package app

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func (b *browser) page(title, dir, text string) string {
	b.h.t.Helper()
	return b.must("POST", "/api/pages", map[string]any{"space": "mine", "dir": dir, "title": title, "text": text}).m["path"].(string)
}
func (b *browser) text(p string) string {
	b.h.t.Helper()
	return b.must("GET", "/api/page?space=mine&path="+url.QueryEscape(p), nil).m["text"].(string)
}
func (b *browser) tree() string {
	b.h.t.Helper()
	b.h.a.readPages()
	var out []string
	for _, i := range b.must("GET", "/api/pages", nil).m["items"].([]any) {
		m := i.(map[string]any)
		s := m["path"].(string)
		if m["folder"] == true {
			s += "/"
		}
		if m["space"] != "mine" {
			s = m["space"].(string) + ":" + s
		}
		out = append(out, s)
	}
	return strings.Join(out, " ")
}

func TestPagesAreFiles(t *testing.T) {
	h := newHouse(t)
	sam := h.owner("Sam")
	p := sam.page("Bread / Butter", "Documents/Kitchen", "# Hello\n")
	if p != "Documents/Kitchen/Bread ⁄ Butter.md" {
		t.Error(p)
	}
	if b, err := os.ReadFile(filepath.Join(h.dir, "files/sam", p)); err != nil || string(b) != "# Hello\n" {
		t.Errorf("%q %v", b, err)
	}
	if p := sam.page("Bread / Butter", "Documents/Kitchen", ""); p != "Documents/Kitchen/Bread ⁄ Butter (2).md" {
		t.Error(p)
	}
	sam.must("POST", "/api/folders", map[string]any{"space": "mine", "path": "Documents", "name": "Empty"})
	// papers in the documents are no pages, and folders with nothing but them are not in the tree
	os.MkdirAll(filepath.Join(h.dir, "files/sam/Documents/Taxes/2026"), 0o755)
	os.WriteFile(filepath.Join(h.dir, "files/sam/Documents/Taxes/2026/a.pdf"), []byte("x"), 0o644)
	s, _ := h.a.disk.Space("sam")
	h.a.indexTree(s, "")
	if got := sam.tree(); got != "Documents/Kitchen/Bread ⁄ Butter (2).md Documents/Kitchen/Bread ⁄ Butter.md Documents/Empty/ Documents/Kitchen/" {
		t.Error(got)
	}
	// written by another program: found, and in the search
	os.WriteFile(filepath.Join(h.dir, "files/sam/Documents/Empty/Outside.md"), []byte("written with Vim, à la carte"), 0o644)
	h.a.indexTree(s, Documents)
	if got := sam.tree(); !strings.Contains(got, "Documents/Empty/Outside.md") {
		t.Error(got)
	}
	items := sam.must("GET", "/api/inside?q="+url.QueryEscape("A la CART"), nil).m["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["path"] != "Documents/Empty/Outside.md" || !strings.Contains(items[0].(map[string]any)["text"].(string), "\x02carte\x03") {
		t.Errorf("%v", items)
	}
	for _, q := range []string{`"`, `a" OR "b`, "NEAR(a b)", "*", "a*b:c^", "title:x", "-"} {
		sam.must("GET", "/api/inside?q="+url.QueryEscape(q), nil)
	}
	sam.refused(400, "nopage", "GET", "/api/page?space=mine&path=Documents/Taxes/2026/a.pdf", nil)
	os.WriteFile(filepath.Join(h.dir, "files/sam/bad.md"), []byte("\xff\xfe\x00"), 0o644)
	sam.refused(400, "nopage", "GET", "/api/page?space=mine&path=bad.md", nil)
}

