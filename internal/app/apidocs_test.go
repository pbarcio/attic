package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
)

// what the addresses read and answer in all the tests, for the reference
var heard = struct {
	sync.Mutex
	query, body, errors map[string]map[string]bool
}{query: map[string]map[string]bool{}, body: map[string]map[string]bool{}, errors: map[string]map[string]bool{}}

func hear(m map[string]map[string]bool, call string, words ...string) {
	if m[call] == nil {
		m[call] = map[string]bool{}
	}
	for _, w := range words {
		m[call][w] = true
	}
}

// fieldsOf are the words a struct takes as JSON.
func fieldsOf(t reflect.Type) (out []string) {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	for i := range t.NumField() {
		f := t.Field(i)
		if f.Anonymous {
			out = append(out, fieldsOf(f.Type)...)
			continue
		}
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if name == "" {
			name = f.Name
		}
		out = append(out, strings.ToLower(name))
	}
	return out
}

func TestMain(m *testing.M) {
	if len(os.Args) > 3 && os.Args[1] == "cage" { // as in main.go: the programs that read files are started through this one
		log.Fatal(Cage(os.Args[2], os.Args[3], os.Args[4:]))
	}
	asked = func(r *http.Request, what any) {
		heard.Lock()
		defer heard.Unlock()
		if r.Pattern == "" { // from inside, a tool of MCP
			return
		}
		switch v := what.(type) {
		case string:
			hear(heard.query, r.Pattern, v)
		case fail:
			hear(heard.errors, r.Pattern, v.Code)
		default:
			hear(heard.body, r.Pattern, fieldsOf(reflect.TypeOf(v))...)
		}
	}
	code := m.Run()
	if code == 0 {
		code = errorsSaid()
	}
	os.Exit(code)
}

// errorsSaid looks whether an address has answered with an error in any of the tests which the reference doesn't tell of.
func errorsSaid() (code int) {
	// these any address can say, or only some tests make them happen
	everywhere := map[string]bool{"signin": true, "scope": true, "gone": true, "question": true, "type": true, "demo": true, "away": true, "trouble": true, "elsewhere": true, "space": true, "confirm": true, "wait": true, "link": true, "demolink": true, "looks": true, "outside": true, "address": true}
	for _, g := range opGroups {
		for _, o := range g.ops {
			for w := range heard.errors[o.call] {
				if !everywhere[w] && !slices.Contains(o.words(), w) {
					fmt.Printf("%s says %q, and the reference doesn't tell\n", o.call, w)
					code = 1
				}
			}
		}
	}
	return code
}

// Every address is in the reference: either with all there is to say, or among those that are only for people.
func TestReferenceHasAll(t *testing.T) {
	said := map[string]string{}
	ids := map[string]bool{}
	for _, g := range opGroups {
		for _, o := range g.ops {
			if said[o.call] != "" || ids[o.id] {
				t.Errorf("%s (%s) is there twice", o.call, o.id)
			}
			said[o.call], ids[o.id] = o.id, true
			if o.route().path == "" {
				t.Errorf("the reference knows %s, and Attic doesn't", o.call)
			}
		}
	}
	only := func(p string) bool {
		for _, o := range onlyWebsite {
			for _, x := range strings.Fields(o.prefixes) {
				if p == x || strings.HasPrefix(p, x+"/") || strings.HasSuffix(x, "/") && strings.HasPrefix(p, x) {
					return true
				}
			}
		}
		return false
	}
	for _, rt := range routes {
		name := rt.method + " " + rt.path
		usable := (rt.key != "" || rt.share && !only(rt.path) || slices.Contains([]string{"/api/status", "/api/openapi.json"}, rt.path)) && !rt.dav
		switch {
		case usable && said[name] == "":
			t.Errorf("a program can use %s, and the reference doesn't know it", name)
		case !usable && said[name] != "":
			t.Errorf("the reference has %s, which no program can use", name)
		case !usable && !rt.dav && !only(rt.path) && !(rt.path == "/api/with" || rt.path == "/api/me" || rt.path == "/api/favorites" || rt.path == "/api/trash"):
			t.Errorf("the reference should say that %s is only for people", name)
		case usable && only(rt.path):
			t.Errorf("the reference says that %s is only for people", name)
		}
	}
	// the words for errors have the status the program gives them
	files, _ := filepath.Glob("*.go")
	pairs := regexp.MustCompile(`no\((\d+), "(\w+)"\)|Status: (\d+), Code: "(\w+)"`)
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") || f == "dav.go" || f == "jobs.go" { // the reference doesn't tell of these
			continue
		}
		b, _ := os.ReadFile(f)
		for _, m := range pairs.FindAllStringSubmatch(string(b), -1) {
			status, code := m[1]+m[3], m[2]+m[4]
			if e, ok := apiErrors[code]; ok && fmt.Sprint(e.status) != status && !(code == "title" || code == "password") {
				t.Errorf("%s: %q is %s, and the reference says %d", f, code, status, e.status)
			}
		}
	}
}

