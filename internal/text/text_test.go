package text

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"testing"
	"unicode/utf16"
)

func packed(parts ...string) []byte {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for i := 0; i < len(parts); i += 2 {
		w, _ := z.Create(parts[i])
		w.Write([]byte(parts[i+1]))
	}
	z.Close()
	return b.Bytes()
}

func read(t *testing.T, name string, b []byte) string {
	t.Helper()
	s, err := Read(Kind(name), name, bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Errorf("%s: %v", name, err)
	}
	return s
}

func TestRead(t *testing.T) {
	windows := []byte{0xFF, 0xFE}
	for _, u := range utf16.Encode([]rune("Grüße 🌱 an alle")) {
		windows = append(windows, byte(u), byte(u>>8))
	}
	for _, c := range []struct {
		name string
		in   []byte
		want string
	}{
		{"a.txt", []byte("one  two\r\n\r\n\r\nthree\x00\t four"), ""},
		{"a.log", []byte("one  two\r\n\r\n\r\nthree\t four\x1b"), "one two\nthree four"},
		{"a.txt", append([]byte("\xEF\xBB\xBF"), "Café"...), "Café"},
		{"a.txt", []byte("Caf\xe9 \x80 5"), "Café € 5"},
		{"a.csv", windows, "Grüße 🌱 an alle"},
		{"a.html", []byte(`<html><head><title>Bread</title><style>p > a { color: red }</style><script>if (a<b) x = "</p>"; '</SCRIPT ></head><body><h1>Rye &amp; <b>w</b>heat</h1><!-- not <this> --> <p title="a > b">Salt&nbsp;2&#37;</p><td>1<td>2 &unknown; & so</body>`), "Bread\nRye & wheat\nSalt 2%\n1 2 &unknown; & so"},
		{"a.rtf", []byte(`{\rtf1\ansi{\fonttbl{\f0 Arial;}}{\*\generator Word;}\f0 Dear {\b Sam},\par it\'92s \u8364?5 {\field{\*\fldinst HYPERLINK "x"}{\fldrslt here}}\tab end \{ok\}\par\u-10180?\u-8433?}`), "Dear Sam,\nit’s €5 here end {ok}\n🌏"},
		{"a.docx", packed("[Content_Types].xml", "<Types/>", "word/document.xml", `<?xml version="1.0"?><w:document><w:body><w:p><w:r><w:t>In</w:t></w:r><w:r><w:t xml:space="preserve">voice </w:t></w:r><w:r><w:tab/><w:t>12&lt;3</w:t></w:r></w:p><w:p><w:r><w:instrText>PAGEREF</w:instrText><w:delText>gone</w:delText><mc:AlternateContent><mc:Choice><w:t>Box</w:t></mc:Choice><mc:Fallback><w:t>Box</w:t></mc:Fallback></mc:AlternateContent></w:r></w:p></w:body></w:document>`, "word/footnotes.xml", `<w:t>Small print</w:t>`, "word/header1.xml", `<w:p><w:t>Acme</w:t></w:p>`), "Invoice 12<3\nBox\nSmall print\nAcme"},
		{"a.xlsx", packed("xl/workbook.xml", "<x/>", "xl/sharedStrings.xml", `<sst><si><t>Rent</t></si><si><r><t>Wa</t></r><r><t>ter</t></r><rPh><t>no</t></rPh></si></sst>`, "xl/worksheets/sheet1.xml", `<worksheet><row r="1"><c r="A1" t="s"><v>0</v></c><c r="B1"><f>SUM(A1)</f><v>1250.5</v></c></row><row><c t="inlineStr"><is><t>Heat</t></is></c></row></worksheet>`), "Rent\nWater\n1250.5\nHeat"},
		{"a.pptx", packed("ppt/slides/slide10.xml", `<a:p><a:r><a:t>Last</a:t></a:r></a:p>`, "ppt/slides/slide2.xml", `<a:p><a:t>Second</a:t></a:p>`, "ppt/slides/slide1.xml", `<a:p><a:t>First</a:t></a:p>`, "ppt/notesSlides/notesSlide2.xml", `<a:p><a:t>Say hello</a:t></a:p>`), "First\fSecond\nSay hello\fLast"},
		{"a.odt", packed("mimetype", "x", "content.xml", `<office:document-content><office:automatic-styles><x>no</x></office:automatic-styles><text:h>Title</text:h><text:p>One<text:s/>two<text:line-break/>three</text:p></office:document-content>`), "Title\nOne two three"},
		{"a.odp", packed("content.xml", `<draw:page><text:p>A</text:p></draw:page><draw:page><text:p>B</text:p></draw:page>`), "A\fB"},
		{"a.epub", packed("OEBPS/one.xhtml", `<html><p>Once</p></html>`, "OEBPS/two.html", `<p>upon <![CDATA[a <time>]]></p>`, "OEBPS/x.css", "no"), "Once\nupon a <time>"},
	} {
		if c.want == "" {
			if _, err := Read(Kind(c.name), c.name, bytes.NewReader(c.in), int64(len(c.in))); !errors.Is(err, ErrDamaged) {
				t.Errorf("%s: %v", c.name, err)
			}
			continue
		}
		if got := read(t, c.name, c.in); got != c.want {
			t.Errorf("%s: %q instead of %q", c.name, got, c.want)
		}
	}
	for name, want := range map[string]string{"Makefile": Plain, "a.JPG": Picture, "x.pdf": PDF, ".env": Plain, "a": None, "a.exe": None, ".pdf": PDF, "a.pages": None} {
		if got := Kind(name); got != want {
			t.Errorf("%s: %q", name, got)
		}
	}
	if got := Clean("The inter-\nnational ofﬁce of A-\nB, 3-\n4 and well-known-\n\nend\x00\x01"); got != "The international office of A-\nB, 3-\n4 and well-known-\nend" {
		t.Errorf("%q", got)
	}
	if got := Clean("x-\n"); got != "x-" {
		t.Errorf("%q", got)
	}
}

