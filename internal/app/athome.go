package app

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/x509"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-webauthn/webauthn/webauthn"
	"golang.org/x/text/unicode/norm"
)

// Attic has a front door and a side door.
//
// The front door is the address people use: https, with a passkey or a sign-in service. It is PUBLIC_URL, or what an owner has entered
// on the website.
//
// The side door is the machine itself, at http://192.168.1.10:8080, for a server that has just been put up and has no address yet.
// Browsers have no passkeys without https, so a name and a password open it, and only for somebody who is in the house or on the VPN.
// Whoever has come in here is in nowhere else. With PUBLIC_URL there is no side door.

type entrance int

const (
	front entrance = iota
	side
	wall // neither: a name Attic doesn't know, or somebody from outside at the side door
)

const freeFor = time.Hour // that nobody has to show the code from the log, at home, after a start

// homeNames are how names in a house end. Any other name could be made to lead here by whoever owns it, from a website somebody at home
// looks at, and that website could then ask Attic as if it was its own.
var homeNames = []string{".local", ".lan", ".home", ".internal", ".intranet", ".localdomain", ".localhost", ".home.arpa", ".fritz.box", ".ts.net"}

// public is the address for the front door; nil: there is none yet.
func (a *App) public() *url.URL {
	if a.cfg.Public != nil {
		return a.cfg.Public
	}
	return a.given.Load()
}

func (a *App) entrance(r *http.Request) entrance {
	if a.cfg.Public != nil {
		return front
	}
	if u := a.given.Load(); u != nil && strings.TrimSuffix(strings.ToLower(r.Host), ":443") == strings.TrimSuffix(u.Host, ":443") {
		return front
	}
	if a.cfg.homely(r.Host) && a.cfg.home(r) {
		return side
	}
	return wall
}

// noDoor says what is wrong with where somebody has come to.
func (a *App) noDoor(r *http.Request) error {
	if a.cfg.homely(r.Host) {
		return no(421, "outside")
	}
	return no(421, "address")
}

// homely says whether a name can only mean a machine in the house.
func (c Config) homely(host string) bool {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.ToLower(strings.TrimSuffix(strings.Trim(host, "[]"), "."))
	if a, err := netip.ParseAddr(host); err == nil {
		return c.near(a)
	}
	return host != "" && (!strings.Contains(host, ".") || slices.ContainsFunc(homeNames, func(end string) bool { return strings.HasSuffix(host, end) }))
}

// https says whether a browser has come over https.
func (a *App) https(r *http.Request) bool {
	switch {
	case a.cfg.Public != nil:
		return a.cfg.Public.Scheme == "https"
	case a.cfg.Share != nil && strings.EqualFold(r.Host, a.cfg.Share.Host):
		return a.cfg.Share.Scheme == "https"
	}
	return a.entrance(r) == front
}

// base is what links to this Attic begin with: the address of the front door, or the one somebody has it open under.
func (c *call) base() string {
	if u := c.a.public(); u != nil {
		return u.String()
	}
	if strings.EqualFold(c.r.Header.Get("X-Forwarded-Proto"), "https") { // "tailscale serve", for example
		return "https://" + c.r.Host
	}
	return "http://" + c.r.Host
}

// base is the same where nobody is asking, as in a notification: at home it is what somebody has come in with last. "": nobody has.
func (a *App) base() string {
	if u := a.public(); u != nil {
		return u.String()
	}
	return a.homeAt()
}
func (a *App) homeAt() string {
	if s := a.seen.Load(); s != nil {
		return *s
	}
	return ""
}

// moveIn takes over the address an owner has entered. Passkeys belong to it.
func (a *App) moveIn(u *url.URL) error {
	if u == nil {
		a.given.Store(nil)
		a.keys.Store(nil)
		return nil
	}
	k, err := webauthn.New(&webauthn.Config{RPID: u.Hostname(), RPDisplayName: "Attic", RPOrigins: []string{u.String()}})
	if err != nil {
		return err
	}
	a.keys.Store(k)
	if a.cfg.Public == nil {
		a.given.Store(u)
	}
	return nil
}

// addresses reads at the start what was entered before.
func (a *App) addresses() error {
	if a.cfg.Public != nil {
		return a.moveIn(a.cfg.Public)
	}
	if seen, _ := a.setting("athome"); seen != "" {
		a.seen.Store(&seen)
	}
	given, err := a.setting("address")
	if given == "" || err != nil {
		return nil // there is none
	}
	u, err := readAddress(given, "The address", "attic.example.com")
	if err != nil {
		return err
	}
	return a.moveIn(u)
}

// ---- a name and a password, at home

func (c *call) atSide() error {
	if c.a.entrance(c.r) != side {
		return no(403, "onlyhome")
	}
	return nil
}