// fits compares an answer with what the reference says about it.
func fits(t *testing.T, at string, fields []string, got map[string]any) {
	t.Helper()
	known := map[string]docField{}
	for _, s := range fields {
		f := readField(s)
		known[f.name] = f
		if _, ok := got[f.name]; !ok && f.always {
			t.Errorf("%s: there is no %q in %v", at, f.name, got)
		}
	}
	for k, v := range got {
		f, ok := known[k]
		if !ok {
			t.Errorf("%s answers with %q, and the reference doesn't know it", at, k)
			continue
		}
		kind, list := strings.CutPrefix(f.kind, "[]")
		all := []any{v}
		if list {
			if all, ok = v.([]any); !ok {
				t.Errorf("%s: %q is %v and not a list", at, k, v)
				continue
			}
		}
		for _, x := range all {
			good := false
			switch kind {
			case "string":
				_, good = x.(string)
			case "space":
				s, _ := x.(string)
				good = s == "mine" || s == "shared" || strings.HasPrefix(s, circlePrefix)
			case "boolean":
				_, good = x.(bool)
			case "integer", "time", "bytes":
				_, good = x.(float64)
			case "object":
				_, good = x.(map[string]any)
			default:
				if m, ok := x.(map[string]any); ok {
					for _, s := range schemas {
						if good = s.name == kind; good {
							fits(t, at+" "+k, s.fields, m)
							break
						}
					}
				}
			}
			if !good {
				t.Errorf("%s: %q is %v and not %s", at, k, x, f.kind)
			}
		}
	}
}

