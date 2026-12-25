package app

import (
	"encoding/base64"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func (s *script) dav(method, path, body string, heads ...string) answer {
	s.h.t.Helper()
	var r []byte
	if body != "" {
		r = []byte(body)
	}
	return s.send(method, "/dav"+path, r, append([]string{"Authorization", "Basic " + base64.StdEncoding.EncodeToString([]byte("whoever:"+s.key)), "Content-Type", ""}, heads...)...)
}

func (s *script) davIs(status int, method, path, body string, heads ...string) answer {
	s.h.t.Helper()
	a := s.dav(method, path, body, heads...)
	if a.status != status {
		s.h.t.Errorf("%s %s: %d, wanted %d: %.300s", method, path, a.status, status, a.raw)
	}
	return a
}

func TestDAV(t *testing.T) {
	h := newHouse(t)
	sam := h.owner("Sam")
	sam.upload("mine", "", "secret.txt", "secret", "ask")
	sam.upload("shared", "", "all.txt", "all", "ask")
	key := sam.script(map[string]any{"may": "change"})
	look := sam.script(map[string]any{"may": "look"})
	to := func(p string) []string {
		return []string{"Destination", h.a.cfg.Public.String() + "/dav" + p, "Overwrite", "T"}
	}

	// nobody gets in without a key, not even a browser that is signed in
	a := h.browser().send("PROPFIND", "/dav/", nil, "Depth", "1")
	if a.status != 401 || !strings.HasPrefix(a.head.Get("WWW-Authenticate"), "Basic") {
		t.Errorf("without a key: %d %v", a.status, a.head)
	}
	sam.refused(401, "signin", "PROPFIND", "/dav/", nil, "Depth", "1")
	sam.refused(401, "signin", "GET", "/dav/My%20files/secret.txt", nil)

	if a := key.davIs(207, "PROPFIND", "/", "", "Depth", "1"); !strings.Contains(string(a.raw), "/dav/My%20files/") || !strings.Contains(string(a.raw), "/dav/Shared/") {
		t.Errorf("on top: %s", a.raw)
	}
	if a := key.davIs(207, "PROPFIND", "/My%20files/", "", "Depth", "1"); !strings.Contains(string(a.raw), "secret.txt") || !strings.Contains(string(a.raw), ">6</D:getcontentlength>") || strings.Contains(string(a.raw), ".attic") {
		t.Errorf("my files: %s", a.raw)
	}
	key.davIs(403, "PROPFIND", "/", "", "Depth", "infinity")
	key.davIs(403, "PROPFIND", "/", "")
	if a := key.davIs(207, "PROPFIND", "/My%20files/", `<propfind xmlns="DAV:"><prop><quota-available-bytes/></prop></propfind>`, "Depth", "0"); !strings.Contains(string(a.raw), "200 OK") {
		t.Errorf("the room that is left: %s", a.raw)
	}

	// writing, over the old one, and away
	key.davIs(201, "MKCOL", "/My%20files/Work", "")
	key.davIs(405, "MKCOL", "/My%20files/Work", "")
	key.davIs(409, "MKCOL", "/My%20files/No/Work", "")
	key.davIs(201, "PUT", "/My%20files/Work/a.txt", "one", "X-OC-Mtime", "1600000000")
	key.davIs(201, "PUT", "/My%20files/Work/a.txt", "two")
	if a := sam.must("GET", "/api/versions?"+at("mine", "Work/a.txt"), nil); len(a.m["items"].([]any)) != 1 || a.m["items"].([]any)[0].(map[string]any)["time"] != 1600000000.0 {
		t.Errorf("the old one: %s", a.raw)
	}
	if a := key.davIs(200, "GET", "/My%20files/Work/a.txt", ""); string(a.raw) != "two" || a.head.Get("Content-Security-Policy") != filePolicy || !strings.HasPrefix(a.head.Get("Content-Disposition"), "attachment") {
		t.Errorf("it is %s %v", a.raw, a.head)
	}
	key.davIs(201, "COPY", "/My%20files/Work", "", to("/Shared/Work")...)
	key.davIs(201, "MOVE", "/My%20files/Work/a.txt", "", to("/My%20files/Work/b%20c.txt")...)
	key.davIs(201, "MOVE", "/Shared/Work/a.txt", "", to("/My%20files/Work/from%20there.txt")...)
	if n := names(sam.must("GET", "/api/files?space=mine&path=Work", nil)); n != "b c.txt,from there.txt" {
		t.Errorf("after moving: %s", n)
	}
	key.davIs(204, "MOVE", "/My%20files/Work/b%20c.txt", "", to("/My%20files/Work/from%20there.txt")...)
	key.davIs(204, "DELETE", "/My%20files/Work", "")
	if n := names(sam.must("GET", "/api/trash", nil)); !strings.Contains(n, "Work") || !strings.Contains(n, "from there.txt") {
		t.Errorf("in the trash: %s", n)
	}

	// the two folders on top stay, and there is nothing beside them
	key.davIs(403, "DELETE", "/My%20files", "")
	key.davIs(409, "PUT", "/x.txt", "x") // there is no folder to put it into
	key.davIs(403, "MOVE", "/Shared", "", to("/My%20files/x")...)
	for _, p := range []string{"/My%20files/../../../etc/passwd", "/My%20files/%2e%2e/%2e%2e/etc/passwd", "/My%20files/.attic/trash", "/sam/secret.txt", "/My%20files/..%2f..%2fdata%2fattic.db", "/mine/secret.txt"} {
		if a := key.dav("GET", p, ""); a.status == 200 {
			t.Errorf("%s: %s", p, a.raw)
		}
		if a := key.dav("PUT", p, "x"); a.status < 300 {
			t.Errorf("PUT %s: %d", p, a.status)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(h.dir, "files/sam/secret.txt")); string(b) != "secret" {
		t.Errorf("the secret is %q", b)
	}

	// a Finder: an empty file, a lock, then the file, with its notes beside it
	key.davIs(201, "PUT", "/My%20files/photo.jpg", "")
	lock := key.davIs(200, "LOCK", "/My%20files/photo.jpg", `<?xml version="1.0"?><D:lockinfo xmlns:D="DAV:"><D:lockscope><D:exclusive/></D:lockscope><D:locktype><D:write/></D:locktype></D:lockinfo>`, "Timeout", "Infinite")
	mark := lock.head.Get("Lock-Token")
	if mark == "" || !strings.Contains(string(lock.raw), "Second-600") {
		t.Errorf("the lock: %s", lock.raw)
	}
	key.davIs(423, "PUT", "/My%20files/photo.jpg", "somebody else")
	key.davIs(201, "PUT", "/My%20files/photo.jpg", "picture", "If", "("+mark+")")
	key.davIs(204, "UNLOCK", "/My%20files/photo.jpg", "", "Lock-Token", mark)
	key.davIs(201, "PUT", "/My%20files/._photo.jpg", "notes")
	if a := key.davIs(200, "GET", "/My%20files/._photo.jpg", ""); string(a.raw) != "notes" {
		t.Errorf("the notes: %s", a.raw)
	}
	key.davIs(207, "PROPFIND", "/My%20files/._photo.jpg", "", "Depth", "0")
	key.davIs(204, "DELETE", "/My%20files/._photo.jpg", "")
	key.davIs(404, "PROPFIND", "/My%20files/._photo.jpg", "", "Depth", "0")
	if a := sam.must("GET", "/api/versions?"+at("mine", "photo.jpg"), nil); len(a.m["items"].([]any)) != 0 {
		t.Errorf("the empty one became a version: %s", a.raw)
	}
	if e, _ := os.ReadDir(filepath.Join(h.dir, "files/sam")); len(e) != 3 {
		t.Errorf("on the disk: %v", e)
	}

	// only looking
	look.davIs(200, "GET", "/My%20files/secret.txt", "")
	for _, m := range []string{"PUT", "DELETE", "MKCOL", "MOVE", "COPY", "LOCK", "UNLOCK", "PROPPATCH"} {
		look.davIs(403, m, "/My%20files/secret.txt", "", to("/Shared/x")...)
	}
	// for one folder: that one is all there is
	sam.must("POST", "/api/folders", map[string]any{"space": "mine", "path": "", "name": "Scans"})
	one := sam.script(map[string]any{"may": "change", "in": map[string]any{"space": "mine", "path": "Scans"}})
	one.davIs(201, "PUT", "/scan.pdf", "scan")
	if a := one.davIs(207, "PROPFIND", "/", "", "Depth", "1"); !strings.Contains(string(a.raw), "/dav/scan.pdf") || strings.Contains(string(a.raw), "secret") || strings.Contains(string(a.raw), "Shared") {
		t.Errorf("for one folder: %s", a.raw)
	}
	one.davIs(404, "GET", "/My%20files/secret.txt", "")
	one.davIs(404, "GET", "/%2e%2e/secret.txt", "")
	one.davIs(403, "DELETE", "/", "")
	if _, err := os.Stat(filepath.Join(h.dir, "files/sam/Scans/scan.pdf")); err != nil {
		t.Error(err)
	}

	// half a file isn't one, and what doesn't fit doesn't come
	r, w := io.Pipe()
	q, _ := http.NewRequest("PUT", h.a.cfg.Public.String()+"/dav/My%20files/secret.txt", r)
	q.SetBasicAuth("", key.key)
	go func() { w.Write([]byte("half")); w.CloseWithError(io.ErrClosedPipe) }()
	if res, err := key.c.Do(q); err == nil {
		res.Body.Close()
	}
	time.Sleep(50 * time.Millisecond)
	if b, _ := os.ReadFile(filepath.Join(h.dir, "files/sam/secret.txt")); string(b) != "secret" {
		t.Errorf("after half a file it is %q", b)
	}
	alex := h.guest(sam, "Alex", 1000).script(map[string]any{"may": "change"})
	alex.davIs(507, "PUT", "/My%20files/big", strings.Repeat("x", 1001))
	alex.davIs(404, "GET", "/My%20files/secret.txt", "")
	var left int
	if h.a.db.QueryRow("SELECT count(*) FROM uploads").Scan(&left); left != 0 {
		t.Errorf("%d uploads are left over", left)
	}
}
