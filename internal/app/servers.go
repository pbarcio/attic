package app

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"golang.org/x/crypto/ssh"

	"github.com/pbarcio/attic/internal/disk"
	"github.com/pbarcio/attic/internal/remote"
)

// Servers: looking at files on another server, over SFTP or in its shared folders (SMB), downloading them and copying them into Attic. Nothing over there can
// be changed from here. Only an owner can do it, only from home (config.go), and opening one asks for the passkey again.

const (
	openFor = 30 * time.Minute // a server stays open in a browser, counted from the last time it was used
	lineFor = 2 * time.Minute  // a connection nobody uses is kept
)

type server struct {
	ID     int64  `json:"id"`
	Kind   string `json:"kind"`  // sftp or smb
	Login  string `json:"login"` // key, password or guest
	Name   string `json:"name"`
	Host   string `json:"host"`
	Port   int    `json:"port"`
	User   string `json:"user"`
	Dir    string `json:"dir"`
	Public string `json:"public"` // Attic's key, the half everybody may see
	Mark   string `json:"mark"`   // the server's fingerprint, once somebody has said yes to it
	Used   int64  `json:"used"`
	Open   bool   `json:"open"`
	known  string
	key    []byte
	secret []byte // the password, encrypted
}

const serverRow = "id, kind, login, secret, name, host, port, user, dir, public, known, key, used"

func (s *server) row() []any {
	return []any{&s.ID, &s.Kind, &s.Login, &s.secret, &s.Name, &s.Host, &s.Port, &s.User, &s.Dir, &s.Public, &s.known, &s.key, &s.Used}
}

// ---- the keys

// vault is what the private keys are encrypted with. It is in a file beside the database: whoever finds only a copy of the
// database can't use them.
func (a *App) vault() (cipher.AEAD, error) {
	a.vaultMu.Lock()
	defer a.vaultMu.Unlock()
	file := filepath.Join(a.cfg.Data, "servers.key")
	b, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		b = make([]byte, 32)
		rand.Read(b)
		var f *os.File
		if f, err = os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600); err != nil {
			return nil, err
		}
		_, err = f.Write(b)
		if err == nil {
			err = f.Sync()
		}
		if cerr := f.Close(); err == nil {
			err = cerr
		}
	}
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(b)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// passwordFor is what a password is tied to: it can't be sent to another server, or for somebody else, than it was typed in for.
func (s server) passwordFor(person int64) []byte {
	return fmt.Appendf(nil, "%d password %s %s %d %s", person, s.Kind, s.Host, s.Port, s.User)
}

// newKey makes a pair of keys. The private one leaves this function encrypted.
func (a *App) newKey(person int64) (public string, private []byte, err error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", nil, err
	}
	k, err := ssh.NewPublicKey(pub)
	if err != nil {
		return "", nil, err
	}
	der, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		return "", nil, err
	}
	v, err := a.vault()
	if err != nil {
		return "", nil, err
	}
	nonce := make([]byte, v.NonceSize())
	rand.Read(nonce)
	public = strings.TrimSpace(string(ssh.MarshalAuthorizedKey(k)))
	return public, v.Seal(nonce, nonce, der, []byte(fmt.Sprint(person, " ", public))), nil
}

func (a *App) login(person int64, s server) (remote.Login, error) {
	l := remote.Login{SMB: s.Kind == "smb", Host: s.Host, Port: s.Port, User: s.User, Known: s.known}
	if s.Login == "guest" {
		l.User = ""
		return l, nil
	}
	v, err := a.vault()
	if err != nil {
		return l, err
	}
	n := v.NonceSize()
	if s.Login == "password" {
		if len(s.secret) < n {
			return l, no(409, "badlogin")
		}
		b, err := v.Open(nil, s.secret[:n], s.secret[n:], s.passwordFor(person))
		if err != nil {
			return l, no(409, "badlogin") // the file with the key for it is another one now: it has to be typed in again
		}
		l.Password = string(b)
		return l, nil
	}
	if len(s.key) < n {
		return l, no(409, "nokey")
	}
	der, err := v.Open(nil, s.key[:n], s.key[n:], []byte(fmt.Sprint(person, " ", s.Public)))
	if err != nil {
		return l, no(409, "nokey") // the file with the key for the keys is another one now
	}
	k, err := x509.ParsePKCS8PrivateKey(der)
	if err != nil {
		return l, err
	}
	l.Key, err = ssh.NewSignerFromKey(k)
	return l, err
}

