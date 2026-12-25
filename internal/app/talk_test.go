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

// talkOn is what somebody sees of the comments on a page: "id>parent by: text", one after the other.
func (b *browser) talkOn(at string) string {
	b.h.t.Helper()
	var out []string
	for _, x := range b.must("GET", at, nil).m["items"].([]any) {
		r := x.(map[string]any)
		s := fmt.Sprintf("%v: %v", r["by"], r["text"])
		if r["parent"] != nil {
			s = "- " + s
		}
		if r["done"] != nil {
			s += " (done)"
		}
		out = append(out, s)
	}
	return strings.Join(out, " | ")
}

func TestComments(t *testing.T) {
	h := newHouse(t)
	sam := h.owner("Sam")
	kim := h.guest(sam, "Kim", 0)
	page := func(b *browser, space, title string) string {
		return b.must("POST", "/api/pages", obj{"space": space, "dir": "Documents", "title": title, "text": "Plant the tomatoes. And the beans."}).m["path"].(string)
	}
	mine, both := page(sam, "mine", "Diary"), page(sam, "shared", "Garden")
	say := func(b *browser, space, p, text string, more obj) string {
		q := obj{"space": space, "path": p, "text": text}
		for k, v := range more {
			q[k] = v
		}
		return fmt.Sprint(b.must("POST", "/api/comments", q).m["id"])
	}
	at := func(space, p string) string { return "/api/comments?space=" + space + "&path=" + url.QueryEscape(p) }
	first := say(sam, "shared", both, "  Which ones?\n", obj{"quote": "the tomatoes", "before": "Plant ", "after": ". And", "spot": 6})
	reply := say(kim, "shared", both, "The red ones.", obj{"parent": jnum(first)})
	if got := kim.talkOn(at("shared", both)); got != "Sam: Which ones? | - Kim: The red ones." {
		t.Fatal(got)
	}
	// what nobody may do
	sam.refused(400, "question", "POST", "/api/comments", obj{"space": "mine", "path": mine, "text": "  "})
	sam.refused(400, "long", "POST", "/api/comments", obj{"space": "mine", "path": mine, "text": strings.Repeat("x", saidMax+1)})
	sam.refused(400, "long", "POST", "/api/comments", obj{"space": "mine", "path": mine, "text": "x", "quote": strings.Repeat("x", quoteMax+1)})
	sam.refused(404, "gone", "POST", "/api/comments", obj{"space": "mine", "path": "Documents/No.md", "text": "x"})
	sam.refused(400, "nopage", "POST", "/api/comments", obj{"space": "mine", "path": "Documents", "text": "x"})
	sam.refused(404, "gone", "POST", "/api/comments", obj{"space": "mine", "path": mine, "text": "x", "parent": jnum(first)})   // one on another page
	sam.refused(404, "gone", "POST", "/api/comments", obj{"space": "shared", "path": both, "text": "x", "parent": jnum(reply)}) // an answer to an answer
	kim.refused(403, "owner", "PUT", "/api/comments/"+first, obj{"text": "Something else"})
	kim.refused(403, "owner", "DELETE", "/api/comments/"+first, nil)
	kim.refused(400, "question", "PUT", "/api/comments/"+reply, obj{"done": true})
	secret := say(sam, "mine", mine, "Only I read this.", nil)
	kim.refused(404, "gone", "PUT", "/api/comments/"+secret, obj{"done": true})
	kim.refused(404, "gone", "DELETE", "/api/comments/"+secret, nil)
	if got := kim.talkOn("/api/comments/open"); got != "Sam: Which ones?" {
		t.Fatal(got)
	}
	// saying it differently, done, and open again with the next answer
	if r := sam.must("PUT", "/api/comments/"+first, obj{"text": "Which tomatoes?"}).m; r["edited"] == nil || r["quote"] != "the tomatoes" {
		t.Fatal(r)
	}
	if r := kim.must("PUT", "/api/comments/"+first, obj{"done": true}).m; r["doneBy"] != "Kim" {
		t.Fatal(r)
	}
	if got := sam.talkOn("/api/comments/open"); got != "Sam: Only I read this." {
		t.Fatal(got)
	}
	say(sam, "shared", both, "All of them?", obj{"parent": jnum(first)})
	if got := sam.talkOn(at("shared", both)); got != "Sam: Which tomatoes? | - Kim: The red ones. | - Sam: All of them?" {
		t.Fatal(got)
	}
	// where the words are now: only on that page, and never nothing
	sam.must("PUT", "/api/comments/places", obj{"space": "shared", "path": both, "items": []obj{{"id": jnum(first), "quote": "the red tomatoes", "before": "Plant ", "after": "."}, {"id": jnum(secret), "quote": "x"}}})
	sam.must("PUT", "/api/comments/places", obj{"space": "shared", "path": both, "items": []obj{{"id": jnum(first), "quote": ""}}})
	if r := sam.must("GET", at("shared", both), nil).m["items"].([]any)[0].(map[string]any); r["quote"] != "the red tomatoes" {
		t.Fatal(r)
	}
	if r := sam.must("GET", at("mine", mine), nil).m["items"].([]any)[0].(map[string]any); r["quote"] != nil {
		t.Fatal(r)
	}
	// they go along: with another name, into another folder, into the trash and back, to the other space
	moved := sam.must("POST", "/api/pages/move", obj{"space": "shared", "path": both, "title": "Vegetables"}).m["path"].(string)
	if got := sam.talkOn(at("shared", moved)); strings.Count(got, "|") != 2 {
		t.Fatal(got)
	}
	ids := sam.must("POST", "/api/pages/trash", obj{"space": "shared", "path": moved}).m["ids"]
	again := page(sam, "shared", "Vegetables") // a new page of that name begins with nothing
	if got := sam.talkOn(at("shared", again)); got != "" {
		t.Fatal(got)
	}
	back := sam.must("POST", "/api/trash/restore", obj{"ids": ids}).m["paths"].([]any)[0].(string)
	if got := sam.talkOn(at("shared", back)); back == again || strings.Count(got, "|") != 2 {
		t.Fatal(back, got)
	}
	there := sam.must("POST", "/api/pages/move", obj{"space": "shared", "path": back, "to": obj{"space": "mine", "path": "Documents"}}).m["path"].(string)
	if got := sam.talkOn(at("mine", there)); strings.Count(got, "|") != 2 {
		t.Fatal(got)
	}
	kim.refused(404, "gone", "PUT", "/api/comments/"+reply, obj{"text": "I can't see it any more"})
	// in one's own files one may delete everything, and the answers go with it
	sam.must("DELETE", "/api/comments/"+first, nil)
	if got := sam.talkOn(at("mine", there)); got != "" {
		t.Fatal(got)
	}
	// what is deleted for good takes its comments with it
	ids = sam.must("POST", "/api/pages/trash", obj{"space": "mine", "path": mine}).m["ids"]
	sam.must("DELETE", "/api/trash", obj{"ids": ids})
	var left int
	if h.a.db.QueryRow("SELECT count(*) FROM comments").Scan(&left); left != 0 {
		t.Fatalf("%d comments are left", left)
	}
	// and so does a page that has been gone for half a year
	say(sam, "shared", again, "Hello?", nil)
	h.a.tidy()
	if got := sam.talkOn(at("shared", again)); got == "" {
		t.Fatal("tidying took a comment")
	}
	sam.refused(400, "nopage", "POST", "/api/comments", obj{"space": "mine", "path": "a.txt", "text": "x"})
}