func TestWritingTogether(t *testing.T) {
	h := newHouse(t)
	sam := h.owner("Sam")
	kim := h.guest(sam, "Kim", 0)
	at := "/api/page?space=shared&path=Documents/Plan.md"
	sam.must("POST", "/api/pages", map[string]any{"space": "shared", "dir": "Documents", "title": "Plan", "text": "one"})
	save := func(b *browser, base, text string) answer {
		return b.send("PUT", "/api/page", map[string]any{"space": "shared", "path": "Documents/Plan.md", "base": base, "text": text})
	}
	versions := func() int {
		return len(sam.must("GET", "/api/versions?space=shared&path=Documents/Plan.md", nil).m["items"].([]any))
	}
	r := sam.must("GET", at, nil).m["rev"].(string)
	for _, text := range []string{"one two", "one two three", "one two three four"} { // one go
		a := save(sam, r, text)
		if a.status != 200 {
			t.Fatalf("%s", a.raw)
		}
		r = a.m["rev"].(string)
		h.at = h.at.Add(time.Minute)
	}
	if n := versions(); n != 0 {
		t.Errorf("%d versions of one go", n)
	}
	h.at = h.at.Add(time.Hour)
	r2 := save(sam, r, "later").m["rev"].(string)
	if n := versions(); n != 1 {
		t.Errorf("%d versions after a break", n)
	}
	// Kim still has the old text
	if a := save(kim, r, "Kim's"); a.status != 409 || a.m["error"] != "changed" || a.m["params"].(map[string]any)["by"] != "Sam" {
		t.Errorf("%d %s", a.status, a.raw)
	}
	if a := save(kim, r, "later"); a.status != 200 {
		t.Errorf("the same text is no quarrel: %s", a.raw)
	}
	r3 := save(kim, r2, "Kim's").m["rev"].(string)
	if n := versions(); n != 2 {
		t.Errorf("%d versions after somebody else wrote", n)
	}
	v := sam.must("GET", "/api/versions?space=shared&path=Documents/Plan.md", nil).m["items"].([]any)[0].(map[string]any)
	if v["by"] != "Sam" {
		t.Errorf("a version is by whoever wrote it: %v", v)
	}
	if got := string(sam.must("GET", "/api/versions/"+v["id"].(string)+"?text=1", nil).raw); got != "later" {
		t.Error(got)
	}
	sam.must("POST", "/api/versions/"+v["id"].(string)+"/restore", nil)
	if a := sam.must("GET", at, nil); a.m["text"] != "later" || a.m["rev"] == r3 {
		t.Errorf("%s", a.raw)
	}
	// pages from elsewhere bring their history
	p := sam.must("POST", "/api/pages", map[string]any{"space": "mine", "dir": "Documents", "title": "Old", "text": "a", "time": 1000000000})
	a := sam.must("PUT", "/api/page", map[string]any{"space": "mine", "path": "Documents/Old.md", "base": p.m["rev"], "text": "b", "keep": true, "time": 1100000000})
	if a.m["time"].(float64) != 1100000000 {
		t.Errorf("%s", a.raw)
	}
	if v := sam.must("GET", "/api/versions?space=mine&path=Documents/Old.md", nil).m["items"].([]any); len(v) != 1 || v[0].(map[string]any)["time"].(float64) != 1000000000 {
		t.Errorf("%v", v)
	}
	h.at = h.at.Add(400 * 24 * time.Hour)
	h.a.tidy()
	if v := sam.signIn; v().status != 200 {
		t.Fatal("back in")
	}
	if n := versions(); n != 2 {
		t.Errorf("the history of a page ends: %d", n)
	}
}

