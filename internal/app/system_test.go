package app

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestSystem(t *testing.T) {
	h := newHouse(t)
	sam := h.owner("Sam")
	alex := h.guest(sam, "Alex", 0)
	alex.refused(403, "owner", "GET", "/api/system", nil)
	sam.upload("mine", "", "a.txt", "hello", "ask")
	s := sam.must("GET", "/api/system", nil).m
	if s["files"] != 1.0 || s["bytes"] != 5.0 || s["proxy"] != nil || s["mute"] != nil {
		t.Errorf("%v", s)
	}
	// a proxy nobody has told us about
	h.a.cfg.Proxies = nil
	if s := sam.must("GET", "/api/system", nil, "X-Forwarded-For", "203.0.113.9").m; s["proxy"] == nil || s["home"] != false {
		t.Errorf("an unknown proxy: %v", s)
	}
	if s := sam.must("GET", "/api/system", nil, "X-Forwarded-Proto", "https").m; s["mute"] != true {
		t.Errorf("a proxy that says nothing: %v", s)
	}
	// a copy every day, seven of them, and whole ones
	for range 10 {
		if err := h.a.copyDB(); err != nil {
			t.Fatal(err)
		}
		h.a.copyDB()
		h.at = h.at.Add(24 * time.Hour)
	}
	all := h.a.copies()
	if len(all) != copiesKept {
		t.Fatalf("copies: %v", all)
	}
	file := filepath.Join(h.a.cfg.Data, "copies", all[6])
	if st, _ := os.Stat(file); st.Mode().Perm() != 0o600 {
		t.Error("others can read the copy")
	}
	d, err := sql.Open("sqlite", file)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	var name, whole string
	if d.QueryRow("SELECT name FROM people ORDER BY id LIMIT 1").Scan(&name); name != "Sam" {
		t.Errorf("in the copy there is %q", name)
	}
	if d.QueryRow("PRAGMA integrity_check").Scan(&whole); whole != "ok" {
		t.Error(whole)
	}
}

// Somebody signs in where nobody has before: whoever it is about hears of it, and only then.
func TestNewDevice(t *testing.T) {
	got := make(chan news, 9)
	ntfy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var n news
		json.NewDecoder(r.Body).Decode(&n)
		got <- n
	}))
	defer ntfy.Close()
	h := newHouse(t, func(c *Config) { c.Ntfy = ntfy.URL })
	sam := h.owner("Sam")
	sam.must("PUT", "/api/notify", map[string]any{"topic": "sams-news"})
	<-got
	next := func() string {
		select {
		case n := <-got:
			return n.Title
		case <-time.After(300 * time.Millisecond):
			return ""
		}
	}
	sam.must("POST", "/api/signout", nil)
	sam.signIn()
	if n := next(); n != "" {
		t.Errorf("the same browser again: %s", n)
	}
	sam.c.Jar, _ = cookiejar.New(nil) // the same passkey in another browser
	sam.signIn()
	if n := next(); n != "Signed in on a new device" {
		t.Errorf("another browser: %q", n)
	}
	sam.script(map[string]any{"may": "look"})
	if n := next(); n != "A new key for an app" {
		t.Errorf("a key: %q", n)
	}
}

var helpLink = regexp.MustCompile(`\]\(([a-z]+)\.md(?:#([^)]+))?\)|\]\(#([^)]+)\)`)

// The help leads where it says, also the links to it from the website, and knows all settings.
func TestHelp(t *testing.T) {
	texts, heads := map[string]string{}, map[string]bool{}
	files, _ := filepath.Glob("../../web/help/*.md")
	for _, f := range files {
		b, _ := os.ReadFile(f)
		name := strings.TrimSuffix(filepath.Base(f), ".md")
		texts[name] = string(b)
		for _, l := range strings.Split(string(b), "\n") {
			if h, ok := strings.CutPrefix(strings.TrimLeft(l, "#"), " "); ok && strings.HasPrefix(l, "#") {
				heads[name+"#"+strings.ReplaceAll(h, " ", "-")] = true
			}
		}
		if !strings.HasPrefix(string(b), "# ") {
			t.Errorf("%s has no title", f)
		}
	}
	for _, g := range opGroups { // the website makes these out of the reference
		for _, o := range g.ops {
			heads["reference#"+o.id] = true
		}
	}
	for _, x := range tools {
		heads["mcp#"+x.name] = true
	}
	for name, text := range texts {
		for _, l := range helpLink.FindAllStringSubmatch(text, -1) {
			to, at := l[1], l[2]
			if to == "" {
				to, at = name, l[3]
			}
			if texts[to] == "" || (at != "" && !heads[to+"#"+at]) {
				t.Errorf("%s: %s leads nowhere", name, l[0])
			}
		}
		if name != "start" && !strings.Contains(texts["start"], "("+name+".md)") {
			t.Errorf("nothing on the first page leads to %s", name)
		}
	}
	web, _ := filepath.Glob("../../web/*.js")
	for _, f := range web {
		b, _ := os.ReadFile(f)
		for _, l := range regexp.MustCompile(`to\('help', '([a-z]+)'(?:, '([^']+)')?\)|#/help/([a-z]+)`).FindAllStringSubmatch(string(b), -1) {
			if to := l[1] + l[3]; texts[to] == "" || (l[2] != "" && !heads[to+"#"+l[2]]) {
				t.Errorf("%s: %s leads nowhere", f, l[0])
			}
		}
	}
	b, _ := os.ReadFile("config.go")
	for _, s := range regexp.MustCompile(`(?:env|address|ranges)\("([A-Z_]+)"`).FindAllStringSubmatch(string(b), -1) {
		if !strings.Contains(texts["running"], "`"+s[1]+"`") {
			t.Errorf("the help doesn't know the setting %s", s[1])
		}
	}
}

// The app says things in the words of the website. WRITE=1 go test -run TestWordsOfTheApp writes them down anew.
func TestWordsOfTheApp(t *testing.T) {
	js, err := os.ReadFile("../../web/lib.js")
	if err != nil {
		t.Fatal(err)
	}
	_, block, _ := strings.Cut(string(js), "const WORDS = {")
	block, _, _ = strings.Cut(block, "\n};")
	words := map[string]string{}
	for _, m := range regexp.MustCompile(`(\w+): '((?:[^'\\]|\\.)*)'`).FindAllStringSubmatch(block, -1) {
		words[m[1]] = strings.ReplaceAll(m[2], `\\`, `\`)
	}
	var b strings.Builder
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	e.SetIndent("", " ")
	e.Encode(words)
	const file = "../../ios/Shared/Words.json"
	if os.Getenv("WRITE") != "" {
		os.WriteFile(file, []byte(b.String()), 0o644)
	}
	if is, _ := os.ReadFile(file); string(is) != b.String() || len(words) < 50 {
		t.Errorf("%s is old; write it with WRITE=1", file)
	}
}
