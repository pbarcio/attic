package app

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"testing/fstest"
	"time"

	"github.com/fxamacker/cbor/v2"
)

// house is a running Attic for one test, with its own folders.
type house struct {
	t   *testing.T
	a   *App
	srv *httptest.Server
	dir string
	out *bytes.Buffer
	at  time.Time
}

func newHouse(t *testing.T, change ...func(*Config)) *house {
	t.Helper()
	h := &house{t: t, dir: t.TempDir(), out: &bytes.Buffer{}, at: time.Now()}
	h.srv = httptest.NewUnstartedServer(nil)
	h.srv.StartTLS()
	pub, _ := url.Parse(strings.Replace(h.srv.URL, "127.0.0.1", "localhost", 1))
	cfg := Config{Public: pub, Files: filepath.Join(h.dir, "files"), Data: filepath.Join(h.dir, "data")}
	for _, f := range change {
		f(&cfg)
	}
	os.MkdirAll(cfg.Files, 0o755)
	a, err := New(cfg, fstest.MapFS{"index.html": {Data: []byte("<!doctype html>")}})
	if err != nil {
		t.Fatal(err)
	}
	a.log = log.New(h.out, "", 0)
	a.now = func() time.Time { return h.at }
	a.newSetupCode()
	h.a = a
	h.srv.Config.Handler = a.Handler()
	t.Cleanup(func() { h.srv.Close(); a.Close() })
	return h
}

func (h *house) code() string {
	for _, l := range strings.Split(h.out.String(), "\n") {
		if l = strings.TrimSpace(l); len(l) == 19 && strings.Count(l, "-") == 3 {
			return l
		}
	}
	h.t.Fatal("no setup code in the log")
	return ""
}

// browser is somebody's browser, with a passkey in it.
type browser struct {
	h      *house
	c      *http.Client
	key    *ecdsa.PrivateKey
	id     []byte
	handle []byte
	count  uint32
	rp     string               // which address the passkey is for; "": localhost
	reads  func(string, answer) // looks at everything they are told, if somebody wants to
}

func (h *house) browser() *browser {
	jar, _ := cookiejar.New(nil)
	c := *h.srv.Client()
	c.Jar = jar
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	c.Transport.(*http.Transport).TLSClientConfig.InsecureSkipVerify = true // the test's certificate isn't for "localhost"
	return &browser{h: h, c: &c}
}

type answer struct {
	status int
	head   http.Header
	raw    []byte
	m      map[string]any
}

func (b *browser) send(method, path string, body any, heads ...string) answer {
	b.h.t.Helper()
	var r io.Reader
	switch v := body.(type) {
	case nil:
	case []byte:
		r = bytes.NewReader(v)
	default:
		j, _ := json.Marshal(v)
		r = bytes.NewReader(j)
	}
	q, err := http.NewRequest(method, b.h.a.cfg.Public.String()+path, r)
	if err != nil {
		b.h.t.Fatal(err)
	}
	q.Header.Set("Content-Type", "application/json")
	for i := 0; i+1 < len(heads); i += 2 {
		q.Header.Set(heads[i], heads[i+1])
	}
	res, err := b.c.Do(q)
	if err != nil {
		b.h.t.Fatal(err)
	}
	defer res.Body.Close()
	a := answer{status: res.StatusCode, head: res.Header}
	a.raw, _ = io.ReadAll(res.Body)
	json.Unmarshal(a.raw, &a.m)
	if b.reads != nil {
		b.reads(method+" "+path, a)
	}
	return a
}

func (b *browser) must(method, path string, body any, heads ...string) answer {
	b.h.t.Helper()
	a := b.send(method, path, body, heads...)
	if a.status != 200 {
		b.h.t.Fatalf("%s %s: %d %s\n%s", method, path, a.status, a.raw, b.h.out)
	}
	return a
}

func (b *browser) refused(status int, code, method, path string, body any, heads ...string) {
	b.h.t.Helper()
	a := b.send(method, path, body, heads...)
	if a.status != status || a.m["error"] != code {
		b.h.t.Errorf("%s %s: %d %.200s, wanted %d %s", method, path, a.status, a.raw, status, code)
	}
}

var b64 = base64.RawURLEncoding

