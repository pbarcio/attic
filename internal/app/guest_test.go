package app

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// visit opens a page through a link, with others.
func (b *browser) visit(link, item, inside, name string) (*ear, obj) {
	b.h.t.Helper()
	more := "&item=" + item + "&path=" + url.QueryEscape(inside) + "&name=" + url.QueryEscape(name)
	m := b.must("POST", "/api/s/"+link+"/live?"+more, obj{}).m
	e := &ear{b: b, id: m["id"].(string), me: m["me"].(string), door: "/api/s/" + link + "/live", more: more}
	e.hear(int(m["v"].(float64)))
	return e, m
}

func (e *ear) save(v int, text, base string, names ...string) obj {
	return obj{"me": e.me, "v": v, "steps": doing(names...), "text": text, "base": base, "sum": "s", "has": "h"}
}
func (e *ear) to() string { return e.door + "/" + e.id + "?" + e.more }

// over waits until nothing more is said to somebody.
func (e *ear) over() {
	e.b.h.t.Helper()
	for {
		select {
		case _, ok := <-e.news:
			if !ok {
				return
			}
		case <-time.After(5 * time.Second):
			e.b.h.t.Fatal("still listening")
		}
	}
}

func TestVisitorsWrite(t *testing.T) {
	told := make(chan news, 20)
	ntfy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var n news
		b, _ := io.ReadAll(r.Body)
		json.Unmarshal(b, &n)
		told <- n
	}))
	defer ntfy.Close()
	h := newHouse(t, func(c *Config) { c.Ntfy = ntfy.URL })
	h.a.quiet = 20 * time.Millisecond
	sam := h.owner("Sam")
	sam.must("PUT", "/api/notify", obj{"topic": "sams-news"})
	<-told
	const plan, other = "Documents/Plan.md", "Documents/Other.md"
	sam.must("POST", "/api/pages", obj{"space": "mine", "dir": "Documents", "title": "Plan", "text": "One."})
	sam.must("POST", "/api/pages", obj{"space": "mine", "dir": "Documents", "title": "Other", "text": "Two."})
	id, link := sam.share(obj{"kind": "files", "items": one("mine", plan), "writing": true})
	_, silent := sam.share(obj{"kind": "files", "items": one("mine", plan)})
	_, second := sam.share(obj{"kind": "files", "items": one("mine", other), "writing": true})
	if l := sam.must("GET", "/api/shares", nil).m["items"].([]any); l[2].(obj)["writing"] != true || l[1].(obj)["writing"] != false {
		t.Fatal(l)
	}
	eve, bob := h.browser(), h.browser()
	in := func(b *browser, link string) string {
		a := b.must("POST", "/api/s/"+link, obj{})
		if a.m["writing"] != (link != silent) {
			t.Fatal(a.m)
		}
		return a.item(0)
	}
	item, item2, item3 := in(eve, link), in(eve, silent), in(eve, second)
	in(bob, link)

	// off, until somebody says so
	eve.refused(404, "gone", "POST", "/api/s/"+silent+"/live?item="+item2, obj{})
	eve.refused(404, "gone", "GET", "/api/s/"+silent+"/page?item="+item2, nil)
	if got := eve.must("GET", "/api/s/"+link+"/page?item="+item, nil).m; got["text"] != "One." || got["rev"] != rev("One.") {
		t.Fatal(got)
	}

	s, _ := sam.listen("mine", plan)
	e, m := eve.visit(link, item, "", " Eve‮  Q ")
	if m["text"] != "One." || !strings.HasPrefix(e.me, "~") || e.id != s.id {
		t.Fatal(m)
	}
	s.next("who")
	who := s.next("who")["who"].([]any)
	if x := who[1].(obj); x["name"] != "Eve Q (guest)" || x["guest"] != true || x["me"] != nil || x["device"] != nil {
		t.Fatal(x)
	}
	if x := e.next("who")["who"].([]any); x[0].(obj)["name"] != "Sam" || x[0].(obj)["me"] != nil || x[1].(obj)["me"] != true {
		t.Fatal(x)
	}
	if e.first["name"] != "Plan.md" {
		t.Fatal(e.first)
	}

	// the same page through another link, a page that isn't in it, the name of somebody else
	eve.refused(404, "gone", "GET", "/api/s/"+silent+"/live/"+e.id+"?item="+item2+"&v=0&me="+url.QueryEscape(e.me), nil)
	eve.refused(410, "over", "POST", "/api/s/"+second+"/live/"+e.id+"?item="+item3, obj{"me": e.me, "v": 0, "steps": doing("x")})
	eve.refused(404, "gone", "POST", "/api/s/"+link+"/live/"+e.id+"?item="+item3, obj{"me": e.me, "v": 0, "steps": doing("x")})
	eve.refused(410, "over", "POST", e.to(), obj{"me": s.me, "v": 0, "steps": doing("x")})
	bob.refused(410, "over", "POST", e.to(), obj{"me": e.me, "v": 0, "steps": doing("x")})
	sam.refused(410, "over", "POST", "/api/live/"+e.id, obj{"me": e.me, "v": 0, "steps": doing("x")})
	h.browser().refused(403, "password", "POST", e.to(), obj{"me": e.me, "v": 0, "steps": doing("x")})
	eve.refused(401, "signin", "POST", "/api/live/"+e.id, obj{"me": e.me, "v": 0, "steps": doing("x")})

	// both write
	if v := e.do(0, "a"); v != 1 || s.done(1) != "a" || e.done(1) != "a" {
		t.Fatal(v)
	}
	if n := <-told; !strings.HasPrefix(n.Title, "Eve Q (guest) wrote on “Plan”") || !strings.HasSuffix(n.Click, "/#/page/mine/Documents/Plan.md") {
		t.Fatal(n)
	}
	s.do(1, "b")
	e.done(1)
	deep := obj{"x": 1}
	for range 210 {
		deep = obj{"content": []any{deep}}
	}
	eve.refused(413, "big", "POST", e.to(), obj{"me": e.me, "v": 2, "steps": []any{deep}})
	eve.refused(400, "question", "PUT", e.to(), e.save(2, "One\x00", rev("One.")))
	a := eve.must("PUT", e.to(), e.save(2, "One, and one.", rev("One."), "c")).m
	if got := s.next("saved"); got["rev"] != a["rev"] || got["saved"] != 3.0 {
		t.Fatal(got)
	}
	if got := sam.must("GET", "/api/page?"+at("mine", plan), nil).m["text"]; got != "One, and one." {
		t.Fatal(got)
	}
	// what was there is a version, and it is Sam's
	versions := func() string {
		out := []string{}
		for _, x := range sam.must("GET", "/api/versions?"+at("mine", plan), nil).m["items"].([]any) {
			out = append(out, fmt.Sprint(x.(obj)["by"]))
		}
		return strings.Join(out, " | ")
	}
	if got := versions(); got != "Sam" {
		t.Fatal(got)
	}
	// they go on, and that isn't another one
	sam.must("PUT", "/api/live/"+s.id, s.save(3, "One, and one, and two.", a["rev"].(string), "d"))
	if got := versions(); got != "Sam" {
		t.Fatal(got)
	}
	var lines []string
	for _, x := range sam.must("GET", "/api/activity", nil).m["items"].([]any) {
		if x := x.(obj); x["what"] == "write" {
			lines = append(lines, fmt.Sprint(x["who"], " ", x["path"]))
		}
	}
	if got := strings.Join(lines, " | "); got != "Eve Q (guest) "+plan {
		t.Fatal(got)
	}

	// it is called something else: that is none of Eve's business, but she goes on
	sam.must("POST", "/api/pages/move", obj{"space": "mine", "path": plan, "title": "New plan"})
	if got := s.next("moved"); got["moved"] != "Documents/New plan.md" {
		t.Fatal(got)
	}
	e.over()
	e.hear(4)
	if e.next("since"); e.first["name"] != "New plan.md" {
		t.Fatal(e.first)
	}
	// and nobody comes to what was written and taken out before they came
	late, m := bob.visit(link, item, "", "")
	if m["saved"] != 4.0 {
		t.Fatal(m)
	}
	bob.refused(410, "over", "GET", late.at(0), nil)
	bob.refused(410, "over", "GET", strings.Replace(late.at(4), "."+"4"+".", ".0.", 1), nil)

	// Sam takes it back
	sam.must("PUT", "/api/shares/"+id, obj{"title": "Plan", "writing": false})
	e.over()
	late.over()
	eve.refused(404, "gone", "GET", e.at(4), nil)
	eve.refused(404, "gone", "POST", e.to(), obj{"me": e.me, "v": 4, "steps": doing("x")})
	eve.refused(404, "gone", "PUT", e.to(), e.save(4, "x", rev("One, and one, and two."), "x"))
	sam.must("PUT", "/api/shares/"+id, obj{"title": "Plan"}) // not named: as it was
	eve.refused(404, "gone", "GET", e.at(4), nil)
	sam.must("PUT", "/api/shares/"+id, obj{"title": "Plan", "writing": true})
	e.hear(4)
	sam.must("DELETE", "/api/shares/"+id, nil)
	e.over()
	eve.refused(404, "link", "POST", e.to(), obj{"me": e.me, "v": 4, "steps": doing("x")})
}

