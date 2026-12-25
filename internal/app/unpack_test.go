package app

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type entry struct {
	name, body string
	mode       fs.FileMode
	flags      uint16
}

func pack(t *testing.T, list ...entry) string {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for _, e := range list {
		h := &zip.FileHeader{Name: e.name, Method: zip.Deflate, Modified: time.Unix(1500000000, 0), Flags: e.flags}
		if e.mode != 0 {
			h.SetMode(e.mode)
		}
		if strings.HasSuffix(e.name, "/") {
			h.Method = zip.Store
		}
		w, err := z.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		if e.body != "" {
			w.Write([]byte(e.body))
		}
	}
	z.Close()
	return b.String()
}

func TestUnpack(t *testing.T) {
	h := newHouse(t)
	sam := h.owner("Sam")
	sam.upload("mine", "", "Trip.zip", pack(t, entry{name: "Trip/"}, entry{name: "Trip/a.txt", body: "a"}, entry{name: "Trip/deep/er/b.txt", body: strings.Repeat("b", 100000)}, entry{name: "__MACOSX/Trip/._a.txt", body: "x"}, entry{name: "Trip/.DS_Store", body: "x"},
		// and what doesn't belong into anybody's folder
		entry{name: "../../evil.txt", body: "x"}, entry{name: "/etc/evil.txt", body: "x"}, entry{name: `..\..\evil2.txt`, body: "x"}, entry{name: "Trip/../../evil3.txt", body: "x"}, entry{name: "Trip/link", body: "/etc/passwd", mode: fs.ModeSymlink | 0o777}, entry{name: ".attic/trash/x", body: "x"}, entry{name: "Trip/‮txt.exe", body: "x"}), "ask")
	j := sam.wait(sam.must("POST", "/api/unpack", map[string]any{"items": []any{map[string]any{"space": "mine", "path": "Trip.zip"}}}).m["job"])
	if j["state"] != "done" || j["at"] != j["size"] {
		t.Fatalf("it ended as %v\n%s", j, h.out)
	}
	var got []string
	filepath.WalkDir(filepath.Join(h.dir, "files"), func(p string, d fs.DirEntry, err error) error {
		if !d.IsDir() && !strings.Contains(p, "/.attic/") {
			r, _ := filepath.Rel(h.dir, p)
			got = append(got, r)
		}
		return nil
	})
	if s := strings.Join(got, " "); s != "files/sam/Trip/Trip/a.txt files/sam/Trip/Trip/deep/er/b.txt files/sam/Trip/etc/evil.txt files/sam/Trip.zip" {
		t.Errorf("there is %s", s)
	}
	if st, _ := os.Stat(filepath.Join(h.dir, "files/sam/Trip/Trip/a.txt")); st == nil || st.ModTime().Unix() != 1500000000 {
		t.Error("the time is lost")
	}
	if j["left"] != 6.0 {
		t.Errorf("%v were left out", j["left"])
	}

	// the parts of an export become one folder without the ones around it, and the ZIPs go
	sam.must("POST", "/api/folders", map[string]any{"space": "mine", "path": "", "name": "Google Drive"})
	sam.upload("mine", "Google Drive", "takeout-001.zip", pack(t, entry{name: "Takeout/Drive/a.txt", body: "a"}, entry{name: "Takeout/archive_browser.html", body: "x"}), "ask")
	sam.upload("mine", "Google Drive", "takeout-002.zip", pack(t, entry{name: "Takeout/Drive/Letters/b.txt", body: "b"}, entry{name: "Takeout/Drive/Letters/empty.txt"}), "ask")
	bring := func(names ...string) map[string]any {
		var items []any
		for _, n := range names {
			items = append(items, map[string]any{"space": "mine", "path": "Google Drive/" + n})
		}
		return sam.wait(sam.must("POST", "/api/unpack", map[string]any{"items": items, "to": map[string]any{"space": "mine", "path": "Google Drive"}, "drop": true}).m["job"])
	}
	if j := bring("takeout-001.zip", "takeout-002.zip"); j["state"] != "done" || j["files"] != 3.0 {
		t.Errorf("the export: %v", j)
	}
	if n := names(sam.must("GET", "/api/files?space=mine&path=Google+Drive", nil)); n != "Letters,a.txt" {
		t.Errorf("the export became %s", n)
	}
	if n := names(sam.must("GET", "/api/trash", nil)); n != "takeout-001.zip,takeout-002.zip" && n != "takeout-002.zip,takeout-001.zip" {
		t.Errorf("in the trash: %s", n)
	}

	// one damaged file doesn't take the others with it, and the ZIP stays
	z := []byte(pack(t, entry{name: "good.txt", body: "good"}, entry{name: "bad.txt", body: strings.Repeat("0123456789", 50)}))
	z[bytes.Index(z, []byte("bad.txt"))+20] ^= 0xff
	sam.upload("mine", "Google Drive", "damaged.zip", string(z), "ask")
	if j := bring("damaged.zip"); j["state"] != "done" || j["left"] != 1.0 || j["files"] != 1.0 {
		t.Errorf("damaged: %v", j)
	}
	if n := names(sam.must("GET", "/api/files?space=mine&path=Google+Drive", nil)); n != "Letters,a.txt,damaged.zip,good.txt" {
		t.Errorf("after the damaged one there is %s", n)
	}

	for name, x := range map[string]struct{ body, code string }{
		"no.zip":     {"this is no ZIP", "nozip"},
		"locked.zip": {pack(t, entry{name: "a.txt", body: "a", flags: 1}), "locked"},
		"bomb.zip":   {bomb(t), "bomb"},
		"bombs.zip":  {bombs(t), "bomb"},
		"many.zip":   {endless(), "big"},
	} {
		os.WriteFile(filepath.Join(h.dir, "files/sam/Google Drive", name), []byte(x.body), 0o644)
		if j := bring(name); j["state"] != "bad" || j["error"] != x.code {
			t.Errorf("%s: %v", name, j)
		}
	}
	var left int
	if h.a.db.QueryRow("SELECT count(*) FROM uploads").Scan(&left); left != 0 {
		t.Errorf("%d uploads are left over", left)
	}
	alex := h.guest(sam, "Alex", 1000)
	alex.refused(404, "gone", "POST", "/api/unpack", map[string]any{"items": []any{map[string]any{"space": "mine", "path": "Trip.zip"}}})
	alex.upload("mine", "", "big.zip", pack(t, entry{name: "zeros", body: strings.Repeat("0", 5000)}), "ask")
	if j := alex.wait(alex.must("POST", "/api/unpack", map[string]any{"items": []any{map[string]any{"space": "mine", "path": "big.zip"}}}).m["job"]); j["error"] != "quota" {
		t.Errorf("more than Alex has room for: %v", j)
	}
}

// bomb says it has a file of 3 GB in it.
func bomb(t *testing.T) string {
	z := []byte(pack(t, entry{name: "zeros", body: "0"}))
	at := bytes.Index(z, []byte("PK\x01\x02"))
	binary.LittleEndian.PutUint32(z[at+24:], 3<<30)
	return string(z)
}

// bombs says it has so many large files in it that their sum begins again below zero.
func bombs(t *testing.T) string {
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for i := range 8193 {
		if _, err := w.CreateRaw(&zip.FileHeader{Name: itoa(i), UncompressedSize64: 1 << 50}); err != nil {
			t.Fatal(err)
		}
	}
	w.Close()
	return b.String()
}

// endless has a list that goes on and on.
func endless() string {
	h := make([]byte, 46)
	copy(h, "PK\x01\x02")
	n := zipListMax/46 + 1000
	b := bytes.Repeat(h, n)
	end := make([]byte, 22)
	copy(end, "PK\x05\x06")
	binary.LittleEndian.PutUint16(end[8:], uint16(n))
	binary.LittleEndian.PutUint16(end[10:], uint16(n))
	binary.LittleEndian.PutUint32(end[12:], uint32(len(b)))
	return string(b) + string(end)
}
