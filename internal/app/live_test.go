package app

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// ear is an open page: what the server says to it.
type ear struct {
	b     *browser
	id    string
	me    string
	news  chan obj
	stop  func()
	who   int    // people there, when it last heard of it
	first obj    // what it was told first
	door  string // the address, and what has to be in every question. A visitor has another one
	more  string
}

// listen opens a page together with others. from: the version it knows; -1: the one it has just been told.
func (b *browser) listen(space, p string) (*ear, obj) {
	b.h.t.Helper()
	m := b.must("POST", "/api/live", obj{"space": space, "path": p}).m
	e := &ear{b: b, id: m["id"].(string), me: m["me"].(string), door: "/api/live"}
	e.hear(int(m["v"].(float64)))
	return e, m
}

func (e *ear) at(v int) string {
	return e.door + "/" + e.id + "?me=" + url.QueryEscape(e.me) + "&v=" + fmt.Sprint(v) + e.more
}

func (e *ear) hear(v int) {
	t := e.b.h.t
	t.Helper()
	r, _ := http.NewRequest("GET", e.b.h.a.cfg.Public.String()+e.at(v), nil)
	res, err := e.b.c.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "text/event-stream; charset=utf-8" {
		t.Fatalf("listening: %d %s", res.StatusCode, res.Header.Get("Content-Type"))
	}
	news := make(chan obj, 1000)
	e.news, e.stop = news, func() { res.Body.Close() }
	t.Cleanup(e.stop)
	go func() {
		defer close(news)
		for s := bufio.NewScanner(res.Body); s.Scan(); {
			if x, ok := strings.CutPrefix(s.Text(), "data: "); ok {
				var m obj
				if json.Unmarshal([]byte(x), &m) == nil {
					news <- m
				}
			}
		}
	}()
}

