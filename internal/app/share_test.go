package app

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type obj = map[string]any

func (b *browser) share(q obj) (id string, token string) {
	b.h.t.Helper()
	m := b.must("POST", "/api/shares", q).m
	link := m["link"].(string)
	return itoa(int(m["id"].(float64))), link[strings.LastIndex(link, "/")+1:]
}
func one(space, path string) []any { return []any{obj{"space": space, "path": path}} }

func (a answer) item(n int) string {
	return itoa(int(a.m["items"].([]any)[n].(map[string]any)["item"].(float64)))
}

// Every address for people with a link, tried by somebody who hasn't been let in, with a wrong link, and with one that is over.
func TestShareDoor(t *testing.T) {
	h := newHouse(t, func(c *Config) { c.Share, _ = url.Parse("https://share.example.com") })
	sam := h.owner("Sam")
	sam.upload("mine", "", "a.txt", "hello", "")
	id, files := sam.share(obj{"kind": "files", "items": one("mine", "a.txt"), "password": "open sesame"})
	_, ask := sam.share(obj{"kind": "request", "title": "Photos", "to": obj{"space": "mine", "path": ""}, "password": "open sesame"})
	eve := h.browser()
	try := func(status int, code, token string) {
		t.Helper()
		for _, rt := range routes {
			if strings.HasPrefix(rt.path, "/api/s/") && rt.path != "/api/s/{token}" {
				eve.refused(status, code, rt.method, strings.NewReplacer("{token}", token, "{id}", strings.Repeat("a", 24)).Replace(rt.path)+"?item=1", nil)
			}
		}
	}
	for _, rt := range routes {
		if rt.share != (strings.HasPrefix(rt.path, "/api/s/") || rt.path == "/api/health") {
			t.Errorf("%s %s: on the wrong side of the door", rt.method, rt.path)
		}
	}
	try(404, "link", "nothing")
	for _, tok := range []string{files, ask} {
		for _, rt := range routes {
			if strings.HasPrefix(rt.path, "/api/s/{token}/") {
				a := eve.send(rt.method, strings.NewReplacer("{token}", tok, "{id}", strings.Repeat("a", 24)).Replace(rt.path)+"?item=1", nil)
				if a.status != 403 && a.status != 404 {
					t.Errorf("%s %s: %d %s", rt.method, rt.path, a.status, a.raw)
				}
			}
		}
	}
	eve.refused(403, "password", "POST", "/api/s/"+files, obj{"password": ""})
	eve.refused(403, "wrong", "POST", "/api/s/"+files, obj{"password": "open"})
	eve.must("POST", "/api/s/"+files, obj{"password": "open sesame"})
	// the pass for one link is nothing for the other
	eve.refused(403, "password", "POST", "/api/s/"+ask+"/uploads", obj{"name": "x", "size": 1})
	if a := eve.must("GET", "/api/s/"+files+"/raw?item=1&path=", nil); string(a.raw) != "hello" || !strings.Contains(a.head.Get("Content-Disposition"), "attachment") {
		t.Error(string(a.raw), a.head)
	}
	// another password: everybody is out again
	sam.must("PUT", "/api/shares/"+id, obj{"title": "a", "password": "new"})
	eve.refused(403, "password", "GET", "/api/s/"+files+"/raw?item=1", nil)
	// guessing
	for range 9 {
		eve.refused(403, "wrong", "POST", "/api/s/"+files, obj{"password": "x"})
	}
	eve.refused(429, "wait", "POST", "/api/s/"+files, obj{"password": "new"})
	h.at = h.at.Add(16 * time.Minute)
	eve.must("POST", "/api/s/"+files, obj{"password": "new"})
	sam.must("PUT", "/api/shares/"+id, obj{"title": "a", "off": true})
	try(404, "link", files)
	eve.refused(404, "link", "POST", "/api/s/"+files, obj{"password": "new"})

	// the address for links knows nothing else, whether by name or by its own port
	by := map[string]http.Handler{"port": h.a.ShareHandler(), "name": h.a.Handler()}
	for name, handler := range by {
		for _, rt := range routes {
			r := httptest.NewRequest(rt.method, "https://share.example.com"+strings.NewReplacer("{id}", "1", "{token}", "x").Replace(rt.path), nil)
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			if !strings.HasPrefix(rt.path, "/api/") && (w.Code == 404 || w.Code == 405) && strings.HasPrefix(w.Body.String(), "There is nothing here") {
				continue
			}
			if !rt.share && (w.Code != 404 || !strings.Contains(w.Body.String(), `"gone"`)) {
				t.Errorf("by its %s: %s %s: %d %s", name, rt.method, rt.path, w.Code, w.Body)
			}
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest("GET", "https://share.example.com/", nil))
		if strings.Contains(w.Body.String(), "<!doctype html>") {
			t.Errorf("by its %s: the front door is there", name)
		}
	}
}

