package app

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

const homeHost = "192.168.1.10:8080"

// neighbor asks a server without PUBLIC_URL: by which name, and from where, is up to them.
type neighbor struct {
	h          *house
	host, from string
	jar        map[string]map[string]string // by host
	key        string                       // of an app
}

func homeHouse(t *testing.T, change ...func(*Config)) *house {
	t.Helper()
	h := &house{t: t, dir: t.TempDir(), out: &bytes.Buffer{}, at: time.Now()}
	cfg := Config{Port: "8080", Files: filepath.Join(h.dir, "files"), Data: filepath.Join(h.dir, "data")}
	for _, f := range change {
		f(&cfg)
	}
	os.MkdirAll(cfg.Files, 0o755)
	h.open(cfg)
	return h
}

func (h *house) open(cfg Config) {
	a, err := New(cfg, fstest.MapFS{"index.html": {Data: []byte("<!doctype html>")}, "nothing.html": {Data: []byte("nothing")}})
	if err != nil {
		h.t.Fatal(err)
	}
	a.log = log.New(h.out, "", 0)
	a.now = func() time.Time { return h.at }
	h.a = a
	h.t.Cleanup(a.Close)
}

func (h *house) neighbor() *neighbor {
	return &neighbor{h: h, host: homeHost, from: "192.168.1.20:5555", jar: map[string]map[string]string{}}
}

func (n *neighbor) send(method, path string, body any, heads ...string) answer {
	n.h.t.Helper()
	var r io.Reader
	if body != nil {
		j, _ := json.Marshal(body)
		r = bytes.NewReader(j)
	}
	q := httptest.NewRequest(method, path, r)
	q.Host, q.RemoteAddr = n.host, n.from
	q.Header.Set("Content-Type", "application/json")
	if n.key != "" {
		q.Header.Set("Authorization", "Bearer "+n.key)
	}
	for k, v := range n.jar[n.host] {
		q.AddCookie(&http.Cookie{Name: k, Value: v})
	}
	for i := 0; i+1 < len(heads); i += 2 {
		q.Header.Set(heads[i], heads[i+1])
	}
	w := httptest.NewRecorder()
	n.h.a.Handler().ServeHTTP(w, q)
	for _, k := range w.Result().Cookies() {
		if n.jar[n.host] == nil {
			n.jar[n.host] = map[string]string{}
		}
		if n.jar[n.host][k.Name] = k.Value; k.MaxAge < 0 {
			delete(n.jar[n.host], k.Name)
		}
	}
	a := answer{status: w.Code, head: w.Header(), raw: w.Body.Bytes()}
	json.Unmarshal(a.raw, &a.m)
	return a
}
func (n *neighbor) must(method, path string, body any, heads ...string) answer {
	n.h.t.Helper()
	a := n.send(method, path, body, heads...)
	if a.status != 200 {
		n.h.t.Fatalf("%s %s: %d %s", method, path, a.status, a.raw)
	}
	return a
}
func (n *neighbor) refused(status int, code, method, path string, body any, heads ...string) {
	n.h.t.Helper()
	if a := n.send(method, path, body, heads...); a.status != status || a.m["error"] != code {
		n.h.t.Errorf("%s %s at %s from %s: %d %.200s, wanted %d %s", method, path, n.host, n.from, a.status, a.raw, status, code)
	}
}

const samsPassword, alexPassword = "a warm blanket 7", "the red bicycle"

func (h *house) samAtHome() *neighbor {
	sam := h.neighbor()
	sam.must("POST", "/api/setup", map[string]any{"code": "", "name": "Sam Example"})
	if r := sam.must("POST", "/api/join/password", map[string]any{"password": samsPassword}).m["recovery"].(string); len(plain(r)) != 24 {
		h.t.Fatal(r)
	}
	return sam
}