// A page of a visitor who writes alone: the one from before is kept, also right after its writer was at it.
func TestVisitorsKeepWhatWas(t *testing.T) {
	h := newHouse(t)
	sam := h.owner("Sam")
	sam.must("POST", "/api/pages", obj{"space": "mine", "dir": "Documents/Trip", "title": "Plan", "text": "One."})
	sam.must("POST", "/api/pages", obj{"space": "mine", "dir": "Documents/Trip", "title": "List", "text": "Bread"})
	_, link := sam.share(obj{"kind": "files", "items": one("mine", "Documents/Trip"), "writing": true})
	eve := h.browser()
	item := eve.must("POST", "/api/s/"+link, obj{}).item(0)
	eve.refused(400, "nopage", "POST", "/api/s/"+link+"/live?item="+item, obj{})
	eve.refused(404, "gone", "POST", "/api/s/"+link+"/live?item="+item+"&path=New.md", obj{})
	e, _ := eve.visit(link, item, "List.md", "")
	eve.refused(410, "over", "POST", "/api/s/"+link+"/live/"+e.id+"?item="+item+"&path=Plan.md", obj{"me": e.me, "v": 0, "steps": doing("x")})
	eve.must("PUT", e.to(), e.save(0, "Bread and jam", rev("Bread"), "a"))
	list := sam.must("GET", "/api/versions?"+at("mine", "Documents/Trip/List.md"), nil).m["items"].([]any)
	if len(list) != 1 || list[0].(obj)["by"] != "Sam" {
		t.Fatal(list)
	}
	sam.must("POST", "/api/versions/"+list[0].(obj)["id"].(string)+"/restore", obj{})
	e.next("outside")
	list = sam.must("GET", "/api/versions?"+at("mine", "Documents/Trip/List.md"), nil).m["items"].([]any)
	if len(list) != 1 || list[0].(obj)["by"] != "A guest" || list[0].(obj)["size"] != 13.0 {
		t.Fatal(list)
	}
	// Sam writes, a visitor whose session is a new one goes on right after: Sam's words are a version again
	sam.must("PUT", "/api/page", obj{"space": "mine", "path": "Documents/Trip/Plan.md", "text": "One. Two.", "base": rev("One.")})
	p, _ := eve.visit(link, item, "Plan.md", "Kim")
	eve.must("PUT", p.to(), p.save(0, "Three.", rev("One. Two."), "a"))
	list = sam.must("GET", "/api/versions?"+at("mine", "Documents/Trip/Plan.md"), nil).m["items"].([]any)
	if len(list) != 1 || list[0].(obj)["size"] != 9.0 {
		t.Fatal(list)
	}
	// a page that can't be read any more: those who live here can begin anew, visitors can't
	if m := eve.must("POST", "/api/s/"+link+"/live?item="+item+"&path=Plan.md", obj{"broken": p.id}).m; m["id"] != p.id {
		t.Fatal(m)
	}
	s, m := sam.listen("mine", "Documents/Trip/Plan.md")
	if m["id"] != p.id {
		t.Fatal(m)
	}
	if m = sam.must("POST", "/api/live", obj{"space": "mine", "path": "Documents/Trip/Plan.md", "broken": p.id}).m; m["id"] == p.id || m["text"] != "Three." || m["v"] != 0.0 {
		t.Fatal(m)
	}
	p.over()
	s.over()
	eve.refused(410, "over", "POST", p.to(), obj{"me": p.me, "v": 1, "steps": doing("x")})
	// thrown away
	q, _ := eve.visit(link, item, "Plan.md", "Kim")
	sam.must("POST", "/api/pages/trash", obj{"space": "mine", "path": "Documents/Trip/Plan.md"})
	if got := q.next("gone"); got["gone"] != "" {
		t.Fatal(got)
	}
}