func TestShareFiles(t *testing.T) {
	h := newHouse(t)
	sam := h.owner("Sam")
	alex := h.guest(sam, "Alex", 0)
	sam.upload("mine", "", "secret.txt", "SECRET", "")
	sam.must("POST", "/api/folders", obj{"space": "mine", "path": "", "name": "Lake"})
	sam.must("POST", "/api/folders", obj{"space": "mine", "path": "Lake", "name": "Boat"})
	sam.upload("mine", "Lake", "one.jpg", "111", "")
	sam.upload("mine", "Lake/Boat", "two.jpg", "22", "")
	sam.upload("shared", "", "one.jpg", "3", "")
	os.Symlink(filepath.Join(h.dir, "files/sam/secret.txt"), filepath.Join(h.dir, "files/sam/Lake/way out"))

	sam.refused(400, "all", "POST", "/api/shares", obj{"kind": "files", "items": one("mine", "")})
	sam.refused(404, "gone", "POST", "/api/shares", obj{"kind": "files", "items": one("mine", "nothing")})
	sam.refused(404, "gone", "GET", "/api/files?space=mine&path=secret.txt", nil)
	alex.refused(404, "gone", "POST", "/api/shares", obj{"kind": "files", "items": one("mine", "secret.txt")})
	sam.refused(400, "namepassword", "POST", "/api/shares", obj{"kind": "files", "items": one("mine", "Lake"), "name": "lake"})
	sam.refused(400, "linkname", "POST", "/api/shares", obj{"kind": "files", "items": one("mine", "Lake"), "name": "../x", "password": "x"})

	id, tok := sam.share(obj{"kind": "files", "title": "The/lake", "message": "Take what you like", "items": append(one("mine", "Lake"), one("shared", "one.jpg")...), "views": 2, "expires": h.at.Add(24 * time.Hour).Unix()})
	if len(tok) != 22 {
		t.Fatal(tok)
	}
	guest := h.browser()
	a := guest.must("POST", "/api/s/"+tok, obj{"password": ""})
	if a.m["by"] != "Sam" || names(a) != "Lake,one.jpg" {
		t.Fatal(a.m)
	}
	if strings.Contains(string(a.raw), "sam") || strings.Contains(string(a.raw), "mine") {
		t.Errorf("it says where the files are: %s", a.raw)
	}
	lake, single := a.item(0), a.item(1)
	if n := names(guest.must("GET", "/api/s/"+tok+"/files?item="+lake, nil)); n != "Boat,one.jpg" && n != "one.jpg,Boat" {
		t.Error(n)
	}
	if x := guest.must("GET", "/api/s/"+tok+"/raw?item="+lake+"&path=Boat/two.jpg", nil); string(x.raw) != "22" {
		t.Error(string(x.raw))
	}
	for _, p := range []string{"../secret.txt", "..", "/etc/passwd", "way out", "Boat/../../secret.txt", ".attic", "Boat\\..\\..\\secret.txt", "one.jpg/../../secret.txt"} {
		for _, what := range []string{"raw", "files", "thumb", "zip"} {
			x := guest.send("GET", "/api/s/"+tok+"/"+what+"?item="+lake+"&path="+url.QueryEscape(p), nil)
			if x.status == 200 || strings.Contains(string(x.raw), "SECRET") {
				t.Errorf("%s of %s: %d %s", what, p, x.status, x.raw)
			}
		}
	}
	guest.refused(404, "gone", "GET", "/api/s/"+tok+"/raw?item=999", nil)
	// a thing of another share, by its number
	_, other := alex.share(obj{"kind": "files", "items": one("shared", "one.jpg")})
	oth := h.browser().must("POST", "/api/s/"+other, obj{}).item(0)
	guest.refused(404, "gone", "GET", "/api/s/"+tok+"/raw?item="+oth, nil)

	z := guest.must("GET", "/api/s/"+tok+"/zip", nil)
	zr, err := zip.NewReader(bytes.NewReader(z.raw), int64(len(z.raw)))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range zr.File {
		r, _ := f.Open()
		b, _ := io.ReadAll(r)
		got = append(got, f.Name+"="+string(b))
	}
	sort.Strings(got)
	if s := strings.Join(got, " "); s != "Lake/= Lake/Boat/= Lake/Boat/two.jpg=22 Lake/one.jpg=111 one.jpg=3" {
		t.Error(s)
	}
	if d := z.head.Get("Content-Disposition"); !strings.Contains(d, "The-lake.zip") {
		t.Error(d)
	}
	// the page again isn't another view; a second person is, a third is one too many
	guest.must("POST", "/api/s/"+tok, obj{})
	h.browser().must("POST", "/api/s/"+tok, obj{})
	h.browser().refused(404, "link", "POST", "/api/s/"+tok, obj{})
	guest.must("GET", "/api/s/"+tok+"/raw?item="+single+"&download=1", nil)
	// (the owner looking at it isn't one)
	sam.must("POST", "/api/s/"+other, obj{})
	l := sam.must("GET", "/api/shares", nil).m["items"].([]any)[0].(map[string]any)
	if l["views"] != 2.0 || l["downloads"] != 2.0 {
		t.Error(l)
	}
	if n := len(alex.must("GET", "/api/shares", nil).m["items"].([]any)); n != 1 {
		t.Error("Alex sees", n)
	}
	alex.refused(404, "gone", "PUT", "/api/shares/"+id, obj{"title": "x"})
	alex.refused(404, "gone", "GET", "/api/shares/"+id+"/qr", nil)
	alex.must("DELETE", "/api/shares/"+id, nil) // does nothing
	guest.must("GET", "/api/s/"+tok+"/files?item="+lake, nil)
}