// A new server without any setting: whoever is at home moves in with a name and a password.
func TestAtHome(t *testing.T) {
	h := homeHouse(t)
	n := h.neighbor()
	if s := n.must("GET", "/api/status", nil).m; s["setup"] != true || s["open"] != true || s["password"] != true || s["passkeys"] != false {
		t.Fatal(s)
	}
	for _, p := range []string{"", "short", "aaaaaaaaaaaaaa", "1234567890", "Password123!", "samexample2026", "qwertyuiop", strings.Repeat("long", 60)} {
		n.must("POST", "/api/setup", map[string]any{"code": "", "name": "Sam Example"})
		n.refused(400, "weak", "POST", "/api/join/password", map[string]any{"password": p})
		n.refused(400, "weak", "POST", "/api/join/password", map[string]any{"password": p}) // they can go on where they were
	}
	n.refused(403, "nopasskeys", "POST", "/api/join/start", nil)
	sam := h.samAtHome()
	if m := sam.must("GET", "/api/me", nil).m; m["name"] != "Sam Example" || m["role"] != "owner" {
		t.Fatal(m)
	}
	if c := sam.jar[homeHost]; c["attic"] == "" || c["__Host-attic"] != "" {
		t.Fatal(c)
	}
	other := h.neighbor() // only one can be the first
	other.refused(403, "code", "POST", "/api/setup", map[string]any{"code": "", "name": "Eve"})

	// in again
	other.refused(403, "nameorpassword", "POST", "/api/auth/password", map[string]any{"name": "Sam Example", "password": "a warm blanket 8"})
	other.refused(403, "nameorpassword", "POST", "/api/auth/password", map[string]any{"name": "Kim", "password": samsPassword})
	other.refused(403, "nameorpassword", "POST", "/api/auth/password", map[string]any{"name": "", "password": samsPassword})
	other.refused(401, "signin", "GET", "/api/me", nil)
	other.must("POST", "/api/auth/password", map[string]any{"name": "  sam  EXAMPLE", "password": samsPassword})
	other.must("GET", "/api/me", nil)

	// is it still you?
	h.at = h.at.Add(11 * time.Minute)
	other.refused(403, "confirm", "POST", "/api/recovery", nil)
	other.refused(403, "nameorpassword", "POST", "/api/auth/password", map[string]any{"password": "wrong wrong wrong"})
	other.must("POST", "/api/auth/password", map[string]any{"password": samsPassword})
	other.must("POST", "/api/recovery", nil)

	// an invitation leads to the same address, and whoever has it chooses a password
	link := other.must("POST", "/api/invites", map[string]any{"name": "Alex", "role": "person", "quota": 0}).m["link"].(string)
	if !strings.HasPrefix(link, "http://"+homeHost+"/#/join/") {
		t.Fatal(link)
	}
	alex := h.neighbor()
	alex.must("POST", "/api/invited", map[string]any{"token": link[strings.LastIndex(link, "/")+1:], "name": "Alex"})
	alex.must("POST", "/api/join/password", map[string]any{"password": alexPassword})
	if m := alex.must("GET", "/api/me", nil).m; m["role"] != "person" {
		t.Fatal(m)
	}
	// and a link that somebody shares
	alex.must("POST", "/api/folders", map[string]any{"space": "mine", "path": "", "name": "Pictures"})
	if l := alex.must("POST", "/api/shares", map[string]any{"kind": "files", "title": "Pictures", "items": []any{map[string]any{"space": "mine", "path": "Pictures"}}}).m["link"].(string); !strings.HasPrefix(l, "http://"+homeHost+"/s/") {
		t.Fatal(l)
	}

	// another password: who came in with the old one is out, only this browser stays
	alex2 := h.neighbor()
	alex2.must("POST", "/api/auth/password", map[string]any{"name": "alex", "password": alexPassword})
	alex.refused(400, "weak", "PUT", "/api/password", map[string]any{"password": "alex123456"})
	alex.must("PUT", "/api/password", map[string]any{"password": "the blue bicycle"})
	alex.must("GET", "/api/me", nil)
	alex2.refused(401, "signin", "GET", "/api/me", nil)
	alex2.refused(403, "nameorpassword", "POST", "/api/auth/password", map[string]any{"name": "alex", "password": alexPassword})
	alex.refused(409, "lastway", "DELETE", "/api/password", nil)

	// ten wrong ones, and it waits
	eve := h.neighbor()
	eve.from = "192.168.1.66:1"
	for range tries {
		eve.refused(403, "nameorpassword", "POST", "/api/auth/password", map[string]any{"name": "sam example", "password": "guess guess"})
	}
	eve.refused(429, "wait", "POST", "/api/auth/password", map[string]any{"name": "sam example", "password": samsPassword})
}

// An hour after a start it takes the code from the log, also at home.
func TestTheHouseIsOpenForAnHour(t *testing.T) {
	h := homeHouse(t)
	h.a.newSetupCode()
	h.at = h.at.Add(61 * time.Minute)
	n := h.neighbor()
	if s := n.must("GET", "/api/status", nil).m; s["setup"] != true || s["open"] != nil {
		t.Fatal(s)
	}
	n.refused(403, "code", "POST", "/api/setup", map[string]any{"code": "", "name": "Eve"})
	n.must("POST", "/api/setup", map[string]any{"code": h.code(), "name": "Sam"})
	n.must("POST", "/api/join/password", map[string]any{"password": samsPassword})
}