// A visitor who writes down the name of a file must not get it.
func TestVisitorsOpenNothing(t *testing.T) {
	h := newHouse(t)
	sam := h.owner("Sam")
	for _, d := range []string{"Private", "Safe", "Elsewhere"} {
		sam.must("POST", "/api/folders", obj{"space": "mine", "path": "", "name": d})
	}
	for _, n := range []string{"secret", "shown", "named"} {
		sam.upload("mine", "Private", n+".png", n, "")
	}
	const first, page, stem = "![](../Private/shown.png) [x](../Private/named.png)", "Documents/Plan.md", "Documents/Plan"
	sam.must("POST", "/api/pages", obj{"space": "mine", "dir": "Documents", "title": "Plan", "text": first})
	sam.must("POST", "/api/folders", obj{"space": "mine", "path": "Documents", "name": "Plan"})
	sam.upload("mine", stem, "old.png", "old", "")
	h.a.now = func() time.Time { return time.Now().Add(3 * time.Hour) } // the pictures have been there for some time
	_, link := sam.share(obj{"kind": "files", "items": one("mine", page), "writing": true})
	eve := h.browser()
	item := eve.must("POST", "/api/s/"+link, obj{}).item(0)
	raw := func(b *browser, link, item, to string) bool {
		t.Helper()
		a := b.send("GET", "/api/s/"+link+"/raw?item="+item+"&link="+url.QueryEscape(to), nil)
		if a.status != 200 && a.status != 404 {
			t.Fatal(a.status, a.m)
		}
		return a.status == 200
	}
	see := func(want string) {
		t.Helper()
		var got []string
		for _, x := range []string{"../Private/shown.png", "../Private/named.png", "../Private/secret.png", "Plan/old.png", "Plan/new.png"} {
			if raw(eve, link, item, x) {
				got = append(got, strings.TrimSuffix(x[strings.LastIndex(x, "/")+1:], ".png"))
			}
		}
		if s := strings.Join(got, " "); s != want {
			t.Fatalf("%q instead of %q", s, want)
		}
	}
	see("shown")
	e, _ := eve.visit(link, item, "", "Eve")
	bad := first + " ![](../Private/secret.png) ![](../Private/named.png) ![](Plan/old.png)"
	eve.must("PUT", e.to(), e.save(0, bad, rev(first), "a"))
	see("shown")
	// also not if somebody else writes it down, or it is put in and taken out again
	s, _ := sam.listen("mine", page)
	e.do(1, "b")
	sam.must("PUT", "/api/live/"+s.id, s.save(2, bad+" more", rev(bad), "c"))
	see("shown")
	// a picture Sam adds while they write is there for both
	sam.upload("mine", stem, "new.png", "new", "")
	now := bad + " more ![](Plan/new.png)"
	sam.must("PUT", "/api/live/"+s.id, s.save(3, now, rev(bad+" more"), "d"))
	see("shown new")

	// other links to the same page, and pages that come from it, don't open it either
	open := func(p string) (*browser, string, string) {
		_, l := sam.share(obj{"kind": "files", "items": one("mine", p)})
		b := h.browser()
		return b, l, b.must("POST", "/api/s/"+l, obj{}).item(0)
	}
	b, l, i := open(page)
	if raw(b, l, i, "../Private/secret.png") || !raw(b, l, i, "../Private/shown.png") {
		t.Fatal("through the second link")
	}
	copied := sam.must("POST", "/api/copy", obj{"items": one("mine", page), "to": obj{"space": "mine", "path": "Elsewhere"}}).m["paths"].([]any)[0].(string)
	h.a.readPages()
	b, l, i = open(copied)
	if raw(b, l, i, "../Private/secret.png") {
		t.Fatal("through a copy")
	}
	made := sam.must("POST", "/api/pages", obj{"space": "mine", "dir": "Documents", "title": "Pasted", "text": now}).m["path"].(string)
	b, l, i = open(made)
	if raw(b, l, i, "../Private/secret.png") || !raw(b, l, i, "../Private/shown.png") {
		t.Fatal("through a page it was pasted into")
	}

	// both may move, and nothing changes
	sam.must("POST", "/api/move", obj{"items": one("mine", "Private/secret.png"), "to": obj{"space": "mine", "path": "Safe"}})
	sam.must("POST", "/api/move", obj{"items": one("mine", "Private/shown.png"), "to": obj{"space": "mine", "path": "Safe"}})
	if raw(eve, link, item, "../Safe/secret.png") || !raw(eve, link, item, "../Safe/shown.png") {
		t.Fatal("after the picture has moved")
	}
	at := sam.must("POST", "/api/pages/move", obj{"space": "mine", "path": page, "to": obj{"space": "mine", "path": "Documents/Deep/Down"}}).m["path"].(string)
	if raw(eve, link, item, "../../../Safe/secret.png") || !raw(eve, link, item, "../../../Safe/shown.png") {
		t.Fatal("after the page has moved to " + at)
	}
	// read all over again
	if _, err := h.a.db.Exec("UPDATE pages SET mtime = 0"); err != nil {
		t.Fatal(err)
	}
	h.a.readPages()
	if raw(eve, link, item, "../../../Safe/secret.png") || !raw(eve, link, item, "../../../Safe/shown.png") {
		t.Fatal("after it was read again")
	}

	// a month and more after the last visitor, what Sam puts in counts again
	h.a.now = func() time.Time { return time.Now().Add(40 * 24 * time.Hour) }
	sam.signIn()
	b, l, i = open(at)
	text := sam.must("GET", "/api/page?space=mine&path="+url.QueryEscape(at), nil).m["text"].(string)
	sam.upload("mine", "Private", "later.png", "later", "")
	sam.must("PUT", "/api/page", obj{"space": "mine", "path": at, "text": text + " ![](../../../Private/later.png)", "base": rev(text)})
	if !raw(b, l, i, "../../../Private/later.png") || raw(b, l, i, "../../../Safe/secret.png") {
		t.Fatal("after a month")
	}
	// what isn't in the text any more is forgotten
	sam.must("PUT", "/api/page", obj{"space": "mine", "path": at, "text": "-", "base": rev(text + " ![](../../../Private/later.png)")})
	var n int
	if h.a.db.QueryRow("SELECT count(*) FROM guest_links WHERE path = ?", at).Scan(&n); n != 0 {
		t.Fatal(n)
	}
}

