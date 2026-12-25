package app

import (
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/url"
	"strings"
	"time"

	"rsc.io/qr"
)

// The app on a phone. It never sees a passkey or a password: it opens the website, somebody signs in there as always and says yes, and the
// website hands it a code that works once. The app keeps a key for itself, which is one of the devices under Account.

const (
	appFor    = 180 * 24 * time.Hour // without being used
	appCode   = 2 * time.Minute
	appWindow = 12 * time.Hour // a page of the website inside the app
	appMark   = "atticapp_"    // in front of its key, so that programs that look for lost keys find it
	appLink   = "attic://"
	appSpeaks = 1 // goes up when an app that is older can't go on with this server
)

// pass is a permission for an app to come in as somebody.
type pass struct {
	person    int64
	challenge string // what only the app that asked has the answer to; "": whoever scans the picture
	until     time.Time
}

func (c *call) appPass(challenge string) (string, error) {
	return c.a.steps.put(pass{c.p.ID, challenge, c.a.now().Add(appCode)}, c.a.now())
}

// appAllow is somebody saying yes on the website, which the app has opened.
func (c *call) appAllow() error {
	var q struct{ Challenge string }
	if err := c.read(&q); err != nil {
		return err
	}
	if b, err := base64.RawURLEncoding.DecodeString(q.Challenge); err != nil || len(b) != sha256.Size {
		return no(400, "question")
	}
	code, err := c.appPass(q.Challenge)
	if err != nil {
		return err
	}
	return c.json(map[string]any{"code": code})
}

// appPair is the picture for a phone to scan.
func (c *call) appPair() error {
	code, err := c.appPass("")
	if err != nil {
		return err
	}
	link := appLink + "pair?" + url.Values{"server": {c.a.cfg.Public.String()}, "code": {code}}.Encode()
	q, err := qr.Encode(link, qr.M)
	if err != nil {
		return err
	}
	q.Scale = 8
	return c.json(map[string]any{"link": link, "picture": "data:image/png;base64," + base64.StdEncoding.EncodeToString(q.PNG()), "for": int(appCode.Seconds())})
}

// appKey gives the app its key for the code. An app that is in already and comes with another code only shows that it is still the same person.
func (c *call) appKey() error {
	var q struct{ Code, Verifier, Name string }
	if err := c.read(&q); err != nil {
		return err
	}
	now := c.a.now()
	if err := c.a.limit.ok("app "+c.ip, now); err != nil {
		return err
	}
	ps, ok := c.a.steps.take(q.Code, now).(pass)
	sum := sha256.Sum256([]byte(q.Verifier))
	if !ok || now.After(ps.until) || (ps.challenge != "" && !same(ps.challenge, base64.RawURLEncoding.EncodeToString(sum[:]))) {
		c.a.limit.wrong("app "+c.ip, now)
		return no(403, "pass")
	}
	if c.s != nil && c.s.Kind == "app" {
		if c.p.ID != ps.person {
			return no(403, "other")
		}
		_, err := c.a.db.Exec("UPDATE sessions SET fresh = ? WHERE id = ?", now.Unix(), c.s.ID)
		return err
	}
	p, err := c.a.personBy("p.id = ?", ps.person)
	if err != nil {
		return err
	}
	if p.Disabled {
		return no(403, "disabled")
	}
	name, err := personName(q.Name)
	if err != nil {
		name = "a phone"
	}
	name = "Attic on " + name
	key := appMark + token()
	if _, err := c.a.db.Exec("INSERT INTO sessions (hash, person, kind, name, ip, created, seen, fresh) VALUES (?, ?, 'app', ?, ?, ?, ?, ?)", hash(key), p.ID, name, c.ip, now.Unix(), now.Unix(), now.Unix()); err != nil {
		return err
	}
	c.p, c.s = p, nil
	c.note("signin", "", "", name)
	c.a.tell(p.ID, "The app is signed in", name+", from "+c.ip+". If that wasn’t you, sign it out under Account.", c.a.cfg.Public.String()+"/#/account")
	return c.json(map[string]any{"key": key, "name": p.Name})
}

// appPage opens a page of the website inside the app, as the same person: documents are written with the same editor everywhere.
// That window gets a session of its own. It ends with the app's, and by itself after half a day.
func (c *call) appPage() error {
	if c.s.Kind != "app" {
		return no(403, "scope")
	}
	key, now := token(), c.a.now()
	if _, err := c.a.db.Exec("INSERT INTO sessions (hash, person, kind, name, ip, created, seen, expires, app) VALUES (?, ?, 'web', ?, ?, ?, ?, ?, ?)", hash(key), c.p.ID, c.s.Name, c.ip, now.Unix(), now.Unix(), now.Add(appWindow).Unix(), c.s.ID); err != nil {
		return err
	}
	c.a.setCookie(c.w, "attic", key, appWindow)
	to := url.URL{Path: "/", RawQuery: "in=app", Fragment: "/" + strings.TrimPrefix(c.query("to"), "/")}
	c.done = true
	http.Redirect(c.w, c.r, to.String(), http.StatusSeeOther)
	return nil
}
