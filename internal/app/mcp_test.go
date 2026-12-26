package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func (s *script) tool(name string, in map[string]any) (string, bool) {
	s.h.t.Helper()
	a := s.must("POST", "/mcp", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": name, "arguments": in}})
	r, ok := a.m["result"].(map[string]any)
	if !ok {
		return string(a.raw), false
	}
	c := r["content"].([]any)[0].(map[string]any)
	if c["type"] != "text" {
		return c["type"].(string), r["isError"] != true
	}
	return c["text"].(string), r["isError"] != true
}

func TestMCP(t *testing.T) {
	h := newHouse(t)
	sam := h.owner("Sam")
	sam.upload("mine", "", "secret.txt", "secret", "ask")
	sam.upload("mine", "", "blob.bin", "a\x00b", "ask")
	type m = map[string]any
	h.browser().refused(401, "signin", "POST", "/mcp", m{"jsonrpc": "2.0", "id": 1, "method": "initialize"})
	share, look := sam.script(m{"may": "share", "name": "Claude"}), sam.script(m{"may": "look"})
	hello := share.must("POST", "/mcp", m{"jsonrpc": "2.0", "id": "x", "method": "initialize", "params": m{"protocolVersion": "2025-06-18"}})
	if r := hello.m["result"].(m); hello.m["id"] != "x" || r["protocolVersion"] != "2025-06-18" {
		t.Errorf("hello: %s", hello.raw)
	}
	if a := share.send("POST", "/mcp", m{"jsonrpc": "2.0", "method": "notifications/initialized"}, share.with(nil)...); a.status != 202 || len(a.raw) != 0 {
		t.Errorf("a notification: %d %s", a.status, a.raw)
	}
	count := func(s *script) int {
		return len(s.must("POST", "/mcp", m{"jsonrpc": "2.0", "id": 1, "method": "tools/list"}).m["result"].(m)["tools"].([]any))
	}
	if count(share) != len(tools) || count(look) != 7 {
		t.Errorf("tools: %d and %d", count(share), count(look))
	}
	is := func(s *script, good bool, want, name string, in m) {
		t.Helper()
		if got, ok := s.tool(name, in); ok != good || !strings.Contains(got, want) {
			t.Errorf("%s %v: %v %s", name, in, ok, got)
		}
	}
	mine := func(more m) m { more["space"] = "mine"; return more }
	is(share, true, "Documents/Bread.md", "new_page", mine(m{"folder": "Documents", "title": "Bread", "text": "Flour, water."}))
	is(share, true, "Documents/Bread/Rye.md", "new_page", mine(m{"folder": "Documents/Bread.md", "title": "Rye", "text": "Rye flour."}))
	is(share, false, "isn't there", "new_page", mine(m{"folder": "Documents/Nothing", "title": "x", "text": "x"}))
	is(share, false, "Documents", "new_page", mine(m{"folder": "", "title": "x", "text": "x"}))
	is(share, true, "Saved", "edit_page", mine(m{"path": "Documents/Bread.md", "old": "water", "new": "water, salt"}))
	is(share, false, "2 times", "edit_page", mine(m{"path": "Documents/Bread.md", "old": "a", "new": "x"}))
	is(share, true, "Flour, water, salt.", "read_page", mine(m{"path": "Documents/Bread.md"}))
	is(share, false, "changed the page", "write_page", mine(m{"path": "Documents/Bread.md", "text": "x", "rev": "old"}))
	is(share, true, "Rye.md", "list_pages", m{})
	is(share, true, "Nobody", "read_comments", mine(m{"path": "Documents/Bread.md"}))
	is(share, false, "aren't on the page", "comment", mine(m{"path": "Documents/Bread.md", "text": "How much?", "quote": "sugar"}))
	is(share, true, "number 1", "comment", mine(m{"path": "Documents/Bread.md", "text": "How much?", "quote": "water, salt"}))
	is(share, true, "number 2", "comment", mine(m{"path": "Documents/Bread.md", "text": "10 g", "reply_to": 1, "done": true}))
	is(share, true, "1, about “water, salt”, done", "read_comments", mine(m{"path": "Documents/Bread.md"}))
	is(share, true, "Its tags: food, rye", "set_properties", mine(m{"path": "Documents/Bread.md", "add_tags": []string{"food", "#rye"}, "properties": m{"status": "open", "minutes": 90}}))
	is(share, true, "Bread.md  #food  #rye  minutes: 90  status: open", "list_pages", m{"tag": "#Food"})
	is(share, true, "No page", "list_pages", m{"tag": "drink"})
	is(share, true, "Bread.md", "search", m{"query": "tag:rye status:open"})
	is(share, true, "Nothing", "search", m{"query": "-tag:rye status:open"})
	is(share, true, "food\"", "set_properties", mine(m{"path": "Documents/Bread.md", "properties": m{"was": "food"}}))
	is(share, true, "Its tags: . Its properties: {}", "set_properties", mine(m{"path": "Documents/Bread.md", "remove_tags": []string{"food", "rye"}, "properties": m{"status": nil, "minutes": nil, "was": nil}}))
	is(look, false, "no tool", "comment", mine(m{"path": "Documents/Bread.md", "text": "x"}))
	is(share, true, "secret.txt (6 B", "list_folder", mine(m{}))
	is(share, true, "secret.txt", "search", m{"query": "secr"})
	is(share, true, "secret", "read_file", mine(m{"path": "secret.txt"}))
	is(share, true, "isn't a text", "read_file", mine(m{"path": "blob.bin"}))
	is(share, false, "name doesn't work", "read_file", mine(m{"path": "../alex/x"}))
	is(share, false, "isn't there", "read_file", mine(m{"path": "nothing.txt"}))
	is(share, true, "Written", "write_file", mine(m{"path": "note.txt", "text": "one"}))
	is(share, false, "already", "write_file", mine(m{"path": "note.txt", "text": "two"}))
	is(share, true, "Written", "write_file", mine(m{"path": "note.txt", "text": "two", "replace": true}))
	is(share, true, "Notes", "new_folder", mine(m{"name": "Notes"}))
	is(share, true, "mine: Notes/n.txt", "move", mine(m{"path": "note.txt", "to_space": "mine", "to_folder": "Notes", "name": "n.txt"}))
	is(share, true, "/s/", "share", mine(m{"paths": []string{"Notes"}}))
	is(share, true, "trash", "trash", mine(m{"paths": []string{"Notes"}}))
	is(look, false, "no tool", "trash", mine(m{"paths": []string{"secret.txt"}}))
	is(look, false, "no tool", "servers", m{})

	// right after Sam wrote, Claude writes: what Sam wrote is a version
	p := sam.must("GET", "/api/page?space=mine&path=Documents/Bread.md", nil).m
	sam.must("PUT", "/api/page", m{"space": "mine", "path": "Documents/Bread.md", "text": "By Sam.", "base": p["rev"]})
	is(share, true, "Saved", "edit_page", mine(m{"path": "Documents/Bread.md", "old": "By Sam", "new": "By Claude"}))
	v := sam.must("GET", "/api/versions?space=mine&path=Documents/Bread.md", nil).m["items"].([]any)
	id := v[0].(m)["id"].(string)
	if a := sam.must("GET", "/api/versions/"+id, nil); string(a.raw) != "By Sam." {
		t.Errorf("before Claude there was %s (%v)", a.raw, v)
	}
	sam.refused(409, "changed", "PUT", "/api/page", m{"space": "mine", "path": "Documents/Bread.md", "text": "x", "base": "old"})

	// a key for one folder can't get out of it with a tool either
	sam.must("POST", "/api/folders", m{"space": "mine", "path": "", "name": "Work"})
	one := sam.script(m{"may": "share", "in": m{"space": "mine", "path": "Work"}})
	for name, in := range map[string]m{"list_folder": {}, "read_file": {"path": "secret.txt"}, "read_page": {"path": "Documents/Bread.md"}, "write_file": {"path": "secret.txt", "text": "x", "replace": true}, "edit_page": {"path": "Documents/Bread.md", "old": "By", "new": "x"},
		"move": {"path": "secret.txt", "to_space": "mine", "to_folder": "Work"}, "trash": {"paths": []string{"secret.txt"}}, "share": {"paths": []string{"secret.txt"}}, "new_folder": {"name": "x"}, "new_page": {"folder": "Documents", "title": "x", "text": "x"}, "search": {"query": "secret"}, "list_pages": {}, "list_tasks": {}, "tick_task": {"path": "Documents/Bread.md", "text": "x", "done": true}, "new_task": {"text": "x"}, "set_properties": {"path": "Documents/Bread.md", "add_tags": []string{"x"}}, "write_page": {"path": "Documents/Bread.md", "text": "x"}} {
		if got, ok := one.tool(name, mine(in)); ok {
			t.Errorf("%s got out: %s", name, got)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(h.dir, "files/sam/secret.txt")); string(b) != "secret" {
		t.Errorf("the secret is %q", b)
	}
	for _, x := range tools {
		if s := x.schema()["inputSchema"].(m); len(s["properties"].(m)) != len(x.props) {
			t.Error(x.name)
		}
	}
}