func TestVisitorsHaveLimits(t *testing.T) {
	h := newHouse(t)
	sam := h.owner("Sam")
	sam.must("POST", "/api/pages", obj{"space": "mine", "dir": "Documents", "title": "Plan", "text": "One."})
	_, link := sam.share(obj{"kind": "files", "items": one("mine", "Documents/Plan.md"), "writing": true})
	eve := h.browser()
	item := eve.must("POST", "/api/s/"+link, obj{}).item(0)
	var all []*ear
	for range guestTabs {
		e, _ := eve.visit(link, item, "", "Eve")
		all = append(all, e)
	}
	m := eve.must("POST", "/api/s/"+link+"/live?item="+item, obj{}).m
	extra := &ear{id: m["id"].(string), me: m["me"].(string), door: all[0].door, more: all[0].more}
	eve.refused(429, "wait", "GET", extra.at(0), nil)
	eve.refused(410, "over", "POST", extra.to(), obj{"me": extra.me, "v": 0, "steps": doing("x")}) // nobody would know who it is
	bob := h.browser()
	bob.must("POST", "/api/s/"+link, obj{})
	bob.visit(link, item, "", "Bob")
	sam.listen("mine", "Documents/Plan.md")

	now := time.Now()
	h.a.now = func() time.Time { return now }
	e, v, wait := all[0], 0, false
	for i := 0; i < 2*guestFull && !wait; i++ {
		a := eve.send("POST", e.to(), obj{"me": e.me, "v": v, "steps": doing("x")})
		if wait = a.status == 429; !wait {
			v++
		}
	}
	if !wait || v < guestFull/2 {
		t.Fatal(v)
	}
	now = now.Add(5 * time.Second)
	big := strings.Repeat("x", 1<<20)
	for i := 0; ; i++ {
		now = now.Add(5 * time.Second)
		a := eve.send("POST", e.to(), obj{"me": e.me, "v": v, "steps": []any{obj{"do": big}}})
		if a.status == 413 && i == 7 {
			break
		} else if a.status != 200 || i > 7 {
			t.Fatal(i, a.status, a.m)
		}
		v++
	}
	now = now.Add(time.Minute)
	eve.must("PUT", e.to(), e.save(v, "Two.", rev("One."))) // written down: it goes on
	eve.must("POST", e.to(), obj{"me": e.me, "v": v, "steps": []any{obj{"do": big}}})
}