func onePixel(t *testing.T) []byte {
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// TestReference asks every address of the reference, with a key as a script has it, and compares.
func TestReference(t *testing.T) {
	h := newHouse(t)
	sam := h.owner("Sam")
	key, guest := sam.script(map[string]any{"may": "share"}), h.browser()
	type m = map[string]any
	done := map[string]bool{}
	ask := func(id string, in m, body any) answer {
		t.Helper()
		for _, g := range opGroups {
			for _, o := range g.ops {
				if o.id != id {
					continue
				}
				done[id] = true
				method, p, _ := strings.Cut(o.call, " ")
				q := url.Values{}
				for k, v := range in {
					if s := fmt.Sprint(v); strings.Contains(p, "{"+k+"}") {
						p = strings.Replace(p, "{"+k+"}", s, 1)
					} else {
						q.Set(k, s)
					}
					if !slices.ContainsFunc(o.in, func(s string) bool { return readField(s).name == k }) {
						t.Errorf("%s: the reference doesn't know %q", id, k)
					}
				}
				var a answer
				if o.route().key == "" {
					a = guest.must(method, p+"?"+q.Encode(), body)
				} else {
					a = key.must(method, p+"?"+q.Encode(), body)
				}
				kind, _, _ := strings.Cut(a.head.Get("Content-Type"), ";")
				if o.file != "" {
					if kind != o.file && o.file != "application/octet-stream" || len(a.raw) == 0 {
						t.Errorf("%s: %d bytes of %s", id, len(a.raw), kind)
					}
				} else if kind != "application/json" {
					t.Errorf("%s is %s", id, kind)
				} else {
					fits(t, id, o.answer, a.m)
				}
				return a
			}
		}
		t.Fatalf("no %s", id)
		return answer{}
	}
	in := func(p string) m { return m{"space": "mine", "path": p} }
	first := func(a answer, of string) any {
		l, _ := a.m[of].([]any)
		if len(l) == 0 {
			t.Fatalf("nothing in %s", a.raw)
		}
		return l[0]
	}

	ask("health", nil, nil)
	ask("status", nil, nil)
	ask("me", nil, nil)
	kim := h.guest(sam, "Kim", 0)
	kim.must("POST", "/api/folders", m{"space": "mine", "path": "", "name": "Kitchen"})
	kim.must("POST", "/api/folders", m{"space": "mine", "path": "Kitchen", "name": "Drawer"})
	kim.must("PUT", "/api/with", m{"space": "mine", "path": "Kitchen", "people": []m{{"id": 1, "change": true}}})
	first(ask("sharedWith", nil, nil), "with")
	first(ask("listFiles", m{"space": "with-1", "path": "Kitchen"}, nil), "items")
	ask("newFolder", nil, m{"space": "mine", "path": "", "name": "Reports"})
	ask("putFile", m{"space": "mine", "path": "Scans/a.txt", "folders": 1}, []byte("one"))
	ask("putFile", m{"space": "mine", "path": "Scans/a.txt", "how": "replace", "time": 1600000000}, []byte("two"))
	ask("putFile", m{"space": "mine", "path": "red.png"}, onePixel(t))
	ask("listFiles", in("Scans"), nil)
	ask("listFiles", in(""), nil)
	ask("getFile", in("Scans/a.txt"), nil)
	if _, err := os.Stat("/usr/bin/vipsthumbnail"); err == nil {
		ask("thumbnail", in("red.png"), nil)
	}
	done["thumbnail"] = true
	ask("zip", in("Scans"), nil)
	ask("copyFiles", nil, m{"items": []m{in("Scans/a.txt")}, "to": in("Reports")})
	ask("moveFiles", nil, m{"items": []m{in("Reports/a.txt")}, "to": in("Reports"), "name": "b.txt"})
	sam.must("POST", "/api/favorites", m{"space": "mine", "path": "Reports", "on": true})
	first(ask("searchFiles", m{"q": "repo"}, nil), "items")
	first(ask("recentFiles", nil, nil), "items")
	h.read()
	ask("fileText", in("Scans/a.txt"), nil)
	first(ask("searchPages", m{"q": "two"}, nil), "files")
	first(ask("favorites", nil, nil), "items")

	up := ask("beginUpload", nil, m{"space": "mine", "path": "Reports", "folder": "Films", "name": "film.mp4", "size": 5}).m["id"]
	ask("sendPiece", m{"id": up, "at": 0}, []byte("hello"))
	ask("uploadState", m{"id": up}, nil)
	ask("finishUpload", m{"id": up}, nil)
	up = ask("beginUpload", nil, m{"space": "mine", "path": "Reports", "name": "x", "size": 5}).m["id"]
	ask("cancelUpload", m{"id": up}, nil)

	v := first(ask("listVersions", in("Scans/a.txt"), nil), "items").(m)["id"]
	if a := ask("getVersion", m{"id": v}, nil); string(a.raw) != "one" {
		t.Errorf("the version is %q", a.raw)
	}
	ask("restoreVersion", m{"id": v}, nil)
	ids := ask("trashFiles", nil, m{"items": []m{in("Reports/b.txt")}}).m["ids"]
	first(ask("listTrash", nil, nil), "items")
	ask("restoreTrash", nil, m{"ids": ids})

	ask("newPage", nil, m{"space": "mine", "dir": "Documents", "title": "House", "text": "See [the garden](House/Garden.md) and [the cellar](House/Cellar.md)."})
	ask("newPage", nil, m{"space": "mine", "dir": "Documents/House", "title": "Garden", "text": "Tomatoes."})
	h.a.readPages()
	p := ask("readPage", in("Documents/House/Garden.md"), nil)
	first(p, "from")
	ask("newTask", nil, m{"space": "mine", "text": "Buy seeds", "due": "2027-03-01"})
	first(ask("listTasks", nil, nil), "pages")
	first(ask("listTasks", m{"before": "2027-03-02"}, nil), "items")
	ask("tickTask", nil, m{"space": "mine", "path": "Documents/To do.md", "n": 0, "text": "Buy seeds 2027-03-01", "done": true})
	ask("savePage", nil, m{"space": "mine", "path": "Documents/House/Garden.md", "text": "Tomatoes and beans.", "base": p.m["rev"], "keep": true})
	key.refused(409, "changed", "PUT", "/api/page", m{"space": "mine", "path": "Documents/House/Garden.md", "text": "x", "base": p.m["rev"]})
	ask("setProperties", nil, m{"space": "mine", "path": "Documents/House/Garden.md", "tags": []string{"garden", "winter"}, "add": []string{"spring"}, "remove": []string{"winter"}, "props": m{"status": "open", "cost": 40, "people": []string{"Kim"}, "nothing": nil}})
	first(ask("searchPages", m{"q": "beans tag:garden status:open"}, nil), "items")
	first(ask("listPages", nil, nil), "items")
	first(ask("listTags", nil, nil), "props")
	first(ask("listTags", nil, nil), "tags")
	ask("changeTag", nil, m{"from": "garden", "to": "outside"})
	first(ask("brokenLinks", nil, nil), "items")
	said := ask("newComment", nil, m{"space": "mine", "path": "Documents/House/Garden.md", "text": "Which ones?", "quote": "beans", "before": "Tomatoes and ", "after": ".", "spot": 13}).m["id"]
	ask("newComment", nil, m{"space": "mine", "path": "Documents/House/Garden.md", "text": "The red ones.", "parent": said})
	first(ask("listComments", in("Documents/House/Garden.md"), nil), "items")
	first(ask("openComments", nil, nil), "items")
	ask("moveComments", nil, m{"space": "mine", "path": "Documents/House/Garden.md", "items": []m{{"id": said, "quote": "red beans", "before": "Tomatoes and ", "after": ".", "spot": 13}}})
	ask("changeComment", m{"id": said}, m{"text": "Which ones do you mean?", "done": true})
	ask("deleteComment", m{"id": said}, nil)
	ask("orderPages", nil, m{"space": "mine", "dir": "Documents/House", "names": []string{"Garden"}})
	ask("movePage", nil, m{"space": "mine", "path": "Documents/House/Garden.md", "title": "Vegetables"})
	ask("trashPage", nil, in("Documents/House/Vegetables.md"))

	files := ask("newShare", nil, m{"kind": "files", "items": []m{in("Scans")}, "title": "Scans", "password": "correct horse"})
	request := ask("newShare", nil, m{"kind": "request", "to": in("Reports"), "title": "Photos"})
	ask("listShares", nil, nil)
	ask("shareQR", m{"id": files.m["id"]}, nil)
	ask("changeShare", m{"id": files.m["id"]}, m{"title": "Scans of 2026"})
	token := func(a answer) string { l := a.m["link"].(string); return l[strings.LastIndex(l, "/")+1:] }
	k := token(files)
	item := first(ask("openLink", m{"token": k}, m{"password": "correct horse"}), "items").(m)["item"]
	ask("linkFiles", m{"token": k, "item": item}, nil)
	ask("linkFile", m{"token": k, "item": item, "path": "a.txt"}, nil)
	ask("linkZip", m{"token": k}, nil)
	ask("linkZip", m{"token": k, "item": item, "path": "a.txt"}, nil)
	talk := token(ask("newShare", nil, m{"kind": "files", "items": []m{in("Documents/House.md")}, "title": "House", "comments": true}))
	page := first(ask("openLink", m{"token": talk}, m{}), "items").(m)["item"]
	ask("linkComment", m{"token": talk, "item": page}, m{"name": "Alex", "text": "Nice.", "quote": "the garden", "before": "See ", "after": " and", "spot": 4})
	word := first(ask("linkComments", m{"token": talk, "item": page}, nil), "items").(m)["id"]
	ask("linkUnsay", m{"token": talk, "id": word}, nil)
	k = token(request)
	ask("openLink", m{"token": k}, m{})
	up = ask("linkBegin", m{"token": k}, m{"name": "beach.jpg", "size": 5, "from": "Alex"}).m["id"]
	ask("linkState", m{"token": k, "id": up}, nil)
	ask("linkPiece", m{"token": k, "id": up, "at": 0}, []byte("hello"))
	ask("linkDone", m{"token": k, "id": up}, nil)
	up = ask("linkBegin", m{"token": k}, m{"name": "x", "size": 5}).m["id"]
	ask("linkCancel", m{"token": k, "id": up}, nil)
	done["linkThumbnail"], done["linkSealed"] = true, true // TestShareDoor and TestSealed ask them
	ask("listShares", nil, nil)
	ask("endShare", m{"id": files.m["id"]}, nil)

	short := ask("newShort", nil, m{"url": "https://example.org/a", "title": "A"}).m["id"]
	ask("listShorts", nil, nil)
	ask("changeShort", m{"id": short}, m{"url": "https://example.org/b"})
	ask("shortQR", m{"id": short}, nil)
	ask("dropShort", m{"id": short}, nil)

	ask("mcp", nil, m{"jsonrpc": "2.0", "id": 1, "method": "tools/list"})
	doc := ask("openapi", nil, nil)

	quiet := map[string][]string{"linkBegin": {"space", "path", "how"}, "newShare": {"off"}, "changeShare": {"name", "kind", "items", "to"}}
	heard.Lock()
	defer heard.Unlock()
	for _, g := range opGroups {
		for _, o := range g.ops {
			if !done[o.id] {
				t.Errorf("nobody has tried %s here", o.id)
			}
			var query, body []string
			for _, s := range o.in {
				if f := readField(s); !strings.Contains(o.call, "{"+f.name+"}") {
					query = append(query, f.name)
				}
			}
			for _, s := range o.body {
				body = append(body, strings.ToLower(readField(s).name))
			}
			for w := range heard.query[o.call] {
				if !slices.Contains(query, w) && !(o.id == "linkFiles" && w == "link") { // it looks, and it means nothing there
					t.Errorf("%s looks at %q, and the reference doesn't tell", o.id, w)
				}
			}
			for _, w := range query {
				if !heard.query[o.call][w] && !(o.id == "zip" && w == "path") && !strings.HasSuffix(o.id, "humbnail") && o.id != "linkSealed" {
					t.Errorf("the reference tells of %q, and %s doesn't look at it", w, o.id)
				}
			}
			if o.id == "mcp" {
				continue
			}
			for w := range heard.body[o.call] {
				if !slices.Contains(body, w) && !slices.Contains(quiet[o.id], w) {
					t.Errorf("%s takes %q, and the reference doesn't tell", o.id, w)
				}
			}
			for _, w := range body {
				if !heard.body[o.call][w] {
					t.Errorf("the reference tells of %q, and %s doesn't take it", w, o.id)
				}
			}
		}
	}

	// it is whole: every $ref leads somewhere, and every link between addresses too
	things := doc.m["components"].(m)["schemas"].(m)
	for _, r := range regexp.MustCompile(`"#/components/schemas/(\w+)"`).FindAllStringSubmatch(string(doc.raw), -1) {
		if things[r[1]] == nil {
			t.Errorf("there is no %s", r[1])
		}
	}
	for _, r := range regexp.MustCompile(`\]\(#(\w+)\)`).FindAllStringSubmatch(string(doc.raw), -1) {
		if !done[r[1]] {
			t.Errorf("there is no %s", r[1])
		}
	}
	if out := os.Getenv("OPENAPI"); out != "" { // to look at it with other programs
		b, _ := json.MarshalIndent(doc.m, "", " ")
		os.WriteFile(out, b, 0o644)
	}
}

// Whatever a script says instead of a path, it is told what is wrong. "trouble" is for what nobody has thought of.
func TestOddPaths(t *testing.T) {
	h := newHouse(t)
	sam := h.owner("Sam")
	key := sam.script(map[string]any{"may": "share"})
	type m = map[string]any
	paths := []any{"", "Documents", "a.txt", "a.txt/b", "none", "none/b", "Documents/House.md", "Documents/House.md/x", "a/../b", "/a.txt", "a.txt/", ".attic", ".attic/trash", ".", "a\x00b", "a\nb", "\xff", strings.Repeat("a", 300), strings.Repeat("a/", 3000) + "a", " ", "CON", 7, nil}
	n, fresh := 0, true
	for _, g := range opGroups {
		for _, o := range g.ops {
			if o.route().key == "" || o.id == "mcp" {
				continue
			}
			method, address, _ := strings.Cut(o.call, " ")
			odd := func(of []string, in m, put func(m) (url.Values, any)) {
				for _, s := range of {
					f := readField(s)
					was := in[f.name]
					for _, p := range paths {
						if fresh { // all is there again, whatever the one before has done
							key.send("PUT", "/api/raw?space=mine&path=a.txt&how=replace", []byte("one"), key.with(nil)...)
							key.send("POST", "/api/pages", m{"space": "mine", "dir": "Documents", "title": "House", "text": "x"}, key.with(nil)...)
						}
						switch f.name {
						case "path", "dir", "folder", "name", "title", "id", "item", "how":
							in[f.name] = p
						case "to":
							in[f.name] = m{"space": "mine", "path": p}
						case "items":
							in[f.name] = []any{m{"space": "mine", "path": p}}
						case "names", "ids":
							in[f.name] = []any{p}
						default:
							continue
						}
						q, body := put(in)
						a := key.send(method, strings.ReplaceAll(address, "{id}", "none")+"?"+q.Encode(), body, key.with(nil)...)
						fresh = method != "GET" && a.status == 200
						if a.status == 401 {
							t.Fatal("the key doesn't get in")
						}
						if n++; a.status >= 500 && a.status != 507 {
							t.Errorf("%s, with %.40q as its %s: %d %.200s", o.id, fmt.Sprint(p), f.name, a.status, a.raw)
						}
					}
					in[f.name] = was
				}
			}
			query, body := m{}, m{}
			for _, s := range o.in {
				if f := readField(s); f.always || f.name == "space" || f.name == "path" {
					query[f.name] = f.like
				}
				query["space"] = "mine"
			}
			for _, s := range o.body {
				if f := readField(s); f.like != nil {
					body[f.name] = f.like
				}
			}
			values := func(x m) url.Values {
				q := url.Values{}
				for k, v := range x {
					if v != nil {
						q.Set(k, fmt.Sprint(v))
					}
				}
				return q
			}
			odd(o.in, query, func(x m) (url.Values, any) {
				if o.body != nil {
					return values(x), body
				}
				return values(x), nil
			})
			odd(o.body, body, func(x m) (url.Values, any) { return values(query), x })
		}
	}
	t.Logf("%d questions", n)
}