// The side door is only there for people at home who come by the address of the machine.
func TestSideDoorIsOnlyForHome(t *testing.T) {
	h := homeHouse(t)
	sam := h.samAtHome()
	in := map[string]any{"name": "Sam Example", "password": samsPassword}
	for _, c := range []struct {
		host, from, code string
		heads            []string
	}{
		{homeHost, "203.0.113.7:99", "outside", nil},
		{homeHost, "172.18.0.2:99", "outside", []string{"X-Forwarded-For", "203.0.113.7"}},
		{homeHost, "172.18.0.2:99", "outside", []string{"Cf-Connecting-Ip", "203.0.113.7"}},
		{homeHost, "172.18.0.2:99", "outside", []string{"Forwarded", `for="[2001:db8::7]"`}},
		{"evil.example.com:8080", "192.168.1.20:5", "address", nil}, // a website somebody at home looks at, with a name that leads here
		{"attic.example.com", "192.168.1.20:5", "address", nil},
		{"192.168.1.10.example.com", "192.168.1.20:5", "address", nil},
		{"8.8.8.8:8080", "192.168.1.20:5", "address", nil},
		{"", "192.168.1.20:5", "address", nil},
	} {
		n := &neighbor{h: h, host: c.host, from: c.from, jar: map[string]map[string]string{c.host: sam.jar[homeHost]}} // even with somebody's cookie
		for _, rt := range routes {
			if rt.wall {
				continue
			}
			n.refused(421, c.code, rt.method, strings.NewReplacer("{id}", "1", "{token}", "x").Replace(strings.TrimSuffix(rt.path, "{path...}")), nil, c.heads...)
		}
		n.refused(421, c.code, "POST", "/api/auth/password", in, c.heads...)
	}
	for _, host := range []string{homeHost, "10.0.0.5", "tower:8080", "tower", "Tower.local:8080", "nas.lan", "attic.home.arpa", "[fd00::5]:8080", "[fe80::1]", "localhost:8080", "127.0.0.1:8080", "100.64.0.9:8080", "tower.fritz.box", "tower.tail1234.ts.net"} {
		n := &neighbor{h: h, host: host, from: "100.99.1.2:5", jar: map[string]map[string]string{}}
		n.must("POST", "/api/auth/password", in)
		n.must("GET", "/api/me", nil)
		if a := n.send("GET", "/", nil); a.head.Get("Strict-Transport-Security") != "" || a.head.Get("Content-Security-Policy") != pagePolicy {
			t.Error(host, a.head)
		}
	}
}

// With PUBLIC_URL there is no side door, whatever somebody calls the server.
func TestNoSideDoorWithAnAddress(t *testing.T) {
	h := newHouse(t)
	sam := h.owner("Sam")
	for _, host := range []string{homeHost, "localhost"} {
		n := &neighbor{h: h, host: host, from: "192.168.1.20:5", jar: map[string]map[string]string{}}
		n.refused(403, "onlyhome", "POST", "/api/auth/password", map[string]any{"name": "Sam", "password": samsPassword})
		if s := n.must("GET", "/api/status", nil).m; s["password"] != nil || s["passkeys"] != true {
			t.Fatal(s)
		}
	}
	sam.refused(404, "gone", "PUT", "/api/password", map[string]any{"password": samsPassword})
	sam.refused(403, "onlyhome", "POST", "/api/over", nil)
	sam.refused(409, "addressset", "PUT", "/api/system/address", map[string]any{"address": "https://other.example.com", "anyway": true})
	if w := sam.must("GET", "/api/ways", nil).m; w["password"] != false || w["sideDoor"] != false {
		t.Fatal(w)
	}
}