func (b *browser) client(kind, challenge, origin string) []byte {
	j, _ := json.Marshal(map[string]any{"type": kind, "challenge": challenge, "origin": origin, "crossOrigin": false})
	return j
}

func (b *browser) data(flags byte) []byte {
	b.count++
	if b.rp == "" {
		b.rp = "localhost"
	}
	rp := sha256.Sum256([]byte(b.rp))
	d := append(rp[:], flags)
	return binary.BigEndian.AppendUint32(d, b.count)
}

// create is what a browser does with navigator.credentials.create()
func (b *browser) create(options map[string]any, origin string) any {
	pk := options["publicKey"].(map[string]any)
	b.key, _ = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	b.id = make([]byte, 16)
	rand.Read(b.id)
	b.handle, _ = b64.DecodeString(pk["user"].(map[string]any)["id"].(string))
	pub, _ := b.key.PublicKey.Bytes() // 4, x, y
	cose, _ := cbor.Marshal(map[int]any{1: 2, 3: -7, -1: 1, -2: pub[1:33], -3: pub[33:]})
	d := b.data(0x45) // present, verified, with a key
	d = append(d, make([]byte, 16)...)
	d = binary.BigEndian.AppendUint16(d, uint16(len(b.id)))
	d = append(append(d, b.id...), cose...)
	att, _ := cbor.Marshal(map[string]any{"fmt": "none", "attStmt": map[string]any{}, "authData": d})
	return map[string]any{"id": b64.EncodeToString(b.id), "rawId": b64.EncodeToString(b.id), "type": "public-key", "response": map[string]any{
		"clientDataJSON": b64.EncodeToString(b.client("webauthn.create", pk["challenge"].(string), origin)), "attestationObject": b64.EncodeToString(att)}}
}

// get is navigator.credentials.get()
func (b *browser) get(options map[string]any, origin string) any {
	pk := options["publicKey"].(map[string]any)
	d, cl := b.data(0x05), b.client("webauthn.get", pk["challenge"].(string), origin)
	ch := sha256.Sum256(cl)
	sum := sha256.Sum256(append(append([]byte{}, d...), ch[:]...))
	sig, _ := ecdsa.SignASN1(rand.Reader, b.key, sum[:])
	return map[string]any{"id": b64.EncodeToString(b.id), "rawId": b64.EncodeToString(b.id), "type": "public-key", "response": map[string]any{
		"clientDataJSON": b64.EncodeToString(cl), "authenticatorData": b64.EncodeToString(d), "signature": b64.EncodeToString(sig), "userHandle": b64.EncodeToString(b.handle)}}
}

func (b *browser) origin() string { return b.h.a.cfg.Public.String() }

func (b *browser) join() string {
	b.h.t.Helper()
	o := b.must("POST", "/api/join/start", nil)
	return b.must("POST", "/api/join/finish", b.create(o.m, b.origin())).m["recovery"].(string)
}
func (b *browser) signIn() answer {
	o := b.must("POST", "/api/auth/passkey/start", nil)
	return b.send("POST", "/api/auth/passkey/finish", b.get(o.m, b.origin()))
}

func (h *house) owner(name string) *browser {
	b := h.browser()
	b.must("POST", "/api/setup", map[string]any{"code": h.code(), "name": name})
	b.join()
	return b
}

func (h *house) guest(by *browser, name string, quota int64) *browser {
	link := by.must("POST", "/api/invites", map[string]any{"name": name, "role": "person", "quota": quota}).m["link"].(string)
	b := h.browser()
	b.must("POST", "/api/invited", map[string]any{"token": link[strings.LastIndex(link, "/")+1:]})
	b.join()
	return b
}

func (b *browser) upload(space, path, name, body string, how string) string {
	b.h.t.Helper()
	u := b.must("POST", "/api/uploads", map[string]any{"space": space, "path": path, "name": name, "size": len(body), "time": 1700000000, "how": how})
	id := u.m["id"].(string)
	sum := sha256.Sum256([]byte(body))
	b.must("PUT", "/api/uploads/"+id+"?at=0", []byte(body), "X-Piece-Sha256", hex.EncodeToString(sum[:]))
	return b.must("POST", "/api/uploads/"+id+"/done", nil).m["path"].(string)
}

func at(space, path string) string {
	return "space=" + space + "&path=" + url.QueryEscape(path)
}