func TestShareMovesAlong(t *testing.T) {
	h := newHouse(t)
	sam := h.owner("Sam")
	sam.must("POST", "/api/folders", obj{"space": "mine", "path": "", "name": "New"})
	sam.upload("mine", "", "a.txt", "hello", "")
	_, tok := sam.share(obj{"kind": "files", "items": one("mine", "a.txt")})
	guest := h.browser()
	item := guest.must("POST", "/api/s/"+tok, obj{}).item(0)
	get := func(status int) {
		t.Helper()
		if a := guest.send("GET", "/api/s/"+tok+"/raw?item="+item, nil); a.status != status || (status == 200 && string(a.raw) != "hello") {
			t.Fatal(a.status, string(a.raw))
		}
	}
	sam.must("POST", "/api/move", obj{"items": one("mine", "a.txt"), "to": obj{"space": "mine", "path": "New"}, "name": "b.txt"})
	get(200)
	sam.must("POST", "/api/move", obj{"items": one("mine", "New"), "to": obj{"space": "shared", "path": ""}})
	get(200)
	sam.must("POST", "/api/trash", obj{"items": one("shared", "New/b.txt")})
	get(404)
	h.at = h.at.Add(13 * time.Hour)
	guest.refused(403, "password", "GET", "/api/s/"+tok+"/raw?item="+item, nil)
}

