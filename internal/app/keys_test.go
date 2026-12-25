package app

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// script is a program with a key.
type script struct {
	*browser
	key string
}

func (b *browser) script(q map[string]any) *script {
	b.h.t.Helper()
	if q["name"] == nil {
		q["name"] = "Script"
	}
	return &script{b.h.browser(), b.must("POST", "/api/keys", q).m["key"].(string)}
}

func (s *script) with(heads []string) []string {
	return append([]string{"Authorization", "Bearer " + s.key}, heads...)
}
func (s *script) must(method, path string, body any, heads ...string) answer {
	s.h.t.Helper()
	return s.browser.must(method, path, body, s.with(heads)...)
}
func (s *script) refused(status int, code, method, path string, body any, heads ...string) {
	s.h.t.Helper()
	s.browser.refused(status, code, method, path, body, s.with(heads)...)
}

func TestKeys(t *testing.T) {
	h := newHouse(t)
	sam := h.owner("Sam")
	sam.upload("mine", "", "secret.txt", "secret", "ask")
	sam.must("POST", "/api/folders", map[string]any{"space": "mine", "path": "", "name": "Work"})
	sam.upload("mine", "Work", "a.txt", "a", "ask")
	look := sam.script(map[string]any{"may": "look"})
	change := sam.script(map[string]any{"may": "change"})
	share := sam.script(map[string]any{"may": "share"})
	limited := sam.script(map[string]any{"may": "share", "in": map[string]any{"space": "mine", "path": "Work"}})

	for _, rt := range routes {
		if rt.who == anyone || rt.dav {
			continue
		}
		p := strings.ReplaceAll(rt.path, "{id}", "1")
		for _, x := range []struct {
			s   *script
			may string
		}{{look, " look "}, {change, " look change "}, {share, " look change share "}, {limited, " look change share "}} {
			a := x.s.send(rt.method, p, nil, x.s.with(nil)...)
			refused := a.status == 403 && a.m["error"] == "scope"
			if should := rt.key == "" || !strings.Contains(x.may, " "+rt.key+" ") || (x.s == limited && rt.wide); refused != should {
				t.Errorf("%s %s with a key that may%s: %d %.100s", rt.method, rt.path, x.may, a.status, a.raw)
			}
		}
	}
	h.at = h.at.Add(time.Hour)
	sam.refused(403, "confirm", "POST", "/api/keys", map[string]any{"name": "x", "may": "look"})
	sam.count += 10
	sam.signIn()

	// what a key does is written down with its name, and the browser's list of devices has no keys in it
	change.must("PUT", "/api/raw?space=mine&path=Work/b.txt", []byte("bee"))
	if a := sam.must("GET", "/api/activity", nil); !strings.Contains(string(a.raw), `"via":"Script"`) {
		t.Errorf("the activity has %.300s", a.raw)
	}
	if a := sam.must("GET", "/api/devices", nil); strings.Contains(string(a.raw), "Script") {
		t.Errorf("devices: %s", a.raw)
	}
	list := sam.must("GET", "/api/keys", nil)
	if strings.Contains(string(list.raw), look.key) || strings.Contains(string(list.raw), hash(look.key)) || len(list.m["items"].([]any)) != 4 {
		t.Errorf("the list of keys: %s", list.raw)
	}
	sam.must("DELETE", "/api/devices", nil)
	look.must("GET", "/api/files?space=mine", nil)

	// ends: by date, by hand, with the person
	short := sam.script(map[string]any{"may": "look", "days": 30})
	short.must("GET", "/api/files?space=mine", nil)
	h.at = h.at.AddDate(0, 0, 31)
	short.refused(401, "signin", "GET", "/api/files?space=mine", nil)
	look.must("GET", "/api/files?space=mine", nil) // others don't end by not being used
	sam.count += 10
	sam.signIn()
	alex := h.guest(sam, "Alex", 0)
	id := num(list.m["items"].([]any)[3].(map[string]any)["id"])
	alex.must("DELETE", "/api/keys/"+id, nil)
	look.must("GET", "/api/files?space=mine", nil)
	sam.must("DELETE", "/api/keys/"+id, nil)
	look.refused(401, "signin", "GET", "/api/files?space=mine", nil)
	theirs := alex.script(map[string]any{"may": "change"})
	theirs.refused(404, "gone", "GET", "/api/raw?space=mine&path=secret.txt", nil)
	for _, i := range sam.must("GET", "/api/people", nil).m["people"].([]any) {
		if p := i.(map[string]any); p["name"] == "Alex" {
			sam.must("PUT", "/api/people/"+num(p["id"]), map[string]any{"role": "person", "quota": 0, "disabled": true})
		}
	}
	theirs.refused(401, "signin", "GET", "/api/files?space=mine", nil)

	// only from home
	home := sam.script(map[string]any{"may": "look", "home": true})
	home.must("GET", "/api/files?space=mine", nil)
	home.refused(403, "away", "GET", "/api/files?space=mine", nil, "X-Forwarded-For", "203.0.113.9")
	// a key isn't a cookie, and a cookie isn't a key
	nobody := h.browser()
	nobody.refused(401, "signin", "GET", "/api/files?space=mine", nil, "Cookie", "attic="+home.key)
	nobody.refused(401, "signin", "GET", "/api/files?space=mine", nil, "Cookie", "__Host-attic="+home.key)
	nobody.refused(401, "signin", "GET", "/api/files?space=mine", nil, "Authorization", "Bearer attic_"+token())
}