// ---- connections, one for each server, for everything that needs it at the moment

type lines struct {
	mu   sync.Mutex
	open map[int64]*held
}

type held struct {
	mu    sync.Mutex // while it is being connected
	conn  *remote.Conn
	users int
}

// line gives a connection to a server; what comes back with it has to be called at the end.
func (a *App) line(ctx context.Context, person int64, s server) (*remote.Conn, func(), error) {
	a.lines.mu.Lock()
	h := a.lines.open[s.ID]
	if h == nil {
		h = &held{}
		a.lines.open[s.ID] = h
	}
	a.lines.mu.Unlock()
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.conn == nil || h.conn.Dead() {
		if h.conn != nil {
			h.conn.Close()
			h.conn = nil
		}
		l, err := a.login(person, s)
		if err != nil {
			return nil, nil, err
		}
		conn, err := remote.Dial(ctx, l, s.Dir)
		if err != nil {
			return nil, nil, a.lineFail(s, err)
		}
		h.conn, h.users = conn, 0
	}
	conn := h.conn
	h.users++
	var once sync.Once
	return conn, func() {
		once.Do(func() {
			h.mu.Lock()
			defer h.mu.Unlock()
			if h.conn != conn {
				return
			}
			if h.users--; h.users > 0 {
				return
			}
			time.AfterFunc(lineFor, func() {
				h.mu.Lock()
				defer h.mu.Unlock()
				if h.conn == conn && h.users == 0 {
					conn.Close()
					h.conn = nil
				}
			})
		})
	}, nil
}

// hangUp ends the connection to a server: it is another one now, or gone.
func (a *App) hangUp(id int64) {
	a.lines.mu.Lock()
	h := a.lines.open[id]
	delete(a.lines.open, id)
	a.lines.mu.Unlock()
	if h != nil {
		h.mu.Lock()
		if h.conn != nil {
			h.conn.Close()
			h.conn = nil
		}
		h.mu.Unlock()
	}
}

func (a *App) lineFail(s server, err error) error {
	var st remote.Stranger
	switch {
	case errors.As(err, &st):
		return fail{Status: 409, Code: "stranger", Params: map[string]any{"mark": st.Mark, "known": remote.Mark(s.known)}}
	case errors.Is(err, remote.ErrLogin):
		return no(409, map[string]string{"key": "nologin", "password": "badlogin", "guest": "noguest"}[s.Login])
	case errors.Is(err, remote.ErrFiles) && s.Kind == "smb":
		return no(409, "nosmb")
	case errors.Is(err, remote.ErrFiles):
		return no(409, "nosftp")
	case errors.Is(err, remote.ErrReach) && strings.HasSuffix(strings.ToLower(s.Host), ".local"):
		return no(502, "nolocal")
	case errors.Is(err, remote.ErrReach):
		return no(502, "noserver")
	}
	return err
}

// ---- who may

// far is around everything here. home: somebody asks from home, or it was allowed from everywhere.
func far(do func(*call, server) error) func(*call) error {
	return func(c *call) error {
		if err := c.mayFar(); err != nil {
			return err
		}
		s := server{}
		if err := c.a.db.QueryRow("SELECT "+serverRow+" FROM servers WHERE id = ? AND person = ?", c.id(), c.p.ID).Scan(s.row()...); err != nil {
			return err
		}
		s.Mark = remote.Mark(s.known)
		return do(c, s)
	}
}

func (c *call) mayFar() error {
	switch {
	case c.a.cfg.Servers == "off":
		return no(403, "noservers")
	case c.a.cfg.Servers != "anywhere" && !c.a.cfg.home(c.r):
		return no(403, "away")
	}
	return nil
}

func (c *call) openKey(id int64) string { return fmt.Sprint(id, " ", c.s.hash) }

// inside is around what looks into a server: it has to have been opened in this browser, with the passkey.
func inside(do func(*call, server) error) func(*call) error {
	return far(func(c *call, s server) error {
		a, k, now := c.a, c.openKey(s.ID), c.a.now()
		a.lines.mu.Lock()
		at, ok := a.opened[k]
		if ok = ok && now.Sub(at) < openFor; ok {
			a.opened[k] = now
		} else {
			delete(a.opened, k)
		}
		a.lines.mu.Unlock()
		if !ok {
			return no(409, "closed")
		}
		return do(c, s)
	})
}

