package app

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pbarcio/attic/internal/db"
)

func (h *house) read() {
	h.t.Helper()
	if err := h.a.readFiles(context.Background()); err != nil {
		h.t.Fatal(err)
	}
}

func (b *browser) put(space, path string, body []byte) {
	b.h.t.Helper()
	b.must("PUT", "/api/raw?space="+space+"&how=replace&folders=1&path="+url.QueryEscape(path), body)
}

// finds says in which files the words are, as "space path page: passage".
func (b *browser) finds(words string) string {
	b.h.t.Helper()
	var out []string
	for _, x := range b.must("GET", "/api/inside?q="+url.QueryEscape(words), nil).m["files"].([]any) {
		m := x.(map[string]any)
		s := fmt.Sprintf("%s %s", m["space"], m["path"])
		if m["page"] != nil {
			s += fmt.Sprint(" p", m["page"])
		}
		out = append(out, s+": "+strings.NewReplacer("\x02", "[", "\x03", "]").Replace(m["text"].(string)))
	}
	return strings.Join(out, " | ")
}

func (b *browser) finding(words, want string) {
	b.h.t.Helper()
	if got := b.finds(words); got != want {
		b.h.t.Errorf("%s: %q instead of %q", words, got, want)
	}
}

func docx(text string) []byte {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	w, _ := z.Create("word/document.xml")
	fmt.Fprintf(w, "<w:p><w:t>%s</w:t></w:p>", text)
	z.Close()
	return b.Bytes()
}