// What is damaged or made up ends quickly, and with little memory.
func TestBad(t *testing.T) {
	whole := packed("word/document.xml", "<w:p><w:t>"+strings.Repeat("word ", 1000)+"</w:t></w:p>")
	for _, b := range [][]byte{nil, []byte("PK"), whole[:len(whole)/2], append(bytes.Clone(whole[:60]), whole[70:]...)} {
		if s, err := Read(Office, "a.docx", bytes.NewReader(b), int64(len(b))); !errors.Is(err, ErrDamaged) {
			t.Errorf("%d bytes: %.20q %v", len(b), s, err)
		}
	}
	for _, s := range []string{"<", "<a", `<a href="`, "&", "&#", "<!--", "<![CDATA[", "<![CDATA[x]]", "<script>", "</", "<>", "{\\rtf", "{\\rtf1\\", "{\\rtf1\\'", "{\\rtf1\\bin99999999 x", "}}}}", "{\\rtf1}}}}}x", "\xff\xfe", "\xff\xfex", "\xfe\xff\xd8"} {
		for _, name := range []string{"a.txt", "a.html", "a.rtf"} {
			Read(Kind(name), name, strings.NewReader(s), int64(len(s))) // it only has to come back
		}
	}
	// 300 MB of one letter, of one tag, of one word: packed they are small
	for what, x := range map[string]string{"letters": strings.Repeat("a", 1<<20), "tags": "<" + strings.Repeat("b", 1<<20), "open": strings.Repeat("<w:p>", 200000), "words": strings.Repeat("<w:t>one two</w:t>", 60000)} {
		var b bytes.Buffer
		z := zip.NewWriter(&b)
		w, _ := z.Create("word/document.xml")
		w.Write([]byte("<w:p><w:t>"))
		for range 300 {
			w.Write([]byte(x))
		}
		z.Close()
		runtime.GC()
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		s, err := Read(Office, "a.docx", bytes.NewReader(b.Bytes()), int64(b.Len()))
		runtime.ReadMemStats(&after)
		if err != nil || len(s) > Max+64<<10 {
			t.Errorf("%s: %d %v", what, len(s), err)
		}
		if grown := int64(after.HeapSys) - int64(before.HeapSys); grown > 24<<20 {
			t.Errorf("%s took %d MB", what, grown>>20)
		}
	}
	var list bytes.Buffer
	z := zip.NewWriter(&list)
	for i := range 120000 {
		z.CreateHeader(&zip.FileHeader{Name: fmt.Sprintf("word/%080d", i)})
	}
	z.Close()
	if _, err := Read(Office, "a.docx", bytes.NewReader(list.Bytes()), int64(list.Len())); !errors.Is(err, ErrDamaged) {
		t.Errorf("a list without end: %v", err)
	}
}

func TestFind(t *testing.T) {
	low := func(s string) string {
		return strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(s, "é", "e"), "É", "e"))
	}
	long := strings.Repeat("nothing to see here ", 50)
	for _, c := range []struct {
		in, words, want string
		page            int
	}{
		{"The invoice of March", "inv", "The \x02invoice\x03 of March", 0},
		{"Two CAFÉS\nat the café", "cafe", "Two \x02CAFÉS\x03 at the \x02café\x03", 0},
		{"first page\fThe rent is 900\nin May\fthe end", "may rent", "The \x02rent\x03 is 900 in \x02May\x03", 2},
		{long + "rent " + long + "the rent of May is due " + long, "rent may", "", 0},
		{"rental 2027 x2027", "2027", "rental \x022027\x03 x2027", 0},
		{"nothing", "rent", "-", 0},
		{"", "rent", "-", 0},
		{strings.Repeat("x", 5000) + " rent", "rent", "… \x02rent\x03", 0},
		{"rent" + strings.Repeat("x", 5000), "rent", "\x02rent" + strings.Repeat("x", 5000) + "\x03", 0},
	} {
		got, page := Find(c.in, strings.Fields(c.words), low)
		if c.want == "" {
			if !strings.Contains(got, "the \x02rent\x03 of \x02May\x03 is due nothing") || !strings.HasPrefix(got, "… ") || !strings.HasSuffix(got, " …") || len(got) > 300 {
				t.Errorf("%q", got)
			}
			continue
		}
		if want := strings.TrimPrefix(c.want, "-"); got != want || page != c.page {
			t.Errorf("%.40q: %q on %d instead of %q", c.in, got, page, want)
		}
	}
	big := strings.Repeat("rent may and june ", 200000)
	Find(big, []string{"rent", "may", "zebra"}, low)
}
