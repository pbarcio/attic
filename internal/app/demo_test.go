package app

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDemo(t *testing.T) {
	h := newHouse(t, func(c *Config) { c.Demo = true; c.Servers = "off" })
	h.browser().refused(403, "demo", "POST", "/api/setup", map[string]any{"code": "x", "name": "Eve"})
	one, two := h.browser(), h.browser()
	one.must("POST", "/api/demo", nil)
	two.must("POST", "/api/demo", nil)
	if n := len(one.must("GET", "/api/files?space=mine&path=Photos/Lake%202026", nil).m["items"].([]any)); n != 5 {
		t.Errorf("%d pictures", n)
	}
	if n := one.tree(); !strings.Contains(n, "Documents/House/Garden/Watering.md") || !strings.Contains(n, "shared:Documents/Holiday/Packing list.md") {
		t.Error(n)
	}
	// they don't meet, not in Shared either
	one.upload("shared", "", "hello.txt", "from one", "ask")
	two.refused(404, "gone", "GET", "/api/raw?space=shared&path=hello.txt", nil)
	if s := string(two.must("GET", "/api/search?q=hello", nil).raw); strings.Contains(s, "hello.txt") {
		t.Error("two finds what one has")
	}
	if s := string(one.must("GET", "/api/search?q=hello", nil).raw); !strings.Contains(s, `"space":"shared"`) {
		t.Error(s)
	}
	// both folders are only so large
	one.refused(507, "quota", "POST", "/api/uploads", map[string]any{"space": "shared", "path": "", "name": "x", "size": demoRoom, "time": 1})
	// what leads out, or in, isn't for the demo; the passkey is never asked for
	for _, rt := range routes {
		if rt.real && rt.who == person {
			one.refused(403, "demo", rt.method, strings.ReplaceAll(rt.path, "{id}", "1"), map[string]any{})
		}
	}
	one.refused(403, "owner", "GET", "/api/people", nil)
	one.must("DELETE", "/api/trash", map[string]any{"all": true})
	// a link opens for whoever is at the same place
	_, tok := one.share(obj{"kind": "files", "items": []obj{{"space": "mine", "path": "House"}}, "title": "House"})
	h.browser().must("POST", "/api/s/"+tok, obj{})
	h.a.cfg.Proxies, _ = ranges("X", "")
	if _, err := h.a.db.Exec("UPDATE sessions SET ip = '203.0.113.7'"); err != nil {
		t.Fatal(err)
	}
	h.browser().refused(403, "demolink", "POST", "/api/s/"+tok, obj{})
	// after three hours all of it is gone, and only that
	h.at = h.at.Add(2 * time.Hour)
	late := h.browser()
	late.must("POST", "/api/demo", nil)
	os.WriteFile(filepath.Join(h.dir, "files/somebody.txt"), []byte("x"), 0o644)
	h.at = h.at.Add(90 * time.Minute)
	h.a.demoTidy()
	one.refused(401, "signin", "GET", "/api/me", nil)
	late.must("GET", "/api/files?space=shared&path=", nil)
	left, _ := os.ReadDir(filepath.Join(h.dir, "files"))
	if len(left) != 3 { // the late one's two, and what isn't the demo's
		t.Errorf("%v", left)
	}
	var n int
	for _, table := range []string{"files", "pages", "share_items", "activity"} {
		if h.a.db.QueryRow("SELECT count(DISTINCT space) FROM " + table + " WHERE space <> ''").Scan(&n); n > 2 {
			t.Errorf("%s still has something", table)
		}
	}
	// not more than some from one address
	last := answer{}
	for range 15 {
		last = h.browser().send("POST", "/api/demo", nil)
	}
	if last.status != http.StatusTooManyRequests {
		t.Errorf("%d %s", last.status, last.raw)
	}
}

// The demo deletes things. So it doesn't start where somebody lives, and nobody else can start one.
func TestDemoStaysAway(t *testing.T) {
	h := newHouse(t)
	h.browser().refused(404, "gone", "POST", "/api/demo", nil)
	sam := h.owner("Guest-abc") // even with a name like that
	sam.upload("mine", "", "a.txt", "x", "ask")
	h.at = h.at.Add(100 * time.Hour)
	h.a.demoTidy()
	if _, err := os.Stat(filepath.Join(h.dir, "files/guest-abc/a.txt")); err != nil {
		t.Error(err)
	}
	h.a.cfg.Demo = true
	if err := h.a.demoReady(); err == nil {
		t.Error("a demo where somebody lives")
	}
	h2 := newHouse(t)
	h2.a.cfg.Demo = true
	os.WriteFile(filepath.Join(h2.dir, "files/a.txt"), []byte("x"), 0o644)
	if err := h2.a.demoReady(); err == nil {
		t.Error("a demo where files are")
	}
	os.Remove(filepath.Join(h2.dir, "files/a.txt"))
	if err := h2.a.demoReady(); err != nil {
		t.Error(err)
	}
	h2.a.cfg.Demo = false // it becomes a real one, and can't go back
	h2.a.demoReady()
	h2.owner("Guest")
	h2.a.cfg.Demo = true
	if err := h2.a.demoReady(); err == nil {
		t.Error("a real one became a demo again")
	}
	for _, key := range []string{"sam", "Shared", "..", "", "Shared-sam"} {
		if h2.a.disk.Erase(key, demoGuest) == nil {
			t.Errorf("deleted %q", key)
		}
	}
	if h2.a.disk.Erase("sam", "") == nil {
		t.Error("deleted without a mark")
	}
}
