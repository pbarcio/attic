package app

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"net/url"
	"strings"
	"testing"
	"time"
)

// phone is the app: it has no cookies, only its key.
func (b *browser) phone() *script {
	b.h.t.Helper()
	verifier := token()
	sum := sha256.Sum256([]byte(verifier))
	code := b.must("POST", "/api/app/allow", obj{"challenge": b64.EncodeToString(sum[:])}).m["code"]
	p := &script{browser: b.h.browser()}
	p.key = p.browser.must("POST", "/api/app/key", obj{"code": code, "verifier": verifier, "name": "iPhone"}).m["key"].(string)
	return p
}

func TestApp(t *testing.T) {
	h := newHouse(t)
	sam := h.owner("Sam")
	alex := h.guest(sam, "Alex", 0)
	sam.upload("mine", "", "a.txt", "hello", "ask")
	eve := h.browser()
	key := func(q obj) answer { return eve.send("POST", "/api/app/key", q) }

	// the code alone is worth nothing, works once, and not for long
	verifier := token()
	sum := sha256.Sum256([]byte(verifier))
	allow := func() any {
		return sam.must("POST", "/api/app/allow", obj{"challenge": b64.EncodeToString(sum[:])}).m["code"]
	}
	sam.refused(400, "question", "POST", "/api/app/allow", obj{"challenge": "short"})
	code := allow()
	eve.refused(403, "pass", "POST", "/api/app/key", obj{"code": code, "name": "iPhone"})
	eve.refused(403, "pass", "POST", "/api/app/key", obj{"code": code, "verifier": verifier, "name": "iPhone"}) // the wrong try has used it up
	code = allow()
	h.at = h.at.Add(appCode + time.Second)
	eve.refused(403, "pass", "POST", "/api/app/key", obj{"code": code, "verifier": verifier, "name": "iPhone"})
	code = allow()
	if a := key(obj{"code": code, "verifier": verifier, "name": "iPhone"}); a.status != 200 || !strings.HasPrefix(a.m["key"].(string), appMark) || len(a.head["Set-Cookie"]) > 0 {
		t.Fatalf("%d %s", a.status, a.raw)
	}
	eve.refused(403, "pass", "POST", "/api/app/key", obj{"code": code, "verifier": verifier, "name": "iPhone"})
	for range tries {
		key(obj{"code": "guess", "name": "x"})
	}
	eve.refused(429, "wait", "POST", "/api/app/key", obj{"code": allow(), "verifier": verifier, "name": "iPhone"})
	h.at = h.at.Add(window + time.Second)
	sam.signIn()
	alex.signIn()

	// scanned from the screen
	link, _ := url.Parse(sam.must("POST", "/api/app/pair", nil).m["link"].(string))
	if link.Scheme+"://"+link.Host != appLink+"pair" || link.Query().Get("server") != h.a.cfg.Public.String() {
		t.Fatal(link)
	}
	pad := &script{browser: h.browser()}
	pad.key = pad.browser.must("POST", "/api/app/key", obj{"code": link.Query().Get("code"), "name": "iPad"}).m["key"].(string)

	// in there it can what its person can, and nobody else's
	app := sam.phone()
	if n := names(app.must("GET", "/api/files?"+at("mine", ""), nil)); n != "a.txt" {
		t.Error(n)
	}
	if n := names(alex.phone().must("GET", "/api/files?"+at("mine", ""), nil)); n != "" {
		t.Error(n)
	}
	app.refused(403, "scope", "PROPFIND", "/dav/", nil)
	if n := len(sam.must("GET", "/api/devices", nil).m["items"].([]any)); n != 4 { // the browser, two phones and an iPad
		t.Errorf("%d devices", n)
	}
	// what takes a passkey takes it here, too: the website asks and says so with another code
	h.at = h.at.Add(11 * time.Minute)
	app.refused(403, "confirm", "DELETE", "/api/trash", nil)
	sam.refused(403, "confirm", "POST", "/api/app/pair", nil)
	sam.signIn()
	alex.signIn()
	other := alex.must("POST", "/api/app/allow", obj{"challenge": b64.EncodeToString(sum[:])}).m["code"]
	app.refused(403, "other", "POST", "/api/app/key", obj{"code": other, "verifier": verifier})
	app.must("POST", "/api/app/key", obj{"code": allow(), "verifier": verifier})
	app.must("DELETE", "/api/trash", obj{"all": true})

	// a page of the website in the app
	sam.refused(403, "scope", "GET", "/api/app/page?to=docs", nil)
	eve.refused(401, "signin", "GET", "/api/app/page?to=docs", nil)
	a := app.send("GET", "/api/app/page?to="+url.QueryEscape("page/mine/Köln %.md\r\nX-Bad: 1"), nil, app.with(nil)...)
	if to := a.head.Get("Location"); a.status != 303 || to != "/?in=app#/page/mine/K%C3%B6ln%20%25.md%0D%0AX-Bad:%201" || a.head.Get("X-Bad") != "" {
		t.Errorf("%d %q", a.status, to)
	}
	in := app.browser // it has the cookie now
	in.must("GET", "/api/me", nil)
	in.refused(403, "scope", "GET", "/api/app/page?to=docs", nil)
	if n := len(sam.must("GET", "/api/devices", nil).m["items"].([]any)); n != 4 {
		t.Errorf("%d devices", n) // the window in the app isn't one more
	}
	h.at = h.at.Add(appWindow)
	in.refused(401, "signin", "GET", "/api/me", nil)
	app.must("GET", "/api/me", nil)
	app.send("GET", "/api/app/page?to=docs", nil, app.with(nil)...)
	in.must("GET", "/api/me", nil)

	// signing the app out ends its windows
	app.must("POST", "/api/signout", nil)
	app.refused(401, "signin", "GET", "/api/me", nil)
	in.refused(401, "signin", "GET", "/api/me", nil)

	// and by itself after half a year
	pad.must("GET", "/api/me", nil)
	h.at = h.at.Add(appFor - time.Hour)
	pad.must("GET", "/api/me", nil)
	h.at = h.at.Add(appFor + time.Hour)
	pad.refused(401, "signin", "GET", "/api/me", nil)
	h.a.tidy()
	var n int
	if h.a.db.QueryRow("SELECT count(*) FROM sessions").Scan(&n); n != 0 {
		t.Errorf("%d sessions are left", n)
	}
}