func TestFilesAreFoundByWhatIsInThem(t *testing.T) {
	h := newHouse(t)
	sam := h.owner("Sam")
	alex := h.guest(sam, "Alex", 0)
	sam.put("mine", "Bills/Electricity.txt", []byte("Dear Sam, your meter reading is due in Märch."))
	sam.put("mine", "Bills/Water.docx", docx("The meter in the cellar has to be read"))
	sam.put("shared", "House/rules.csv", []byte("rule;who\nno shoes;everybody\n"))
	alex.put("mine", "secret.txt", []byte("The meter of Alex"))
	alex.put("mine", "blob.txt", []byte("meter\x00\x01\x02"))
	sam.put("mine", "Documents/Meter.md", []byte("The meter is behind the door"))
	sam.put("mine", "meter.bin", []byte("meter"))
	sam.finding("meter", "") // nobody has read them yet
	if m := sam.must("GET", "/api/text?space=mine&path=Bills/Water.docx", nil).m; m["state"] != "soon" {
		t.Error(m)
	}
	h.read()
	h.a.readPages()
	sam.finding("meter reading", "mine Bills/Electricity.txt: Dear Sam, your [meter] [reading] is due in Märch.")
	sam.finding("METER cell", "mine Bills/Water.docx: The [meter] in the [cellar] has to be read")
	sam.finding("water meter", "mine Bills/Water.docx: The [meter] in the cellar has to be read") // one in the name
	sam.finding("water", "")                                                                      // only in the name: the other search finds it
	sam.finding("march", "mine Bills/Electricity.txt: Dear Sam, your meter reading is due in [Märch].")
	sam.finding("alex", "")
	alex.finding("meter", "mine secret.txt: The [meter] of Alex")
	for _, b := range []*browser{sam, alex} {
		b.finding("shoes", "shared House/rules.csv: rule;who no [shoes];everybody")
	}
	for _, q := range []string{"", "  ", `"`, "*", "meter tag:x", "a b c d e f g h i j k", "NEAR(", `meter" OR "x`, "́"} {
		sam.finding(q, "")
	}
	if n := len(sam.must("GET", "/api/inside?q=door", nil).m["items"].([]any)); n != 1 { // pages have their own list
		t.Error("pages:", n)
	}

	// the text itself
	text := func(b *browser, space, path string) string {
		m := b.must("GET", "/api/text?space="+space+"&path="+url.QueryEscape(path), nil).m
		return fmt.Sprint(m["state"], " ", m["text"])
	}
	if s := text(sam, "mine", "Bills/Water.docx"); s != "read The meter in the cellar has to be read" {
		t.Error(s)
	}
	if s := text(sam, "mine", "meter.bin"); s != "never " {
		t.Error(s)
	}
	if s := text(alex, "mine", "blob.txt"); s != "never " {
		t.Error(s)
	}
	alex.refused(404, "gone", "GET", "/api/text?space=mine&path=Bills/Water.docx", nil)
	sam.refused(400, "folder", "GET", "/api/text?space=mine&path=Bills", nil)

	// it goes along without being read again, and what is gone is gone
	h.a.reader.db.Exec("UPDATE bodies SET body = ? WHERE id IN (SELECT id FROM texts WHERE path = 'Bills/Water.docx')", press("as it was read the first time, the meter"))
	sam.must("POST", "/api/move", map[string]any{"items": []any{map[string]string{"space": "mine", "path": "Bills"}}, "to": map[string]string{"space": "shared", "path": ""}})
	sam.finding("meter", "")
	h.read()
	alex.finding("cellar", "") // that is from the text it had
	alex.finding("first time", "shared Bills/Water.docx: as it was read the [first] [time], the meter")
	sam.must("POST", "/api/trash", map[string]any{"items": []any{map[string]string{"space": "shared", "path": "Bills/Water.docx"}}})
	alex.finding("first time", "")
	h.read()
	var n int
	h.a.reader.db.QueryRow("SELECT count(*) FROM texts WHERE path LIKE '%Water%'").Scan(&n)
	if n != 0 {
		t.Error("what is in the trash can still be found")
	}
	// a new version
	alex.put("shared", "Bills/Electricity.txt", []byte("Everything is paid"))
	h.read()
	sam.finding("reading", "")
	sam.finding("paid", "shared Bills/Electricity.txt: Everything is [paid]")
	h.a.reader.db.QueryRow("SELECT count(*) FROM words WHERE words MATCH 'reading'").Scan(&n)
	if n != 0 {
		t.Error("the old words are still there")
	}

	// how far it is, and what the owner can set
	alex.refused(403, "owner", "PUT", "/api/system/reading", map[string]any{"scans": "none", "langs": []string{"eng"}})
	for _, q := range []map[string]any{{"scans": "some", "langs": []string{"eng"}}, {"scans": "all", "langs": []string{}}, {"scans": "all", "langs": []string{"../x"}}, {"scans": "all", "langs": []string{"--psm"}}} {
		sam.refused(400, "question", "PUT", "/api/system/reading", q)
	}
	if m := sam.must("GET", "/api/system", nil).m["reading"].(map[string]any); m["left"] != 0.0 || m["files"].(float64) < 3 {
		t.Error(m)
	}
	// a second round has nothing to do
	list, err := h.a.unreadFiles(h.a.reading(), false, 100, nil)
	if err != nil || len(list) != 0 {
		t.Error(list, err)
	}
}

func TestTextDatabase(t *testing.T) {
	h := newHouse(t)
	h.owner("Sam").put("mine", "a.txt", []byte("words"))
	h.read()
	main, file := filepath.Join(h.dir, "data", "attic.db"), filepath.Join(t.TempDir(), "text.db")
	count := func() (n int) {
		d, err := db.OpenText(file, main)
		if err != nil {
			t.Fatal(err)
		}
		defer d.Close()
		if err := d.QueryRow("SELECT count(*) FROM texts").Scan(&n); err != nil {
			t.Error(err)
		}
		if _, err := d.Exec("DELETE FROM attic.files"); err == nil {
			t.Error("it can change the other database")
		}
		d.Exec("INSERT INTO texts (space, path, size, mtime, print, state, langs, pages) VALUES ('x', hex(randomblob(4)), 0, 0, '', 0, '', 0)")
		return n
	}
	if a, b := count(), count(); a != 0 || b != 1 {
		t.Error("it isn't kept:", a, b)
	}
	d, _ := db.OpenText(file, main)
	d.Exec("PRAGMA user_version = 99")
	d.Close()
	if n := count(); n != 0 {
		t.Error("one from another version:", n)
	}
	os.WriteFile(file, bytes.Repeat([]byte("rubbish "), 4096), 0o600)
	if n := count(); n != 0 {
		t.Error("a damaged one:", n)
	}
}

