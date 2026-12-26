// Package remote looks at files on a server somewhere else, over SFTP or in its shared folders (SMB). It can't change
// anything there: there is no function in here that writes. (Shell only opens the door, for the backup.)
package remote

import (
	"bufio"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"io/fs"
	"net"
	"path"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"

	"github.com/pbarcio/attic/internal/disk"
)

// Login is where to go and who to be there.
type Login struct {
	SMB      bool // shared folders; else SFTP
	Host     string
	Port     int
	User     string     // "" is a guest, which only shared folders know
	Password string     // or the key, for SFTP
	Key      ssh.Signer // nil: with the password
	Known    string     // SFTP: the server's own key, as it was when somebody said "yes, that is my server"; "": nobody has yet
}

// Stranger is a server that shows another key than the one that is known, or one nobody has said yes to.
type Stranger struct {
	Key  string // as in Known; "" when it has none of the kind that is known
	Mark string // what people compare: SHA256:…
}

func (s Stranger) Error() string { return "the server's key is " + s.Mark }

var (
	ErrReach = errors.New("the server can't be reached")
	ErrLogin = errors.New("the server doesn't take the key or the password")
	ErrFiles = errors.New("the server has no SFTP, or no shared folders")
	ErrMany  = errors.New("too many files in one folder")
)

const (
	patience   = 12 * time.Second // for getting in
	folderMax  = 50000            // in one folder
	readAhead  = 1 << 20          // asked for at once: without it every 32 KB would wait for the one before
	stillThere = 20 * time.Second
)

// the kinds of keys a server may have, the best first
var kinds = []string{ssh.KeyAlgoED25519, ssh.KeyAlgoECDSA256, ssh.KeyAlgoECDSA384, ssh.KeyAlgoECDSA521, ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256}

// side is one way to look at the files of a server. The paths are whole ones, beginning with "/".
type side interface {
	list(ctx context.Context, p string) ([]fs.FileInfo, error)
	stat(ctx context.Context, p string) (fs.FileInfo, error)
	open(p string) (io.ReadSeekCloser, error)
	alive() error // asks the server something small
	end()
}

// Conn is a connection. Several can use it at once.
type Conn struct {
	side
	top  string
	dead atomic.Bool
}

func line(k ssh.PublicKey) string {
	return k.Type() + " " + base64.StdEncoding.EncodeToString(k.Marshal())
}

// Mark is the fingerprint of a key that is known.
func Mark(known string) string {
	_, b, _ := strings.Cut(known, " ")
	raw, _ := base64.StdEncoding.DecodeString(b)
	k, err := ssh.ParsePublicKey(raw)
	if err != nil {
		return ""
	}
	return ssh.FingerprintSHA256(k)
}

// Dial connects. dir is the folder everything is looked at from; "" is where the login begins.
func Dial(ctx context.Context, l Login, dir string) (*Conn, error) {
	ctx, stopped := context.WithTimeout(ctx, patience)
	defer stopped()
	raw, err := (&net.Dialer{KeepAlive: 15 * time.Second}).DialContext(ctx, "tcp", net.JoinHostPort(l.Host, strconv.Itoa(l.Port)))
	if err != nil {
		return nil, errors.Join(ErrReach, err)
	}
	raw.SetDeadline(time.Now().Add(patience))
	stop := context.AfterFunc(ctx, func() { raw.SetDeadline(time.Unix(1, 0)) })
	defer stop()
	conn := &Conn{}
	if l.SMB {
		conn.side, conn.top, err = smbDial(ctx, raw, l, dir)
	} else {
		conn.side, conn.top, err = sftpDial(raw, l, dir)
	}
	if err != nil {
		raw.Close()
		return nil, err
	}
	if !stop() { // it took too long after all, and the connection is cut off already
		conn.Close()
		return nil, ErrReach
	}
	raw.SetDeadline(time.Time{})
	go conn.watch(raw)
	return conn, nil
}

type sftpSide struct {
	ssh *ssh.Client
	ftp *sftp.Client
}

// Shell gets into a server and does nothing there: for the backup (internal/backup), which has a folder of its own to write in.
func Shell(ctx context.Context, l Login) (*ssh.Client, error) {
	ctx, stopped := context.WithTimeout(ctx, patience)
	defer stopped()
	raw, err := (&net.Dialer{KeepAlive: 15 * time.Second}).DialContext(ctx, "tcp", net.JoinHostPort(l.Host, strconv.Itoa(l.Port)))
	if err != nil {
		return nil, errors.Join(ErrReach, err)
	}
	raw.SetDeadline(time.Now().Add(patience))
	c, err := getIn(raw, l)
	if err != nil {
		raw.Close()
		return nil, err
	}
	raw.SetDeadline(time.Time{})
	return c, nil
}