// openHouse says whether the first person needs no code: at home, and not long after a start. Whoever has just started it is there now.
func (c *call) openHouse() bool {
	return c.a.entrance(c.r) == side && c.a.now().Sub(c.a.began) < freeFor
}

// goodPassword refuses what is tried first.
func goodPassword(password, name string) error {
	p := strings.ToLower(password)
	n, signs := utf8.RuneCountInString(p), map[rune]bool{}
	for _, r := range p {
		signs[r] = true
	}
	if n < 10 || len(password) > 200 || len(signs) < 5 || strings.Contains("01234567890 qwertyuiopasdfghjklzxcvbnm qwertzuiopasdfghjklyxcvbnm abcdefghijklmnopqrstuvwxyz", p) ||
		slices.ContainsFunc([]string{"password", "attic", "welcome", "letmein", "changeme", strings.ToLower(strings.Join(strings.Fields(name), ""))}, func(w string) bool {
			return w != "" && utf8.RuneCountInString(strings.Trim(strings.ReplaceAll(p, w, ""), "0123456789!.-_ ")) < 3
		}) {
		return no(400, "weak")
	}
	return nil
}

func (c *call) joinPassword() error {
	var q struct{ Password string }
	if err := c.read(&q); err != nil {
		return err
	}
	if err := c.atSide(); err != nil {
		return err
	}
	j, ok := c.resume().(joining)
	if !ok {
		return no(409, "again")
	}
	if err := goodPassword(q.Password, j.Name); err != nil {
		c.begin(j) // they may try another one
		return err
	}
	locked := lockUp(q.Password)
	p, code, err := c.join(j, func(tx *sql.Tx, id int64) error {
		_, err := tx.Exec("UPDATE people SET password = ? WHERE id = ?", locked, id)
		return err
	})
	if err != nil {
		return err
	}
	if err := c.signIn(p); err != nil {
		return err
	}
	c.note("join", "", "", "")
	return c.json(map[string]any{"recovery": code})
}

func sameName(a, b string) bool {
	f := func(s string) string { return strings.Join(strings.Fields(norm.NFC.String(strings.ToLower(s))), " ") }
	return f(a) == f(b)
}