func TestPagesMoveWithWhatBelongsToThem(t *testing.T) {
	h := newHouse(t)
	sam := h.owner("Sam")
	sam.page("Bread", "Documents", "![crust](Bread/crust%20a.png) [below](Bread/Rye.md) [butter](Butter.md)")
	sam.page("Rye", "Documents/Bread", "[up](../Bread.md) [out](../Butter.md)")
	sam.page("Butter", "Documents", "[bread](Bread.md) `[bread](Bread.md)`")
	os.WriteFile(filepath.Join(h.dir, "files/sam/Documents/Bread/crust a.png"), []byte("png"), 0o644)
	h.a.readPages()
	if from := sam.must("GET", "/api/page?space=mine&path=Documents/Bread.md", nil).m["from"].([]any); len(from) != 2 {
		t.Errorf("%v", from)
	}
	move := func(p string, more map[string]any) answer {
		more["space"], more["path"] = "mine", p
		return sam.send("POST", "/api/pages/move", more)
	}
	a := move("Documents/Bread.md", map[string]any{"title": "Käse (alt)"})
	if a.status != 200 || a.m["path"] != "Documents/Käse (alt).md" || a.m["rev"] != rev(a.m["text"].(string)) {
		t.Fatalf("%s", a.raw)
	}
	for p, want := range map[string]string{
		"Documents/Käse (alt).md":     "![crust](Käse%20%28alt%29/crust%20a.png) [below](Käse%20%28alt%29/Rye.md) [butter](Butter.md)",
		"Documents/Käse (alt)/Rye.md": "[up](../Käse%20%28alt%29.md) [out](../Butter.md)",
		"Documents/Butter.md":         "[bread](Käse%20%28alt%29.md) `[bread](Bread.md)`",
	} {
		if got := sam.text(p); got != want {
			t.Errorf("%s: %s", p, got)
		}
	}
	if n := len(sam.must("GET", "/api/versions?space=mine&path="+url.QueryEscape("Documents/Käse (alt).md"), nil).m["items"].([]any)); n != 0 {
		t.Error("a new name is not a new version")
	}
	// under another page: its folder is made
	if a := move("Documents/Käse (alt).md", map[string]any{"to": map[string]any{"space": "mine", "path": "Documents/Butter"}}); a.m["path"] != "Documents/Butter/Käse (alt).md" {
		t.Fatalf("%s", a.raw)
	}
	if got := sam.text("Documents/Butter.md"); !strings.HasPrefix(got, "[bread](Butter/Käse%20%28alt%29.md)") {
		t.Error(got)
	}
	if got := sam.text("Documents/Butter/Käse (alt)/Rye.md"); got != "[up](../Käse%20%28alt%29.md) [out](../../Butter.md)" {
		t.Error(got)
	}
	if got := sam.text("Documents/Butter/Käse (alt).md"); got != "![crust](Käse%20%28alt%29/crust%20a.png) [below](Käse%20%28alt%29/Rye.md) [butter](../Butter.md)" {
		t.Error(got)
	}
	// not into itself, not over another one
	if a := move("Documents/Butter.md", map[string]any{"to": map[string]any{"space": "mine", "path": "Documents/Butter"}}); a.m["error"] != "inside" {
		t.Errorf("%s", a.raw)
	}
	sam.page("Jam", "Documents", "")
	if a := move("Documents/Jam.md", map[string]any{"title": "Butter"}); a.m["error"] != "exists" {
		t.Errorf("%s", a.raw)
	}
	// also when the files are moved like files
	sam.must("POST", "/api/move", map[string]any{"items": []any{map[string]any{"space": "mine", "path": "Documents/Butter"}}, "to": map[string]any{"space": "mine", "path": "Documents"}, "name": "Fat"})
	if got := sam.text("Documents/Butter.md"); !strings.HasPrefix(got, "[bread](Fat/Käse%20%28alt%29.md)") {
		t.Error(got)
	}
	// and back out: the folder that was only there for it goes
	sam.must("POST", "/api/move", map[string]any{"items": []any{map[string]any{"space": "mine", "path": "Documents/Fat"}}, "to": map[string]any{"space": "mine", "path": "Documents"}, "name": "Butter"})
	move("Documents/Butter/Käse (alt).md", map[string]any{"to": map[string]any{"space": "mine", "path": "Documents"}, "title": "Bread"})
	if _, err := os.Stat(filepath.Join(h.dir, "files/sam/Documents/Butter")); err == nil {
		t.Error("an empty folder stayed")
	}
	if got := sam.text("Documents/Bread.md"); got != "![crust](Bread/crust%20a.png) [below](Bread/Rye.md) [butter](Butter.md)" {
		t.Error(got)
	}
	// the trash takes both, and gives both back
	ids := sam.must("POST", "/api/pages/trash", map[string]any{"space": "mine", "path": "Documents/Bread.md"}).m["ids"].([]any)
	if got := sam.tree(); len(ids) != 2 || got != "Documents/Butter.md Documents/Jam.md" {
		t.Errorf("%v %s", ids, got)
	}
	sam.must("POST", "/api/trash/restore", map[string]any{"ids": ids})
	if got := sam.tree(); got != "Documents/Bread.md Documents/Bread/Rye.md Documents/Butter.md Documents/Jam.md Documents/Bread/" {
		t.Error(got)
	}
	// an order somebody made stays with a new name
	sam.must("PUT", "/api/pages/order", map[string]any{"space": "mine", "dir": "Documents", "names": []string{"Jam", "Bread", "Butter"}})
	move("Documents/Jam.md", map[string]any{"title": "Marmalade"})
	for _, i := range sam.must("GET", "/api/pages", nil).m["items"].([]any) {
		m := i.(map[string]any)
		if want := map[string]any{"Documents/Marmalade.md": 1.0, "Documents/Bread.md": 2.0, "Documents/Bread": 2.0, "Documents/Butter.md": 3.0}[m["path"].(string)]; want != m["pos"] {
			t.Errorf("%v", m)
		}
	}
	// into the other space
	a = move("Documents/Bread.md", map[string]any{"to": map[string]any{"space": "shared", "path": "Documents"}})
	if got := sam.tree(); a.status != 200 || got != "Documents/Butter.md Documents/Marmalade.md shared:Documents/Bread.md shared:Documents/Bread/Rye.md shared:Documents/Bread/" {
		t.Errorf("%s %s", a.raw, got)
	}
}