func getIn(raw net.Conn, l Login) (*ssh.Client, error) {
	want := kinds
	if kind, _, _ := strings.Cut(l.Known, " "); kind == ssh.KeyAlgoRSA {
		want = []string{ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256}
	} else if kind != "" {
		want = []string{kind}
	}
	var stranger *Stranger
	auth := []ssh.AuthMethod{ssh.Password(l.Password), ssh.KeyboardInteractive(func(_, _ string, ask []string, echo []bool) ([]string, error) {
		out := make([]string, len(ask)) // some servers ask for the password this way
		for i := range ask {
			if echo[i] { // it wants to know something else
				return nil, ErrLogin
			}
			out[i] = l.Password
		}
		return out, nil
	})}
	if l.Key != nil {
		auth = []ssh.AuthMethod{ssh.PublicKeys(l.Key)}
	}
	cfg := &ssh.ClientConfig{User: l.User, Auth: auth, ClientVersion: "SSH-2.0-Attic", HostKeyAlgorithms: want,
		HostKeyCallback: func(_ string, _ net.Addr, k ssh.PublicKey) error { // comes before the login: a stranger learns nothing
			if got := line(k); got != l.Known {
				stranger = &Stranger{Key: got, Mark: ssh.FingerprintSHA256(k)}
				return stranger
			}
			return nil
		}}
	c, chans, reqs, err := ssh.NewClientConn(raw, l.Host, cfg)
	if err != nil {
		switch {
		case stranger != nil:
			return nil, *stranger
		case l.Known != "" && strings.Contains(err.Error(), "no common algorithm for host key"):
			return nil, Stranger{}
		case strings.Contains(err.Error(), "unable to authenticate"), strings.Contains(err.Error(), "unexpected message type 51"): // the second: OpenSSH says no before it has asked anything
			return nil, errors.Join(ErrLogin, err)
		}
		return nil, errors.Join(ErrReach, err)
	}
	return ssh.NewClient(c, chans, reqs), nil
}

func sftpDial(raw net.Conn, l Login, dir string) (side, string, error) {
	client, err := getIn(raw, l)
	if err != nil {
		return nil, "", err
	}
	ftp, err := sftp.NewClient(client, sftp.MaxConcurrentRequestsPerFile(32))
	if err != nil {
		client.Close()
		return nil, "", errors.Join(ErrFiles, err)
	}
	if !path.IsAbs(dir) {
		if dir, err = ftp.RealPath(path.Join(".", dir)); err != nil {
			client.Close()
			return nil, "", errors.Join(ErrFiles, err)
		}
	}
	return &sftpSide{client, ftp}, dir, nil
}

func (s *sftpSide) list(ctx context.Context, p string) ([]fs.FileInfo, error) {
	l, err := s.ftp.ReadDirContext(ctx, p)
	return l, told(err)
}
func (s *sftpSide) stat(_ context.Context, p string) (fs.FileInfo, error) {
	i, err := s.ftp.Stat(p)
	return i, told(err)
}
func (s *sftpSide) open(p string) (io.ReadSeekCloser, error) {
	f, err := s.ftp.Open(p)
	if err != nil {
		return nil, told(err)
	}
	return f, nil
}
func (s *sftpSide) alive() error {
	_, _, err := s.ssh.SendRequest("keepalive@openssh.com", true, nil)
	return err
}
func (s *sftpSide) end() { s.ftp.Close(); s.ssh.Close() }

// watch asks now and then whether the server is still there. A connection that is gone without a word would hang for ever.
func (c *Conn) watch(raw net.Conn) {
	for !c.dead.Load() {
		time.Sleep(stillThere)
		cut := time.AfterFunc(stillThere, func() { raw.Close() })
		err := c.alive()
		cut.Stop()
		if err != nil {
			c.dead.Store(true)
			raw.Close()
			return
		}
	}
}

// Top is the folder on the server everything is looked at from.
func (c *Conn) Top() string { return c.top }

// Dead says whether the connection is gone.
func (c *Conn) Dead() bool { return c.dead.Load() }

// Close ends the connection.
func (c *Conn) Close() {
	if !c.dead.Swap(true) {
		c.end()
	}
}

// heard passes an answer on, and notices when it means that the connection is gone.
func (c *Conn) heard(err error) error {
	if err != nil && Lost(err) && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) && !c.dead.Swap(true) {
		c.end()
	}
	return err
}

// at is the whole path. p has been checked (Clean), so there is no ".." in it.
func (c *Conn) at(p string) string { return path.Join(c.top, "/"+p) }

// Clean checks a path that came from outside. "" is the folder everything begins at.
func Clean(p string) (string, error) {
	p = strings.Trim(p, "/")
	if p == "" {
		return "", nil
	}
	if len(p) > 4000 {
		return "", disk.ErrName
	}
	for part := range strings.SplitSeq(p, "/") {
		if !disk.Good(part) {
			return "", disk.ErrName
		}
	}
	return p, nil
}

func entry(dir string, i fs.FileInfo) disk.Entry {
	e := disk.Entry{Name: i.Name(), Path: disk.Join(dir, i.Name()), Dir: i.IsDir(), Time: i.ModTime()}
	if !e.Dir {
		e.Size = max(i.Size(), 0)
	}
	return e
}

// Found is one thing in a folder on the server.
type Found struct {
	disk.Entry
	Link bool // it is a link that leads to this
}