func names(a answer) string {
	var out []string
	for _, i := range a.m["items"].([]any) {
		out = append(out, i.(map[string]any)["name"].(string))
	}
	return strings.Join(out, ",")
}

// ----------------------------------------------------------------

// Every address in the list is tried by somebody who isn't signed in, and the owner's by somebody who isn't one.
func TestEveryAddressIsGuarded(t *testing.T) {
	h := newHouse(t)
	sam := h.owner("Sam")
	alex := h.guest(sam, "Alex", 0)
	nobody := h.browser()
	open := map[string]bool{}
	for _, rt := range routes {
		p := strings.ReplaceAll(rt.path, "{id}", "1")
		switch rt.who {
		case anyone:
			open[rt.method+" "+rt.path] = true
		case person:
			nobody.refused(401, "signin", rt.method, p, nil)
		case owner:
			nobody.refused(401, "signin", rt.method, p, nil)
			alex.refused(403, "owner", rt.method, p, nil)
		}
		if rt.fresh {
			h.at = h.at.Add(11 * time.Minute)
			sam.refused(403, "confirm", rt.method, p, nil)
		}
	}
	// a new address for everybody has to be added here on purpose
	for _, k := range []string{"GET /api/health", "GET /api/status", "GET /api/openapi.json", "POST /api/demo", "POST /api/setup", "POST /api/invited", "POST /api/join/start", "POST /api/join/finish", "POST /api/auth/passkey/start",
		"POST /api/auth/passkey/finish", "POST /api/join/password", "POST /api/auth/password", "POST /api/auth/come", "GET /api/here", // athome_test.go
		"POST /api/auth/provider", "GET /api/auth/provider/back", "POST /api/auth/recovery",
		"POST /api/app/key", // TestApp
		// share links; TestShareDoor tries each of them
		"POST /api/s/{token}", "GET /api/s/{token}/files", "GET /api/s/{token}/raw", "GET /api/s/{token}/thumb", "GET /api/s/{token}/zip", "GET /api/s/{token}/sealed",
		"GET /api/s/{token}/comments", "POST /api/s/{token}/comments", "DELETE /api/s/{token}/comments/{id}",
		"GET /api/s/{token}/page", "POST /api/s/{token}/live", "GET /api/s/{token}/live/{id}", "POST /api/s/{token}/live/{id}", "PUT /api/s/{token}/live/{id}", // and TestVisitorsWrite
		"POST /api/s/{token}/uploads", "GET /api/s/{token}/uploads/{id}", "PUT /api/s/{token}/uploads/{id}", "POST /api/s/{token}/uploads/{id}/done", "DELETE /api/s/{token}/uploads/{id}"} {
		delete(open, k)
	}
	if len(open) > 0 {
		t.Errorf("open for everybody, and nobody said so: %v", open)
	}
}

func TestComingIn(t *testing.T) {
	h := newHouse(t)
	b := h.browser()
	if s := b.must("GET", "/api/status", nil); s.m["setup"] != true {
		t.Fatal("no setup")
	}
	b.refused(403, "code", "POST", "/api/setup", map[string]any{"code": "aaaa-aaaa-aaaa-aaaa", "name": "Eve"})
	b.refused(409, "again", "POST", "/api/join/start", nil)
	b.must("POST", "/api/setup", map[string]any{"code": strings.ToUpper(h.code()), "name": "  Zoë   Q. "})
	recovery := b.join()
	if m := b.must("GET", "/api/me", nil).m; m["name"] != "Zoë Q." || m["role"] != "owner" {
		t.Fatal(m)
	}
	if _, err := os.Stat(filepath.Join(h.dir, "files", "zoe-q")); err != nil {
		t.Fatal(err)
	}
	// the code is used up
	h.browser().refused(403, "code", "POST", "/api/setup", map[string]any{"code": h.code(), "name": "Eve"})

	b.must("POST", "/api/signout", nil)
	b.refused(401, "signin", "GET", "/api/me", nil)
	if a := b.signIn(); a.status != 200 {
		t.Fatalf("%s %s", a.raw, h.out)
	}
	b.must("GET", "/api/me", nil)

	// a page somewhere else that asks for the passkey gets something that doesn't work here
	b.must("POST", "/api/signout", nil)
	o := b.must("POST", "/api/auth/passkey/start", nil)
	b.refused(403, "passkey", "POST", "/api/auth/passkey/finish", b.get(o.m, "https://evil.example"))
	// an answer can't be used twice
	o = b.must("POST", "/api/auth/passkey/start", nil)
	said := b.get(o.m, b.origin())
	b.must("POST", "/api/auth/passkey/finish", said)
	b.refused(409, "again", "POST", "/api/auth/passkey/finish", said)

	// the code for the day everything is lost works once
	c := h.browser()
	next := c.must("POST", "/api/auth/recovery", map[string]any{"code": recovery}).m["recovery"].(string)
	c.must("GET", "/api/me", nil)
	h.browser().refused(403, "code", "POST", "/api/auth/recovery", map[string]any{"code": recovery})
	h.browser().must("POST", "/api/auth/recovery", map[string]any{"code": next})
}