// Giving it an address: it is looked at whether it leads here, and then everybody can go over there and make a passkey.
func TestAnAddress(t *testing.T) {
	h := homeHouse(t)
	sam := h.samAtHome()
	put := func(at string, anyway bool) answer {
		return sam.send("PUT", "/api/system/address", map[string]any{"address": at, "anyway": anyway})
	}
	for _, bad := range []string{"http://attic.example.com", "https://192.168.1.10", "https://[fd00::1]", "https://attic", "https://attic.example.com/there", "https://sam@attic.example.com", "ftp://attic.example.com", "attic example.com"} {
		if a := put(bad, true); a.status != 400 || a.m["error"] != "addresshttps" {
			t.Errorf("%s: %d %s", bad, a.status, a.raw)
		}
	}
	// a proxy in front of it, at attic.example.com
	proxy := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host == "guarded.example.com" {
			http.Redirect(w, r, "https://login.example.com", 302)
			return
		}
		if r.Host == "other.example.com" {
			io.WriteString(w, "<h1>Welcome to nginx</h1>")
			return
		}
		r.RemoteAddr = "172.18.0.2:1"
		r.Header.Set("X-Forwarded-For", "203.0.113.7")
		h.a.Handler().ServeHTTP(w, r)
	}))
	defer proxy.Close()
	tr := proxy.Client().Transport.(*http.Transport).Clone()
	to, _ := url.Parse(proxy.URL)
	tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if strings.HasPrefix(addr, "nowhere.") {
			return nil, &net.DNSError{Err: "no such host", Name: "nowhere.example.com", IsNotFound: true}
		}
		return (&net.Dialer{}).DialContext(ctx, network, to.Host)
	}
	tr.TLSClientConfig.ServerName = "example.com" // what the test's certificate is for
	h.a.ask.Transport = tr
	for at, code := range map[string]string{"https://guarded.example.com": "addressguard", "https://other.example.com": "addressother", "https://nowhere.example.com": "addressname"} {
		if a := put(at, false); a.status != 409 || a.m["error"] != code {
			t.Errorf("%s: %d %s", at, a.status, a.raw)
		}
	}
	tr.TLSClientConfig.ServerName = "elsewhere.example.org"
	if a := put("https://attic.example.com", false); a.m["error"] != "addresscert" {
		t.Errorf("%d %s", a.status, a.raw)
	}
	tr.TLSClientConfig.ServerName = "example.com"
	if a := put(" Attic.Example.com/ ", false); a.status != 200 {
		t.Fatalf("%d %s\n%s", a.status, a.raw, h.out)
	}
	if s := sam.must("GET", "/api/status", nil).m; s["address"] != "https://attic.example.com" || s["password"] != true {
		t.Fatal(s)
	}

	// over to the front door
	over := sam.must("POST", "/api/over", nil).m["go"].(string)
	token, ok := strings.CutPrefix(over, "https://attic.example.com/#/come/")
	if !ok {
		t.Fatal(over)
	}
	out := h.neighbor()
	out.refused(403, "over", "POST", "/api/auth/come", map[string]any{"token": token}) // not at the side door; and that was its only try
	token = strings.TrimPrefix(sam.must("POST", "/api/over", nil).m["go"].(string), "https://attic.example.com/#/come/")
	out.host, out.from = "attic.example.com", "203.0.113.7:9"
	out.refused(403, "onlyhome", "POST", "/api/auth/password", map[string]any{"name": "Sam Example", "password": samsPassword})
	if s := out.must("GET", "/api/status", nil).m; s["passkeys"] != true || s["password"] != nil {
		t.Fatal(s)
	}
	out.must("POST", "/api/auth/come", map[string]any{"token": token})
	if out.jar["attic.example.com"]["__Host-attic"] == "" {
		t.Fatal(out.jar)
	}
	k := &browser{h: h, rp: "attic.example.com"} // what makes a passkey there
	o := out.must("POST", "/api/passkeys/start", nil)
	out.must("POST", "/api/passkeys/finish", k.create(o.m, "https://attic.example.com"))
	fresh := h.neighbor()
	fresh.host, fresh.from = out.host, out.from
	o = fresh.must("POST", "/api/auth/passkey/start", nil)
	fresh.must("POST", "/api/auth/passkey/finish", k.get(o.m, "https://attic.example.com"))
	fresh.must("GET", "/api/me", nil)
	out.refused(403, "over", "POST", "/api/auth/come", map[string]any{"token": token}) // once
	out.refused(403, "onlyhome", "PUT", "/api/system/address", map[string]any{"address": "", "anyway": false})

	// what is signed in at the side door is worth nothing from outside, under whatever name it comes
	thief := h.neighbor()
	thief.host, thief.from = "attic.example.com", "203.0.113.66:1"
	thief.jar["attic.example.com"] = map[string]string{"__Host-attic": sam.jar[homeHost]["attic"], "attic": sam.jar[homeHost]["attic"]}
	thief.refused(403, "away", "GET", "/api/me", nil)

	// after a new start it knows the address, and where home is
	cfg := h.a.cfg
	h.a.Close()
	h.open(cfg)
	out.must("GET", "/api/me", nil)
	out.must("POST", "/api/auth/passkey/start", nil)
	if s := out.must("GET", "/api/system", nil).m; s["address"] != "https://attic.example.com" || s["homeAddress"] != "http://"+homeHost || s["fixed"] != false || s["side"] != false {
		t.Fatal(s)
	}
	// the address goes, the side door stays
	sam.must("POST", "/api/auth/password", map[string]any{"password": samsPassword})
	sam.must("PUT", "/api/system/address", map[string]any{"address": "", "anyway": false})
	out.refused(421, "address", "GET", "/api/me", nil)
	sam.must("GET", "/api/me", nil)
	sam.refused(404, "gone", "POST", "/api/over", nil)
}