func num(v any) string { return itoa(int(v.(float64))) }

// A key for one folder tries to get at what is beside it, with every address that takes a place.
func TestKeyForOneFolder(t *testing.T) {
	h := newHouse(t)
	sam := h.owner("Sam")
	for _, f := range []string{"Work", "Workshop", "Private"} {
		sam.must("POST", "/api/folders", map[string]any{"space": "mine", "path": "", "name": f})
		sam.upload("mine", f, "a.txt", f, "ask")
		sam.must("POST", "/api/pages", map[string]any{"space": "mine", "dir": f, "title": "Page", "text": "[a](/Work/Page.md) " + f})
	}
	sam.upload("shared", "", "all.txt", "all", "ask")
	id := sam.must("POST", "/api/uploads", map[string]any{"space": "mine", "path": "Private", "name": "half.txt", "size": 5, "time": 1}).m["id"].(string)
	key := sam.script(map[string]any{"may": "share", "in": map[string]any{"space": "mine", "path": "Work"}})
	type m = map[string]any
	in, out := m{"space": "mine", "path": "Work"}, m{"space": "mine", "path": "Private"}
	file, other := m{"space": "mine", "path": "Work/a.txt"}, m{"space": "mine", "path": "Private/a.txt"}
	tries := map[string][]any{ // every one of these has to end with "it isn't there"
		"GET /api/files": {"?space=mine", "?space=mine&path=Private", "?space=mine&path=Workshop", "?space=shared"}, "GET /api/raw": {"?space=mine&path=Private/a.txt", "?space=shared&path=all.txt", "?space=mine&path=Workshop/a.txt"},
		"PUT /api/raw": {"?space=mine&path=x.txt", "?space=mine&path=Private/a.txt&how=replace", "?space=shared&path=x"}, "GET /api/thumb": {"?space=mine&path=Private/a.txt"}, "GET /api/zip": {"?space=mine&path=Private", "?space=mine&path=Work&path=Private", "?space=mine&path="},
		"GET /api/versions": {"?space=mine&path=Private/a.txt"}, "GET /api/page": {"?space=mine&path=Private/Page.md"},
		"POST /api/folders": {m{"space": "mine", "path": "", "name": "x"}, m{"space": "shared", "path": "", "name": "x"}},
		"POST /api/move":    {m{"items": []m{file}, "to": out}, m{"items": []m{other}, "to": in}, m{"items": []m{file, other}, "to": in}, m{"items": []m{file}, "to": m{"space": "mine", "path": ""}}},
		"POST /api/copy":    {m{"items": []m{file}, "to": out}, m{"items": []m{other}, "to": in}},
		"POST /api/uploads": {m{"space": "mine", "path": "Private", "name": "x", "size": 1}, m{"space": "shared", "path": "", "name": "x", "size": 1}},
		"POST /api/trash":   {m{"items": []m{other}}, m{"items": []m{out}}}, "POST /api/pages": {m{"space": "mine", "dir": "Private", "title": "x"}, m{"space": "mine", "dir": "", "title": "x"}},
		"PUT /api/page": {m{"space": "mine", "path": "Private/Page.md", "text": "x"}}, "POST /api/shares": {m{"kind": "files", "items": []m{other}}, m{"kind": "request", "title": "x", "to": out}},
		"GET /api/uploads/{id}": {"/" + id}, "PUT /api/uploads/{id}": {"/" + id + "?at=0"}, "POST /api/uploads/{id}/done": {"/" + id + "/done"}, "DELETE /api/uploads/{id}": {"/" + id},
	}
	for _, rt := range routes {
		name := rt.method + " " + rt.path
		if rt.key == "" || rt.wide || rt.dav || rt.path == "/mcp" { // that one is tried in mcp_test.go, tool by tool
			continue
		}
		if tries[name] == nil {
			t.Errorf("%s can be used with a key for one folder, and nobody tries to get out of it here", name)
		}
		for _, x := range tries[name] {
			if s, ok := x.(string); ok {
				key.refused(404, "gone", rt.method, strings.TrimSuffix(strings.TrimSuffix(rt.path, "/done"), "/{id}")+s, []byte("hello"))
			} else {
				key.refused(404, "gone", rt.method, rt.path, x)
			}
		}
	}
	for _, f := range []string{"Private/a.txt", "Workshop/a.txt"} {
		if b, _ := os.ReadFile(filepath.Join(h.dir, "files/sam", f)); len(b) == 0 {
			t.Errorf("%s is gone", f)
		}
	}
	// what it is for works, but not moving the folder itself
	if n := names(key.must("GET", "/api/files?space=mine&path=Work", nil)); n != "a.txt,Page.md" {
		t.Errorf("in the folder: %s", n)
	}
	if a := key.must("GET", "/api/page?space=mine&path=Work/Page.md", nil); strings.Contains(string(a.raw), "Private") || strings.Contains(string(a.raw), "Workshop") {
		t.Errorf("the page tells of others: %s", a.raw)
	}
	key.refused(403, "scope", "POST", "/api/trash", m{"items": []m{in}})
	key.refused(403, "scope", "POST", "/api/move", m{"items": []m{in}, "to": in, "name": "x"})
	// it goes along when the folder gets another name, and doesn't go to what comes in its place
	sam.must("POST", "/api/move", m{"items": []m{in}, "to": m{"space": "mine", "path": "Private"}, "name": "Job"})
	sam.must("POST", "/api/folders", m{"space": "mine", "path": "", "name": "Work"})
	key.must("GET", "/api/files?space=mine&path=Private/Job", nil)
	key.refused(404, "gone", "GET", "/api/files?space=mine&path=Work", nil)
}