func TestGuessingIsSlow(t *testing.T) {
	h := newHouse(t)
	b := h.browser()
	for range tries {
		b.refused(403, "code", "POST", "/api/auth/recovery", map[string]any{"code": "x"})
	}
	b.refused(429, "wait", "POST", "/api/auth/recovery", map[string]any{"code": "x"})
	b.refused(429, "wait", "POST", "/api/setup", map[string]any{"code": h.code(), "name": "Sam"})
	// saying to be somebody else doesn't help
	b.refused(429, "wait", "POST", "/api/auth/recovery", map[string]any{"code": "x"}, "X-Forwarded-For", "9.9.9.9")
	h.at = h.at.Add(window + time.Second)
	b.must("POST", "/api/setup", map[string]any{"code": h.code(), "name": "Sam"})
}

func TestSessionsEnd(t *testing.T) {
	h := newHouse(t)
	sam := h.owner("Sam")
	alex := h.guest(sam, "Alex", 0)
	h.at = h.at.Add(sessionFor - time.Hour)
	sam.must("GET", "/api/me", nil)
	h.at = h.at.Add(2 * time.Hour)
	sam.must("GET", "/api/me", nil) // used in between, so it goes on
	alex.refused(401, "signin", "GET", "/api/me", nil)
	if a := alex.signIn(); a.status != 200 {
		t.Fatal(string(a.raw))
	}
	sam.signIn()
	// shut out: at once, everywhere
	sam.must("PUT", "/api/people/2", map[string]any{"role": "person", "quota": 0, "disabled": true})
	alex.refused(401, "signin", "GET", "/api/me", nil)
	if a := alex.signIn(); a.status != 403 {
		t.Fatal("a person who is shut out came in")
	}
	// there is always an owner
	sam.refused(409, "lastowner", "PUT", "/api/people/1", map[string]any{"role": "person", "quota": 0, "disabled": false})
	sam.refused(409, "yourself", "DELETE", "/api/people/1", nil)
}