func TestPagesArePrivate(t *testing.T) {
	h := newHouse(t)
	sam := h.owner("Sam")
	kim := h.guest(sam, "Kim", 1000)
	sam.page("Diary", "Documents", "secret words")
	h.a.readPages()
	if got := kim.tree(); got != "" {
		t.Error(got)
	}
	if n := len(kim.must("GET", "/api/inside?q=secret", nil).m["items"].([]any)); n != 0 {
		t.Error("found somebody else's page")
	}
	kim.refused(404, "gone", "GET", "/api/page?space=mine&path=Documents/Diary.md", nil)
	kim.refused(400, "name", "GET", "/api/page?space=mine&path=../sam/Documents/Diary.md", nil)
	kim.refused(400, "name", "PUT", "/api/page", map[string]any{"space": "mine", "path": "../sam/Documents/Diary.md", "text": "x", "base": rev("secret words")})
	kim.refused(400, "name", "POST", "/api/pages", map[string]any{"space": "mine", "dir": "../sam", "title": "x"})
	kim.refused(400, "name", "POST", "/api/pages", map[string]any{"space": "mine", "dir": ".attic/versions", "title": "x"})
	kim.refused(507, "quota", "POST", "/api/pages", map[string]any{"space": "mine", "dir": "", "title": "x", "text": strings.Repeat("x", 2000)})
	kim.refused(400, "name", "PUT", "/api/pages/order", map[string]any{"space": "mine", "dir": "", "names": []string{"../sam/x"}})
}