// next waits until something is said that has this word in it.
func (e *ear) next(word string) obj {
	t := e.b.h.t
	t.Helper()
	for {
		select {
		case m, ok := <-e.news:
			if !ok {
				t.Fatalf("nothing more is said, and there was no %q", word)
			}
			if list, ok := m["who"].([]any); ok {
				e.who = len(list)
			}
			if _, first := m["turn"]; first && m["since"] != nil {
				e.first = m
				if word != "since" {
					continue
				}
			}
			if _, ok := m[word]; ok {
				return m
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("nobody says %q", word)
		}
	}
}

// done is all of the steps in what was said, as "who:step", in order.
func (e *ear) done(n int) string {
	e.b.h.t.Helper()
	var out []string
	for len(out) < n {
		for _, b := range e.next("since")["since"].([]any) {
			b := b.(map[string]any)
			for _, s := range b["steps"].([]any) {
				out = append(out, fmt.Sprintf("%v", s.(map[string]any)["do"]))
			}
		}
	}
	return strings.Join(out, " ")
}

func doing(names ...string) []obj {
	out := []obj{}
	for _, n := range names {
		out = append(out, obj{"do": n})
	}
	return out
}

func (e *ear) do(v int, names ...string) int {
	e.b.h.t.Helper()
	return int(e.b.must("POST", e.door+"/"+e.id+"?"+e.more, obj{"me": e.me, "v": v, "steps": doing(names...)}).m["v"].(float64))
}

func TestLive(t *testing.T) {
	h := newHouse(t)
	sam := h.owner("Sam")
	kim := h.guest(sam, "Kim", 0)
	made := sam.must("POST", "/api/pages", obj{"space": "shared", "dir": "Documents", "title": "Plan", "text": "one\n"}).m
	p, base := made["path"].(string), made["rev"].(string)
	a, m := sam.listen("shared", p)
	if m["text"] != "one\n" || m["v"] != 0.0 || m["outside"] != nil {
		t.Fatalf("%v", m)
	}
	if n := len(sam.must("POST", "/api/live", obj{"space": "shared", "path": p, "rev": base}).m["steps"].([]any)); n != 0 {
		t.Fatal(n)
	}
	b, m2 := kim.listen("shared", p)
	if m2["id"] != m["id"] || m2["me"] == m["me"] {
		t.Fatal("not the same session, or the same name")
	}
	for a.who < 2 {
		a.next("who")
	}
	who := b.next("who")["who"].([]any)
	if x := who[0].(map[string]any); x["name"] != "Sam" || x["me"] != nil || x["device"] != nil || x["color"] != 0.0 {
		t.Fatalf("%v", who)
	}
	if x := who[1].(map[string]any); x["me"] != true || x["device"] == nil || x["color"] != 1.0 {
		t.Fatalf("%v", who)
	}

	// steps go in one order, and only from whoever knows all of them
	if v := a.do(0, "a1", "a2"); v != 2 {
		t.Fatal(v)
	}
	kim.refused(409, "behind", "POST", "/api/live/"+b.id, obj{"me": b.me, "v": 0, "steps": doing("b1")})
	if v := b.do(2, "b1"); v != 3 {
		t.Fatal(v)
	}
	if x := b.done(3); x != "a1 a2 b1" {
		t.Fatal(x)
	}
	if x := a.done(3); x != "a1 a2 b1" {
		t.Fatal(x)
	}
	// who comes back hears how much of what they did had arrived
	for v, n := range []float64{2, 2, 0} { // a1 and a2 went together
		if m := sam.must("POST", "/api/live", obj{"space": "shared", "path": p, "me": a.me, "v": v}).m; m["mine"] != n {
			t.Fatal(v, m["mine"])
		}
	}
	// where somebody is goes to the others
	kim.must("POST", "/api/live/"+b.id, obj{"me": b.me, "v": 3, "at": []int{4, 9}})
	if x := a.next("at"); fmt.Sprint(x["at"]) != "[4 9]" || x["by"] != b.me || x["v"] != 3.0 {
		t.Fatalf("%v", x)
	}

	// what can't be
	kim.refused(410, "over", "POST", "/api/live/"+b.id, obj{"me": a.me, "v": 3, "steps": doing("x")}) // as somebody else
	kim.refused(410, "over", "POST", "/api/live/nothing", obj{"me": b.me, "v": 3, "steps": doing("x")})
	kim.refused(400, "question", "POST", "/api/live/"+b.id, obj{"me": b.me, "v": 3, "steps": []any{"x"}})
	kim.refused(400, "question", "POST", "/api/live/"+b.id, obj{"me": b.me, "v": 3, "at": []int{-4, 9}})
	kim.refused(410, "over", "GET", b.at(9), nil)
	kim.refused(410, "over", "GET", "/api/live/"+b.id+"?me="+a.me+"&v=0", nil)
	kim.refused(400, "question", "GET", "/api/live/"+b.id+"?me="+b.me+"&v=x", nil)

	// one writes it down, with a last step
	kim.refused(409, "behind", "PUT", "/api/live/"+b.id, obj{"me": b.me, "v": 2, "steps": doing("b2"), "text": "two\n", "base": base})
	kim.refused(409, "behind", "PUT", "/api/live/"+b.id, obj{"me": b.me, "v": 3, "steps": doing("b2"), "text": "two\n", "base": "x"})
	saved := kim.must("PUT", "/api/live/"+b.id, obj{"me": b.me, "v": 3, "steps": doing("b2"), "text": "two\n", "base": base, "fixes": doing("blank"), "sum": "s", "has": "h"}).m
	if saved["saved"] != 4.0 || saved["turn"] != 1.0 || saved["rev"] != rev("two\n") {
		t.Fatalf("%v", saved)
	}
	if x := a.next("saved"); x["saved"] != 4.0 || x["rev"] != saved["rev"] || x["has"] != "h" || x["by"] != b.me {
		t.Fatalf("%v", x)
	}
	if x := sam.must("GET", "/api/page?space=shared&path="+url.QueryEscape(p), nil).m; x["text"] != "two\n" || x["versions"] != 1.0 {
		t.Fatalf("%v", x)
	}
	// somebody who comes in now gets the text, what is missing in it, and what was done since
	a.do(4, "a3")
	_, m3 := sam.listen("shared", p)
	if m3["text"] != "two\n" || m3["saved"] != 4.0 || m3["v"] != 5.0 || fmt.Sprintf("%v %v %d", m3["fixes"], m3["sum"], len(m3["steps"].([]any))) != "[map[do:blank]] s 1" {
		t.Fatalf("%v", m3)
	}
	// and it doesn't become a version each time the other one saves it
	x := sam.must("PUT", "/api/live/"+a.id, obj{"me": a.me, "v": 5, "text": "three\n", "base": saved["rev"]}).m
	if n := sam.must("GET", "/api/page?space=shared&path="+url.QueryEscape(p), nil).m["versions"]; n != 1.0 {
		t.Fatalf("%v versions", n)
	}
	// whoever was away hears what they have missed
	b.stop()
	for a.next("who"); a.who != 2; a.next("who") {
	}
	a.do(5, "a4")
	b.hear(4)
	if x := b.done(2); x != "a3 a4" {
		t.Fatal(x)
	}
	if b.first["saved"] != 5.0 || b.first["turn"] != 2.0 || b.first["rev"] != x["rev"] { // or it can never save again
		t.Fatalf("%v", b.first)
	}

	// something else writes on the page, and everybody hears of it: with the file as it is now they can go on
	now := sam.must("PUT", "/api/page", obj{"space": "shared", "path": p, "text": "other\n", "base": x["rev"]}).m["rev"].(string)
	if x := b.next("outside"); x["outside"] != now {
		t.Fatalf("%v", x)
	}
	sam.refused(409, "changed", "PUT", "/api/live/"+a.id, obj{"me": a.me, "v": 6, "text": "four\n", "base": x["rev"]})
	_, m4 := sam.listen("shared", p)
	if m4["outside"] != now || m4["text"] != "three\n" {
		t.Fatalf("%v", m4)
	}
	sam.must("PUT", "/api/live/"+a.id, obj{"me": a.me, "v": 6, "steps": doing("a5"), "text": "other\nfour\n", "base": now})
	if x := b.next("saved"); x["saved"] != 7.0 {
		t.Fatalf("%v", x)
	}

	// comments, another title, the trash
	sam.must("POST", "/api/comments", obj{"space": "shared", "path": p, "text": "Good"})
	b.next("talk")
	sam.must("POST", "/api/pages/move", obj{"space": "shared", "path": p, "title": "Better plan"})
	if x := b.next("moved"); x["moved"] != "Documents/Better plan.md" {
		t.Fatalf("%v", x)
	}
	if v := b.do(7, "b3"); v != 8 {
		t.Fatal(v)
	}
	sam.must("POST", "/api/pages/trash", obj{"space": "shared", "path": "Documents/Better plan.md"})
	if x := b.next("gone"); x["gone"] != "Sam" {
		t.Fatalf("%v", x)
	}
	if _, ok := <-b.news; ok {
		t.Fatal("something is still said about a page that is gone")
	}
	kim.refused(410, "over", "POST", "/api/live/"+b.id, obj{"me": b.me, "v": 8, "steps": doing("x")})
}

// Nobody hears anything of pages that aren't theirs, and nobody goes on hearing who may not any more.
func TestLiveIsForThem(t *testing.T) {
	was := liveTold
	liveTold = 50 * time.Millisecond
	defer func() { liveTold = was }()
	h := newHouse(t)
	sam := h.owner("Sam")
	kim := h.guest(sam, "Kim", 0)
	p := sam.page("Diary", "Documents", "mine\n")
	a, _ := sam.listen("mine", p)
	kim.refused(404, "gone", "POST", "/api/live", obj{"space": "mine", "path": p})
	kim.refused(410, "over", "GET", a.at(0), nil)
	kim.refused(410, "over", "PUT", "/api/live/"+a.id, obj{"me": a.me, "v": 0, "text": "x", "base": rev("mine\n")})
	k := sam.script(map[string]any{"may": "change"})
	k.refused(403, "scope", "POST", "/api/live", obj{"space": "mine", "path": p})

	both := sam.must("POST", "/api/pages", obj{"space": "shared", "dir": "Documents", "title": "Plan", "text": "one\n"}).m["path"].(string)
	b, _ := kim.listen("shared", both)
	b.next("who")
	time.Sleep(200 * time.Millisecond)
	if _, err := h.a.db.Exec("UPDATE people SET disabled = 1 WHERE name = 'Kim'"); err != nil {
		t.Fatal(err)
	}
	select {
	case m, ok := <-b.news:
		if ok {
			t.Fatalf("%v", m)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("somebody without an account still listens")
	}
}

// A session ends some time after the last one has left, but not while something in it isn't written down.
func TestLiveEnds(t *testing.T) {
	h := newHouse(t)
	sam := h.owner("Sam")
	one, two := sam.page("One", "Documents", "1\n"), sam.page("Two", "Documents", "2\n")
	a, _ := sam.listen("mine", one)
	b, _ := sam.listen("mine", two)
	b.do(0, "x")
	count := func() (n int) { h.a.db.QueryRow("SELECT count(*) FROM live").Scan(&n); return }
	h.at = h.at.Add(2 * time.Hour)
	h.a.tidy()
	if n := count(); n != 2 {
		t.Fatalf("%d while both are open", n)
	}
	a.stop()
	b.stop()
	for i := 0; i < 100; i++ {
		h.a.lives.mu.Lock()
		n := len(h.a.lives.rooms)
		h.a.lives.mu.Unlock()
		if n == 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	h.at = h.at.Add(2 * time.Hour)
	h.a.tidy()
	if n := count(); n != 1 {
		t.Fatalf("%d", n)
	}
	// whoever opens it now has what wasn't written down
	c, m := sam.listen("mine", two)
	if m["id"] != b.id || len(m["steps"].([]any)) != 1 {
		t.Fatalf("%v", m)
	}
	// when the server goes down, nobody keeps it waiting
	h.a.Hush()
	for range c.news {
	}
	sam.refused(503, "trouble", "GET", c.at(1), nil)
}