func TestNobodyGetsAtOtherPeoplesFiles(t *testing.T) {
	h := newHouse(t)
	sam := h.owner("Sam")
	alex := h.guest(sam, "Alex", 0)
	sam.upload("mine", "", "diary.txt", "SECRET 1", "")
	sam.upload("mine", "", "diary.txt", "SECRET 2", "replace")
	sam.upload("mine", "", "old.txt", "old", "")
	sam.must("POST", "/api/trash", map[string]any{"items": []any{map[string]any{"space": "mine", "path": "old.txt"}}})
	version := sam.must("GET", "/api/versions?"+at("mine", "diary.txt"), nil).m["items"].([]any)[0].(map[string]any)["id"].(string)
	thrown := sam.must("GET", "/api/trash", nil).m["items"].([]any)[0].(map[string]any)["id"].(string)
	u := sam.must("POST", "/api/uploads", map[string]any{"space": "mine", "path": "", "name": "big", "size": 5, "time": 1}).m["id"].(string)

	outs := []string{"../sam/diary.txt", "/../sam/diary.txt", "..%2fsam", ".attic/versions/" + version, ".ATTIC/versions/" + version, "a/../../sam/diary.txt", "../../data/attic.db", "\x00", "..\\sam\\diary.txt"}
	for _, p := range outs {
		for _, addr := range []string{"/api/raw?", "/api/files?", "/api/thumb?", "/api/zip?", "/api/versions?"} {
			for _, sp := range []string{"mine", "shared", "sam", "../sam", "", "Shared", ".attic"} {
				a := alex.send("GET", addr+at(sp, p), nil)
				if a.status == 200 && !strings.HasPrefix(addr, "/api/versions") {
					t.Errorf("%s%s %s: %s", addr, sp, p, a.raw)
				}
				if bytes.Contains(a.raw, []byte("SECRET")) {
					t.Errorf("%s%s %s gave it away", addr, sp, p)
				}
			}
		}
		it := map[string]any{"space": "mine", "path": p}
		for _, addr := range []string{"/api/move", "/api/copy"} {
			if a := alex.send("POST", addr, map[string]any{"items": []any{it}, "to": map[string]any{"space": "mine", "path": ""}}); a.status == 200 {
				t.Errorf("%s from %s", addr, p)
			}
			alex.upload("mine", "", "f", "f", "both")
			if a := alex.send("POST", addr, map[string]any{"items": []any{map[string]any{"space": "mine", "path": "f"}}, "to": it}); a.status == 200 {
				t.Errorf("%s to %s", addr, p)
			}
		}
		if a := alex.send("POST", "/api/trash", map[string]any{"items": []any{it}}); a.status == 200 {
			t.Errorf("threw away %s", p)
		}
		for _, q := range []map[string]any{{"space": "mine", "path": p, "name": "x", "size": 1}, {"space": "mine", "path": "", "folder": p, "name": "x", "size": 1}, {"space": "mine", "path": "", "name": p, "size": 1}} {
			if a := alex.send("POST", "/api/uploads", q); a.status == 200 && p != "..%2fsam" { // that one is an odd name, but only a name
				t.Errorf("upload %v: %s", q, a.raw)
			}
		}
	}
	alex.refused(404, "gone", "GET", "/api/versions/"+version, nil)
	alex.refused(404, "gone", "POST", "/api/versions/"+version+"/restore", nil)
	alex.refused(404, "gone", "POST", "/api/trash/restore", map[string]any{"ids": []string{thrown}})
	alex.refused(404, "gone", "DELETE", "/api/trash", map[string]any{"ids": []string{thrown}})
	alex.refused(404, "gone", "GET", "/api/uploads/"+u, nil)
	alex.refused(404, "gone", "PUT", "/api/uploads/"+u+"?at=0", []byte("hello"))
	alex.refused(404, "gone", "POST", "/api/uploads/"+u+"/done", nil)
	alex.refused(404, "gone", "DELETE", "/api/uploads/"+u, nil)
	if n := names(alex.must("GET", "/api/search?q=diary", nil)); n != "" {
		t.Error("found", n)
	}
	if n := names(alex.must("GET", "/api/recent", nil)); strings.Contains(n, "diary") {
		t.Error("recent", n)
	}
	// and Alex, all by themselves, can't sign Sam's devices out
	alex.must("DELETE", "/api/devices/1", nil)
	sam.must("GET", "/api/me", nil)
	// the owner sees that something happened in other people's folders, but not with what
	alex.upload("mine", "", "surprise for sam.txt", "x", "")
	if a := sam.must("GET", "/api/activity?who=all", nil); bytes.Contains(a.raw, []byte("surprise")) {
		t.Error("the owner reads what others have")
	}
	if a := alex.must("GET", "/api/activity?who=all", nil); bytes.Contains(a.raw, []byte("diary")) {
		t.Error("everybody reads the log")
	}
}

func TestOtherWebsitesCantUseTheBrowser(t *testing.T) {
	h := newHouse(t)
	sam := h.owner("Sam")
	sam.refused(403, "elsewhere", "POST", "/api/signout", nil, "Sec-Fetch-Site", "cross-site")
	sam.refused(403, "elsewhere", "POST", "/api/signout", nil, "Origin", "https://evil.example")
	sam.refused(415, "type", "POST", "/api/folders", map[string]any{"space": "mine", "name": "x"}, "Content-Type", "text/plain")
	sam.must("GET", "/api/me", nil)
}

