package app

import (
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-webauthn/webauthn/webauthn"
	"golang.org/x/text/unicode/norm"
)

// Person is somebody with files here.
type Person struct {
	ID       int64
	Name     string
	Slug     string // the name of their folder; never changes
	Role     string
	Quota    int64 // 0 = no limit
	Disabled bool
	Handle   []byte
	keys     []webauthn.Credential
}

// what a passkey wants to know about somebody
func (p *Person) WebAuthnID() []byte                         { return p.Handle }
func (p *Person) WebAuthnName() string                       { return p.Name }
func (p *Person) WebAuthnDisplayName() string                { return p.Name }
func (p *Person) WebAuthnCredentials() []webauthn.Credential { return p.keys }

// Session is a device somebody is signed in on.
type Session struct {
	ID    int64
	Kind  string
	Seen  int64
	Fresh int64 // when they last showed that it is them
	App   int64 // a page of the website inside the app: the session of the app it belongs to
	hash  string

	// of a key for an app; see keys.go
	Name       string
	Scope      string
	Space, Dir string // the only folder it is for; "": all of them
	Home       bool
	Expires    int64
}

// device is the session that stands for the whole device: a page inside the app belongs to the app. The app asks who is there (Face ID)
// for its pages, too, so those are as fresh as it is.
func (s *Session) device() int64 {
	if s.App != 0 {
		return s.App
	}
	return s.ID
}

const (
	sessionFor = 30 * 24 * time.Hour // without being used
	freshFor   = 10 * time.Minute
)

const personRow = "p.id, p.name, p.slug, p.role, p.quota, p.disabled, p.handle"

func (p *Person) row() []any {
	return []any{&p.ID, &p.Name, &p.Slug, &p.Role, &p.Quota, &p.Disabled, &p.Handle}
}

func (a *App) personBy(where string, arg any) (*Person, error) {
	p := &Person{}
	if err := a.db.QueryRow("SELECT "+personRow+" FROM people p WHERE "+where, arg).Scan(p.row()...); err != nil {
		return nil, err
	}
	rows, err := a.db.Query("SELECT data FROM passkeys WHERE person = ?", p.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var data string
		var k webauthn.Credential
		if err := rows.Scan(&data); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(data), &k); err != nil {
			return nil, err
		}
		p.keys = append(p.keys, k)
	}
	return p, rows.Err()
}

// cookie is the name of the cookie. With __Host- in front a browser takes it only over https, for this address alone and from itself.
func (a *App) cookie(r *http.Request, name string) string {
	if a.https(r) {
		return "__Host-" + name
	}
	return name
}

func (c *call) setCookie(name, value string, age time.Duration) {
	k := &http.Cookie{Name: c.a.cookie(c.r, name), Value: value, Path: "/", HttpOnly: true, Secure: c.a.https(c.r), SameSite: http.SameSiteLaxMode, MaxAge: int(age.Seconds())}
	if value == "" {
		k.MaxAge = -1
	}
	http.SetCookie(c.w, k)
}

func (c *call) cookie(name string) string {
	if k, err := c.r.Cookie(c.a.cookie(c.r, name)); err == nil {
		return k.Value
	}
	return ""
}

// whoAsks finds out who it is, from the cookie of a browser or the key of an app.
func (c *call) whoAsks(dav bool) error {
	kind, key := "web", c.cookie("attic")
	if h, ok := strings.CutPrefix(c.r.Header.Get("Authorization"), "Bearer "); ok {
		if kind, key = "app", h; strings.HasPrefix(h, keyMark) {
			kind = "key"
		}
	} else if dav { // a program that opens Attic like a disk. It has the key as its password, and a cookie doesn't count
		_, key, _ = c.r.BasicAuth()
		kind = "key"
	}
	if key == "" {
		return nil
	}
	p, s := &Person{}, &Session{hash: hash(key)}
	err := c.a.db.QueryRow("SELECT "+personRow+", s.id, s.kind, s.seen, max(s.fresh, coalesce((SELECT a.fresh FROM sessions a WHERE a.id = s.app), 0)), s.app, s.name, s.scope, s.space, s.dir, s.home, s.expires FROM sessions s JOIN people p ON p.id = s.person WHERE s.hash = ? AND s.kind = ?", s.hash, kind).
		Scan(append(p.row(), &s.ID, &s.Kind, &s.Seen, &s.Fresh, &s.App, &s.Name, &s.Scope, &s.Space, &s.Dir, &s.Home, &s.Expires)...)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	} else if err != nil {
		return err
	}
	now := c.a.now()
	if p.Disabled || (s.Kind == "web" && now.Sub(time.Unix(s.Seen, 0)) > sessionFor) || (s.Kind == "app" && now.Sub(time.Unix(s.Seen, 0)) > appFor) || (s.Expires > 0 && now.Unix() >= s.Expires) {
		return nil
	}
	if s.Home && !c.a.cfg.home(c.r) {
		return no(403, "away")
	}
	if now.Unix()-s.Seen > 300 {
		if _, err := c.a.db.Exec("UPDATE sessions SET seen = ?, ip = ? WHERE id = ?", now.Unix(), c.ip, s.ID); err != nil {
			return err
		}
		if s.Kind == "web" {
			c.setCookie("attic", key, sessionFor)
		}
	}
	c.p, c.s = p, s
	return nil
}

