package app

import (
	"crypto/ecdsa"
	"crypto/elliptic"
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
	appSigns  = "Attic: it is me. " // in front of what the app signs, so that it can't be used for anything else
	appSpeaks = 1                   // goes up when an app that is older can't go on with this server
)

// pass is a permission for an app to come in as somebody.
type pass struct {
	person    int64
	challenge string // what only the app that asked has the answer to; "": whoever scans the picture
	again     bool   // only for an app that is in already: this makes no new key
	until     time.Time
}

func (c *call) appPass(challenge string, again bool) string {
	return c.a.steps.put(pass{c.p.ID, challenge, again, c.a.now().Add(appCode)}, c.from(), c.a.now())
}

// appAllow is somebody saying yes on the website, which the app has opened.
func (c *call) appAllow() error {
	var q struct {
		Challenge string
		Again     bool
	}
	if err := c.read(&q); err != nil {
		return err
	}
	if b, err := base64.RawURLEncoding.DecodeString(q.Challenge); err != nil || len(b) != sha256.Size {
		return no(400, "question")
	}
	return c.json(map[string]any{"code": c.appPass(q.Challenge, q.Again)})
}

// appPair is the picture for a phone to scan.
func (c *call) appPair() error {
	link := appLink + "pair?" + url.Values{"server": {c.base()}, "code": {c.appPass("", false)}}.Encode()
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
	if err := c.a.limit.try("app "+c.from(), tries, now); err != nil {
		return err
	}
	ps, ok := c.a.steps.take(q.Code, now).(pass)
	sum := sha256.Sum256([]byte(q.Verifier))
	if !ok || now.After(ps.until) || (ps.challenge != "" && !same(ps.challenge, base64.RawURLEncoding.EncodeToString(sum[:]))) {
		return no(403, "pass")
	}
	c.a.limit.right("app " + c.from())
	if c.s != nil && c.s.Kind == "app" {
		if c.p.ID != ps.person {
			return no(403, "other")
		}
		_, err := c.a.db.Exec("UPDATE sessions SET fresh = ? WHERE id = ?", now.Unix(), c.s.ID)
		return err
	}
	if ps.again {
		return no(403, "pass")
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
	if _, err := c.a.db.Exec("INSERT INTO sessions (hash, person, kind, name, ip, created, seen, fresh, home) VALUES (?, ?, 'app', ?, ?, ?, ?, ?, ?)", hash(key), p.ID, name, c.ip, now.Unix(), now.Unix(), now.Unix(), c.a.entrance(c.r) == side); err != nil {
		return err
	}
	c.p, c.s = p, nil
	c.note("signin", "", "", name)
	c.a.tell(p.ID, "The app is signed in", name+", from "+c.ip+". If that wasn’t you, sign it out under Account.", "/#/account")
	return c.json(map[string]any{"key": key, "name": p.Name})
}

// What can't be undone asks who is there. The website asks for the passkey. The app has a key in the phone for it that signs only after
// Face ID, Touch ID or the code, and nobody can take that key out: with the app's own key alone, nothing can be deleted for good.

// appPresence takes the public half of that key, right after somebody has signed in or has shown with the passkey that it is them.
func (c *call) appPresence() error {
	if c.s.Kind != "app" {
		return no(403, "scope")
	}
	var q struct{ Key []byte }
	if err := c.read(&q); err != nil {
		return err
	}
	if _, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), q.Key); err != nil {
		return no(400, "question")
	}
	_, err := c.a.db.Exec("UPDATE sessions SET presence = ? WHERE id = ?", q.Key, c.s.ID)
	return err
}

// proof is a question for the key in a phone. It can be answered once.
type proof struct {
	session int64
	until   time.Time
}

// appProve asks (without a challenge), and hears the answer. Whatever is wrong with it: the passkey is always a way.
func (c *call) appProve() error {
	if c.s.Kind != "app" {
		return no(403, "scope")
	}
	var q struct {
		Challenge string
		Signature []byte
	}
	if err := c.read(&q); err != nil {
		return err
	}
	var key []byte
	if err := c.a.db.QueryRow("SELECT presence FROM sessions WHERE id = ?", c.s.ID).Scan(&key); err != nil {
		return err
	}
	pub, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), key)
	if err != nil {
		return no(403, "confirm")
	}
	now := c.a.now()
	if q.Challenge == "" {
		return c.json(map[string]any{"challenge": c.a.steps.put(proof{c.s.ID, now.Add(appCode)}, c.from(), now)})
	}
	pr, ok := c.a.steps.take(q.Challenge, now).(proof)
	sum := sha256.Sum256([]byte(appSigns + q.Challenge))
	if !ok || pr.session != c.s.ID || now.After(pr.until) || !ecdsa.VerifyASN1(pub, sum[:], q.Signature) {
		return no(403, "confirm")
	}
	_, err = c.a.db.Exec("UPDATE sessions SET fresh = ? WHERE id = ?", now.Unix(), c.s.ID)
	return err
}

// appPage opens a page of the website inside the app, as the same person: documents are written with the same editor everywhere.
// That window gets a session of its own. It ends with the app's, and by itself after half a day.
func (c *call) appPage() error {
	if c.s.Kind != "app" {
		return no(403, "scope")
	}
	key, now := token(), c.a.now()
	if _, err := c.a.db.Exec("INSERT INTO sessions (hash, person, kind, name, ip, created, seen, expires, app, home) VALUES (?, ?, 'web', ?, ?, ?, ?, ?, ?, ?)", hash(key), c.p.ID, c.s.Name, c.ip, now.Unix(), now.Unix(), now.Add(appWindow).Unix(), c.s.ID, c.a.entrance(c.r) == side); err != nil {
		return err
	}
	c.setCookie("attic", key, appWindow)
	to := url.URL{Path: "/", RawQuery: "in=app", Fragment: "/" + strings.TrimPrefix(c.query("to"), "/")}
	c.done = true
	http.Redirect(c.w, c.r, to.String(), http.StatusSeeOther)
	return nil
}