// List is what is in a folder. left is how many things can't be shown: links that lead nowhere, sockets, names no file here could have.
func (c *Conn) List(ctx context.Context, dir string) (out []Found, left int, err error) {
	list, err := c.list(ctx, c.at(dir))
	if err != nil {
		return nil, 0, c.heard(err)
	}
	if len(list) > folderMax {
		return nil, 0, ErrMany
	}
	for _, i := range list {
		if i.Name() == "." || i.Name() == ".." {
			continue
		}
		if !disk.Good(i.Name()) { // the names are the server's word, and nobody says it is a friendly one
			left++
			continue
		}
		f := Found{Link: i.Mode()&fs.ModeSymlink != 0}
		if f.Link {
			to, err := c.stat(ctx, c.at(disk.Join(dir, i.Name())))
			if err != nil {
				left++
				continue
			}
			i = named{to, i.Name()}
		}
		if !i.IsDir() && !i.Mode().IsRegular() {
			left++
			continue
		}
		f.Entry = entry(dir, i)
		out = append(out, f)
	}
	return out, left, nil
}

type named struct {
	fs.FileInfo
	name string
}

func (n named) Name() string { return n.name }

// Stat looks at one thing.
func (c *Conn) Stat(p string) (disk.Entry, error) {
	i, err := c.stat(context.Background(), c.at(p))
	if err != nil {
		return disk.Entry{}, c.heard(err)
	}
	if !i.IsDir() && !i.Mode().IsRegular() {
		return disk.Entry{}, fs.ErrNotExist
	}
	return entry(disk.Dir(p), named{i, path.Base("/" + p)}), nil
}

// Walk goes through everything below a folder. It doesn't follow links to folders: they could go in a circle.
func (c *Conn) Walk(ctx context.Context, dir string, each func(disk.Entry) error) (left int, err error) {
	return c.walk(ctx, dir, each, 0)
}

func (c *Conn) walk(ctx context.Context, dir string, each func(disk.Entry) error, deep int) (int, error) {
	if deep > 200 {
		return 0, ErrMany
	}
	list, left, err := c.List(ctx, dir)
	if err != nil {
		return left, err
	}
	for _, e := range list {
		if err := ctx.Err(); err != nil {
			return left, err
		}
		if e.Dir && e.Link {
			left++
			continue
		}
		if err := each(e.Entry); err != nil {
			return left, err
		}
		if e.Dir {
			n, err := c.walk(ctx, e.Path, each, deep+1)
			left += n
			if errors.Is(err, fs.ErrPermission) || errors.Is(err, fs.ErrNotExist) {
				left++
			} else if err != nil {
				return left, err
			}
		}
	}
	return left, nil
}

// File is a file on the server. It reads ahead, and starts over when somebody jumps.
type File struct {
	c   *Conn
	f   io.ReadSeekCloser
	buf *bufio.Reader
	at  int64
	end int64
}

// Open opens a file.
func (c *Conn) Open(p string) (*File, disk.Entry, error) {
	e, err := c.Stat(p)
	if err != nil {
		return nil, e, err
	}
	if e.Dir {
		return nil, e, fs.ErrInvalid
	}
	f, err := c.open(c.at(p))
	if err != nil {
		return nil, e, c.heard(err)
	}
	return &File{c: c, f: f, end: e.Size}, e, nil
}

func (f *File) Read(b []byte) (int, error) {
	if f.buf == nil {
		if _, err := f.f.Seek(f.at, io.SeekStart); err != nil {
			return 0, f.c.heard(err)
		}
		f.buf = bufio.NewReaderSize(f.f, readAhead)
	}
	n, err := f.buf.Read(b)
	f.at += int64(n)
	if err != nil && err != io.EOF {
		f.c.heard(err)
	}
	return n, err
}

func (f *File) Seek(to int64, from int) (int64, error) {
	switch from {
	case io.SeekCurrent:
		to += f.at
	case io.SeekEnd:
		to += f.end
	}
	if to < 0 {
		return f.at, fs.ErrInvalid
	}
	if to != f.at {
		f.at, f.buf = to, nil
	}
	return to, nil
}

func (f *File) Close() error { return f.f.Close() }

// told turns what the server says into what the rest of Attic understands.
func told(err error) error {
	var s *sftp.StatusError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &s) && s.FxCode() == sftp.ErrSSHFxPermissionDenied:
		return fs.ErrPermission
	case errors.As(err, &s) && s.FxCode() == sftp.ErrSSHFxNoSuchFile:
		return fs.ErrNotExist
	case errors.Is(err, sftp.ErrSSHFxConnectionLost), errors.Is(err, io.EOF), errors.Is(err, io.ErrClosedPipe):
		return errors.Join(ErrReach, err)
	}
	return err
}

// Lost says whether an error means that the connection broke, so that it is worth trying again.
func Lost(err error) bool {
	var n net.Error
	return errors.Is(err, ErrReach) || errors.Is(err, sftp.ErrSSHFxConnectionLost) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.ErrClosedPipe) || errors.Is(err, net.ErrClosed) || errors.As(err, &n)
}