// device is what a browser calls itself, in words people know.
func device(ua string) string {
	has := func(s string) bool { return strings.Contains(ua, s) }
	on := "a computer"
	switch {
	case has("iPhone"):
		on = "iPhone"
	case has("iPad"):
		on = "iPad"
	case has("Android"):
		on = "Android"
	case has("Mac OS X"):
		on = "Mac"
	case has("Windows"):
		on = "Windows"
	case has("CrOS"):
		on = "Chromebook"
	case has("Linux"):
		on = "Linux"
	}
	with := ""
	switch {
	case has("Edg/"), has("EdgiOS/"):
		with = "Edge"
	case has("Firefox/"), has("FxiOS/"):
		with = "Firefox"
	case has("Chrome/"), has("CriOS/"):
		with = "Chrome"
	case has("Safari/"):
		with = "Safari"
	default:
		return on
	}
	return with + " on " + on
}

// signIn starts a session in this browser.
func (c *call) signIn(p *Person) error {
	if p.Disabled {
		return no(403, "disabled")
	}
	key, now, name, home := token(), c.a.now().Unix(), device(c.r.UserAgent()), c.a.entrance(c.r) == side
	res, err := c.a.db.Exec("INSERT INTO sessions (hash, person, kind, name, ip, created, seen, fresh, home) VALUES (?, ?, 'web', ?, ?, ?, ?, ?, ?)", hash(key), p.ID, name, c.ip, now, now, now, home)
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	c.p, c.s = p, &Session{ID: id, Kind: "web", Seen: now, Fresh: now, Home: home, hash: hash(key)}
	if at := c.base(); home && at != c.a.homeAt() && c.a.public() == nil {
		c.a.seen.Store(&at)
		if err := c.a.settingSet("athome", at); err != nil {
			return err
		}
	}
	c.setCookie("attic", key, sessionFor)
	c.note("signin", "", "", name)
	if !c.known(p) {
		c.a.tell(p.ID, "Signed in on a new device", name+", from "+c.ip+". If that wasn’t you, sign out all others under Account, and look at your ways to sign in.", "/#/account")
	}
	return nil
}

// note writes something into the activity log.
func (c *call) note(what, space, path, detail string) {
	var id int64
	name, via := "", c.via()
	if c.p != nil {
		id, name = c.p.ID, c.p.Name
	}
	if _, err := c.a.db.Exec("INSERT INTO activity (at, person, who, what, space, path, detail, ip, via) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)", c.a.now().Unix(), id, name, what, space, path, detail, c.ip, via); err != nil {
		c.a.log.Printf("activity: %v", err)
	}
}

// joining is somebody who may become a person here: by the code of the first start, or by an invitation.
type joining struct {
	Name, Role string
	Quota      int64
	Invite     string // its hash; "" for the first person
	Handle     []byte
	ceremony   *webauthn.SessionData
}

func personName(n string) (string, error) {
	n = strings.Join(strings.Fields(norm.NFC.String(n)), " ")
	if n == "" || utf8.RuneCountInString(n) > 60 || strings.ContainsFunc(n, func(r rune) bool { return r < 32 || r == 127 }) {
		return "", no(400, "personname")
	}
	return n, nil
}