// ---- the list

func (c *call) serverList() error {
	if err := c.mayFar(); err != nil {
		return err
	}
	rows, err := c.a.db.Query("SELECT "+serverRow+" FROM servers WHERE person = ? ORDER BY name COLLATE NOCASE", c.p.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	out := []server{}
	for rows.Next() {
		s := server{}
		if err := rows.Scan(s.row()...); err != nil {
			return err
		}
		s.Mark = remote.Mark(s.known)
		c.a.lines.mu.Lock()
		at, ok := c.a.opened[c.openKey(s.ID)]
		c.a.lines.mu.Unlock()
		s.Open = ok && c.a.now().Sub(at) < openFor
		out = append(out, s)
	}
	return c.json(map[string]any{"items": out})
}

type serverSaid struct {
	Kind, Login, Name, Host, User, Dir string
	Port                               int
	Password                           *string // not there: as it was
	Connect                            bool    // only keep it if it can be opened, and open it
	Trust                              string  // for that: the fingerprint somebody has seen
}

// address takes apart what people know as an address: smb://tower/Media, sftp://sam@tower:2222, or \\tower\Media as Windows
// writes it. A login or a folder that was said in a field of its own counts more.
func (q *serverSaid) address() {
	h, ok := strings.TrimSpace(q.Host), false
	if strings.HasPrefix(h, `\\`) {
		h = "smb://" + strings.ReplaceAll(h[2:], `\`, "/")
	}
	how, rest, whole := strings.Cut(h, "://")
	if ok = whole || q.Kind == "smb"; !whole { // nothing else can be meant by 192.168.1.10/Media there
		rest = h
	} else if how = strings.ToLower(how); how == "smb" || how == "cifs" {
		q.Kind = "smb"
	} else if how == "sftp" || how == "ssh" {
		q.Kind = "sftp"
	} else {
		return // some other kind of address: it is refused later
	}
	rest, dir, _ := strings.Cut(rest, "/")
	if q.Dir = strings.TrimSpace(q.Dir); q.Dir == "" && ok {
		if q.Dir, _ = url.PathUnescape(strings.Trim(dir, "/")); q.Dir != "" && q.Kind == "sftp" {
			q.Dir = "/" + q.Dir
		}
	} else if !ok && dir != "" {
		return
	}
	if at := strings.LastIndex(rest, "@"); at >= 0 && ok {
		if user, _ := url.PathUnescape(rest[:at]); strings.TrimSpace(q.User) == "" {
			q.User, _, _ = strings.Cut(user, ":") // a password doesn't belong into an address
		}
		rest = rest[at+1:]
	}
	if name, port, err := net.SplitHostPort(rest); err == nil {
		if n, err := strconv.Atoi(port); err == nil {
			q.Port, rest = n, name
		}
	}
	q.Host = rest
}

// check puts in order what somebody has entered, and says what doesn't work about it.
func (q serverSaid) check() (_ serverSaid, err error) {
	odd := func(s string, more string) bool {
		return s == "" || len(s) > 255 || strings.HasPrefix(s, "-") || strings.ContainsFunc(s, func(r rune) bool { return r <= 32 || r == 127 }) || strings.ContainsAny(s, more)
	}
	if len(q.Host) > 4000 {
		return q, no(400, "host")
	}
	q.address()
	switch q.Kind {
	case "", "sftp":
		q.Kind = "sftp"
	case "smb":
	default:
		return q, no(400, "question")
	}
	smb := q.Kind == "smb"
	if q.Login == "" {
		if q.Login = "key"; smb {
			q.Login = "password"
		}
	}
	if !(q.Login == "password" || q.Login == "key" && !smb || q.Login == "guest" && smb) {
		return q, no(400, "question")
	}
	q.Host, q.User, q.Dir = strings.Trim(strings.TrimSpace(q.Host), "[]"), strings.TrimSpace(q.User), strings.TrimSpace(q.Dir)
	if q.Port == 0 {
		if q.Port = 22; smb {
			q.Port = 445
		}
	}
	if odd(q.Host, "/@?#[]") || q.Port < 1 || q.Port > 65535 {
		return q, no(400, "host")
	}
	switch {
	case q.Login == "guest":
		q.User, q.Password = "", nil
	case smb: // names there may have blanks, and a domain in front
		if q.User == "" || len(q.User) > 255 || strings.ContainsAny(q.User, "/:") || strings.ContainsFunc(q.User, unicode.IsControl) {
			return q, no(400, "user")
		}
	case odd(q.User, "/:@"):
		return q, no(400, "user")
	}
	if q.Password != nil && (q.Login != "password" || *q.Password == "") {
		q.Password = nil
	}
	if q.Password != nil && len(*q.Password) > 1024 {
		return q, no(400, "long")
	}
	if q.Name = strings.Join(strings.Fields(q.Name), " "); q.Name == "" {
		q.Name = q.Host
	}
	if len(q.Name) > 100 || strings.ContainsFunc(q.Name, func(r rune) bool { return r < 32 || r == 127 }) {
		return q, no(400, "name")
	}
	if len(q.Dir) > 4000 || strings.ContainsRune(q.Dir, 0) {
		return q, no(400, "name")
	}
	if smb {
		if q.Dir, err = remote.Clean(strings.ReplaceAll(q.Dir, `\`, "/")); err != nil {
			return q, err
		}
	} else if q.Dir != "" {
		q.Dir = path.Clean(q.Dir)
	}
	return q, nil
}

// secrets gives a server what it signs in with: a key of its own, or the password that was typed in.
func (c *call) secrets(s *server, password *string) (err error) {
	switch {
	case s.Login == "key" && s.Public == "":
		s.Public, s.key, err = c.a.newKey(c.p.ID)
	case s.Login == "password" && password != nil:
		v, err := c.a.vault()
		if err != nil {
			return err
		}
		nonce := make([]byte, v.NonceSize())
		rand.Read(nonce)
		s.secret = v.Seal(nonce, nonce, []byte(*password), s.passwordFor(c.p.ID))
	case s.Login == "password" && len(s.secret) == 0:
		return no(400, "needpassword")
	}
	if s.Login != "password" {
		s.secret = []byte{}
	}
	if s.Login != "key" {
		s.Public, s.key = "", []byte{}
	}
	return err
}

// tryOut connects with what isn't saved yet.
func (c *call) tryOut(s *server, trust string) error {
	l, err := c.a.login(c.p.ID, *s)
	if err != nil {
		return err
	}
	conn, err := remote.Dial(c.r.Context(), l, s.Dir)
	var st remote.Stranger
	if errors.As(err, &st) {
		before := remote.Mark(l.Known)
		if l.Known != "" { // it has shown nothing but that it is another one
			l.Known = ""
			if _, err = remote.Dial(c.r.Context(), l, s.Dir); !errors.As(err, &st) {
				return c.a.lineFail(*s, err)
			}
		}
		if trust == "" || trust != st.Mark {
			return fail{Status: 409, Code: "stranger", Params: map[string]any{"mark": st.Mark, "known": before}}
		}
		s.known, l.Known = st.Key, st.Key
		conn, err = remote.Dial(c.r.Context(), l, s.Dir)
		if err == nil {
			c.note("servertrust", "", "", s.Name)
		}
	}
	if err != nil {
		return c.a.lineFail(*s, err)
	}
	defer conn.Close()
	return begins(conn)
}

// begins says whether the folder everything begins in is there.
func begins(conn *remote.Conn) error {
	switch _, err := conn.Stat(""); {
	case err == nil:
		return nil
	case errors.Is(err, fs.ErrPermission):
		return no(403, "notallowed")
	case remote.Lost(err):
		return no(502, "noserver")
	}
	return no(409, "nofolder")
}

// isOpen lets this browser look into a server for a while.
func (c *call) isOpen(s server) error {
	now := c.a.now()
	c.a.lines.mu.Lock()
	for k, at := range c.a.opened {
		if now.Sub(at) > openFor {
			delete(c.a.opened, k)
		}
	}
	c.a.opened[c.openKey(s.ID)] = now
	c.a.lines.mu.Unlock()
	if _, err := c.a.db.Exec("UPDATE servers SET used = ? WHERE id = ?", now.Unix(), s.ID); err != nil {
		return err
	}
	c.note("serveropen", "", "", s.Name)
	return nil
}

// about is what is said about a server that was made or changed.
func (s server) about() map[string]any {
	return map[string]any{"id": s.ID, "public": s.Public, "kind": s.Kind, "login": s.Login, "name": s.Name, "host": s.Host, "port": s.Port, "user": s.User, "dir": s.Dir}
}

func (s *server) said(q serverSaid) {
	s.Kind, s.Login, s.Name, s.Host, s.Port, s.User, s.Dir = q.Kind, q.Login, q.Name, q.Host, q.Port, q.User, q.Dir
}

func (c *call) serverNew() error {
	if err := c.mayFar(); err != nil {
		return err
	}
	var q serverSaid
	if err := c.read(&q); err != nil {
		return err
	}
	q, err := q.check()
	if err != nil {
		return err
	}
	var s server
	s.said(q)
	if err := c.secrets(&s, q.Password); err != nil {
		return err
	}
	if q.Connect {
		if err := c.tryOut(&s, q.Trust); err != nil {
			return err
		}
	}
	res, err := c.a.db.Exec("INSERT INTO servers (person, kind, login, name, host, port, user, dir, public, key, secret, known, created) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)", c.p.ID, s.Kind, s.Login, s.Name, s.Host, s.Port, s.User, s.Dir, s.Public, s.key, s.secret, s.known, c.a.now().Unix())
	if err != nil {
		return err
	}
	s.ID, _ = res.LastInsertId()
	c.note("server", "", "", q.Name)
	if q.Connect {
		if err := c.isOpen(s); err != nil {
			return err
		}
	}
	return c.json(s.about())
}

func (c *call) serverChange(s server) error {
	var q serverSaid
	if err := c.read(&q); err != nil {
		return err
	}
	q, err := q.check()
	if err != nil {
		return err
	}
	if q.Host != s.Host || q.Port != s.Port || q.Kind != s.Kind { // another server: somebody has to say yes to it again
		s.known = ""
	}
	if q.Host != s.Host || q.Port != s.Port || q.Kind != s.Kind || q.User != s.User { // and type in the password for it
		s.secret = nil
	}
	s.said(q)
	if err := c.secrets(&s, q.Password); err != nil {
		return err
	}
	if q.Connect {
		if err := c.tryOut(&s, q.Trust); err != nil {
			return err
		}
	}
	if _, err = c.a.db.Exec("UPDATE servers SET kind = ?, login = ?, name = ?, host = ?, port = ?, user = ?, dir = ?, known = ?, public = ?, key = ?, secret = ? WHERE id = ?", s.Kind, s.Login, s.Name, s.Host, s.Port, s.User, s.Dir, s.known, s.Public, s.key, s.secret, s.ID); err != nil {
		return err
	}
	c.a.hangUp(s.ID)
	if q.Connect {
		if err := c.isOpen(s); err != nil {
			return err
		}
	}
	return c.json(s.about())
}

// serverKey makes a new key. The old one is gone for good.
func (c *call) serverKey(s server) error {
	if s.Login != "key" {
		return no(400, "question")
	}
	public, private, err := c.a.newKey(c.p.ID)
	if err != nil {
		return err
	}
	if _, err := c.a.db.Exec("UPDATE servers SET public = ?, key = ? WHERE id = ?", public, private, s.ID); err != nil {
		return err
	}
	c.a.hangUp(s.ID)
	return c.json(map[string]any{"public": public})
}

func (c *call) serverDrop(s server) error {
	if _, err := c.a.db.Exec("DELETE FROM servers WHERE id = ?", s.ID); err != nil {
		return err
	}
	c.a.hangUp(s.ID)
	c.note("serverdrop", "", "", s.Name)
	return nil
}

// serverOpen connects. The first time, and when the server's key has changed, somebody has to say yes to its fingerprint:
// they send the one they have seen, so that nothing can come in between.
func (c *call) serverOpen(s server) error {
	var q struct{ Trust string }
	if err := c.read(&q); err != nil {
		return err
	}
	conn, end, err := c.a.line(c.r.Context(), c.p.ID, s)
	var f fail
	if errors.As(err, &f) && f.Code == "stranger" {
		l, lerr := c.a.login(c.p.ID, s)
		if lerr != nil {
			return lerr
		}
		l.Known = "" // whatever kind of key it has now
		var st remote.Stranger
		if _, derr := remote.Dial(c.r.Context(), l, s.Dir); !errors.As(derr, &st) {
			return c.a.lineFail(s, derr)
		}
		if q.Trust == "" || q.Trust != st.Mark {
			f.Params["mark"] = st.Mark
			return f
		}
		if _, err := c.a.db.Exec("UPDATE servers SET known = ? WHERE id = ?", st.Key, s.ID); err != nil {
			return err
		}
		c.note("servertrust", "", "", s.Name)
		s.known = st.Key
		conn, end, err = c.a.line(c.r.Context(), c.p.ID, s)
	}
	if err != nil {
		return err
	}
	defer end()
	if err := begins(conn); err != nil {
		return err
	}
	if err := c.isOpen(s); err != nil {
		return err
	}
	return c.json(map[string]any{"top": conn.Top()})
}

func (c *call) serverClose(s server) error {
	c.a.lines.mu.Lock()
	delete(c.a.opened, c.openKey(s.ID))
	c.a.lines.mu.Unlock()
	return nil
}

// ---- looking around

// at asks a server something, a second time if the connection turns out to be gone.
func (c *call) at(s server, do func(*remote.Conn) error) error {
	for try := 0; ; try++ {
		conn, end, err := c.a.line(c.r.Context(), c.p.ID, s)
		if err != nil {
			return err
		}
		err = do(conn)
		end()
		if err == nil || c.done || try > 0 || !remote.Lost(err) {
			return farFail(err)
		}
		conn.Close()
	}
}

func farFail(err error) error {
	switch {
	case errors.Is(err, fs.ErrPermission):
		return no(403, "notallowed")
	case errors.Is(err, remote.ErrMany):
		return no(413, "big")
	case remote.Lost(err):
		return no(502, "noserver")
	}
	return err
}

func (c *call) serverFiles(s server) error {
	p, err := remote.Clean(c.query("path"))
	if err != nil {
		return err
	}
	return c.at(s, func(conn *remote.Conn) error {
		list, left, err := conn.List(c.r.Context(), p)
		if err != nil {
			return err
		}
		out := make([]item, 0, len(list))
		for _, e := range list {
			out = append(out, item{Path: e.Path, Name: e.Name, Folder: e.Dir, Size: e.Size, Time: e.Time.Unix()})
		}
		return c.json(map[string]any{"items": out, "left": left})
	})
}

func (c *call) serverRaw(s server) error {
	p, err := remote.Clean(c.query("path"))
	if err != nil {
		return err
	}
	return c.at(s, func(conn *remote.Conn) error {
		f, e, err := conn.Open(p)
		if errors.Is(err, fs.ErrInvalid) {
			return no(400, "folder")
		} else if err != nil {
			return err
		}
		defer f.Close()
		sendHeaders(c.w.Header(), e.Name, c.query("download") != "", c.query("text") != "")
		c.w.Header().Set("ETag", tag(e, 0))
		c.done = true
		http.ServeContent(c.w, c.r, "", e.Time, f)
		return nil
	})
}

// onServer is a server as something to make a ZIP of.
type onServer struct {
	c    *call
	conn *remote.Conn
}

func (o onServer) Stat(p string) (disk.Entry, error) { return o.conn.Stat(p) }
func (o onServer) Read(p string) (io.ReadCloser, disk.Entry, error) {
	f, e, err := o.conn.Open(p)
	if err != nil {
		return nil, e, err
	}
	return f, e, nil
}
func (o onServer) Walk(p string, each func(disk.Entry) error) error {
	_, err := o.conn.Walk(o.c.r.Context(), p, each)
	return err
}

func farPaths(list []string) ([]string, error) {
	if len(list) == 0 || len(list) > 1000 {
		return nil, no(400, "question")
	}
	for i, p := range list {
		var err error
		if list[i], err = remote.Clean(p); err != nil {
			return nil, err
		}
	}
	return list, nil
}

func (c *call) serverZip(s server) error {
	paths, err := farPaths(c.r.URL.Query()["path"])
	if err != nil {
		return err
	}
	return c.at(s, func(conn *remote.Conn) error {
		name := s.Name + ".zip"
		if len(paths) == 1 && paths[0] != "" {
			name = path.Base(paths[0]) + ".zip"
		}
		spots := make([]spot, len(paths))
		for i, p := range paths {
			spots[i] = spot{onServer{c, conn}, p}
		}
		return c.sendZip(spots, name)
	})
}

// serverCopy brings files and folders from the server into Attic. It goes on when the browser is closed.
func (c *call) serverCopy(s server) error {
	var q struct {
		Paths []string
		To    place
	}
	if err := c.read(&q); err != nil {
		return err
	}
	paths, err := farPaths(q.Paths)
	if err != nil {
		return err
	}
	to, dir, err := c.where(q.To.Space, q.To.Path)
	if err != nil {
		return err
	}
	if e, err := to.Stat(dir); err != nil {
		return err
	} else if !e.Dir {
		return no(404, "gone")
	}
	title := s.Name
	if len(paths) == 1 && paths[0] != "" {
		title = path.Base(paths[0])
	}
	return c.background(&job{What: "fetch", Title: title, Space: q.To.Space, Path: dir}, func(ctx context.Context, j *job) error {
		return farFail(c.fetch(ctx, j, s, paths, to, dir))
	})
}

type take struct { // one file or folder on the server, and where it goes
	from string
	to   string // below the folder everything goes to
	disk.Entry
}

func (c *call) fetch(ctx context.Context, j *job, s server, paths []string, to *disk.Space, dir string) error {
	conn, end, err := c.a.line(ctx, c.p.ID, s)
	if err != nil {
		return err
	}
	defer func() { end() }()
	// first what there is, so that somebody can see how far it is, and learns now that it doesn't fit
	var list []take
	var size int64
	add := func(t take) error {
		if len(list) >= 200000 {
			return remote.ErrMany
		}
		list = append(list, t)
		size += t.Size
		return nil
	}
	left := 0
	for _, p := range paths {
		e, err := conn.Stat(p)
		if err != nil {
			return err
		}
		top := e.Name
		if p == "" {
			top = strings.ReplaceAll(s.Name, "/", "-")
		}
		if err := add(take{p, top, e}); err != nil {
			return err
		}
		if e.Dir {
			n, err := conn.Walk(ctx, p, func(e disk.Entry) error { return add(take{e.Path, top + "/" + strings.TrimPrefix(e.Path, p+"/"), e}) })
			if left += n; err != nil {
				return err
			}
		}
	}
	files := 0
	for _, t := range list {
		if !t.Dir {
			files++
		}
	}
	j.change(func() { j.Size, j.Of, j.Left = size, files, left })
	if err := c.a.room(c.p, to, size); err != nil {
		return err
	}
	renamed := map[string]string{} // a folder on top may get another name, because there is one with that name already
	for _, t := range list {
		if err := ctx.Err(); err != nil {
			return err
		}
		head, rest, below := strings.Cut(t.to, "/")
		if !below && t.Dir {
			at, err := to.MkdirFree(dir, head)
			if err != nil {
				return err
			}
			renamed[head] = at
			if err := c.a.placed(to, at); err != nil {
				return err
			}
			c.note("fetch", to.Key, at, s.Name)
			continue
		}
		at := disk.Join(dir, head)
		if below {
			at = renamed[head] + "/" + rest
		}
		if t.Dir {
			if err := to.Folders(at); err != nil {
				return err
			}
			if err := c.a.placed(to, at); err != nil {
				return err
			}
			continue
		}
		name, err := disk.Name(path.Base(at))
		if err != nil {
			j.change(func() { j.Left++ })
			continue
		}
		got, err := c.a.bring(ctx, c.p, to, coming{dir: disk.Dir(at), name: name, size: t.Size, time: t.Time, again: true, open: func(from int64) (io.ReadCloser, error) {
			if conn.Dead() {
				end()
				next, nextEnd, err := c.a.line(ctx, c.p.ID, s)
				if err != nil {
					var f fail
					if errors.As(err, &f) && f.Code == "noserver" {
						return nil, remote.ErrReach // it may come back
					}
					return nil, err
				}
				conn, end = next, nextEnd
			}
			f, e, err := conn.Open(t.from)
			if err != nil {
				return nil, err
			}
			if e.Size != t.Size || !e.Time.Equal(t.Time) {
				f.Close()
				return nil, no(409, "moving")
			}
			f.Seek(from, io.SeekStart)
			return f, nil
		}}, j)
		if errors.Is(err, fs.ErrPermission) || errors.Is(err, fs.ErrNotExist) || isCode(err, "moving") {
			j.change(func() { j.Left++; j.Size -= t.Size })
			continue
		} else if err != nil {
			return err
		}
		if !below {
			c.note("fetch", to.Key, got, s.Name)
		}
		j.change(func() { j.Files++ })
	}
	return nil
}

func isCode(err error, code string) bool {
	var f fail
	return errors.As(err, &f) && f.Code == code
}
