package app

import (
	"bytes"
	"io"
	"io/fs"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/pbarcio/attic/internal/backup"
)

// rested waits until the backup is done and says how it went.
func (b *browser) rested() map[string]any {
	b.h.t.Helper()
	for range 1000 {
		if a := b.must("GET", "/api/backup", nil).m; a["running"] == nil {
			return a
		}
		time.Sleep(10 * time.Millisecond)
	}
	b.h.t.Fatal("it doesn't end")
	return nil
}

// jobDone begins something that goes on in the background, and waits for it.
func (b *browser) jobDone(path string, body any) map[string]any {
	b.h.t.Helper()
	id := b.must("POST", path, body).m["job"]
	for range 1000 {
		for _, x := range b.must("GET", "/api/jobs", nil).m["items"].([]any) {
			if j := x.(map[string]any); j["id"] == id && j["state"] != "wait" && j["state"] != "run" {
				return j
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	b.h.t.Fatal("it doesn't end")
	return nil
}

func TestBackup(t *testing.T) {
	place := t.TempDir()
	h := newHouse(t, func(c *Config) { c.Backup = place })
	sam := h.owner("Sam")
	alex := h.guest(sam, "Alex", 0)
	sam.upload("mine", "", "one.txt", "first", "")
	sam.upload("mine", "", "one.txt", "second", "replace") // the first one is an earlier version now
	sam.must("POST", "/api/folders", map[string]any{"space": "mine", "path": "", "name": "Trip"})
	sam.upload("mine", "Trip", "beach.txt", "sand", "")
	sam.must("POST", "/api/folders", map[string]any{"space": "mine", "path": "Trip", "name": "Empty"})
	sam.upload("mine", "", "gone.txt", "thrown away", "")
	sam.must("POST", "/api/trash", map[string]any{"items": []map[string]any{{"space": "mine", "path": "gone.txt"}}})
	sam.upload("shared", "", "ours.txt", "for both", "")
	alex.upload("mine", "", "secret.txt", "only for Alex", "")
	link := sam.must("POST", "/api/shares", map[string]any{"kind": "files", "title": "Trip", "items": []map[string]any{{"space": "mine", "path": "Trip"}}}).m["id"]

	if a := sam.must("GET", "/api/backup", nil).m; a["on"] != false || a["folder"] != true {
		t.Fatal(a)
	}
	for _, x := range []struct {
		code string
		body map[string]any
	}{
		{"question", map[string]any{"kind": "tape"}}, {"backupurl", map[string]any{"kind": "s3", "url": "https://host/bucket", "bucket": "x", "id": "x", "secret": "x"}}, {"backupempty", map[string]any{"kind": "s3", "url": "s3.example.com", "bucket": "x", "id": "x"}},
		{"needpassword", map[string]any{"kind": "sftp", "host": "127.0.0.1", "user": "sam"}}, {"host", map[string]any{"kind": "sftp", "host": "a b", "user": "sam", "password": "x"}},
	} {
		if a := sam.send("PUT", "/api/backup", x.body); a.m["error"] != x.code {
			t.Errorf("%v: %s", x.body, a.raw)
		}
	}
	far := []string{"X-Forwarded-For", "203.0.113.9"}
	sam.refused(403, "backuphome", "PUT", "/api/backup", map[string]any{"kind": "sftp", "host": "192.168.1.10", "user": "sam", "password": "x"}, far...)
	sam.refused(403, "backuphome", "PUT", "/api/backup", map[string]any{"kind": "s3", "url": "http://192.168.1.10:9000", "bucket": "x", "id": "x", "secret": "x"}, far...)

	got := sam.must("PUT", "/api/backup", map[string]any{"kind": "folder", "hour": 3, "dir": "/etc"}).m
	key, kit := got["key"].(string), got["kit"].(string)
	if len(key) != 39 || !strings.Contains(kit, key) || !strings.Contains(kit, kitMark) {
		t.Fatal(kit)
	}
	s := sam.rested()
	if s["trouble"] != "" || s["done"].(float64) == 0 || s["left"].(float64) != 0 || s["saved"] != false || s["days"].(float64) != 1 || s["name"] != place {
		t.Fatal(s, h.out)
	}
	if s["files"].(float64) < 8 { // one, its earlier version, beach, gone, ours, secret, the database, the key for the key
		t.Fatal(s)
	}
	filepath.WalkDir(place, func(p string, d fs.DirEntry, err error) error {
		if !d.IsDir() {
			b, _ := os.ReadFile(p)
			for _, x := range []string{"sand", "secret", "Alex", "SQLite", plain(key)} {
				if bytes.Contains(b, []byte(x)) || strings.Contains(p, x) {
					t.Errorf("%q can be read in %s", x, p)
				}
			}
		}
		return nil
	})
	if b, _ := os.ReadDir(h.a.cfg.Data); strings.Contains(strings.Join(func() (n []string) {
		for _, e := range b {
			n = append(n, e.Name())
		}
		return
	}(), " "), "backup.tmp") {
		t.Error("the copy of the database is left over")
	}
	// neither the key nor the password for the place is in the database as it is
	var raw string
	h.a.db.QueryRow("SELECT group_concat(value) FROM settings").Scan(&raw)
	if strings.Contains(raw, key) || strings.Contains(raw, place) {
		t.Error("it can be read in the database")
	}
	sam.must("POST", "/api/backup/now", map[string]any{"do": "saved"})
	if a := sam.must("GET", "/api/backup", nil).m; a["saved"] != true {
		t.Fatal(a)
	}
	if again := sam.must("POST", "/api/backup/key", map[string]any{}).m; again["key"] != key {
		t.Fatal(again)
	}

	// looking into it
	days := sam.must("GET", "/api/backup/days", nil).m["items"].([]any)
	if len(days) != 1 {
		t.Fatal(days)
	}
	day := "/api/backup/days/" + days[0].(map[string]any)["id"].(string)
	for q, want := range map[string]string{at("mine", ""): "Trip,one.txt", at("mine", "Trip"): "Empty,beach.txt", at("shared", ""): "ours.txt", at("mine", "") + "&q=BEACH": "beach.txt", at("mine", "Trip") + "&q=one": ""} {
		if got := names(sam.must("GET", day+"?"+q, nil)); got != want {
			t.Errorf("%s: %s, not %s", q, got, want)
		}
	}
	sam.refused(400, "name", "GET", day+"?"+at("mine", ".attic/trash"), nil)
	sam.refused(404, "gone", "GET", day+"?"+at("mine", "nowhere"), nil)
	sam.refused(400, "space", "GET", day+"?"+at("alex", ""), nil)
	sam.refused(404, "gone", "GET", "/api/backup/days/20200101T000000Z-aaaa?"+at("mine", ""), nil)
	sam.refused(404, "gone", "GET", "/api/backup/days/..%2f..%2fattic-backup.json?"+at("mine", ""), nil)
	for _, rt := range [][2]string{{"GET", "/api/backup"}, {"GET", "/api/backup/days"}, {"POST", "/api/backup/key"}, {"POST", day + "/back"}} {
		alex.refused(403, "owner", rt[0], rt[1], map[string]any{})
	}

	// something is lost, and comes back
	sam.upload("mine", "", "one.txt", "third", "replace")
	sam.must("POST", "/api/trash", map[string]any{"items": []map[string]any{{"space": "mine", "path": "Trip"}}})
	sam.must("DELETE", "/api/trash", map[string]any{"all": true})
	j := sam.jobDone(day+"/back", map[string]any{"space": "mine", "paths": []string{"Trip", "one.txt"}})
	if j["state"] != "done" || j["files"].(float64) != 2 || !strings.HasPrefix(j["path"].(string), "Back from ") {
		t.Fatal(j, h.out)
	}
	top := j["path"].(string)
	if got := names(sam.must("GET", "/api/files?"+at("mine", top), nil)); got != "Trip,one.txt" {
		t.Fatal(got)
	}
	if got := string(sam.must("GET", "/api/raw?"+at("mine", top+"/Trip/beach.txt"), nil).raw); got != "sand" {
		t.Fatal(got)
	}
	if got := string(sam.must("GET", "/api/raw?"+at("mine", top+"/one.txt"), nil).raw); got != "second" {
		t.Fatal(got)
	}
	if got := names(sam.must("GET", "/api/files?"+at("mine", top+"/Trip"), nil)); got != "Empty,beach.txt" {
		t.Fatal(got)
	}
	if got := string(sam.must("GET", "/api/raw?"+at("mine", "one.txt"), nil).raw); got != "third" { // nothing was written over
		t.Fatal(got)
	}
	if j := sam.jobDone(day+"/back", map[string]any{"space": "mine", "paths": []string{"nothing of that name"}}); j["state"] != "bad" || j["error"] != "gone" {
		t.Fatal(j)
	}

	// the next night only what is new goes out
	h.at = h.at.Add(24 * time.Hour)
	if !h.a.backupDue(backupState{Hour: h.at.UTC().Hour(), Done: h.at.Add(-24 * time.Hour).Unix()}) {
		t.Error("it is time")
	}
	alex.upload("mine", "", "more.txt", "only for Alex, too", "")
	sam.must("POST", "/api/backup/now", map[string]any{"do": "start"})
	if s = sam.rested(); s["trouble"] != "" || s["days"].(float64) != 2 {
		t.Fatal(s, h.out)
	}

	// ---- and then the server is gone. A new one, with nothing but the kit
	fresh := t.TempDir()
	files, data := filepath.Join(fresh, "files"), filepath.Join(fresh, "data")
	os.MkdirAll(files, 0o755)
	os.MkdirAll(data, 0o755)
	restore := func(said string) (string, error) {
		var out bytes.Buffer
		err := Restore(files, data, place, "1", strings.NewReader(said), &out)
		return out.String(), err
	}
	line := kit[strings.LastIndex(kit, kitMark):]
	if _, err := restore("nonsense\n"); err == nil {
		t.Fatal("that wasn't a kit")
	}
	if _, err := restore(""); err == nil || !strings.Contains(err.Error(), "-it") {
		t.Fatal(err)
	}
	out, err := restore(line + "\n\n") // the newest one
	if err != nil {
		t.Fatal(out, err)
	}
	pub, _ := url.Parse(h.a.cfg.Public.String())
	a, err := New(Config{Public: pub, Files: files, Data: data, Backup: place}, fstest.MapFS{"index.html": {Data: []byte("<!doctype html>")}})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	a.log = log.New(io.Discard, "", 0)
	h.srv.Config.Handler = a.Handler() // the same address, and another server
	h.a.backups.end()
	if got := string(alex.must("GET", "/api/raw?"+at("mine", "more.txt"), nil).raw); got != "only for Alex, too" { // still signed in
		t.Fatal(got)
	}
	if got := names(sam.must("GET", "/api/files?"+at("mine", ""), nil)); !strings.Contains(got, "one.txt") {
		t.Fatal(got)
	}
	v := sam.must("GET", "/api/versions?"+at("mine", "one.txt"), nil).m["items"].([]any)
	if len(v) != 2 || string(sam.must("GET", "/api/versions/"+v[1].(map[string]any)["id"].(string), nil).raw) != "first" {
		t.Fatal(v)
	}
	if a := sam.must("GET", "/api/shares", nil).m["items"].([]any); len(a) != 1 || a[0].(map[string]any)["id"] != link {
		t.Fatal(a)
	}
	st, err := os.Stat(filepath.Join(files, "sam", "one.txt"))
	if err != nil || st.ModTime().Unix() != 1700000000 {
		t.Fatal(st, err)
	}
	if a := sam.must("GET", "/api/backup", nil).m; a["on"] != true || a["paused"] != true {
		t.Fatal("two servers must not write to the same place by themselves:", a)
	}
	h.at = h.at.Add(-24 * time.Hour)
	sam.must("POST", "/api/backup/now", map[string]any{"do": "start"})
	if s := sam.rested(); s["paused"] != false || s["trouble"] != "" || s["days"].(float64) != 3 || s["sent"].(float64) > 40000 { // the files are known; only the database is new
		t.Fatal(s)
	}
	if _, err := restore(line + "\n1\n"); err == nil || !strings.Contains(err.Error(), "lives") {
		t.Fatal(err)
	}
}

// It broke off in the middle, and goes on.
func TestRestoreGoesOn(t *testing.T) {
	place := t.TempDir()
	h := newHouse(t, func(c *Config) { c.Backup = place })
	sam := h.owner("Sam")
	for _, n := range []string{"a", "b", "c", "d"} {
		sam.upload("mine", "", n+".txt", strings.Repeat(n, 1000), "")
	}
	kit := sam.must("PUT", "/api/backup", map[string]any{"kind": "folder"}).m
	if s := sam.rested(); s["trouble"] != "" {
		t.Fatal(s, h.out)
	}
	files, data := t.TempDir(), t.TempDir()
	run := func(said string) error { return Restore(files, data, place, "1", strings.NewReader(said), io.Discard) }
	typed := "\n3\n" + strings.ToUpper(kit["key"].(string)) + "\n1\n"
	os.Mkdir(filepath.Join(files, "sam"), 0o755)
	os.Mkdir(filepath.Join(files, "sam", "c.txt"), 0o755) // something is in the way
	if err := run(typed); err == nil || !strings.Contains(err.Error(), "goes on") {
		t.Fatal(err)
	}
	pub, _ := url.Parse("https://localhost")
	if _, err := New(Config{Public: pub, Files: files, Data: data}, fstest.MapFS{}); err == nil || !strings.Contains(err.Error(), "restore") {
		t.Fatal("half of it must not start:", err)
	}
	os.Remove(filepath.Join(files, "sam", "c.txt"))
	if err := run(typed); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(files, "sam", "c.txt")); err != nil || string(b) != strings.Repeat("c", 1000) {
		t.Fatal(string(b), err)
	}
	if _, err := os.Stat(filepath.Join(data, restoreMark)); err == nil {
		t.Fatal("it is done")
	}
	// files, but no Attic: nothing is written over
	if err := Restore(files, t.TempDir(), place, "1", strings.NewReader(typed), io.Discard); err == nil || !strings.Contains(err.Error(), "files in") {
		t.Fatal(err)
	}
}

func TestBackupTrouble(t *testing.T) {
	place := t.TempDir()
	h := newHouse(t, func(c *Config) { c.Backup = place })
	sam := h.owner("Sam")
	sam.upload("mine", "", "one.txt", strings.Repeat("one ", 100), "")
	sam.upload("shared", "", "two.txt", strings.Repeat("two ", 100), "")
	first := sam.must("PUT", "/api/backup", map[string]any{"kind": "folder"}).m["key"].(string)
	if s := sam.rested(); s["trouble"] != "" {
		t.Fatal(s, h.out)
	}
	again := func() map[string]any {
		h.at = h.at.Add(48 * time.Hour)
		sam.must("POST", "/api/backup/now", map[string]any{"do": "start"})
		return sam.rested()
	}
	// a disk with files isn't there: that must not look as if everything had been deleted
	os.Rename(filepath.Join(h.dir, "files", "Shared"), filepath.Join(h.dir, "away"))
	if s := again(); s["trouble"] != "backupfiles" || s["late"] != true || sam.must("GET", "/api/me", nil).m["backupLate"] != true {
		t.Fatal(s)
	}
	os.Rename(filepath.Join(h.dir, "away"), filepath.Join(h.dir, "files", "Shared"))
	// the disk with the backup isn't there: nothing new is begun in the empty folder
	os.Rename(place, place+"-away")
	if s := again(); s["trouble"] != "backupdisk" {
		t.Fatal(s)
	}
	os.Mkdir(place, 0o755)
	if s := again(); s["trouble"] != "backupgone" {
		t.Fatal(s)
	}
	if l, _ := os.ReadDir(place); len(l) != 0 {
		t.Fatal(l)
	}
	os.Remove(place)
	os.Rename(place+"-away", place)
	if s := again(); s["trouble"] != "" || s["late"] != false {
		t.Fatal(s)
	}
	// something is damaged over there: that is noticed within a week, and healed
	var n int
	filepath.WalkDir(filepath.Join(place, "data"), func(p string, d fs.DirEntry, _ error) error {
		if !d.IsDir() {
			b, _ := os.ReadFile(p)
			b[len(b)/2] ^= 1
			os.WriteFile(p, b, 0o600)
			n++
		}
		return nil
	})
	h.at = h.at.Add(8 * 24 * time.Hour)
	if s := again(); s["bad"].(float64) == 0 || s["trouble"] != "" {
		t.Fatal(s, n, h.out)
	}
	if !h.a.backups.soon {
		t.Fatal("it should be sent again soon")
	}
	if s := again(); s["trouble"] != "" {
		t.Fatal(s)
	}
	h.at = h.at.Add(8 * 24 * time.Hour)
	if s := again(); s["bad"].(float64) != 0 || s["trouble"] != "" {
		t.Fatal(s, h.out)
	}
	day := sam.must("GET", "/api/backup/days", nil).m["items"].([]any)[0].(map[string]any)["id"].(string)
	sam.signIn()
	if j := sam.jobDone("/api/backup/days/"+day+"/back", map[string]any{"space": "shared", "paths": []string{""}}); j["state"] != "done" || j["files"].(float64) != 1 {
		t.Fatal(j, h.out)
	}

	// turned off, and on again: there is one already, and its key is asked for
	sam.must("DELETE", "/api/backup", nil)
	if a := sam.must("GET", "/api/backup", nil).m; a["on"] != false {
		t.Fatal(a)
	}
	if l, _ := os.ReadDir(place); len(l) == 0 {
		t.Fatal("what is there stays there")
	}
	sam.refused(409, "backupother", "PUT", "/api/backup", map[string]any{"kind": "folder"})
	sam.refused(409, "backupkey", "PUT", "/api/backup", map[string]any{"kind": "folder", "key": backup.NewKey()})
	if a := sam.must("PUT", "/api/backup", map[string]any{"kind": "folder", "key": strings.ToUpper(first)}).m; a["key"] != first {
		t.Fatal(a)
	}
	if s := sam.rested(); s["trouble"] != "" || s["days"].(float64) < 2 {
		t.Fatal(s)
	}
	// another key for what is encrypted in the database (only half of /data was brought back)
	os.Remove(filepath.Join(h.a.cfg.Data, "servers.key"))
	if a := sam.must("GET", "/api/backup", nil).m; a["on"] != true || a["trouble"] != "backupvault" {
		t.Fatal(a)
	}
}

func TestBackupOverSFTP(t *testing.T) {
	e := newElsewhere(t)
	e.pass, e.writes = "right", true
	h := newHouse(t)
	sam := h.owner("Sam")
	sam.upload("mine", "", "one.txt", "one", "")
	q := map[string]any{"kind": "sftp", "host": "127.0.0.1", "port": e.port(), "user": "sam", "password": "right", "dir": filepath.Join(e.dir, "for attic")}
	a := sam.send("PUT", "/api/backup", q)
	if a.status != 409 || a.m["error"] != "stranger" {
		t.Fatal(a.status, string(a.raw))
	}
	q["trust"] = a.m["params"].(map[string]any)["mark"]
	q["password"] = "wrong"
	sam.refused(409, "badlogin", "PUT", "/api/backup", q)
	q["password"] = "right"
	sam.must("PUT", "/api/backup", q)
	if s := sam.rested(); s["trouble"] != "" || s["place"].(map[string]any)["password"] != nil {
		t.Fatal(s, h.out)
	}
	delete(q, "trust")
	q["password"] = "" // as it was
	sam.must("PUT", "/api/backup", q)
	if s := sam.rested(); s["trouble"] != "" || s["days"].(float64) != 2 {
		t.Fatal(s, h.out)
	}
	// somebody else says they are that server
	e.mu.Lock()
	e.host = newSigner(t)
	e.mu.Unlock()
	h.at = h.at.Add(72 * time.Hour)
	sam.must("POST", "/api/backup/now", map[string]any{"do": "start"})
	if s := sam.rested(); s["trouble"] != "stranger" {
		t.Fatal(s)
	}
	sam.signIn()
	e2 := newElsewhere(t) // one that lets nobody write
	e2.pass = "right"
	q["port"], q["password"], q["dir"] = e2.port(), "right", e2.dir
	q["trust"] = sam.send("PUT", "/api/backup", q).m["params"].(map[string]any)["mark"]
	sam.refused(409, "backupwrite", "PUT", "/api/backup", q)
}

func TestBackupDue(t *testing.T) {
	h := newHouse(t)
	h.at = time.Date(2026, 12, 26, 3, 10, 0, 0, time.UTC)
	ago := func(d time.Duration) int64 { return h.at.Add(-d).Unix() }
	for n, x := range []struct {
		s    backupState
		want bool
	}{
		{backupState{Hour: 3, Done: ago(24 * time.Hour)}, true}, {backupState{Hour: 4, Done: ago(24 * time.Hour)}, false}, {backupState{Hour: 3, Done: ago(5 * time.Minute)}, false}, {backupState{Hour: 9, Done: ago(31 * time.Hour)}, true},
		{backupState{Hour: 9, Done: ago(31 * time.Hour), Tried: ago(30 * time.Minute)}, false}, {backupState{Hour: 3, Done: ago(24 * time.Hour), Paused: true}, false}, {backupState{Hour: 9}, true},
	} {
		if h.a.backupDue(x.s) != x.want {
			t.Error(n, x)
		}
	}
}
