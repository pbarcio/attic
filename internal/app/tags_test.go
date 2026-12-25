package app

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestTags(t *testing.T) {
	h := newHouse(t)
	sam := h.owner("Sam")
	kim := h.guest(sam, "Kim", 0)
	page := func(b *browser, space, title, text string) string {
		return b.must("POST", "/api/pages", obj{"space": space, "dir": "Documents", "title": title, "text": text}).m["path"].(string)
	}
	bread := page(sam, "mine", "Bread", "---\nicon: 🍞\ntags: [food, food/rye]\nstatus: open\ndue: 2027-03-01\ncost: 9\n---\n\nFlour and water.\n")
	page(sam, "mine", "Wall", "---\ntags: #house, Food\nstatus: done\ndue: 2027-01-15\ncost: 120.5\nmore:\n  a: b\n---\n\nPaint and water. Note: white.\n")
	page(sam, "shared", "Roof", "---\ntags:\n  - house\nStatus: open\n---\nTiles.\n")
	page(sam, "mine", "Plain", "Nothing about it. Status: unknown.\n")
	page(kim, "mine", "Secret", "---\ntags: [house, secret]\nhidden: yes\n---\nWater.\n")
	find := func(b *browser, q string) string {
		var out []string
		for _, x := range b.must("GET", "/api/inside?q="+url.QueryEscape(q), nil).m["items"].([]any) {
			out = append(out, strings.TrimSuffix(x.(map[string]any)["name"].(string), ".md"))
		}
		slices.Sort(out)
		return strings.Join(out, " ")
	}
	for q, want := range map[string]string{
		"tag:food": "Bread Wall", "#food": "Bread Wall", "tag:FOOD/rye": "Bread", "#fo": "Bread Wall", "tag:house": "Roof Wall", "tag:house water": "Wall", "-tag:house": "Bread Plain", "-tag:house water": "Bread", "tag:secret": "", "tag:nothing": "", "#nothing": "Plain",
		"status:open": "Bread Roof", "status:o": "Bread Roof", `status:"open"`: "Bread Roof", "status:open tag:food": "Bread", "-status:open tag:food": "Wall", "status:*": "Bread Roof Wall", "-status:*": "Plain", "tag:*": "Bread Roof Wall",
		"due:<2027-02-01": "Wall", "due:>=2027-02-01": "Bread", "due:2027": "Bread Wall", "due:2027-03": "Bread", "cost:>100": "Wall", "cost:<=9": "Bread", "cost:<100 water": "Bread", "note: white": "Wall", "hidden:yes": "", "status: unknown": "Plain", "water": "Bread Wall", "\"\"": "", "tag:": "Bread Roof Wall", "'; DROP TABLE pages; --": "",
	} {
		if got := find(sam, q); got != want {
			t.Errorf("%s: %q, want %q", q, got, want)
		}
	}
	if got := find(kim, "tag:house"); got != "Roof Secret" {
		t.Errorf("Kim finds %q", got)
	}
	// what there is
	list := func(b *browser) string {
		m := b.must("GET", "/api/tags", nil).m
		var out []string
		for _, x := range m["tags"].([]any) {
			out = append(out, fmt.Sprint(x.(map[string]any)["value"], x.(map[string]any)["pages"]))
		}
		for _, x := range m["props"].([]any) {
			p := x.(map[string]any)
			s := fmt.Sprint(p["name"], p["pages"], ":")
			for _, v := range p["values"].([]any) {
				s += fmt.Sprint(" ", v.(map[string]any)["value"], v.(map[string]any)["pages"])
			}
			out = append(out, s)
		}
		slices.Sort(out)
		return strings.Join(out, ", ")
	}
	if got := list(sam); got != "cost2: 120.51 91, due2: 2027-01-151 2027-03-011, food/rye1, food2, house2, status3: open2 done1" {
		t.Error(got)
	}
	if got := list(kim); got != "Status1: open1, hidden1: yes1, house2, secret1" {
		t.Error(got)
	}
	for _, x := range sam.must("GET", "/api/pages", nil).m["items"].([]any) {
		p := x.(map[string]any)
		if want := map[string]string{"Bread": "[food food/rye] map[cost:9 due:2027-03-01 status:open]", "Roof": "[house] map[Status:open]", "Plain": "<nil> <nil>"}[strings.TrimSuffix(filepath.Base(p["path"].(string)), ".md")]; want != "" && fmt.Sprint(p["tags"], " ", p["props"]) != want {
			t.Errorf("%v: %v %v", p["path"], p["tags"], p["props"])
		}
	}
	// changing them leaves the text alone
	set := func(more obj) map[string]any {
		q := obj{"space": "mine", "path": bread}
		for k, v := range more {
			q[k] = v
		}
		return sam.must("PUT", "/api/page/props", q).m
	}
	file := func(name string) string {
		b, err := os.ReadFile(filepath.Join(h.dir, "files", name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	a := set(obj{"add": []string{"#new", "FOOD"}, "remove": []string{"Food/Rye"}, "props": obj{"status": "Done: yes", "due": nil, "cost": 9.5, "vegan": true, "with": []string{"Kim", "a, b"}}})
	if got, want := file("sam/"+bread), "---\nicon: 🍞\ntags: [food, new]\nstatus: \"Done: yes\"\ncost: 9.5\nvegan: true\nwith: [Kim, \"a, b\"]\n---\n\nFlour and water.\n"; got != want {
		t.Errorf("got %s want %s", got, want)
	}
	if fmt.Sprint(a["tags"], a["props"]) != "[food new] map[cost:9.5 status:Done: yes vegan:true with:[Kim a, b]]" || a["rev"] != rev(file("sam/"+bread)) {
		t.Error(a)
	}
	if got := find(sam, "vegan:true with:kim"); got != "Bread" {
		t.Error(got)
	}
	set(obj{"tags": []string{}, "props": obj{"status": nil, "cost": nil, "vegan": nil, "with": nil}})
	if got := file("sam/" + bread); got != "---\nicon: 🍞\n---\n\nFlour and water.\n" {
		t.Error(got)
	}
	set(obj{"tags": []string{"food"}})
	for _, x := range []obj{{"path": "Documents/No.md"}, {"path": bread, "props": obj{"": "x"}}, {"path": bread, "props": obj{"tags": "x"}}, {"path": bread, "props": obj{"icon": "x"}}, {"path": bread, "props": obj{"a": obj{"b": 1}}}, {"path": bread, "tags": []string{strings.Repeat("x", 81)}}, {"path": "Documents/Wall.md", "props": obj{"more": "x"}}} {
		x["space"] = "mine"
		if a := sam.send("PUT", "/api/page/props", x); a.status < 400 || a.status > 409 {
			t.Errorf("%v: %d", x, a.status)
		}
	}
	kim.refused(404, "gone", "PUT", "/api/page/props", obj{"space": "mine", "path": bread, "tags": []string{"x"}})
	// one tag on all pages
	if n := sam.must("PUT", "/api/tags", obj{"from": "Food", "to": "#Eating"}).m["pages"]; n != 2.0 {
		t.Error(n)
	}
	if got := find(sam, "tag:eating"); got != "Bread Wall" {
		t.Error(got)
	}
	if got := file("sam/Documents/Wall.md"); !strings.HasPrefix(got, "---\ntags: [house, Eating]\nstatus: done\n") || !strings.HasSuffix(got, "more:\n  a: b\n---\n\nPaint and water. Note: white.\n") {
		t.Error(got)
	}
	if n := sam.must("PUT", "/api/tags", obj{"from": "house", "to": "eating"}).m["pages"]; n != 2.0 {
		t.Error(n)
	}
	if got := file("sam/Documents/Wall.md"); !strings.HasPrefix(got, "---\ntags: [eating]\n") {
		t.Error(got)
	}
	sam.must("PUT", "/api/tags", obj{"from": "eating", "to": ""})
	if got := list(sam); strings.Contains(strings.ToLower(got), "eating") || strings.Contains(got, "house") {
		t.Error(got)
	}
	if got := file("kim/Documents/Secret.md"); !strings.Contains(got, "[house, secret]") {
		t.Error("Sam has changed a page of Kim:", got)
	}
	if got := file("Shared/Documents/Roof.md"); got != "---\nStatus: open\n---\nTiles.\n" {
		t.Error(got)
	}
	sam.refused(400, "question", "PUT", "/api/tags", obj{"from": " # ", "to": "x"})
}