func jnum(s string) json.Number { return json.Number(s) }

func TestCommentsOfGuests(t *testing.T) {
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
	sam.must("POST", "/api/pages", obj{"space": "mine", "dir": "Documents", "title": "Plan", "text": "One. Two. Three."})
	sam.must("POST", "/api/pages", obj{"space": "mine", "dir": "Documents", "title": "Other", "text": "Four."})
	own := fmt.Sprint(sam.must("POST", "/api/comments", obj{"space": "mine", "path": "Documents/Plan.md", "text": "Between us."}).m["id"])
	id, link := sam.share(obj{"kind": "files", "items": one("mine", "Documents/Plan.md"), "comments": true})
	_, second := sam.share(obj{"kind": "files", "items": one("mine", "Documents/Plan.md"), "comments": true})
	_, silent := sam.share(obj{"kind": "files", "items": one("mine", "Documents/Plan.md")})
	eve, bob := h.browser(), h.browser()
	enter := func(b *browser, link string) string {
		a := b.must("POST", "/api/s/"+link, obj{})
		return "/api/s/" + link + "/comments?item=" + fmt.Sprint(a.m["items"].([]any)[0].(map[string]any)["item"])
	}
	at, other, none := enter(eve, link), enter(bob, second), enter(eve, silent)
	bobs := enter(bob, link)
	eve.refused(404, "gone", "GET", none, nil)
	eve.refused(404, "gone", "POST", none, obj{"text": "x"})
	if got := eve.talkOn(at); got != "" { // what they say among themselves is nobody's business
		t.Fatal(got)
	}
	eve.refused(404, "gone", "POST", at, obj{"text": "x", "parent": jnum(own)})
	made := eve.must("POST", at, obj{"name": " Eve  Q ", "text": "<b>Why</b> two?", "quote": "Two", "before": "One. ", "after": ". Three.", "spot": 5}).m
	if made["by"] != "Eve Q" || made["me"] != true || made["guest"] != true {
		t.Fatal(made)
	}
	n := <-told
	if !strings.Contains(n.Title, "Eve Q commented on “Plan”") || !strings.HasSuffix(n.Click, "/#/page/mine/Documents/Plan.md?talk="+fmt.Sprint(made["id"])) || n.Message != "<b>Why</b> two?" {
		t.Fatal(n)
	}
	word := fmt.Sprint(made["id"])
	// others with the same link see it, the ones with another link don't, and nobody can take it back but Eve
	if got := bob.talkOn(bobs); got != "Eve Q: <b>Why</b> two?" {
		t.Fatal(got)
	}
	if got := bob.talkOn(other); got != "" {
		t.Fatal(got)
	}
	bob.refused(404, "gone", "DELETE", "/api/s/"+link+"/comments/"+word, nil)
	bob.refused(404, "gone", "DELETE", "/api/s/"+second+"/comments/"+word, nil)
	bob.refused(404, "gone", "POST", other, obj{"text": "x", "parent": jnum(word)})
	sam.must("POST", "/api/comments", obj{"space": "mine", "path": "Documents/Plan.md", "text": "Because.", "parent": jnum(word)})
	if got := eve.talkOn(at); got != "Eve Q: <b>Why</b> two? | - Sam: Because." {
		t.Fatal(got)
	}
	eve.refused(404, "gone", "DELETE", "/api/s/"+link+"/comments/"+word, nil) // Sam has answered
	slip := fmt.Sprint(eve.must("POST", at, obj{"text": "Oops"}).m["id"])
	eve.must("DELETE", "/api/s/"+link+"/comments/"+slip, nil)
	eve.refused(404, "gone", "DELETE", "/api/s/"+link+"/comments/"+own, nil)
	if got := sam.talkOn("/api/comments?space=mine&path=Documents/Plan.md"); got != "Sam: Between us. | Eve Q: <b>Why</b> two? | - Sam: Because." {
		t.Fatal(got)
	}
	// only so many at a time, whoever sends them
	for i := 0; i < 27; i++ {
		eve.must("POST", at, obj{"text": "and"})
	}
	eve.refused(429, "wait", "POST", at, obj{"text": "and"})
	// turned off again, and nothing else of the link changes
	sam.must("PUT", "/api/shares/"+id, obj{"title": "Plan"})
	eve.must("GET", at, nil)
	sam.must("PUT", "/api/shares/"+id, obj{"title": "Plan", "comments": false})
	eve.refused(404, "gone", "GET", at, nil)
	eve.refused(404, "gone", "DELETE", "/api/s/"+link+"/comments/"+word, nil)
	// what a guest has said can be deleted by whoever has the page
	sam.must("DELETE", "/api/comments/"+word, nil)
}