func TestFilesCantAttack(t *testing.T) {
	h := newHouse(t)
	sam := h.owner("Sam")
	for name, want := range map[string]string{"a.html": "application/octet-stream", "a.svg": "application/octet-stream", "a.xml": "application/octet-stream", "a.js": "application/octet-stream", "noending": "application/octet-stream", "a.jpg": "image/jpeg", "a.PDF": "application/pdf"} {
		sam.upload("mine", "", name, "<script>alert(1)</script>", "")
		a := sam.must("GET", "/api/raw?"+at("mine", name), nil)
		if a.head.Get("Content-Type") != want || a.head.Get("X-Content-Type-Options") != "nosniff" || !strings.HasPrefix(a.head.Get("Content-Security-Policy"), "default-src 'none'") {
			t.Errorf("%s: %v", name, a.head)
		}
		if want == "application/octet-stream" && !strings.HasPrefix(a.head.Get("Content-Disposition"), "attachment") {
			t.Errorf("%s is opened", name)
		}
	}
	if a := sam.must("GET", "/api/raw?text=1&"+at("mine", "a.html"), nil); a.head.Get("Content-Type") != "text/plain; charset=utf-8" || !strings.Contains(a.head.Get("Content-Security-Policy"), "sandbox") {
		t.Error("text", a.head)
	}
}

func TestUploadsGoOn(t *testing.T) {
	h := newHouse(t)
	sam := h.owner("Sam")
	what := map[string]any{"space": "mine", "path": "", "folder": "Trips/Lake", "name": "film.mp4", "size": 10, "time": 1700000000}
	id := sam.must("POST", "/api/uploads", what).m["id"].(string)
	sam.must("PUT", "/api/uploads/"+id+"?at=0", []byte("hello"))
	sam.refused(400, "broken", "PUT", "/api/uploads/"+id+"?at=5", []byte("wrong"), "X-Piece-Sha256", strings.Repeat("00", 32))
	sam.refused(409, "offset", "PUT", "/api/uploads/"+id+"?at=3", []byte("lo"))
	sam.refused(400, "size", "PUT", "/api/uploads/"+id+"?at=5", []byte("much too long"))
	sam.refused(409, "offset", "POST", "/api/uploads/"+id+"/done", nil)
	// the server was killed in the middle of a piece: what nobody checked doesn't count
	part := filepath.Join(h.dir, "files/sam/.attic/uploads", id)
	if f, err := os.OpenFile(part, os.O_APPEND|os.O_WRONLY, 0); err != nil {
		t.Fatal(err)
	} else {
		f.WriteString("XX")
		f.Close()
	}
	if a := sam.must("GET", "/api/uploads/"+id, nil).m["at"]; a != 5.0 {
		t.Fatal(a)
	}
	// the browser was closed: the same file goes on where it was
	again := sam.must("POST", "/api/uploads", what).m
	if again["id"] != id || again["at"] != 5.0 {
		t.Fatal(again)
	}
	sam.must("PUT", "/api/uploads/"+id+"?at=5", []byte("world"))
	if p := sam.must("POST", "/api/uploads/"+id+"/done", nil).m["path"]; p != "Trips/Lake/film.mp4" {
		t.Fatal(p)
	}
	if a := sam.must("GET", "/api/raw?"+at("mine", "Trips/Lake/film.mp4"), nil); string(a.raw) != "helloworld" {
		t.Fatal(string(a.raw))
	}
	if a := sam.send("GET", "/api/raw?"+at("mine", "Trips/Lake/film.mp4"), nil, "Range", "bytes=5-"); a.status != 206 || string(a.raw) != "world" {
		t.Fatal(a.status, string(a.raw))
	}
	what["folder"], what["path"] = "", "Trips/Lake"
	sam.refused(409, "exists", "POST", "/api/uploads", what)
	if n := names(sam.must("GET", "/api/search?q=FÌLM", nil)); n != "film.mp4" {
		t.Fatal(n)
	}
	if st, _ := os.Stat(filepath.Join(h.dir, "files/sam/Trips/Lake/film.mp4")); st.ModTime().Unix() != 1700000000 {
		t.Error("lost its date")
	}
}