func TestPutInOneGo(t *testing.T) {
	h := newHouse(t)
	sam := h.owner("Sam")
	key := sam.script(map[string]any{"may": "change"})
	at := "/api/raw?space=mine&path=Notes/today.txt"
	key.refused(404, "gone", "PUT", at, []byte("one"))
	key.must("PUT", at+"&folders=1&time=1600000000", []byte("one"))
	key.refused(409, "exists", "PUT", at, []byte("two"))
	key.must("PUT", at+"&how=replace", []byte("two"))
	if a := key.must("PUT", at+"&how=both", []byte("three")); a.m["path"] != "Notes/today (2).txt" {
		t.Errorf("beside it: %s", a.raw)
	}
	if a := key.must("GET", at, nil); string(a.raw) != "two" {
		t.Errorf("it is %s", a.raw)
	}
	if a := key.must("GET", "/api/versions?space=mine&path=Notes/today.txt", nil); len(a.m["items"].([]any)) != 1 {
		t.Errorf("versions: %s", a.raw)
	}
	key.refused(400, "name", "PUT", "/api/raw?space=mine&path=../x", []byte("x"))
	key.refused(400, "question", "PUT", "/api/raw?space=mine&path=", []byte("x"))
	key.refused(409, "exists", "PUT", "/api/raw?space=mine&path=Notes&how=replace", []byte("x"))

	// it breaks off in the middle: what was there stays
	r, w := io.Pipe()
	q, _ := http.NewRequest("PUT", h.a.cfg.Public.String()+at+"&how=replace", r)
	q.Header.Set("Authorization", "Bearer "+key.key)
	q.ContentLength = 100
	go func() { w.Write([]byte("half")); w.CloseWithError(io.ErrClosedPipe) }()
	if res, err := key.c.Do(q); err == nil {
		res.Body.Close()
		t.Errorf("half a file: %d", res.StatusCode)
	}
	time.Sleep(50 * time.Millisecond)
	if a := key.must("GET", at, nil); string(a.raw) != "two" {
		t.Errorf("after half a file it is %s", a.raw)
	}
	var left int
	if h.a.db.QueryRow("SELECT count(*) FROM uploads").Scan(&left); left != 0 {
		t.Errorf("%d uploads are left over", left)
	}
	// more than there is room for, whether it is announced or not
	alex := h.guest(sam, "Alex", 1000)
	theirs := alex.script(map[string]any{"may": "change"})
	theirs.refused(507, "quota", "PUT", "/api/raw?space=mine&path=x", make([]byte, 1001))
	q, _ = http.NewRequest("PUT", h.a.cfg.Public.String()+"/api/raw?space=mine&path=x", io.LimitReader(zeros{}, 5000))
	q.Header.Set("Authorization", "Bearer "+theirs.key)
	res, err := theirs.c.Do(q)
	if err != nil || res.StatusCode != 507 {
		t.Errorf("too much without saying so: %v %v", res, err)
	}
	theirs.must("PUT", "/api/raw?space=mine&path=x", make([]byte, 900))
}

type zeros struct{}

func (zeros) Read(b []byte) (int, error) { clear(b); return len(b), nil }

// The help has every address a key can use, with what the key needs for it.
func TestAPIHelp(t *testing.T) {
	b, err := os.ReadFile("../../web/help/api.md")
	if err != nil {
		t.Fatal(err)
	}
	said := map[string]string{}
	for _, l := range strings.Split(string(b), "\n") {
		if c := strings.Split(l, " | "); len(c) == 3 && strings.HasPrefix(c[0], "| `") {
			address, _, _ := strings.Cut(strings.Trim(c[0], "| `"), "?")
			said[address] = strings.TrimSpace(c[1])
		}
	}
	for _, rt := range routes {
		if !strings.HasPrefix(rt.path, "/api/") {
			continue
		}
		name, want := rt.method+" "+rt.path, rt.key
		if rt.wide {
			want += ` \*`
		}
		if said[name] != want {
			t.Errorf("%s: the help says %q, and it is %q", name, said[name], want)
		}
		delete(said, name)
	}
	for name := range said {
		t.Errorf("the help knows %s, and Attic doesn't", name)
	}
}