func TestShareEnds(t *testing.T) {
	h := newHouse(t)
	sam := h.owner("Sam")
	alex := h.guest(sam, "Alex", 0)
	alex.upload("mine", "", "a.txt", "hello", "")
	id, tok := alex.share(obj{"kind": "files", "items": one("mine", "a.txt"), "expires": h.at.Add(time.Hour).Unix()})
	guest := h.browser()
	guest.must("POST", "/api/s/"+tok, obj{})
	h.at = h.at.Add(61 * time.Minute)
	guest.refused(404, "link", "GET", "/api/s/"+tok+"/raw?item=1", nil)
	alex.must("PUT", "/api/shares/"+id, obj{"title": "a.txt", "expires": 0})
	guest.must("GET", "/api/s/"+tok+"/raw?item=1", nil)
	// whoever is turned off doesn't share anything any more
	sam.signIn()
	n := itoa(int(sam.must("GET", "/api/people", nil).m["people"].([]any)[1].(map[string]any)["id"].(float64)))
	sam.must("PUT", "/api/people/"+n, obj{"role": "person", "disabled": true})
	guest.refused(404, "link", "GET", "/api/s/"+tok+"/raw?item=1", nil)
}

func TestShareRequest(t *testing.T) {
	var told atomic.Int32
	var last atomic.Value
	ntfy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var n news
		json.NewDecoder(r.Body).Decode(&n)
		last.Store(n)
		told.Add(1)
	}))
	defer ntfy.Close()
	h := newHouse(t, func(c *Config) { c.Ntfy = ntfy.URL })
	h.a.quiet = 50 * time.Millisecond
	sam := h.owner("Sam")
	sam.refused(400, "topic", "PUT", "/api/notify", obj{"topic": "../x"})
	sam.must("PUT", "/api/notify", obj{"topic": "sams-news"})
	sam.must("POST", "/api/folders", obj{"space": "mine", "path": "", "name": "Wedding"})
	sam.upload("mine", "Wedding", "a.jpg", "mine!", "")
	_, tok := sam.share(obj{"kind": "request", "title": "Wedding photos", "to": obj{"space": "mine", "path": "Wedding"}, "maxFiles": 3, "maxBytes": 20, "notify": true})
	guest, eve := h.browser(), h.browser()
	guest.must("POST", "/api/s/"+tok, obj{})
	eve.must("POST", "/api/s/"+tok, obj{})
	put := func(b *browser, q obj, body string) string {
		t.Helper()
		id := b.must("POST", "/api/s/"+tok+"/uploads", q).m["id"].(string)
		b.must("PUT", "/api/s/"+tok+"/uploads/"+id+"?at=0", []byte(body))
		a := b.must("POST", "/api/s/"+tok+"/uploads/"+id+"/done", nil)
		if strings.Contains(string(a.raw), "Wedding") {
			t.Errorf("it says where it went: %s", a.raw)
		}
		return id
	}
	put(guest, obj{"name": "a.jpg", "size": 5}, "guest")
	put(guest, obj{"name": "b.jpg", "size": 5, "from": "../Aunt/ Mary", "how": "replace"}, "guest")
	read := func(p string) string {
		b, _ := os.ReadFile(filepath.Join(h.dir, "files/sam/Wedding", p))
		return string(b)
	}
	if read("a.jpg") != "mine!" || read("a (2).jpg") != "guest" || read(".. Aunt  Mary/b.jpg") != "guest" {
		t.Error("not where they belong")
		filepath.Walk(filepath.Join(h.dir, "files"), func(p string, _ os.FileInfo, _ error) error { t.Log(p); return nil })
	}
	for _, p := range []string{"../../x", "..", ".attic", "a/b"} {
		if a := guest.send("POST", "/api/s/"+tok+"/uploads", obj{"name": p, "size": 1}); a.status == 200 {
			t.Errorf("a file called %s", p)
		}
		if a := guest.send("POST", "/api/s/"+tok+"/uploads", obj{"name": "x", "folder": "../" + p, "size": 1}); a.status == 200 {
			t.Errorf("a folder called %s", p)
		}
	}
	// what is on its way counts, too
	guest.refused(507, "enough", "POST", "/api/s/"+tok+"/uploads", obj{"name": "c.jpg", "size": 11})
	id := guest.must("POST", "/api/s/"+tok+"/uploads", obj{"name": "c.jpg", "size": 2}).m["id"].(string)
	guest.refused(507, "enough", "POST", "/api/s/"+tok+"/uploads", obj{"name": "d.jpg", "size": 1})
	// somebody else with the same link has nothing to do with it, and neither has whoever lives here
	eve.refused(404, "gone", "GET", "/api/s/"+tok+"/uploads/"+id, nil)
	eve.refused(404, "gone", "DELETE", "/api/s/"+tok+"/uploads/"+id, nil)
	sam.refused(404, "gone", "GET", "/api/uploads/"+id, nil)
	guest.must("DELETE", "/api/s/"+tok+"/uploads/"+id, nil)
	// it is a way in, not a way to look
	guest.refused(404, "gone", "GET", "/api/s/"+tok+"/files?item=1", nil)
	guest.refused(404, "gone", "GET", "/api/s/"+tok+"/zip", nil)
	for n := 0; told.Load() < 4 && n < 100; n++ {
		time.Sleep(20 * time.Millisecond)
	}
	if n := last.Load().(news); told.Load() != 4 || n.Topic != "sams-news" { // the test, two visitors, the files in one
		t.Error(told.Load(), n)
	}
}

