package remote

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"path"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/cloudsoda/go-smb2"
)

// Shared folders, as Windows, macOS, Samba and every NAS have them. At the top are the names of the folders the server shares.
// Version 1 of the protocol, the unsafe one, isn't spoken here.

type smbSide struct {
	s   *smb2.Session
	raw net.Conn
	mu  sync.Mutex
	in  map[string]*smb2.Share // the folders that were looked into
}

// what a server says to somebody it doesn't let in
const (
	noAccess      = 0xC0000022
	noSuchUser    = 0xC0000064
	wrongPassword = 0xC000006A
	noLogon       = 0xC000006D
	restricted    = 0xC000006E
	badHours      = 0xC000006F
	badStation    = 0xC0000070
	oldPassword   = 0xC0000071
	disabled      = 0xC0000072
	notThisWay    = 0xC000015B
	mustChange    = 0xC0000224
	lockedOut     = 0xC0000234
)

// and when something isn't there, or not any more
const (
	noShare       = 0xC00000CC
	nameGone      = 0xC00000C9
	notAFolder    = 0xC0000103
	badName       = 0xC0000033
	sessionGone   = 0xC0000203
	sessionOver   = 0xC000035C
	fileClosed    = 0xC0000128
	badNetworkDir = 0xC00000BE
)

// caught turns a panic of the library into a connection that is lost. It has one when a connection is closed while an answer is still
// awaited: then it takes a packet with nothing in it for the answer. Outside of a request nobody else would catch it, and all of Attic
// would go down because of one computer that was switched off.
func caught(err *error) {
	if x := recover(); x != nil {
		*err = errors.Join(ErrReach, fmt.Errorf("the connection broke off in the middle: %v", x))
	}
}

