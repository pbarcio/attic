package text

import (
	"archive/zip"
	"errors"
	"io"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
)

// Word, Excel, PowerPoint, LibreOffice and books: each is a ZIP with XML in it.

const (
	listMax  = 8 << 20 // the list of what is in the ZIP
	partsMax = 2000
)

// listed lets a ZIP be read while its list is looked at, but not without end: a made-up list would fill the memory.
type listed struct {
	io.ReaderAt
	left atomic.Int64
	open atomic.Bool
}

func (l *listed) ReadAt(b []byte, at int64) (int, error) {
	if !l.open.Load() && l.left.Add(-int64(len(b))) < 0 {
		return 0, ErrDamaged
	}
	return l.ReaderAt.ReadAt(b, at)
}

func office(p *page, ext string, f io.ReaderAt, size int64) error {
	l := &listed{ReaderAt: f}
	l.left.Store(listMax)
	z, err := zip.NewReader(l, size)
	l.open.Store(true)
	if err != nil {
		return ErrDamaged
	}
	left := int64(2 * most) // of everything in it together
	read := func(name string, how func(io.Reader) error) error {
		i := slices.IndexFunc(z.File, func(f *zip.File) bool { return f.Name == name })
		if i < 0 {
			return nil
		}
		r, err := z.File[i].Open()
		if err != nil {
			return ErrDamaged
		}
		defer r.Close()
		in := &io.LimitedReader{R: r, N: min(left, most)}
		had := in.N
		err = how(&stopper{in, p})
		if left -= had - in.N; left <= 0 && err == nil {
			return errFull
		}
		if errors.Is(err, zip.ErrChecksum) || errors.Is(err, zip.ErrFormat) || errors.Is(err, io.ErrUnexpectedEOF) {
			return ErrDamaged
		}
		return err
	}
	// the parts of a kind, in the order of their numbers: slide2 is before slide10
	parts := func(dir, begins string) (out []string) {
		for _, f := range z.File {
			if d, n := path.Split(f.Name); d == dir && strings.HasPrefix(n, begins) && strings.HasSuffix(n, ".xml") && len(out) < partsMax {
				out = append(out, f.Name)
			}
		}
		slices.SortStableFunc(out, func(a, b string) int { return number(a) - number(b) })
		return out
	}
	each := func(names []string, how func(io.Reader) error) error {
		for _, n := range names {
			p.add('\n')
			if err := read(n, how); err != nil {
				return err
			}
		}
		return nil
	}
	drawn := func(r io.Reader) error { return drawing(p, r) }
	switch ext[1:] {
	case "docx", "docm", "dotx":
		if err := each([]string{"word/document.xml", "word/footnotes.xml", "word/endnotes.xml", "word/comments.xml"}, drawn); err != nil {
			return err
		}
		return each(append(parts("word/", "header"), parts("word/", "footer")...), drawn)
	case "xlsx", "xlsm", "xltx":
		if err := each([]string{"xl/sharedStrings.xml"}, drawn); err != nil {
			return err
		}
		if err := each(parts("xl/worksheets/", "sheet"), func(r io.Reader) error { return sheet(p, r) }); err != nil {
			return err
		}
		return each(parts("xl/", "comments"), drawn)
	case "pptx", "pptm", "ppsx", "potx":
		for i, n := range parts("ppt/slides/", "slide") {
			if i > 0 {
				p.add(Break)
			}
			if err := read(n, drawn); err != nil {
				return err
			}
			p.add('\n')
			if err := read("ppt/notesSlides/notesSlide"+strconv.Itoa(number(n))+".xml", drawn); err != nil {
				return err
			}
		}
	case "odt", "ott", "ods", "ots", "odp", "otp":
		return read("content.xml", func(r io.Reader) error { return open(p, r) })
	case "epub":
		for _, f := range z.File {
			if e := strings.ToLower(path.Ext(f.Name)); e == ".xhtml" || e == ".html" || e == ".htm" {
				p.add('\n')
				if err := read(f.Name, func(r io.Reader) error { return web(p, r) }); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// number is the one at the end of a part's name.
func number(name string) int {
	s := strings.TrimSuffix(path.Base(name), path.Ext(name))
	n, _ := strconv.Atoi(s[strings.LastIndexFunc(s, func(r rune) bool { return r < '0' || r > '9' })+1:])
	return n
}

// drawing reads what Microsoft's programs write. The words are in w:t, a:t and t, and in nothing else.
func drawing(p *page, r io.Reader) error {
	words, skip := false, ""
	return markup(r, func(s string) {
		if words && skip == "" {
			p.write(s)
		}
	}, func(name, all string, end bool) {
		if skip != "" { // the same thing a second time, for older programs; or how a word is pronounced
			if end && name == skip {
				skip = ""
			}
			return
		}
		switch name {
		case "mc:fallback", "rph":
			if !end {
				skip = name
			}
		case "w:t", "a:t", "t":
			words = !end
		case "w:p", "a:p", "si", "comment", "w:tr", "a:tr":
			p.add('\n')
		case "w:tab", "w:br", "a:br", "w:tc", "a:tc", "w:cr":
			p.add(' ')
		}
	})
}

// sheet reads the numbers of a table. Its words are in a list of their own, and the cells only say which one.
func sheet(p *page, r io.Reader) error {
	words, listed := false, false
	return markup(r, func(s string) {
		if words {
			p.write(s)
		}
	}, func(name, all string, end bool) {
		switch name {
		case "c":
			if !end {
				listed = strings.Contains(all, ` t="s"`)
			}
			p.add(' ')
		case "v":
			words = !end && !listed
		case "t": // words that are in the cell after all
			words = !end
		case "row":
			p.add('\n')
		}
	})
}

// open reads LibreOffice's.
func open(p *page, r io.Reader) error {
	skip := ""
	return markup(r, func(s string) {
		if skip == "" {
			p.write(s)
		}
	}, func(name, all string, end bool) {
		switch {
		case skip != "":
			if end && name == skip {
				skip = ""
			}
		case !end && (name == "office:automatic-styles" || name == "office:font-face-decls" || name == "text:tracked-changes" || name == "office:binary-data" || name == "svg:desc"):
			skip = name
		case name == "text:p" || name == "text:h" || name == "table:table-row":
			p.add('\n')
		case name == "text:s" || name == "text:tab" || name == "text:line-break" || name == "table:table-cell":
			p.add(' ')
		case name == "draw:page" && end:
			p.add(Break)
		}
	})
}