func TestShareSealed(t *testing.T) {
	h := newHouse(t)
	sam := h.owner("Sam")
	alex := h.guest(sam, "Alex", 0)
	id, tok := sam.share(obj{"kind": "sealed", "expires": h.at.Add(time.Hour).Unix()})
	alex.refused(404, "gone", "POST", "/api/shares/"+id+"/sealed", obj{"size": 1, "meta": "x"})
	up := sam.must("POST", "/api/shares/"+id+"/sealed", obj{"size": 5, "meta": "c2VjcmV0"}).m["id"].(string)
	sam.must("PUT", "/api/uploads/"+up+"?at=0", []byte("#####"))
	sam.must("POST", "/api/uploads/"+up+"/done", nil)
	if n := names(sam.must("GET", "/api/files?space=mine&path=", nil)); n != "" {
		t.Error("it is in the folder:", n)
	}
	guest, eve := h.browser(), h.browser()
	i := guest.must("POST", "/api/s/"+tok, obj{}).m["items"].([]any)[0].(map[string]any)
	if i["meta"] != "c2VjcmV0" || i["item"] != up {
		t.Fatal(i)
	}
	if a := guest.must("GET", "/api/s/"+tok+"/sealed?item="+up, nil); string(a.raw) != "#####" {
		t.Error(string(a.raw))
	}
	eve.refused(403, "password", "GET", "/api/s/"+tok+"/sealed?item="+up, nil)
	_, other := alex.share(obj{"kind": "sealed"})
	guest.must("POST", "/api/s/"+other, obj{})
	guest.refused(404, "gone", "GET", "/api/s/"+other+"/sealed?item="+up, nil)
	if m := sam.must("GET", "/api/me", nil).m; m["used"] != 5.0 {
		t.Error("doesn't count:", m["used"])
	}
	// the link is over, and a week later the files are gone
	h.at = h.at.Add(2 * time.Hour)
	guest.refused(404, "link", "GET", "/api/s/"+tok+"/sealed?item="+up, nil)
	h.a.tidy()
	file := filepath.Join(h.dir, "files/sam/.attic/sealed", up)
	if _, err := os.Stat(file); err != nil {
		t.Error("too soon")
	}
	h.at = h.at.Add(8 * 24 * time.Hour)
	h.a.tidy()
	if _, err := os.Stat(file); err == nil {
		t.Error("still there")
	}
}

// Somebody copies a folder straight onto the disk and shares it by its address, before anybody has looked at the folder above.
func TestShareUnseen(t *testing.T) {
	h := newHouse(t, func(c *Config) { c.Share, _ = url.Parse("https://share.example.com") })
	sam := h.owner("Sam")
	dir := filepath.Join(h.a.cfg.Files, "sam", "Photos", "Coast")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "Low tide.jpg"), []byte("x"), 0o644)
	sam.share(obj{"kind": "files", "items": one("mine", "Photos/Coast")})
	sam.share(obj{"kind": "files", "items": one("mine", "Photos/Coast/Low tide.jpg")})
	for _, h := range sam.must("GET", "/api/shares", nil).m["items"].([]any) {
		i := h.(map[string]any)["items"].([]any)[0].(map[string]any)
		if i["gone"] != false || i["folder"] != (i["name"] == "Coast") {
			t.Errorf("it is there, and the list says %v", i)
		}
	}
}