func TestQuota(t *testing.T) {
	h := newHouse(t)
	sam := h.owner("Sam")
	alex := h.guest(sam, "Alex", 10)
	alex.upload("mine", "", "a", "123456", "")
	alex.refused(507, "quota", "POST", "/api/uploads", map[string]any{"space": "mine", "name": "b", "size": 5})
	// announced is taken: many small ones at once don't get around it
	alex.must("POST", "/api/uploads", map[string]any{"space": "mine", "name": "b", "size": 4})
	alex.refused(507, "quota", "POST", "/api/uploads", map[string]any{"space": "mine", "name": "c", "size": 1})
	alex.refused(507, "quota", "POST", "/api/copy", map[string]any{"items": []any{map[string]any{"space": "mine", "path": "a"}}, "to": map[string]any{"space": "mine", "path": ""}})
	alex.upload("shared", "", "c", "1234567890123", "")
	alex.refused(507, "quota", "POST", "/api/move", map[string]any{"items": []any{map[string]any{"space": "shared", "path": "c"}}, "to": map[string]any{"space": "mine", "path": ""}})
}

func TestMovingTakesEverythingAlong(t *testing.T) {
	h := newHouse(t)
	sam := h.owner("Sam")
	sam.upload("mine", "", "plan.txt", "one", "")
	sam.upload("mine", "", "plan.txt", "two", "replace")
	sam.must("POST", "/api/favorites", map[string]any{"space": "mine", "path": "plan.txt", "on": true})
	sam.must("POST", "/api/folders", map[string]any{"space": "mine", "path": "", "name": "Höuse"})
	it := []any{map[string]any{"space": "mine", "path": "plan.txt"}}
	sam.must("POST", "/api/move", map[string]any{"items": it, "to": map[string]any{"space": "mine", "path": "Höuse"}})
	sam.must("POST", "/api/move", map[string]any{"items": []any{map[string]any{"space": "mine", "path": "Höuse"}}, "to": map[string]any{"space": "mine", "path": ""}, "name": "Home"})
	if a := sam.must("GET", "/api/favorites", nil); !bytes.Contains(a.raw, []byte(`"Home/plan.txt"`)) {
		t.Error("favorite lost", string(a.raw))
	}
	v := sam.must("GET", "/api/versions?"+at("mine", "Home/plan.txt"), nil).m["items"].([]any)
	if len(v) != 1 {
		t.Fatal("versions lost")
	}
	sam.must("POST", "/api/versions/"+v[0].(map[string]any)["id"].(string)+"/restore", nil)
	if a := sam.must("GET", "/api/raw?"+at("mine", "Home/plan.txt"), nil); string(a.raw) != "one" {
		t.Fatal(string(a.raw))
	}
	// into the shared folder: the old one is in the trash, not gone
	sam.must("POST", "/api/move", map[string]any{"items": []any{map[string]any{"space": "mine", "path": "Home"}}, "to": map[string]any{"space": "shared", "path": ""}})
	if n := names(sam.must("GET", "/api/files?"+at("shared", ""), nil)); n != "Home" {
		t.Error(n)
	}
	if n := names(sam.must("GET", "/api/files?"+at("mine", ""), nil)); n != "" {
		t.Error(n)
	}
	thrown := sam.must("GET", "/api/trash", nil).m["items"].([]any)[0].(map[string]any)["id"]
	sam.must("POST", "/api/trash/restore", map[string]any{"ids": []any{thrown}})
	if n := names(sam.must("GET", "/api/search?q=plan", nil)); n != "plan.txt,plan.txt" {
		t.Error(n)
	}
}

func TestTheIndexFollowsTheDisk(t *testing.T) {
	h := newHouse(t)
	sam := h.owner("Sam")
	sam.upload("mine", "", "a.txt", "a", "")
	deep := filepath.Join(h.dir, "files/sam/New/Deep")
	os.MkdirAll(deep, 0o755)
	os.WriteFile(filepath.Join(deep, "found.txt"), []byte("12345"), 0o644)
	os.Remove(filepath.Join(h.dir, "files/sam/a.txt"))
	h.at = h.at.Add(time.Minute)
	h.a.scanAll()
	if n := names(sam.must("GET", "/api/search?q=found", nil)); n != "found.txt" {
		t.Error(n)
	}
	if n := names(sam.must("GET", "/api/search?q=a.txt", nil)); n != "" {
		t.Error(n)
	}
	if u := sam.must("GET", "/api/me", nil).m["used"]; u != 5.0 {
		t.Error(u)
	}
	// a disk that is missing isn't a reason to forget
	os.Rename(filepath.Join(h.dir, "files/sam"), filepath.Join(h.dir, "files/away"))
	h.a.scanAll()
	if n := names(sam.must("GET", "/api/search?q=found", nil)); n != "found.txt" {
		t.Error("forgot everything")
	}
}