// slug makes the name of a folder out of the name of a person.
func slug(name string) string {
	var b strings.Builder
	for _, r := range norm.NFD.String(strings.ToLower(name)) {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
		case (r == ' ' || r == '-' || r == '_' || r == '.') && b.Len() > 0 && !strings.HasSuffix(b.String(), "-"):
			b.WriteByte('-')
		}
	}
	s := strings.Trim(b.String(), "-")
	if len(s) > 40 {
		s = strings.Trim(s[:40], "-")
	}
	if s == "" || s == "shared" {
		s = "person"
	}
	return s
}

// join makes the person, with the first way for them to sign in, all or nothing. It returns the code for the day all passkeys are lost.
func (c *call) join(j joining, first func(*sql.Tx, int64) error) (*Person, string, error) {
	a := c.a
	a.setupMu.Lock() // one at a time: only one person can be the first
	defer a.setupMu.Unlock()
	tx, err := a.db.Begin()
	if err != nil {
		return nil, "", err
	}
	defer tx.Rollback()
	if j.Invite == "" {
		var n int
		if err := tx.QueryRow("SELECT count(*) FROM people").Scan(&n); err != nil {
			return nil, "", err
		} else if n > 0 {
			return nil, "", no(409, "taken")
		}
	} else {
		res, err := tx.Exec("DELETE FROM invites WHERE hash = ? AND expires > ?", j.Invite, a.now().Unix())
		if err != nil {
			return nil, "", err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return nil, "", no(404, "invite")
		}
	}
	base, s := slug(j.Name), ""
	for i := 1; ; i++ {
		s = base
		if i > 1 {
			s = base + "-" + itoa(i)
		}
		var there int
		// a folder of that name that is there already may be somebody's who was removed: it isn't given to somebody else
		if err := tx.QueryRow("SELECT count(*) FROM people WHERE slug = ?", s).Scan(&there); err != nil {
			return nil, "", err
		}
		if there == 0 && (j.Invite == "" || !a.disk.Has(s)) {
			break
		}
	}
	if j.Handle == nil {
		j.Handle = newHandle()
	}
	code := words(24)
	res, err := tx.Exec("INSERT INTO people (name, slug, role, quota, created, recovery, handle) VALUES (?, ?, ?, ?, ?, ?, ?)", j.Name, s, j.Role, j.Quota, a.now().Unix(), hash(plain(code)), j.Handle)
	if err != nil {
		return nil, "", err
	}
	id, _ := res.LastInsertId()
	if err := first(tx, id); err != nil {
		return nil, "", err
	}
	if err := tx.Commit(); err != nil {
		return nil, "", err
	}
	a.setup = ""
	p, err := a.personBy("p.id = ?", id)
	if err != nil {
		return nil, "", err
	}
	if _, err := a.disk.Space(p.Slug); err != nil {
		return nil, "", err
	}
	if _, err := a.disk.Space(Shared); err != nil {
		return nil, "", err
	}
	return p, code, nil
}

func newHandle() []byte { h := make([]byte, 32); rand.Read(h); return h }

func itoa(i int) string { b, _ := json.Marshal(i); return string(b) }

func same(a, b string) bool { return a != "" && subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }

// NewRecovery makes a new code for somebody who can't get in any more (attic recovery <folder name>, on the server itself).
func (a *App) NewRecovery(slug string) (string, error) {
	code := words(24)
	res, err := a.db.Exec("UPDATE people SET recovery = ? WHERE slug = ?", hash(plain(code)), slug)
	if err != nil {
		return "", err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return "", errors.New("there is nobody with that folder")
	}
	return code, nil
}

// NewOwner makes the first person without the setup code, for somebody the sign-in service knows (attic owner <name> <their id there>).
func (a *App) NewOwner(name, subject string) error {
	if a.cfg.OIDCIssuer == "" || subject == "" {
		return errors.New("this needs OIDC_ISSUER, and the id that person has there")
	}
	name, err := personName(name)
	if err != nil {
		return errors.New("that is not a name")
	}
	c := &call{a: a}
	_, _, err = c.join(joining{Name: name, Role: "owner"}, func(tx *sql.Tx, id int64) error {
		_, err := tx.Exec("INSERT INTO identities (issuer, subject, person) VALUES (?, ?, ?)", a.cfg.OIDCIssuer, subject, id)
		return err
	})
	if f, ok := err.(fail); ok && f.Code == "taken" {
		return errors.New("somebody lives here already")
	}
	return err
}