func smbDial(ctx context.Context, raw net.Conn, l Login, dir string) (_ side, _ string, err error) {
	defer caught(&err)
	user, domain := l.User, ""
	if d, u, ok := strings.Cut(user, `\`); ok {
		domain, user = d, u
	}
	i := &smb2.NTLMInitiator{User: user, Password: l.Password, Domain: domain}
	if user == "" {
		i.User = "Guest"
	}
	// Everything somebody with a name asks and hears is signed: nobody on the way can change it, and a server that only takes
	// them for a guest, which some do when the name is wrong, isn't taken for the right one (guest). Guests have nothing to sign with.
	d := &smb2.Dialer{Initiator: i, Negotiator: smb2.Negotiator{RequireMessageSigning: user != ""}}
	s, err := d.DialConn(ctx, raw, l.Host)
	if err != nil {
		var said *smb2.ResponseError
		var odd *smb2.InvalidResponseError
		var late net.Error
		switch {
		case errors.As(err, &said):
			switch said.Code {
			case noAccess, noSuchUser, wrongPassword, noLogon, restricted, badHours, badStation, oldPassword, disabled, notThisWay, mustChange, lockedOut:
				return nil, "", errors.Join(ErrLogin, err)
			}
			return nil, "", errors.Join(ErrFiles, err)
		case errors.Is(err, fs.ErrPermission), errors.As(err, &odd) && strings.Contains(err.Error(), "doesn't support signing"):
			return nil, "", errors.Join(ErrLogin, err)
		case errors.As(err, &odd) && strings.Contains(err.Error(), "STATUS_"): // the first answer of the login already was a no
			return nil, "", errors.Join(ErrLogin, err)
		case ctx.Err() != nil, errors.As(err, &late) && late.Timeout():
			return nil, "", errors.Join(ErrReach, err)
		}
		return nil, "", errors.Join(ErrFiles, err) // somebody took the call and hung up, or said something else: another service, or only version 1
	}
	if user != "" && guest(s) {
		s.WithContext(ctx).Logoff()
		return nil, "", errors.Join(ErrLogin, errors.New("it took the login for a guest"))
	}
	return &smbSide{s: s, raw: raw, in: map[string]*smb2.Share{}}, path.Join("/", dir), nil
}

// guest says whether the server has let somebody in without knowing who they are. The library knows it and doesn't say it, and
// then signs nothing any more, no matter what was asked for. If it can't be found out, it is a yes.
func guest(s *smb2.Session) bool {
	in := reflect.ValueOf(s).Elem().FieldByName("s")
	if in.Kind() != reflect.Pointer || in.IsNil() {
		return true
	}
	flags := in.Elem().FieldByName("sessionFlags")
	return flags.Kind() != reflect.Uint16 || flags.Uint()&3 != 0 // SMB2_SESSION_FLAG_IS_GUEST, SMB2_SESSION_FLAG_IS_NULL
}

// share is the shared folder a path is in, and the rest of the path. At the top it is nil.
func (s *smbSide) share(ctx context.Context, p string) (_ *smb2.Share, _ string, err error) {
	defer caught(&err)
	name, rest, _ := strings.Cut(strings.Trim(p, "/"), "/")
	if name == "" {
		return nil, "", nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	in := s.in[strings.ToLower(name)]
	if in == nil {
		if strings.Contains(name, `\`) || strings.EqualFold(name, "IPC$") { // the second isn't a folder
			return nil, "", fs.ErrNotExist
		}
		// Macs write names Windows doesn't have, such as "a:b", with other signs instead: here they are what they were
		if in, err = s.s.WithContext(ctx).Mount(name, smb2.WithMapPosix()); err != nil {
			return nil, "", smbTold(err)
		}
		s.in[strings.ToLower(name)] = in
	}
	return in, rest, nil
}

// shared is a folder at the top.
type shared string

func (s shared) Name() string       { return string(s) }
func (s shared) Size() int64        { return 0 }
func (s shared) Mode() fs.FileMode  { return fs.ModeDir | 0o555 }
func (s shared) ModTime() time.Time { return time.Unix(0, 0) } // it doesn't say
func (s shared) IsDir() bool        { return true }
func (s shared) Sys() any           { return nil }

func (s *smbSide) list(ctx context.Context, p string) (_ []fs.FileInfo, err error) {
	defer caught(&err)
	in, rest, err := s.share(ctx, p)
	if err != nil {
		return nil, err
	}
	if in != nil {
		l, err := in.WithContext(ctx).ReadDir(rest)
		return l, smbTold(err)
	}
	all, err := s.s.WithContext(ctx).ListShares()
	if err != nil {
		if err = smbTold(err); errors.Is(err, fs.ErrNotExist) {
			return nil, fs.ErrPermission
		}
		return nil, err
	}
	out := []fs.FileInfo{}
	for _, i := range all {
		if i.Type() == smb2.ShareTypeDiskTree && !i.IsSpecial() && !strings.HasSuffix(i.Name, "$") { // the others are printers, or for the server itself
			out = append(out, shared(i.Name))
		}
	}
	return out, nil
}

func (s *smbSide) stat(ctx context.Context, p string) (_ fs.FileInfo, err error) {
	defer caught(&err)
	in, rest, err := s.share(ctx, p)
	if err != nil {
		return nil, err
	}
	if in == nil {
		return shared("/"), nil
	}
	if rest == "" {
		return shared(path.Base(p)), nil
	}
	i, err := in.WithContext(ctx).Stat(rest)
	return i, smbTold(err)
}

func (s *smbSide) open(p string) (_ io.ReadSeekCloser, err error) {
	defer caught(&err)
	ctx := context.Background()
	in, rest, err := s.share(ctx, p)
	if err != nil {
		return nil, err
	}
	if in == nil || rest == "" {
		return nil, fs.ErrInvalid
	}
	f, err := in.Open(rest)
	if err != nil {
		return nil, smbTold(err)
	}
	return smbFile{f}, nil
}

type smbFile struct{ *smb2.File }

func (f smbFile) Read(b []byte) (n int, err error) {
	defer caught(&err)
	n, err = f.File.Read(b)
	if err == io.EOF { // plain, as everybody else says it
		return n, err
	}
	return n, smbTold(err)
}

func (f smbFile) Seek(to int64, from int) (at int64, err error) {
	defer caught(&err)
	return f.File.Seek(to, from)
}

func (f smbFile) Close() (err error) {
	defer caught(&err)
	return f.File.Close()
}

func (s *smbSide) alive() (err error) {
	defer caught(&err)
	ctx, stop := context.WithTimeout(context.Background(), stillThere) // the library waits for ever if the connection ended just before
	defer stop()
	return s.s.WithContext(ctx).Echo()
}

func (s *smbSide) end() {
	defer s.raw.Close()
	var err error
	defer caught(&err)
	ctx, stop := context.WithTimeout(context.Background(), 2*time.Second)
	defer stop()
	s.s.WithContext(ctx).Logoff()
}

// smbTold turns what the server says into what the rest of Attic understands.
func smbTold(err error) error {
	var said *smb2.ResponseError
	var line *smb2.TransportError
	switch {
	case err == nil:
		return nil
	case errors.Is(err, fs.ErrPermission):
		return fs.ErrPermission
	case errors.Is(err, fs.ErrNotExist):
		return fs.ErrNotExist
	case errors.As(err, &line), errors.Is(err, io.ErrClosedPipe), errors.Is(err, net.ErrClosed):
		return errors.Join(ErrReach, err)
	case errors.As(err, &said):
		switch said.Code {
		case noShare, notAFolder, badName, badNetworkDir:
			return fs.ErrNotExist
		case sessionGone, sessionOver, nameGone, fileClosed:
			return errors.Join(ErrReach, err)
		}
		return fmt.Errorf("the server says %#x: %w", said.Code, err)
	}
	return err
}