func TestTidying(t *testing.T) {
	h := newHouse(t)
	sam := h.owner("Sam")
	for i := range versionsMax + 5 {
		sam.upload("mine", "", "a.txt", fmt.Sprint(i), "replace")
		h.at = h.at.Add(time.Second)
	}
	sam.upload("mine", "", "b.txt", "b", "")
	sam.must("POST", "/api/trash", map[string]any{"items": []any{map[string]any{"space": "mine", "path": "b.txt"}}})
	h.a.tidy()
	count := func(kind string) int {
		l, _ := os.ReadDir(filepath.Join(h.dir, "files/sam/.attic", kind))
		return len(l)
	}
	if count("versions") != versionsMax || count("trash") != 1 {
		t.Fatal(count("versions"), count("trash"))
	}
	h.at = h.at.Add(trashFor + time.Hour)
	h.a.tidy()
	if count("versions") != versionsMax || count("trash") != 0 {
		t.Fatal(count("versions"), count("trash"))
	}
	if a, _ := os.ReadFile(filepath.Join(h.dir, "files/sam/a.txt")); string(a) != fmt.Sprint(versionsMax+4) {
		t.Fatal("the file itself")
	}
}

func TestWhoIsAsking(t *testing.T) {
	t.Setenv("PUBLIC_URL", "https://attic.example.com")
	t.Setenv("TRUSTED_PROXIES", "172.18.0.0/16, 10.0.0.1")
	c, err := FromEnv()
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range []struct{ remote, said, want string }{
		{"8.8.8.8:1", "1.1.1.1", "8.8.8.8"}, {"172.18.0.5:1", "1.1.1.1", "1.1.1.1"}, {"172.18.0.5:1", "6.6.6.6, 1.1.1.1", "1.1.1.1"},
		{"172.18.0.5:1", "6.6.6.6, 1.1.1.1, 10.0.0.1", "1.1.1.1"}, {"172.18.0.5:1", "nonsense", "172.18.0.5"}, {"[::ffff:172.18.0.5]:1", "2001:db8::1", "2001:db8::1"},
	} {
		if got := c.clientIP(x.remote, []string{x.said}); got != x.want {
			t.Errorf("%v: %s", x, got)
		}
	}
	for _, bad := range []string{"attic.example.com", "http://attic.example.com", "https://a.example.com/attic", "https://sam@a.example.com"} {
		t.Setenv("PUBLIC_URL", bad)
		if _, err := FromEnv(); err == nil {
			t.Errorf("PUBLIC_URL=%q is fine?", bad)
		}
	}
	// without any setting: a proxy in another container is believed, somebody in the house isn't
	t.Setenv("PUBLIC_URL", "")
	t.Setenv("TRUSTED_PROXIES", "")
	if c, err = FromEnv(); err != nil || c.Public != nil || c.clientIP("172.18.0.5:1", []string{"1.1.1.1"}) != "1.1.1.1" || c.clientIP("192.168.1.5:1", []string{"1.1.1.1"}) != "192.168.1.5" {
		t.Fatal(c, err)
	}
	t.Setenv("TRUSTED_PROXIES", "none")
	if c, err = FromEnv(); err != nil || c.clientIP("172.18.0.5:1", []string{"1.1.1.1"}) != "172.18.0.5" {
		t.Fatal(c, err)
	}
	for v, good := range map[string]bool{"": true, "022": true, "002": true, "0002": true, "077": true, "222": false, "9": false, "rw": false} {
		t.Setenv("UMASK", v)
		if err := Rights(); (err == nil) != good {
			t.Errorf("UMASK %q: %v", v, err)
		}
	}
	syscall.Umask(0o022)
	t.Setenv("OIDC_ISSUER", "https://id.example.com")
	t.Setenv("OIDC_CLIENT_ID", "x")
	if _, err = FromEnv(); err == nil {
		t.Error("a sign-in service without an address to come back to")
	}
}