// passwordIn lets somebody in, or believes somebody who is in already that it is still them.
func (c *call) passwordIn() error {
	var q struct{ Name, Password string }
	if err := c.read(&q); err != nil {
		return err
	}
	if err := c.atSide(); err != nil {
		return err
	}
	from, now := "code "+c.from(), c.a.now()
	if err := c.a.limit.try(from, tries, now); err != nil {
		return err
	}
	type one struct {
		id     int64
		locked string
	}
	var who []one
	confirm := int64(0)
	if c.p != nil {
		confirm = c.p.ID
	}
	rows, err := c.a.db.Query("SELECT id, name, slug, password FROM people WHERE password <> ''")
	if err != nil {
		return err
	}
	for rows.Next() {
		var o one
		var name, slug string
		if err := rows.Scan(&o.id, &name, &slug, &o.locked); err != nil {
			rows.Close()
			return err
		}
		if confirm == o.id || confirm == 0 && (sameName(name, q.Name) || sameName(slug, q.Name)) {
			who = append(who, o)
		}
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if len(who) == 0 {
		opens(q.Password, nobody) // it takes as long as with somebody, so nobody learns who lives here
	}
	for _, o := range who[:min(len(who), 3)] { // names can be there twice
		one := "password " + itoa(int(o.id))
		if err := c.a.limit.try(one, 50, now); err != nil { // from very many addresses
			return err
		}
		if !opens(q.Password, o.locked) {
			continue
		}
		c.a.limit.right(one)
		c.a.limit.right(from)
		p, err := c.a.personBy("p.id = ?", o.id)
		if err != nil {
			return err
		}
		return c.enter(p, confirm)
	}
	return no(403, "nameorpassword")
}

var nobody = lockUp(token())

// passwordSet is for whoever is in already, wherever that is: it opens the side door.
func (c *call) passwordSet() error {
	var q struct{ Password string }
	if err := c.read(&q); err != nil {
		return err
	}
	if c.a.cfg.Public != nil {
		return no(404, "gone")
	}
	if err := goodPassword(q.Password, c.p.Name); err != nil {
		return err
	}
	if _, err := c.a.db.Exec("UPDATE people SET password = ? WHERE id = ?", lockUp(q.Password), c.p.ID); err != nil {
		return err
	}
	// whoever is in with the old one is out. The app has a key of its own
	if _, err := c.a.db.Exec("DELETE FROM sessions WHERE person = ? AND kind = 'web' AND home = 1 AND app = 0 AND id <> ?", c.p.ID, c.s.ID); err != nil {
		return err
	}
	c.note("password", "", "", "")
	c.a.tell(c.p.ID, "Your password was changed", "If that wasn’t you, look at your ways to sign in under Account.", "/#/account")
	return nil
}

func (c *call) passwordDrop() error {
	return c.keepOneWay("UPDATE people SET password = '' WHERE id = ?", c.p.ID)
}

// ---- from the side door to the front door

// crossing is somebody who is in at home and wants to be in at the front, too, to make a passkey there.
type crossing struct{ person int64 }

func (c *call) comeOver() error {
	if err := c.atSide(); err != nil {
		return err
	}
	u := c.a.public()
	if u == nil {
		return no(404, "gone")
	}
	return c.json(map[string]any{"go": u.String() + "/#/come/" + c.a.steps.put(crossing{c.p.ID}, c.from(), c.a.now())})
}

func (c *call) come() error {
	var q struct{ Token string }
	if err := c.read(&q); err != nil {
		return err
	}
	if err := c.a.limit.try("code "+c.from(), tries, c.a.now()); err != nil {
		return err
	}
	who, ok := c.a.steps.take(q.Token, c.a.now()).(crossing)
	if !ok || c.a.entrance(c.r) != front {
		return no(403, "over")
	}
	c.a.limit.right("code " + c.from())
	p, err := c.a.personBy("p.id = ?", who.person)
	if err != nil {
		return err
	}
	return c.signIn(p)
}

// ---- giving it an address

// here is how Attic recognizes itself from outside: only this one knows the answer.
func (a *App) here(n string) string {
	m := hmac.New(sha256.New, a.secret)
	io.WriteString(m, "here\n"+n)
	return hex.EncodeToString(m.Sum(nil))
}
func (c *call) hereIs() error {
	n := c.query("n")
	if len(n) < 20 || len(n) > 100 {
		return no(400, "question")
	}
	return c.json(map[string]any{"here": c.a.here(n)})
}

// arrives asks at an address whether this very Attic is there.
func (a *App) arrives(ctx context.Context, u *url.URL) error {
	n := token()
	ctx, end := context.WithTimeout(ctx, 15*time.Second)
	defer end()
	r, err := http.NewRequestWithContext(ctx, "GET", u.String()+"/api/here?n="+n, nil)
	if err != nil {
		return err
	}
	r.Header.Set("User-Agent", "Attic")
	res, err := a.ask.Do(r)
	if err != nil {
		a.log.Printf("%s: %v", u, err)
		var name x509.HostnameError
		var signer x509.UnknownAuthorityError
		var bad x509.CertificateInvalidError
		if errors.As(err, &name) || errors.As(err, &signer) || errors.As(err, &bad) {
			return no(409, "addresscert")
		}
		var dns *net.DNSError
		if errors.As(err, &dns) {
			return no(409, "addressname")
		}
		return no(409, "addressquiet")
	}
	defer res.Body.Close()
	var said struct{ Here string }
	if json.NewDecoder(io.LimitReader(res.Body, 4<<10)).Decode(&said) != nil || !same(said.Here, a.here(n)) {
		a.log.Printf("%s answers with %d, but isn't this Attic", u, res.StatusCode)
		if res.StatusCode >= 300 && res.StatusCode < 400 || res.StatusCode == 401 || res.StatusCode == 403 {
			return no(409, "addressguard")
		}
		return no(409, "addressother")
	}
	return nil
}

func (c *call) addressSet() error {
	var q struct {
		Address string
		Anyway  bool
	}
	if err := c.read(&q); err != nil {
		return err
	}
	if c.a.cfg.Public != nil {
		return no(409, "addressset")
	}
	if err := c.atSide(); err != nil { // so that whoever changes it doesn't lock themselves out
		return err
	}
	var u *url.URL
	if v := strings.TrimSpace(q.Address); v != "" {
		if !strings.Contains(v, "://") {
			v = "https://" + v
		}
		var err error
		if u, err = readAddress(v, "", ""); err != nil || u.Scheme != "https" {
			return no(400, "addresshttps")
		}
		if _, err := netip.ParseAddr(strings.Trim(u.Hostname(), "[]")); err == nil || !strings.Contains(u.Hostname(), ".") || c.a.cfg.Share != nil && u.Host == c.a.cfg.Share.Host {
			return no(400, "addresshttps")
		}
		if !q.Anyway {
			if err := c.a.arrives(c.r.Context(), u); err != nil {
				return err
			}
		}
	}
	value := ""
	if u != nil {
		value = u.String()
	}
	if err := c.a.settingSet("address", value); err != nil {
		return err
	}
	if err := c.a.moveIn(u); err != nil {
		return err
	}
	c.note("address", "", "", value)
	return nil
}

// front is the address of the front door, "" if there is none.
func (c *call) front() string {
	if u := c.a.public(); u != nil {
		return u.String()
	}
	return ""
}

// Where says in the log how to get in.
func (a *App) Where() string {
	if u := a.public(); u != nil {
		return u.String()
	}
	return "at home"
}