// What can't be undone takes a passkey on the website. In the app it takes a key that only signs for the owner of the phone.
func TestAppProves(t *testing.T) {
	h := newHouse(t)
	sam := h.owner("Sam")
	alex := h.guest(sam, "Alex", 0)
	app, two, others := sam.phone(), sam.phone(), alex.phone()
	face := func(p *script) *ecdsa.PrivateKey {
		k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := k.PublicKey.Bytes()
		p.must("POST", "/api/app/presence", obj{"key": b})
		return k
	}
	mine, second := face(app), face(two)
	face(others)
	ask := func(p *script) string {
		return p.must("POST", "/api/app/prove", obj{}).m["challenge"].(string)
	}
	sign := func(k *ecdsa.PrivateKey, what string) []byte {
		sum := sha256.Sum256([]byte(what))
		b, _ := ecdsa.SignASN1(rand.Reader, k, sum[:])
		return b
	}
	stale := func(p *script) {
		t.Helper()
		p.refused(403, "confirm", "DELETE", "/api/trash", obj{"all": true})
	}
	thrown := func() {
		sam.upload("mine", "", "a.txt", "hello", "ask")
		sam.must("POST", "/api/trash", obj{"items": []obj{{"space": "mine", "path": "a.txt"}}})
	}
	left := func() int { return len(sam.must("GET", "/api/trash", nil).m["items"].([]any)) }

	thrown()
	h.at = h.at.Add(11 * time.Minute)
	stale(app)
	// a key of a phone can't be put in place of another without the passkey
	app.refused(403, "confirm", "POST", "/api/app/presence", obj{"key": []byte("x")})

	refused := func(p *script, challenge string, signature []byte) {
		t.Helper()
		p.refused(403, "confirm", "POST", "/api/app/prove", obj{"challenge": challenge, "signature": signature})
		stale(p)
	}
	q := ask(app)
	refused(app, q, nil)
	refused(app, q, sign(mine, appSigns+q)) // one try each
	q = ask(app)
	refused(app, q, sign(second, appSigns+q)) // another phone of the same person
	q = ask(app)
	refused(app, q, sign(mine, q)) // something else that was signed with it
	q = ask(two)
	refused(app, q, sign(mine, appSigns+q)) // a question for the other phone
	refused(app, "made up", sign(mine, appSigns+"made up"))
	q = ask(app)
	h.at = h.at.Add(appCode + time.Second)
	refused(app, q, sign(mine, appSigns+q))
	if n := left(); n != 1 {
		t.Fatalf("%d left", n)
	}

	q = ask(app)
	yes := sign(mine, appSigns+q)
	app.must("POST", "/api/app/prove", obj{"challenge": q, "signature": yes})
	stale(two)
	stale(others)
	app.must("DELETE", "/api/trash", obj{"all": true})
	if n := left(); n != 0 {
		t.Fatalf("%d left", n)
	}
	h.at = h.at.Add(11 * time.Minute) // it counts for a while, as a passkey does
	stale(app)
	refused(app, q, yes)

	// nobody else has any use for it
	sam.refused(403, "scope", "POST", "/api/app/prove", obj{})
	sam.signIn()
	sam.refused(403, "scope", "POST", "/api/app/presence", obj{"key": []byte("x")})
	for _, bad := range []obj{{}, {"key": []byte{}}, {"key": make([]byte, 65)}, {"key": []byte("\x04short")}} {
		sam.phone().refused(400, "question", "POST", "/api/app/presence", bad)
	}

	// a phone that has no such key yet goes through the website, whose yes is good for that and for nothing else
	old := sam.phone()
	h.at = h.at.Add(11 * time.Minute)
	stale(old)
	old.refused(403, "confirm", "POST", "/api/app/prove", obj{})
	sam.signIn()
	verifier := token()
	sum := sha256.Sum256([]byte(verifier))
	again := func() any {
		return sam.must("POST", "/api/app/allow", obj{"challenge": b64.EncodeToString(sum[:]), "again": true}).m["code"]
	}
	h.browser().refused(403, "pass", "POST", "/api/app/key", obj{"code": again(), "verifier": verifier, "name": "iPhone"})
	old.must("POST", "/api/app/key", obj{"code": again(), "verifier": verifier})
	new := face(old)
	h.at = h.at.Add(11 * time.Minute)
	stale(old)
	q = ask(old)
	old.must("POST", "/api/app/prove", obj{"challenge": q, "signature": sign(new, appSigns+q)})
	old.must("DELETE", "/api/trash", obj{"all": true})
}