func TestSharedPage(t *testing.T) {
	h := newHouse(t)
	sam := h.owner("Sam")
	sam.page("Trip", "Documents", "![a](Trip/a.png) ![b](../b.png) [c](Trip/c.pdf) [d](../secret.pdf) [e](Other.md) ![f](Other.md) ![g](../.attic/x) [h](Trip/Day.md)")
	sam.page("Other", "Documents", "private")
	sam.page("Day", "Documents/Trip", "![a](a.png)")
	for _, f := range []string{"Documents/Trip/a.png", "b.png", "Documents/Trip/c.pdf", "secret.pdf", ".attic/x", "Documents/Trip/unused.png"} {
		os.WriteFile(filepath.Join(h.dir, "files/sam", f), []byte(f), 0o644)
	}
	h.a.readPages()
	sam.must("POST", "/api/shares", obj{"kind": "files", "items": one("mine", "Documents/Trip.md")})
	if s := sam.must("GET", "/api/shares", nil).m["items"].([]any)[0].(obj); s["title"] != "Trip" {
		t.Fatal("a page is called by its title, not by its file: ", s["title"])
	}
	open := func(paths ...string) (*browser, string) {
		var items []any
		for _, p := range paths {
			items = append(items, map[string]any{"space": "mine", "path": p})
		}
		link := sam.must("POST", "/api/shares", map[string]any{"kind": "files", "title": "Trip", "items": items, "expires": h.at.Unix() + 1000}).m["link"].(string)
		at := "/api/s/" + link[strings.LastIndex(link, "/")+1:]
		v := h.browser()
		i := v.must("POST", at, map[string]any{}).m["items"].([]any)[0].(map[string]any)["item"].(float64)
		return v, at + "/raw?item=" + itoa(int(i))
	}
	try := func(v *browser, at, link string, want bool) {
		t.Helper()
		if a := v.send("GET", at+"&link="+url.QueryEscape(link), nil); (a.status == 200) != want {
			t.Errorf("%s: %d %.80s", link, a.status, a.raw)
		}
	}
	v, at := open("Documents/Trip.md")
	if a := v.must("GET", at+"&text=1", nil); !strings.HasPrefix(string(a.raw), "![a]") {
		t.Errorf("%s", a.raw)
	}
	for link, want := range map[string]bool{"Trip/a.png": true, "../b.png": true, "Trip/c.pdf": true, "../secret.pdf": false, "Other.md": false, "../.attic/x": false, "Trip/Day.md": false, "Trip/unused.png": false, "../../kim/x.png": false, "/etc/passwd": false} {
		try(v, at, link, want)
	}
	v, at = open("Documents/Trip")
	try(v, at+"&path=Day.md", "a.png", true)
	try(v, at+"&path=Day.md", "unused.png", true)
	try(v, at+"&path=Day.md", "../Other.md", false)
	try(v, at+"&path=Day.md", "../../b.png", false)
}

// Things are moved while the whole folder is being read in the background: nothing may get lost from the list on the way.
func TestIndexWhileMoving(t *testing.T) {
	h := newHouse(t)
	sam := h.owner("Sam")
	for _, f := range []string{"a", "b"} {
		sam.must("POST", "/api/folders", map[string]any{"space": "mine", "path": "", "name": f})
		for i := range 40 {
			sam.upload("mine", f, fmt.Sprint(f, i, ".txt"), "x", "ask")
		}
	}
	h.at = h.at.Add(time.Minute)
	h.a.now = time.Now
	s, _ := h.a.disk.Space("sam")
	stop, done := make(chan struct{}), make(chan struct{})
	for range 2 {
		go func() {
			defer func() { done <- struct{}{} }()
			for {
				select {
				case <-stop:
					return
				default:
					h.a.indexTree(s, "")
				}
			}
		}()
	}
	at := "a/a7.txt"
	for i := range 120 {
		to := []string{"b", "a"}[i%2]
		sam.must("POST", "/api/move", map[string]any{"items": []any{map[string]any{"space": "mine", "path": at}}, "to": map[string]any{"space": "mine", "path": to}})
		at = to + "/a7.txt"
	}
	close(stop)
	<-done
	<-done
	var n int
	if h.a.db.QueryRow("SELECT count(*) FROM files WHERE space = 'sam' AND name = 'a7.txt'").Scan(&n); n != 1 {
		t.Errorf("a7.txt is %d times in the index", n)
	}
	if h.a.db.QueryRow("SELECT count(*) FROM files WHERE space = 'sam' AND folder = 0").Scan(&n); n != 80 {
		t.Errorf("%d of 80 files are in the index", n)
	}
	h.a.indexTree(s, "")
	if h.a.db.QueryRow("SELECT count(*) FROM files WHERE space = 'sam' AND path = ?", at).Scan(&n); n != 1 {
		t.Error("it isn't where it is")
	}
}

