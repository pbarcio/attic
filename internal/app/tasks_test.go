package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// todo is what is on the list, as "space page number: text (due)".
func (b *browser) todo(more string) string {
	b.h.t.Helper()
	b.h.a.readPages()
	var out []string
	for _, x := range b.must("GET", "/api/tasks"+more, nil).m["items"].([]any) {
		m := x.(map[string]any)
		s := fmt.Sprintf("%s %s %v: %s", m["space"], strings.TrimSuffix(strings.TrimPrefix(m["path"].(string), "Documents/"), ".md"), m["n"], m["text"])
		if m["due"] != nil {
			s += fmt.Sprintf(" (%s)", m["due"])
		}
		out = append(out, s)
	}
	return strings.Join(out, "\n")
}

func TestTasks(t *testing.T) {
	h := newHouse(t)
	sam := h.owner("Sam")
	alex := h.guest(sam, "Alex", 0)
	type m = map[string]any
	put := func(b *browser, space, p, text string) {
		t.Helper()
		b.put(space, p, []byte(text))
		h.at = h.at.Add(time.Second)
	}
	put(sam, "mine", "Documents/House.md", "# Spring\n- [ ] Sow\n- [x] Dig\n- [ ] Pay the gardener 2027-03-01\n")
	put(sam, "mine", "Documents/Templates/Trip.md", "- [ ] Passport\n")
	put(sam, "mine", "Code/README.md", "- [ ] Tests\n")
	put(sam, "shared", "Documents/Party.md", "- [ ] Cake 2027-01-10\n- [ ]\n- [ ] Music\n")
	put(alex, "mine", "Documents/Alex.md", "- [ ] Secret plan\n")
	want := "shared Party 0: Cake 2027-01-10 (2027-01-10)\nmine House 2: Pay the gardener 2027-03-01 (2027-03-01)\n"
	if got := sam.todo(""); got != want+"shared Party 2: Music\nmine House 0: Sow" && got != want+"mine House 0: Sow\nshared Party 2: Music" {
		t.Error(got)
	}
	if got := alex.todo(""); !strings.Contains(got, "Secret plan") || strings.Contains(got, "Sow") || !strings.Contains(got, "Music") {
		t.Error(got)
	}
	if got := sam.todo("?before=2027-01-11"); got != "shared Party 0: Cake 2027-01-10 (2027-01-10)" {
		t.Error(got)
	}
	sam.refused(400, "question", "GET", "/api/tasks?before=soon", nil)
	for _, x := range sam.must("GET", "/api/tasks", nil).m["pages"].([]any) {
		if p := x.(m); p["path"] == "Documents/House.md" && (p["open"] != 2.0 || p["all"] != 3.0) || p["path"] == "Documents/Party.md" && (p["open"] != 2.0 || p["all"] != 2.0) {
			t.Error(p)
		}
	}

	// ticked here, it is ticked in the page, and nothing else has changed
	read := func(p string) string {
		b, _ := os.ReadFile(filepath.Join(h.dir, "files", p))
		return string(b)
	}
	sam.must("PUT", "/api/tasks", m{"space": "mine", "path": "Documents/House.md", "n": 0, "text": "Sow", "done": true})
	if s := read("sam/Documents/House.md"); s != "# Spring\n- [x] Sow\n- [x] Dig\n- [ ] Pay the gardener 2027-03-01\n" {
		t.Error(s)
	}
	if got := sam.todo(""); strings.Contains(got, "Sow") {
		t.Error(got)
	}
	sam.must("PUT", "/api/tasks", m{"space": "mine", "path": "Documents/House.md", "text": "Sow", "done": false}) // and back
	if got := sam.todo(""); !strings.Contains(got, "mine House 0: Sow") {
		t.Error(got)
	}
	sam.refused(409, "taskgone", "PUT", "/api/tasks", m{"space": "mine", "path": "Documents/House.md", "n": 0, "text": "Reap", "done": true})
	sam.refused(404, "gone", "PUT", "/api/tasks", m{"space": "mine", "path": "Documents/Alex.md", "n": 0, "text": "Secret plan", "done": true})
	sam.refused(400, "folder", "PUT", "/api/tasks", m{"space": "mine", "path": "Code", "n": 0, "text": "x", "done": true})
	alex.must("PUT", "/api/tasks", m{"space": "shared", "path": "Documents/Party.md", "n": 2, "text": "Music", "done": true})

	// something new
	made := sam.must("POST", "/api/tasks", m{"space": "mine", "text": "  Call\nthe plumber ", "due": "2027-02-02"}).m
	if made["path"] != "Documents/To do.md" || made["n"] != 0.0 || read("sam/Documents/To do.md") != "- [ ] Call the plumber 2027-02-02\n" {
		t.Error(made, read("sam/Documents/To do.md"))
	}
	if made := sam.must("POST", "/api/tasks", m{"space": "mine", "text": "Buy tape"}).m; made["n"] != 1.0 {
		t.Error(made)
	}
	if made := sam.must("POST", "/api/tasks", m{"space": "mine", "path": "Documents/House.md", "text": "Rest"}).m; made["n"] != 3.0 {
		t.Error(made)
	}
	for _, q := range []m{{"space": "mine", "text": " "}, {"space": "mine", "text": "", "due": "2027-01-01"}, {"space": "mine", "text": "x", "due": "tomorrow"}} {
		sam.refused(400, "question", "POST", "/api/tasks", q)
	}
	sam.refused(400, "long", "POST", "/api/tasks", m{"space": "mine", "text": strings.Repeat("x", 3000)})
	sam.refused(400, "nopage", "POST", "/api/tasks", m{"space": "mine", "path": "Code/x.txt", "text": "x"})
	sam.refused(404, "gone", "POST", "/api/tasks", m{"space": "mine", "path": "Documents/Nothing.md", "text": "x"})

	// a page in the trash has nothing to do any more, and one that moved takes it along
	sam.must("POST", "/api/move", m{"items": []any{m{"space": "mine", "path": "Documents/House.md"}}, "to": m{"space": "mine", "path": "Documents"}, "name": "Home.md"})
	if got := sam.todo(""); !strings.Contains(got, "mine Home 3: Rest") || strings.Contains(got, "House") {
		t.Error(got)
	}
	sam.must("POST", "/api/trash", m{"items": []any{m{"space": "mine", "path": "Documents/Home.md"}}})
	if got := sam.todo(""); strings.Contains(got, "Rest") {
		t.Error(got)
	}

	// an assistant
	key := sam.script(m{"may": "change"})
	if s, ok := key.tool("new_task", m{"text": "Water the tree", "due": "2027-01-05"}); !ok || !strings.Contains(s, "To do.md") {
		t.Error(s)
	}
	if s, ok := key.tool("list_tasks", m{"until": "2027-01-05"}); !ok || !strings.Contains(s, "- Water the tree 2027-01-05") || strings.Contains(s, "plumber") {
		t.Error(s)
	}
	if s, ok := key.tool("tick_task", m{"space": "mine", "path": "Documents/To do.md", "text": "Water the tree 2027-01-05", "done": true}); !ok {
		t.Error(s)
	}
	if s, _ := key.tool("list_tasks", m{}); strings.Contains(s, "Water") || !strings.Contains(s, "- Buy tape") {
		t.Error(s)
	}
}