// A page of the website in the app belongs to the app: it is as sure of who is there, and stands for the same device.
func TestAppWindow(t *testing.T) {
	h := newHouse(t)
	sam := h.owner("Sam")
	alex := h.guest(sam, "Alex", 0)
	app, other, theirs := sam.phone(), sam.phone(), alex.phone()
	page := func(p *script) *browser {
		if a := p.send("GET", "/api/app/page?to=account", nil, p.with(nil)...); a.status != 303 {
			t.Fatalf("%d %s", a.status, a.raw)
		}
		return p.browser
	}
	in, there := page(app), page(other)

	h.at = h.at.Add(11 * time.Minute)
	for _, w := range []*browser{in, there} {
		w.refused(403, "confirm", "POST", "/api/app/pair", nil)
		w.refused(403, "confirm", "POST", "/api/keys", obj{"name": "x", "may": "look"})
	}
	sam.signIn()
	verifier := token()
	sum := sha256.Sum256([]byte(verifier))
	code := sam.must("POST", "/api/app/allow", obj{"challenge": b64.EncodeToString(sum[:]), "again": true}).m["code"]
	app.must("POST", "/api/app/key", obj{"code": code, "verifier": verifier})
	in.must("POST", "/api/app/pair", nil)
	in.must("POST", "/api/keys", obj{"name": "x", "may": "look"})
	there.refused(403, "confirm", "POST", "/api/app/pair", nil) // the other phone of the same person

	here := func(b *browser) (n int, name string) {
		for _, x := range b.must("GET", "/api/devices", nil).m["items"].([]any) {
			if d := x.(map[string]any); d["this"] == true {
				n, name = n+1, d["kind"].(string)
			}
		}
		return
	}
	for _, b := range []*browser{in, there, sam} {
		if n, _ := here(b); n != 1 {
			t.Errorf("%d devices are this one", n)
		}
	}
	if _, kind := here(in); kind != "app" {
		t.Error(kind)
	}

	// "sign out all others" there keeps the app and its pages, and the keys of programs
	second := page(app)
	in.must("DELETE", "/api/devices", nil)
	in.must("GET", "/api/me", nil)
	second.must("GET", "/api/me", nil)
	app.must("GET", "/api/me", nil)
	theirs.must("GET", "/api/me", nil)
	there.refused(401, "signin", "GET", "/api/me", nil)
	other.refused(401, "signin", "GET", "/api/me", nil)
	sam.refused(401, "signin", "GET", "/api/me", nil)
	if n := len(in.must("GET", "/api/keys", nil).m["items"].([]any)); n != 1 {
		t.Errorf("%d keys", n)
	}
	// and the app itself, with its key, does the same
	app.must("DELETE", "/api/devices", nil)
	in.must("GET", "/api/me", nil)
}