// The pictures in a page don't push everything else off the first page. What somebody put there on purpose stays.
func TestPicturesOfPagesAreNoNews(t *testing.T) {
	h := newHouse(t)
	sam := h.owner("Sam")
	sam.page("Bread", "Documents", "![crust](Bread/crust.png)")
	sam.page("Rye", "Documents/Bread", "dark")
	sam.upload("mine", "Documents/Bread", "crust.png", "png", "")
	sam.upload("mine", "Documents/Bread", "left over.pdf", "pdf", "")
	sam.upload("mine", "Documents", "loose.pdf", "pdf", "")
	sam.must("POST", "/api/folders", map[string]any{"space": "mine", "path": "", "name": "Trip"})
	sam.upload("mine", "", "Trip.md", "![map](Trip/map.png)", "")
	sam.upload("mine", "Trip", "map.png", "png", "")
	sam.upload("mine", "Trip", "ticket.pdf", "pdf", "")
	sam.upload("mine", "", "photo.jpg", "jpg", "")
	h.a.readPages()
	for _, p := range []string{"Documents/Bread.md", "Documents/Bread/crust.png", "Trip/map.png", "Trip/ticket.pdf"} {
		sam.must("POST", "/api/opened", map[string]any{"space": "mine", "path": p})
	}
	has := func(address, want string) {
		got := strings.Fields(strings.ReplaceAll(names(sam.must("GET", address, nil)), ",", " "))
		slices.Sort(got)
		if g := strings.Join(got, " "); g != want {
			t.Errorf("%s: %s, not %s", address, g, want)
		}
	}
	has("/api/recent", "Bread.md Rye.md Trip.md loose.pdf photo.jpg ticket.pdf")
	has("/api/opened", "Bread.md ticket.pdf")
	has("/api/search?q=crust", "crust.png") // it can still be found
	sam.must("POST", "/api/favorites", map[string]any{"space": "mine", "path": "Documents/Bread/crust.png", "on": true})
	has("/api/favorites", "crust.png") // and be a favorite
}

func TestBrokenLinks(t *testing.T) {
	h := newHouse(t)
	sam := h.owner("Sam")
	sam.page("House", "Documents", "[garden](House/Garden.md#beds) [cellar](House/Cellar.md) ![](House/plan.png) [web](https://example.com/x.md) [here](#rooms) `[no](House/None.md)`")
	sam.page("Garden", "Documents/House", "")
	sam.must("PUT", "/api/raw?space=mine&path=Notes.md", []byte("[a](b.md)")) // not in the documents
	h.a.readPages()
	broken := func() string { return fmt.Sprint(sam.must("GET", "/api/pages/broken", nil).m["items"]) }
	if got := broken(); got != "[map[missing:[Documents/House/Cellar.md Documents/House/plan.png] path:Documents/House.md space:mine]]" {
		t.Error(got)
	}
	sam.page("Cellar", "Documents/House", "")
	if got := broken(); got != "[map[missing:[Documents/House/plan.png] path:Documents/House.md space:mine]]" {
		t.Error(got)
	}
	sam.must("POST", "/api/pages/trash", map[string]any{"space": "mine", "path": "Documents/House/Garden.md"})
	if got := broken(); !strings.Contains(got, "Garden.md") {
		t.Error("a page in the trash is no page:", got)
	}
	if kim := h.guest(sam, "Kim", 0); fmt.Sprint(kim.must("GET", "/api/pages/broken", nil).m["items"]) != "[]" {
		t.Error("somebody else's pages")
	}
}
