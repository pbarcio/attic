package app

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func things1(space string, paths ...string) []obj {
	var out []obj
	for _, p := range paths {
		out = append(out, obj{"space": space, "path": p})
	}
	return out
}

// lets shares something of somebody with others, and says what it is called for them.
func (b *browser) lets(p string, change bool, others ...*browser) string {
	b.h.t.Helper()
	people := []obj{}
	for _, o := range others {
		people = append(people, obj{"id": o.number(), "change": change})
	}
	return fmt.Sprintf("with-%v", b.must("PUT", "/api/with", obj{"space": "mine", "path": p, "people": people}).m["id"])
}

func (b *browser) number() (id int64) {
	b.h.t.Helper()
	name := b.must("GET", "/api/me", nil).m["name"]
	if err := b.h.a.db.QueryRow("SELECT id FROM people WHERE name = ?", name).Scan(&id); err != nil {
		b.h.t.Fatal(err)
	}
	return
}

func paths(a answer) string {
	var out []string
	for _, i := range a.m["items"].([]any) {
		m := i.(map[string]any)
		out = append(out, fmt.Sprint(m["space"], ":", m["path"]))
	}
	return strings.Join(out, " ")
}

// What somebody shares with certain people is all they see: not the folder it is in, not what is beside it, and nobody else sees anything.
func TestWith(t *testing.T) {
	told := make(chan news, 50)
	ntfy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var n news
		b, _ := io.ReadAll(r.Body)
		json.Unmarshal(b, &n)
		told <- n
	}))
	defer ntfy.Close()
	h := newHouse(t, func(c *Config) { c.Ntfy = ntfy.URL })
	h.a.quiet = 20 * time.Millisecond
	hears := func() news {
		t.Helper()
		select {
		case n := <-told:
			return n
		case <-time.After(5 * time.Second):
			t.Error("nobody is told")
			return news{}
		}
	}
	sam := h.owner("Sam")
	kim, alex := h.guest(sam, "Kim", 0), h.guest(sam, "Alex", 1000)
	for n, b := range map[string]*browser{"kims": kim, "sams": sam} {
		b.must("PUT", "/api/notify", obj{"topic": n + "-news"})
		hears()
	}
	sam.must("PUT", "/api/raw?folders=1&"+at("mine", "Zebra/House/plan.txt"), []byte("wallpaper"))
	sam.must("PUT", "/api/raw?folders=1&"+at("mine", "Zebra/House/Sub/deep.txt"), []byte("chandelier"))
	sam.must("PUT", "/api/raw?"+at("mine", "Zebra/quokka.txt"), []byte("wallpaper of the quokka"))
	sam.must("PUT", "/api/raw?how=replace&"+at("mine", "Zebra/House/plan.txt"), []byte("wallpaper 2"))
	page := func(dir, title, text string) {
		sam.must("POST", "/api/pages", obj{"space": "mine", "dir": dir, "title": title, "text": text})
	}
	page("Documents", "Zebra", "")
	page("Documents/Zebra", "Quokka", "The quokka and [the garden](Garden.md). #tag\n\n- [ ] Feed the quokka")
	page("Documents/Zebra", "Garden", "---\ntags: [green]\n---\nAsters.\n\n- [ ] Water them 2027-03-01")
	page("Documents/Zebra/Garden", "Beds", "Of oak. [Up](../Garden.md)")
	h.a.scanAll()
	h.a.readPages()
	h.read()

	// from here on nothing that Kim or Alex hears may tell of Zebra or the quokka
	secret := func(who string) func(string, answer) {
		return func(q string, a answer) {
			for _, w := range []string{"zebra", "quokka"} {
				if strings.Contains(strings.ToLower(string(a.raw)), w) || strings.Contains(strings.ToLower(fmt.Sprint(a.head)), w) {
					t.Errorf("%s hears of the %s from %s: %.400s", who, w, q, a.raw)
				}
			}
		}
	}
	kim.reads, alex.reads = secret("Kim"), secret("Alex")

	house, garden := sam.lets("Zebra/House", false, kim), sam.lets("Documents/Zebra/Garden.md", true, kim)
	if n := hears(); n.Title != "Sam shares “House” with you" || !strings.HasSuffix(n.Click, "/#/files/"+house+"/House") || !strings.Contains(n.Message, "look at it") {
		t.Error(n)
	}
	if n := hears(); n.Title != "Sam shares “Garden” with you" || !strings.HasSuffix(n.Click, "/#/page/"+garden+"/Documents/Garden.md") || !strings.Contains(n.Message, "change it") {
		t.Error(n)
	}

	// ---- finding it
	if got := paths(kim.must("GET", "/api/files?"+at("shared", ""), nil)); got != garden+":Documents/Garden.md "+garden+":Documents/Garden "+house+":House" {
		t.Error("among the shared ones:", got)
	}
	if got := paths(alex.must("GET", "/api/files?"+at("shared", ""), nil)); got != "" {
		t.Error("Alex finds", got)
	}
	l := kim.must("GET", "/api/files?"+at(house, "House"), nil)
	if got := paths(l); got != house+":House/Sub "+house+":House/plan.txt" || l.m["look"] != true || l.m["by"] != "Sam" {
		t.Error("in the house:", string(l.raw))
	}
	if l.m["root"] != true || kim.must("GET", "/api/files?"+at(house, "House/Sub"), nil).m["root"] != false {
		t.Error("which one is shared:", string(l.raw))
	}
	sees := func(u, want string) {
		t.Helper()
		if got := fmt.Sprint(sam.must("GET", u, nil).m["people"]); got != want {
			t.Errorf("Sam hears that %s see %s, and not %s", got, u, want)
		}
	}
	sees("/api/files?"+at("mine", "Zebra"), "<nil>")
	sees("/api/files?"+at("mine", "Zebra/House"), "[Kim]")
	sees("/api/files?"+at("mine", "Zebra/House/Sub"), "[Kim]")
	sees("/api/page?"+at("mine", "Documents/Zebra/Garden.md"), "[Kim]")
	sees("/api/page?"+at("mine", "Documents/Zebra/Quokka.md"), "<nil>")
	if strings.Contains(string(l.raw), "versions") {
		t.Error("who may only look needn't know of versions")
	}
	for _, p := range []string{"", "Documents"} {
		if got := paths(kim.must("GET", "/api/files?"+at(garden, p), nil)); got != garden+":Documents/Garden.md "+garden+":Documents/Garden" {
			t.Errorf("above the garden (%s): %s", p, got)
		}
	}
	w := kim.must("GET", "/api/with", nil).m
	if len(w["with"].([]any)) != 2 || len(w["mine"].([]any)) != 0 || len(w["people"].([]any)) != 2 {
		t.Error(w)
	}
	if w := sam.must("GET", "/api/with", nil); len(w.m["mine"].([]any)) != 2 || !strings.Contains(string(w.raw), `"people":[{"id":2,"name":"Kim","change":true}]`) {
		t.Error(string(w.raw))
	}
	if a := sam.must("GET", "/api/files?"+at("mine", "Zebra"), nil); !strings.Contains(string(a.raw), `"people":1`) {
		t.Error("Sam can't see that it is shared:", string(a.raw))
	}
	for addr, want := range map[string]string{
		"/api/search?q=plan": house + ":House/plan.txt", "/api/search?q=deep": house + ":House/Sub/deep.txt", "/api/search?q=beds": garden + ":Documents/Garden/Beds.md",
		"/api/recent": "", "/api/inside?q=asters": garden + ":Documents/Garden.md", "/api/inside?q=tag:green": garden + ":Documents/Garden.md",
		"/api/pages": garden + ":Documents/Garden.md", "/api/tasks": garden + ":Documents/Garden.md", "/api/comments/open": "", "/api/pages/broken": "",
	} {
		got := paths(kim.must("GET", addr, nil))
		if want != "" && !strings.Contains(got+" ", want+" ") {
			t.Errorf("%s: %q, wanted %q", addr, got, want)
		}
		if got := paths(alex.must("GET", addr, nil)); got != "" {
			t.Errorf("Alex, %s: %s", addr, got)
		}
	}
	if f := kim.must("GET", "/api/inside?q=wallpaper", nil).m["files"].([]any); len(f) != 1 || f[0].(map[string]any)["path"] != "House/plan.txt" || f[0].(map[string]any)["space"] != house {
		t.Error("in files:", f)
	}
	if tags := string(kim.must("GET", "/api/tags", nil).raw); !strings.Contains(tags, "green") {
		t.Error(tags)
	}
	pg := kim.must("GET", "/api/page?"+at(garden, "Documents/Garden.md"), nil)
	if string(pg.raw) == "" || fmt.Sprint(pg.m["from"]) != fmt.Sprintf("[map[path:Documents/Garden/Beds.md space:%s]]", garden) || pg.m["by"] != "Sam" || pg.m["look"] != nil {
		t.Error("the page:", string(pg.raw))
	}

	// ---- what isn't in it isn't there, by whatever name
	for _, sp := range []string{house, garden, "with-99", "with-", "with-0", "with--1", "with-1e0"} {
		for _, p := range []string{"Zebra", "Zebra/House/plan.txt", "quokka.txt", "House/../quokka.txt", "../quokka.txt", "House/../../Zebra/quokka.txt", "Documents/Quokka.md", "Documents/Zebra/Quokka.md", "Documents/Garden/../Quokka.md", "Documents/GardenX", "Housee", "Documents/House/plan.txt", "sam/Zebra"} {
			for _, addr := range []string{"/api/raw?", "/api/files?", "/api/thumb?", "/api/zip?", "/api/versions?", "/api/page?", "/api/text?", "/api/comments?"} {
				if a := kim.send("GET", addr+at(sp, p), nil); a.status == 200 {
					t.Errorf("%s%s %s: %s", addr, sp, p, a.raw)
				}
			}
			if a := kim.send("POST", "/api/copy", obj{"items": things1(sp, p), "to": obj{"space": "mine", "path": ""}}); a.status == 200 {
				t.Errorf("copied %s %s", sp, p)
			}
			if a := kim.send("PUT", "/api/raw?folders=1&"+at(sp, p+"/x.txt"), []byte("x")); a.status == 200 && !strings.HasPrefix(p, "Documents/Garden/") {
				t.Errorf("wrote %s %s/x.txt", sp, p)
			}
		}
	}
	for _, addr := range []string{"/api/raw?" + at(house, "House/plan.txt"), "/api/files?" + at(house, "House"), "/api/files?" + at(house, ""), "/api/page?" + at(garden, "Documents/Garden.md")} {
		alex.refused(404, "gone", "GET", addr, nil)
	}

	// ---- who may only look
	if a := kim.must("GET", "/api/raw?"+at(house, "House/plan.txt"), nil); string(a.raw) != "wallpaper 2" {
		t.Error(string(a.raw))
	}
	if a := kim.must("GET", "/api/zip?"+at(house, "House"), nil); !strings.Contains(string(a.raw), "chandelier") {
		t.Error("the ZIP")
	}
	if a := kim.must("GET", "/api/versions?"+at(house, "House/plan.txt"), nil); paths1(a) != 0 {
		t.Error("versions", string(a.raw))
	}
	old := fmt.Sprint(sam.must("GET", "/api/versions?"+at("mine", "Zebra/House/plan.txt"), nil).m["items"].([]any)[0].(map[string]any)["id"])
	kim.refused(404, "gone", "GET", "/api/versions/"+old, nil)
	kim.refused(404, "gone", "POST", "/api/versions/"+old+"/restore", nil)
	it := things1(house, "House/plan.txt")
	kim.refused(403, "looks", "POST", "/api/folders", obj{"space": house, "path": "House", "name": "New"})
	kim.refused(403, "looks", "PUT", "/api/raw?how=replace&"+at(house, "House/plan.txt"), []byte("mine now"))
	kim.refused(403, "looks", "POST", "/api/uploads", obj{"space": house, "path": "House", "name": "x", "size": 1})
	kim.refused(403, "looks", "POST", "/api/trash", obj{"items": it})
	kim.refused(403, "looks", "POST", "/api/move", obj{"items": it, "to": obj{"space": "mine", "path": ""}})
	kim.refused(403, "looks", "POST", "/api/move", obj{"items": it, "to": obj{"space": house, "path": "House"}, "name": "plan2.txt"})
	kim.must("PUT", "/api/raw?"+at("mine", "own.txt"), []byte("own"))
	kim.refused(403, "looks", "POST", "/api/copy", obj{"items": things1("mine", "own.txt"), "to": obj{"space": house, "path": "House"}})
	kim.refused(403, "looks", "POST", "/api/move", obj{"items": things1("mine", "own.txt"), "to": obj{"space": house, "path": "House"}})
	kim.refused(403, "looks", "POST", "/api/shares", obj{"kind": "files", "items": it})
	kim.refused(403, "looks", "POST", "/api/shares", obj{"kind": "request", "title": "x", "to": obj{"space": house, "path": "House"}})
	kim.refused(403, "looks", "PUT", "/api/with", obj{"space": house, "path": "House", "people": []obj{{"id": 3, "change": true}}})
	kim.must("POST", "/api/copy", obj{"items": it, "to": obj{"space": "mine", "path": ""}})
	kim.must("POST", "/api/favorites", obj{"space": house, "path": "House/plan.txt", "on": true})
	kim.must("POST", "/api/opened", obj{"space": house, "path": "House/plan.txt"})
	if got := paths(kim.must("GET", "/api/favorites", nil)) + paths(kim.must("GET", "/api/opened", nil)); got != house+":House/plan.txt"+house+":House/plan.txt" {
		t.Error("favorites and opened:", got)
	}

	// ---- who may change it, but it stays Sam's
	do := func(method, addr string, body any, want string) answer {
		t.Helper()
		a := kim.must(method, addr, body)
		if want == "" {
			return a
		}
		got := fmt.Sprint(a.m["path"])
		if a.m["path"] == nil {
			got = fmt.Sprint(a.m["paths"].([]any)[0])
		}
		if got != want {
			t.Errorf("%s %s: %s, wanted %s", method, addr, got, want)
		}
		return a
	}
	do("POST", "/api/folders", obj{"space": garden, "path": "Documents/Garden", "name": "Pictures"}, "Documents/Garden/Pictures")
	do("PUT", "/api/raw?"+at(garden, "Documents/Garden/Pictures/a.txt"), []byte("a"), "Documents/Garden/Pictures/a.txt")
	if got := kim.upload(garden, "Documents/Garden/Pictures", "b.txt", "bee", "ask"); got != "Documents/Garden/Pictures/b.txt" {
		t.Error("uploaded to", got)
	}
	do("POST", "/api/copy", obj{"items": things1("mine", "own.txt"), "to": obj{"space": garden, "path": "Documents/Garden/Pictures"}}, "Documents/Garden/Pictures/own.txt")
	do("POST", "/api/move", obj{"items": things1(garden, "Documents/Garden/Pictures/own.txt"), "to": obj{"space": garden, "path": "Documents/Garden/Pictures"}, "name": "c.txt"}, "Documents/Garden/Pictures/c.txt")
	do("POST", "/api/pages", obj{"space": garden, "dir": "Documents/Garden", "title": "Pots", "text": "Of clay."}, "Documents/Garden/Pots.md")
	do("POST", "/api/pages/move", obj{"space": garden, "path": "Documents/Garden/Pots.md", "title": "Jars"}, "Documents/Garden/Jars.md")
	do("PUT", "/api/page/props", obj{"space": garden, "path": "Documents/Garden/Jars.md", "add": []string{"brown"}}, "")
	do("PUT", "/api/pages/order", obj{"space": garden, "dir": "Documents/Garden", "names": []string{"Jars", "Beds"}}, "")
	do("POST", "/api/tasks", obj{"space": garden, "path": "Documents/Garden/Jars.md", "text": "Wash them"}, "Documents/Garden/Jars.md")
	do("PUT", "/api/tasks", obj{"space": garden, "path": "Documents/Garden/Jars.md", "text": "Wash them", "done": true}, "")
	do("PUT", "/api/tags", obj{"from": "brown", "to": "red"}, "")
	do("PUT", "/api/page", obj{"space": garden, "path": "Documents/Garden.md", "text": "Asters and dahlias.\n\n- [ ] Water them 2027-03-01", "base": pg.m["rev"]}, "")
	if b, _ := os.ReadFile(filepath.Join(h.a.cfg.Files, "sam/Documents/Zebra/Garden/Jars.md")); !strings.Contains(string(b), "red") || !strings.Contains(string(b), "[x] Wash them") {
		t.Errorf("on the disk: %s", b)
	}
	sam.upload("mine", "Documents/Zebra/Garden/Pictures", "a.txt", "aa", "replace")
	v := fmt.Sprint(kim.must("GET", "/api/versions?"+at(garden, "Documents/Garden/Pictures/a.txt"), nil).m["items"].([]any)[0].(map[string]any)["id"])
	kim.must("POST", "/api/versions/"+v+"/restore", nil)
	root := things1(garden, "Documents/Garden.md")
	for _, p := range []string{"Documents/Garden.md", "Documents/Garden"} {
		kim.refused(403, "owner", "POST", "/api/move", obj{"items": things1(garden, p), "to": obj{"space": "mine", "path": ""}})
		kim.refused(403, "owner", "POST", "/api/trash", obj{"items": things1(garden, p)})
		kim.refused(403, "owner", "POST", "/api/pages/trash", obj{"space": garden, "path": p})
		kim.refused(403, "owner", "POST", "/api/pages/move", obj{"space": garden, "path": p, "title": "Mine"})
	}
	kim.refused(403, "owner", "POST", "/api/shares", obj{"kind": "files", "items": root})
	kim.refused(403, "owner", "POST", "/api/shares", obj{"kind": "request", "title": "x", "to": obj{"space": garden, "path": "Documents/Garden"}})
	kim.refused(403, "owner", "PUT", "/api/with", obj{"space": garden, "path": "Documents/Garden.md", "people": []obj{{"id": 3, "change": true}}})
	kim.refused(404, "gone", "POST", "/api/pages", obj{"space": garden, "dir": "Documents", "title": "Beside it", "text": ""})
	sam.refused(400, "question", "PUT", "/api/with", obj{"space": "mine", "path": "Zebra", "people": []obj{{"id": 1, "change": true}}})
	sam.refused(400, "all", "PUT", "/api/with", obj{"space": "mine", "path": "", "people": []obj{{"id": 2, "change": true}}})
	sam.refused(404, "gone", "PUT", "/api/with", obj{"space": "mine", "path": "Zebra", "people": []obj{{"id": 77, "change": true}}})
	sam.refused(404, "gone", "PUT", "/api/with", obj{"space": "mine", "path": "Nothing", "people": []obj{{"id": 2, "change": true}}})
	sam.refused(400, "question", "PUT", "/api/with", obj{"space": "mine", "path": "Zebra"})

	// ---- the trash: what they have thrown away themselves they can bring back
	sam.must("POST", "/api/trash", obj{"items": things1("mine", "Documents/Zebra/Garden/Pictures/b.txt")})
	id := kim.must("POST", "/api/trash", obj{"items": things1(garden, "Documents/Garden/Pictures/c.txt")}).m["ids"].([]any)[0]
	if got := paths(kim.must("GET", "/api/trash", nil)); got != garden+":Documents/Garden/Pictures/c.txt" {
		t.Error("Kim's trash:", got)
	}
	kim.refused(403, "owner", "DELETE", "/api/trash", obj{"ids": []any{id}})
	kim.must("DELETE", "/api/trash", obj{"all": true})
	do("POST", "/api/trash/restore", obj{"ids": []any{id}}, "Documents/Garden/Pictures/c.txt")
	kim.must("POST", "/api/trash", obj{"items": things1(garden, "Documents/Garden/Pictures/c.txt")})
	if got := paths(sam.must("GET", "/api/trash", nil)); strings.Count(got, "mine:Documents/Zebra/Garden/Pictures") != 2 {
		t.Error("Sam's trash:", got)
	}

	// ---- what is said, and who hears of it
	said := kim.must("POST", "/api/comments", obj{"space": garden, "path": "Documents/Garden.md", "text": "Why asters?"}).m
	if n := hears(); n.Topic != "sams-news" || !strings.Contains(n.Click, "/#/page/mine/Documents/Zebra/Garden.md?talk=") {
		t.Error("Sam hears", n)
	}
	sam.must("POST", "/api/comments", obj{"space": "mine", "path": "Documents/Zebra/Garden.md", "text": "They were cheap.", "parent": said["id"]})
	if n := hears(); n.Topic != "kims-news" || !strings.Contains(n.Click, "/#/page/"+garden+"/Documents/Garden.md?talk=") || strings.Contains(fmt.Sprint(n), "Zebra") {
		t.Error("Kim hears", n)
	}
	if got := paths(kim.must("GET", "/api/comments/open", nil)); got != garden+":Documents/Garden.md" {
		t.Error("what is open:", got)
	}
	kim.must("PUT", fmt.Sprintf("/api/comments/%v", said["id"]), obj{"done": true})
	alex.refused(404, "gone", "PUT", fmt.Sprintf("/api/comments/%v", said["id"]), obj{"done": true})
	if a := kim.must("GET", "/api/activity", nil); !strings.Contains(string(a.raw), garden) {
		t.Error("what Kim has done:", string(a.raw))
	}
	if a := string(sam.must("GET", "/api/activity", nil).raw); !strings.Contains(a, `"who":"Kim"`) || strings.Contains(a, `"path":"own.txt"`) {
		t.Error("what others did with what is Sam's:", a)
	}

	// ---- both on the page, which gets another name
	ks, _ := kim.listen(garden, "Documents/Garden.md")
	ss, _ := sam.listen("mine", "Documents/Zebra/Garden.md")
	alexHears := alex.send("GET", ks.at(0), nil)
	if alexHears.status != 410 {
		t.Error("Alex listens:", alexHears.status)
	}
	sam.must("POST", "/api/pages/move", obj{"space": "mine", "path": "Documents/Zebra/Garden.md", "title": "Backyard"})
	if m := ks.next("moved"); m["moved"] != "Documents/Backyard.md" || m["space"] != garden {
		t.Error("Kim is told", m)
	}
	if m := ss.next("moved"); m["moved"] != "Documents/Zebra/Backyard.md" || m["space"] != "mine" {
		t.Error("Sam is told", m)
	}
	if got := paths(kim.must("GET", "/api/pages", nil)); !strings.Contains(got, garden+":Documents/Backyard.md") || !strings.Contains(got, garden+":Documents/Backyard/Beds.md") {
		t.Error("after another name:", got)
	}
	sam.must("POST", "/api/move", obj{"items": things1("mine", "Zebra/House"), "to": obj{"space": "mine", "path": "Zebra"}, "name": "Villa"})
	kim.must("GET", "/api/raw?"+at(house, "Villa/plan.txt"), nil)
	kim.refused(404, "gone", "GET", "/api/raw?"+at(house, "House/plan.txt"), nil)
	if got := paths(kim.must("GET", "/api/favorites", nil)); got != house+":Villa/plan.txt" {
		t.Error("the favorite:", got)
	}

	// ---- thrown away it is gone for them too, and something new in that place isn't theirs to see
	back := sam.must("POST", "/api/trash", obj{"items": things1("mine", "Zebra/Villa")}).m["ids"]
	kim.refused(404, "gone", "GET", "/api/files?"+at(house, "Villa"), nil)
	sam.must("PUT", "/api/raw?folders=1&"+at("mine", "Zebra/Villa/plan.txt"), []byte("quokka"))
	kim.refused(404, "gone", "GET", "/api/raw?"+at(house, "Villa/plan.txt"), nil)
	sam.must("POST", "/api/trash", obj{"items": things1("mine", "Zebra/Villa")})
	sam.must("POST", "/api/trash/restore", obj{"ids": back})
	kim.must("GET", "/api/raw?"+at(house, "Villa/plan.txt"), nil)

	// ---- it ends: by leaving, and by being taken off the list, also in the middle of something
	kim.must("DELETE", "/api/with/"+strings.TrimPrefix(house, "with-"), nil)
	kim.refused(404, "gone", "GET", "/api/raw?"+at(house, "Villa/plan.txt"), nil)
	if w := sam.must("GET", "/api/with", nil); len(w.m["mine"].([]any)) != 1 {
		t.Error("Kim has left:", string(w.raw))
	}
	u := kim.must("POST", "/api/uploads", obj{"space": garden, "path": "Documents/Backyard/Pictures", "name": "late.txt", "size": 4}).m["id"].(string)
	alex.refused(404, "gone", "DELETE", "/api/with/"+strings.TrimPrefix(garden, "with-"), nil)
	sam.must("PUT", "/api/with", obj{"space": "mine", "path": "Documents/Zebra/Backyard.md", "people": []obj{{"id": 3, "change": false}}})
	if m := ks.next("gone"); m["gone"] != "" { // at once, also if Kim does nothing
		t.Error("Kim is told", m)
	}
	kim.refused(404, "gone", "PUT", "/api/uploads/"+u+"?at=0", []byte("late"))
	kim.refused(410, "over", "POST", "/api/live/"+ks.id, obj{"me": ks.me, "v": 0})
	kim.refused(404, "gone", "GET", "/api/page?"+at(garden, "Documents/Backyard.md"), nil)
	kim.refused(404, "gone", "POST", "/api/versions/"+v+"/restore", nil)
	if got := paths(kim.must("GET", "/api/search?q=beds", nil)) + paths(kim.must("GET", "/api/pages", nil)) + paths(kim.must("GET", "/api/favorites", nil)) + paths(kim.must("GET", "/api/trash", nil)) + paths(kim.must("GET", "/api/files?"+at("shared", ""), nil)); got != "" {
		t.Error("Kim still finds", got)
	}
	select {
	case n := <-told: // Alex has no notifications, and nothing else was worth telling
		t.Error("somebody hears", n)
	case <-time.After(100 * time.Millisecond):
	}
}