// pdfOf makes a PDF, each page either from words or from a picture (P5).
func pdfOf(pages ...any) []byte {
	var b bytes.Buffer
	var at []int
	obj := func(format string, x ...any) {
		at = append(at, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n"+format+"\nendobj\n", append([]any{len(at)}, x...)...)
	}
	b.WriteString("%PDF-1.4\n")
	obj("<< /Type /Catalog /Pages 2 0 R >>")
	var kids []string
	for i := range pages {
		kids = append(kids, fmt.Sprintf("%d 0 R", 4+3*i))
	}
	obj("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), len(pages))
	obj("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>")
	for i, p := range pages {
		n := 4 + 3*i
		obj("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Contents %d 0 R /Resources << /Font << /F 3 0 R >> /XObject << /I %d 0 R >> >> >>", n+1, n+2)
		draw, pic, w, hi := "q 595 0 0 842 0 0 cm /I Do Q", []byte{255}, 1, 1
		switch p := p.(type) {
		case string:
			draw = "BT /F 14 Tf 60 700 Td 20 TL"
			for l := range strings.Lines(p) {
				draw += " (" + strings.TrimSpace(l) + ") Tj T*"
			}
			draw += " ET"
		case []byte:
			fmt.Sscanf(string(p[:20]), "P5\n%d %d\n255\n", &w, &hi)
			pic = p[len(p)-w*hi:]
		}
		obj("<< /Length %d >>\nstream\n%s\nendstream", len(draw), draw)
		obj("<< /Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace /DeviceGray /BitsPerComponent 8 /Length %d >>\nstream\n%s\nendstream", w, hi, len(pic), pic)
	}
	start := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(at)+1)
	for _, x := range at {
		fmt.Fprintf(&b, "%010d 00000 n \n", x)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(at)+1, start)
	return b.Bytes()
}

// With the real programs, where they are: apk add poppler-utils tesseract-ocr tesseract-ocr-data-eng vips-tools font-liberation
func TestScans(t *testing.T) {
	if !canScan() || !has("pdftotext") {
		t.Skip("the programs aren't here")
	}
	h := newHouse(t)
	sam := h.owner("Sam")
	words := "The gas boiler in the attic was serviced\nby Mister Humphrey on the ninth of October.\nThe next visit is due in the autumn."
	cmd := exec.Command("pdftoppm", "-gray", "-r", "150", "-singlefile", "-")
	cmd.Stdin = bytes.NewReader(pdfOf(words))
	page, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	cmd = exec.Command("vips", "copy", "stdin", ".png")
	cmd.Stdin = bytes.NewReader(page)
	png, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	scan := pdfOf("Cover sheet for the boiler, written by a program", page, "The last page is written by a program as well")
	sam.put("mine", "boiler.pdf", scan)
	sam.put("mine", "photo.png", png)
	sam.put("mine", "broken.pdf", []byte("%PDF-1.4\nnothing"))
	sam.put("mine", "broken.jpg", []byte("nothing"))
	sam.must("PUT", "/api/system/reading", map[string]any{"scans": "none", "langs": []string{"eng"}})
	h.read()
	sam.finding("cover", "mine boiler.pdf p1: [Cover] sheet for the boiler, written by a program")
	sam.finding("last program", "mine boiler.pdf p3: The [last] page is written by a [program] as well")
	sam.finding("humphrey", "")
	state := func(p string) string {
		m := sam.must("GET", "/api/text?space=mine&path="+p, nil).m
		return fmt.Sprintf("%v %v %v;", m["state"], m["pages"], m["seen"])
	}
	if s := state("boiler.pdf") + state("photo.png") + state("broken.pdf"); s != "never 3 <nil>;never <nil> <nil>;never <nil> <nil>;" {
		t.Error(s)
	}

	sam.must("PUT", "/api/system/reading", map[string]any{"scans": "pdf", "langs": []string{"eng"}})
	if s := state("boiler.pdf") + state("photo.png"); s != "soon 3 <nil>;never <nil> <nil>;" {
		t.Error(s)
	}
	for len(h.a.reader.wake) > 0 {
		<-h.a.reader.wake
	}
	h.read()
	sam.finding("humphrey ninth", "mine boiler.pdf p2: The gas boiler in the attic was serviced by Mister [Humphrey] on the [ninth] of October. The next visit is due in the autumn.")
	if s := state("boiler.pdf"); s != "read 3 true;" {
		t.Error(s)
	}
	sam.must("PUT", "/api/system/reading", map[string]any{"scans": "all", "langs": []string{"eng"}})
	<-h.a.reader.wake
	h.read()
	if s := sam.finds("humphrey"); strings.Count(s, "[Humphrey]") != 2 || !strings.Contains(s, "mine photo.png: The gas") {
		t.Error(s)
	}
	if s := state("broken.jpg"); s != "never <nil> <nil>;" {
		t.Error(s)
	}
	if list, _ := h.a.unreadFiles(h.a.reading(), true, 100, nil); len(list) != 0 {
		t.Error("they are read again and again:", list)
	}
	// moved: not read again, neither the scan nor the picture
	h.a.reader.db.Exec("UPDATE bodies SET body = ?", press("known already"))
	sam.must("POST", "/api/move", map[string]any{"items": []any{map[string]string{"space": "mine", "path": "photo.png"}}, "to": map[string]string{"space": "shared", "path": ""}})
	h.read()
	if s := sam.must("GET", "/api/text?space=shared&path=photo.png", nil).m["text"]; s != "known already" {
		t.Error(s)
	}
	if left, _ := os.ReadDir(h.a.reader.dir); len(left) != 0 {
		t.Error("left behind:", left)
	}
}

func TestAssistantsReadFiles(t *testing.T) {
	h := newHouse(t)
	sam := h.owner("Sam")
	key := sam.script(map[string]any{"may": "look"})
	sam.put("mine", "Bills/Water.docx", docx("The meter in the cellar"))
	call := func(name string, args map[string]any) string {
		return string(key.must("POST", "/mcp", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": name, "arguments": args}}).raw)
	}
	file := map[string]any{"space": "mine", "path": "Bills/Water.docx"}
	if s := call("read_file", file); !strings.Contains(s, "Try again in a few minutes") {
		t.Error(s)
	}
	h.read()
	if s := call("read_file", file); !strings.Contains(s, "The meter in the cellar") {
		t.Error(s)
	}
	if s := call("search", map[string]any{"query": "cellar"}); !strings.Contains(s, "file mine: Bills/Water.docx: The meter in the **cellar**") {
		t.Error(s)
	}
	for _, c := range []struct {
		from, most int
		want       string
	}{{0, 1000, "[page 1 of 3]\none\n\n[page 2 of 3]\ntwo\n\n[page 3 of 3]\nthree\n\n"}, {2, 20, "[page 2 of 3]\ntwo\n\n[It goes on with page 3 of 3.]"}, {9, 1000, "[page 3 of 3]\nthree\n\n"}} {
		if got := numbered("one\ftwo\fthree", c.from, c.most); got != c.want {
			t.Errorf("%q", got)
		}
	}
	if got := numbered("ééé", 0, 3); got != "é\n\n[This is the beginning.]" {
		t.Errorf("%q", got)
	}
}