func paths1(a answer) int { return len(a.m["items"].([]any)) }

// The other doors: programs that open Attic like a disk, assistants, keys; and whose room it takes.
func TestWithByOtherDoors(t *testing.T) {
	h := newHouse(t)
	sam := h.owner("Sam")
	kim, alex := h.guest(sam, "Kim", 0), h.guest(sam, "Alex", 100)
	sam.must("PUT", "/api/raw?folders=1&"+at("mine", "Zebra/House/plan.txt"), []byte("wallpaper"))
	sam.must("PUT", "/api/raw?folders=1&"+at("mine", "Zebra/Look/a.txt"), []byte("aye"))
	sam.must("PUT", "/api/raw?"+at("mine", "Zebra/quokka.txt"), []byte("quokka"))
	sam.must("POST", "/api/folders", obj{"space": "shared", "path": "", "name": "House"})
	house, look := sam.lets("Zebra/House", true, kim), sam.lets("Zebra/Look", false, kim)
	key := kim.script(obj{"may": "change"})
	key.reads = func(q string, a answer) {
		if s := strings.ToLower(string(a.raw)); a.status < 300 && (strings.Contains(s, "zebra") || strings.Contains(s, "quokka")) {
			t.Errorf("%s: %.300s", q, a.raw)
		}
	}
	to := func(p string) []string {
		return []string{"Destination", h.a.cfg.Public.String() + "/dav" + p, "Overwrite", "T"}
	}

	// ---- in Apple's Files, with an app from before there was this
	for ua, n := range map[string]int{"AtticFiles/5 CFNetwork/3896.300.31 Darwin/27.3.0": 1, "Attic/5 CFNetwork/3896.300.31 Darwin/27.3.0": 3, "": 3} {
		if l := kim.must("GET", "/api/files?space=shared", nil, "User-Agent", ua).m["items"].([]any); len(l) != n {
			t.Errorf("%q sees %d things in Shared, not %d: %v", ua, len(l), n, l)
		}
	}
	if l := kim.must("GET", "/api/files?space=shared&with=1", nil, "User-Agent", "AtticFiles/6").m["items"].([]any); len(l) != 3 {
		t.Errorf("the new one: %v", l)
	}

	// ---- like a disk
	if a := key.davIs(207, "PROPFIND", "/Shared/", "", "Depth", "1"); !strings.Contains(string(a.raw), "/dav/Shared/House/<") || !strings.Contains(string(a.raw), "/dav/Shared/House%20%28Sam%29/") && !strings.Contains(string(a.raw), "/dav/Shared/House%20(Sam)/") {
		t.Errorf("among the shared ones: %s", a.raw)
	}
	if a := key.davIs(207, "PROPFIND", "/Shared/House%20(Sam)/", "", "Depth", "1"); !strings.Contains(string(a.raw), "plan.txt") {
		t.Errorf("in the house: %s", a.raw)
	}
	if a := key.davIs(200, "GET", "/Shared/House%20(Sam)/plan.txt", ""); string(a.raw) != "wallpaper" {
		t.Error(string(a.raw))
	}
	key.davIs(201, "PUT", "/Shared/House%20(Sam)/new.txt", "new")
	key.davIs(201, "MKCOL", "/Shared/House%20(Sam)/Sub", "")
	key.davIs(201, "MOVE", "/Shared/House%20(Sam)/new.txt", "", to("/Shared/House%20(Sam)/Sub/new2.txt")...)
	key.davIs(201, "COPY", "/Shared/Look%20(Sam)/a.txt", "", to("/My%20files/a.txt")...)
	key.davIs(204, "DELETE", "/Shared/House%20(Sam)/Sub/new2.txt", "")
	for _, x := range []string{"/Shared/House%20(Sam)", "/Shared/Look%20(Sam)", "/Shared/Look%20(Sam)/a.txt"} {
		if a := key.dav("DELETE", x, ""); a.status != 403 {
			t.Errorf("deleted %s: %d", x, a.status)
		}
		if a := key.dav("MOVE", x, "", to("/My%20files/taken")...); a.status != 403 {
			t.Errorf("took %s: %d", x, a.status)
		}
	}
	key.davIs(403, "PUT", "/Shared/Look%20(Sam)/a.txt", "changed")
	if a := key.dav("PUT", "/Shared/Look%20(Sam)/new.txt", "new"); a.status != 403 {
		t.Error("wrote where one may only look:", a.status)
	}
	key.davIs(403, "COPY", "/My%20files/a.txt", "", to("/Shared/Look%20(Sam)/b.txt")...)
	for _, x := range []string{"/Shared/House%20(Sam)/../quokka.txt", "/Shared/House%20(Sam)/..%2fquokka.txt", "/Shared/Zebra", "/House", "/" + house + "/House", "/Shared/House%20(Kim)"} {
		if a := key.dav("GET", x, ""); a.status == 200 { // (the first one is sent elsewhere, where nothing is either)
			t.Errorf("%s: %s", x, a.raw)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(h.a.cfg.Files, "sam/Zebra/Look/a.txt")); string(b) != "aye" {
		t.Errorf("it is %q now", b)
	}

	// ---- a key for a folder in it, until it isn't shared any more
	only := kim.script(obj{"may": "change", "in": obj{"space": house, "path": "House/Sub"}})
	only.davIs(201, "PUT", "/x.txt", "x")
	only.must("GET", "/api/raw?"+at(house, "House/Sub/x.txt"), nil)
	only.refused(404, "gone", "GET", "/api/raw?"+at(house, "House/plan.txt"), nil)
	if a := kim.must("GET", "/api/keys", nil); !strings.Contains(string(a.raw), `"path":"House/Sub","seen":`) || !strings.Contains(string(a.raw), `"space":"`+house+`"`) {
		t.Error("the list of keys:", string(a.raw))
	}

	// ---- assistants
	tool := func(name string, in obj) string {
		a := key.must("POST", "/mcp", obj{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": obj{"name": name, "arguments": in}})
		return string(a.raw)
	}
	for _, x := range []struct {
		name string
		in   obj
		want string
	}{
		{"list_folder", obj{"space": "shared"}, look + ": Look/: from Sam, only to look at"},
		{"list_folder", obj{"space": house, "path": "House"}, "plan.txt"},
		{"search", obj{"query": "plan"}, house + ": House/plan.txt"},
		{"read_file", obj{"space": look, "path": "Look/a.txt"}, "aye"},
		{"write_file", obj{"space": look, "path": "Look/b.txt", "text": "x"}, "not change it"},
		{"write_file", obj{"space": house, "path": "House/b.txt", "text": "x"}, "Written"},
		{"trash", obj{"space": house, "paths": []string{"House"}}, "Only the person it belongs to"},
		{"read_file", obj{"space": house, "path": "quokka.txt"}, "isn't there"},
	} {
		if got := tool(x.name, x.in); !strings.Contains(got, x.want) {
			t.Errorf("%s %v: %s", x.name, x.in, got)
		}
	}

	// ---- what one puts into it takes the room of whoever it belongs to
	alex.must("PUT", "/api/raw?folders=1&"+at("mine", "Small/a.txt"), []byte("a"))
	small := alex.lets("Small", true, kim)
	kim.refused(507, "quota", "PUT", "/api/raw?"+at(small, "Small/b.txt"), []byte(strings.Repeat("b", 200)))
	kim.refused(507, "quota", "POST", "/api/uploads", obj{"space": small, "path": "Small", "name": "b.txt", "size": 200})
	alex.must("PUT", "/api/raw?"+at("mine", "Small/full.txt"), []byte(strings.Repeat("c", 90)))
	kim.must("PUT", "/api/raw?"+at("mine", "b.txt"), []byte(strings.Repeat("b", 200)))
	kim.refused(507, "quota", "POST", "/api/copy", obj{"items": things1("mine", "b.txt"), "to": obj{"space": small, "path": "Small"}})

	// ---- a link of Kim's doesn't lead into what is Sam's, and what goes elsewhere isn't shared there
	_, link := kim.share(obj{"kind": "files", "items": things1("mine", "b.txt")})
	kim.must("POST", "/api/move", obj{"items": things1("mine", "b.txt"), "to": obj{"space": house, "path": "House"}})
	a := h.browser().send("POST", "/api/s/"+link, obj{})
	if items, _ := a.m["items"].([]any); len(items) != 0 {
		t.Error("the link leads to", string(a.raw))
	}
	both := sam.lets("Zebra/House/Sub", false, alex)
	kim.must("POST", "/api/move", obj{"items": things1(house, "House/Sub"), "to": obj{"space": "mine", "path": ""}})
	alex.refused(404, "gone", "GET", "/api/files?"+at(both, "Sub"), nil)
	if w := sam.must("GET", "/api/with", nil); strings.Contains(string(w.raw), "Sub") {
		t.Error("Sam still shares it:", string(w.raw))
	}
	sam.must("POST", "/api/move", obj{"items": things1("mine", "Zebra/Look"), "to": obj{"space": "shared", "path": ""}})
	kim.refused(404, "gone", "GET", "/api/files?"+at(look, "Look"), nil)

	// ---- and when Sam's account ends, so does it
	alex.must("GET", "/api/me", nil)
	sam.must("PUT", fmt.Sprintf("/api/people/%d", kim.number()), obj{"role": "owner"})
	kim.count += 10
	kim.signIn()
	kim.must("DELETE", "/api/people/1", nil)
	kim.refused(404, "gone", "GET", "/api/files?"+at(house, "House"), nil)
	if a := key.dav("GET", "/Shared/House%20(Sam)/plan.txt", ""); a.status == 200 {
		t.Error("still there")
	}
}

// Two that hold the same thing: the one with more rights counts, and what is in another one is shown there.
func TestWithInEachOther(t *testing.T) {
	h := newHouse(t)
	sam := h.owner("Sam")
	kim := h.guest(sam, "Kim", 0)
	sam.must("POST", "/api/pages", obj{"space": "mine", "dir": "Documents", "title": "Work", "text": ""})
	sam.must("POST", "/api/pages", obj{"space": "mine", "dir": "Documents/Work", "title": "House", "text": "Roof."})
	sam.must("POST", "/api/pages", obj{"space": "mine", "dir": "Documents/Work/House", "title": "Cellar", "text": "Damp."})
	work, house := sam.lets("Documents/Work.md", false, kim), sam.lets("Documents/Work/House.md", true, kim)
	got := paths(kim.must("GET", "/api/pages", nil))
	for _, w := range []string{work + ":Documents/Work.md", house + ":Documents/House.md", house + ":Documents/House/Cellar.md"} {
		if !strings.Contains(got+" ", w+" ") {
			t.Errorf("no %s in %s", w, got)
		}
	}
	if got := paths(kim.must("GET", "/api/inside?q=damp", nil)); got != house+":Documents/House/Cellar.md" {
		t.Error("found as", got)
	}
	// by the way of the other one it is the same page, and may be changed as well
	kim.must("PUT", "/api/raw?how=replace&"+at(work, "Documents/Work/House/Cellar.md"), []byte("Dry."))
	kim.refused(403, "looks", "PUT", "/api/raw?how=replace&"+at(work, "Documents/Work.md"), []byte("x"))
	kim.refused(403, "owner", "POST", "/api/trash", obj{"items": things1(work, "Documents/Work/House.md")})
	sam.lets("Documents/Work.md", true, kim)
	got = paths(kim.must("GET", "/api/pages", nil))
	if strings.Contains(got, house) || !strings.Contains(got, work+":Documents/Work/House/Cellar.md") {
		t.Error("now all of it is in the larger one:", got)
	}
	// Sam can use the name Kim calls it by, from a link Kim has sent
	if p := sam.must("GET", "/api/page?"+at(work, "Documents/Work/House.md"), nil); p.m["text"] != "Roof." || p.m["mine"] != "Documents/Work/House.md" || p.m["by"] != nil {
		t.Error(p.m)
	}
	if p := sam.must("POST", "/api/folders", obj{"space": work, "path": "Documents/Work", "name": "New"}).m["path"]; p != "Documents/Work/New" {
		t.Error(p)
	}
	if l := sam.must("GET", "/api/files?"+at(work, "Documents/Work/New"), nil).m; l["mine"] != "Documents/Work/New" || l["by"] != nil {
		t.Error("Sam's own, by Kim's name:", l)
	}
	if l := kim.must("GET", "/api/files?"+at(work, "Documents/Work"), nil).m; l["mine"] != nil {
		t.Error("Kim is told where it really is:", l)
	}
	// what somebody does with a key, and from where, is their own business, unless one looks after the server
	kim.must("PUT", "/api/raw?folders=1&"+at("mine", "Den/a.txt"), []byte("a"))
	den := kim.lets("Den", true, sam)
	sam.script(obj{"may": "change"}).must("PUT", "/api/raw?"+at(den, "Den/b.txt"), []byte("b"))
	n := 0
	for _, x := range kim.must("GET", "/api/activity", nil).m["items"].([]any) {
		if x := x.(obj); x["who"] == "Sam" {
			if n++; x["ip"] != "" || x["via"] != "" || x["path"] != "Den/b.txt" {
				t.Error("Kim hears of Sam:", x)
			}
		}
	}
	if n != 1 {
		t.Error("what Sam did at Kim's:", n)
	}
}
