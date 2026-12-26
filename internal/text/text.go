// Package text gets the words out of files, so that they can be found by what is in them. Everything is read in one go from
// the beginning to the end and little of it is held: a file from somebody else may be made to fill the memory.
package text

import (
	"bufio"
	"bytes"
	"errors"
	"html"
	"io"
	"path"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

// Max is how much of a file's words is kept: about five hundred pages.
const Max = 1 << 20

// most is how much is read of a file or a part of it, unpacked.
const most = 64 << 20

// Break stands between two pages.
const Break = '\f'

// ErrDamaged: the file isn't what its name says.
var ErrDamaged = errors.New("not readable")

// The kinds of files.
const (
	None    = ""
	Plain   = "plain"
	Web     = "web"
	Rich    = "rich"   // RTF
	Office  = "office" // a ZIP with XML in it
	PDF     = "pdf"
	Picture = "picture"
)

var kinds = map[string]string{}

func init() {
	for kind, all := range map[string]string{
		Plain: "txt text log csv tsv json jsonl xml yml yaml toml ini conf cfg env properties tex bib srt vtt ics vcf rst org adoc markdown md diff patch " +
			"js mjs cjs ts tsx jsx css scss less py rb go rs java kt swift c h cc cpp hpp cs m mm php pl lua r jl sql sh bash zsh fish ps1 bat cmd awk vue svelte dart scala ex exs erl hs clj lisp el vim tf gradle cmake dockerfile makefile proto graphql",
		Web:     "html htm xhtml",
		Rich:    "rtf",
		Office:  "docx docm dotx xlsx xlsm xltx pptx pptm ppsx potx odt ott ods ots odp otp epub",
		PDF:     "pdf",
		Picture: "jpg jpeg png heic heif webp tif tiff avif",
	} {
		for _, ext := range strings.Fields(all) {
			kinds["."+ext] = kind
		}
	}
}

// Kind says how a file of this name is read; None if it isn't.
func Kind(name string) string {
	name = strings.ToLower(name)
	if ext := path.Ext(name); ext != "" && ext != name {
		return kinds[ext]
	}
	return kinds["."+strings.TrimPrefix(name, ".")] // Makefile, Dockerfile
}

// Read gets the words out of the kinds that need no other program.
func Read(kind, name string, f io.ReaderAt, size int64) (string, error) {
	var out page
	var err error
	switch kind {
	case Plain:
		err = plain(&out, io.NewSectionReader(f, 0, min(size, 2*Max)))
	case Web:
		var r io.Reader
		if r, err = letters(io.NewSectionReader(f, 0, min(size, most))); err == nil {
			err = web(&out, r)
		}
	case Rich:
		err = rich(&out, io.NewSectionReader(f, 0, min(size, most)))
	case Office:
		err = office(&out, strings.ToLower(path.Ext(name)), f, size)
	default:
		return "", ErrDamaged
	}
	if err != nil && !errors.Is(err, errFull) {
		return "", err
	}
	return out.String(), nil
}

// page collects words: spaces and empty lines are only kept once, and what can't be seen isn't kept at all.
type page struct {
	b    strings.Builder
	last rune
	gap  rune // what is due before the next letter
}

var errFull = errors.New("enough")

func (p *page) full() bool { return p.b.Len() >= Max }

func (p *page) add(r rune) {
	switch {
	case r == Break:
		p.gap = 0
		p.b.WriteRune(Break)
		p.last = Break
		return
	case r == '\n' || r == '\r' || r == 0x2028 || r == 0x2029:
		p.gap = '\n'
		return
	case unicode.IsSpace(r):
		if p.gap == 0 {
			p.gap = ' '
		}
		return
	case r == 0xAD || r == utf8.RuneError || r < ' ' || r == 0x7F || unicode.Is(unicode.Cf, r) && r != 0x200D && r != 0x200C: // a hyphen that is only there if the line ends, and other signs without a shape
		return
	case r >= 0xE000 && r <= 0xF8FF: // letters only one font knows
		r = ' '
		if p.gap == 0 {
			p.gap = r
		}
		return
	}
	if p.gap != 0 {
		if p.last != 0 && p.last != Break {
			p.b.WriteRune(p.gap)
		}
		p.gap = 0
	}
	if s, ok := joined[r]; ok {
		p.b.WriteString(s)
	} else {
		p.b.WriteRune(r)
	}
	p.last = r
}

func (p *page) write(s string) {
	for _, r := range s {
		p.add(r)
	}
}

func (p *page) String() string { return strings.TrimRight(p.b.String(), " \n\f") }

// joined are letters that are printed as one: nobody types them like that.
var joined = map[rune]string{'ﬀ': "ff", 'ﬁ': "fi", 'ﬂ': "fl", 'ﬃ': "ffi", 'ﬄ': "ffl", 'ﬅ': "st", 'ﬆ': "st"}

// Clean tidies up what another program has found, and puts words together again that were cut at the end of a line.
func Clean(s string) string {
	var p page
	for i, r := range s {
		if r == '-' && i > 0 && strings.HasPrefix(s[i+1:], "\n") && len(s) > i+2 {
			before, _ := utf8.DecodeLastRuneInString(s[:i])
			after, _ := utf8.DecodeRuneInString(s[i+2:])
			if unicode.IsLower(before) && unicode.IsLower(after) {
				continue // the line's end that follows is skipped below
			}
		}
		if r == '\n' && i > 1 && s[i-1] == '-' {
			before, _ := utf8.DecodeLastRuneInString(s[:i-1])
			after, _ := utf8.DecodeRuneInString(s[i+1:])
			if unicode.IsLower(before) && unicode.IsLower(after) {
				continue
			}
		}
		p.add(r)
		if p.full() {
			break
		}
	}
	return p.String()
}

// letters makes UTF-8 out of what a text file may be written in.
func letters(r io.Reader) (io.Reader, error) {
	b := bufio.NewReaderSize(r, 32<<10)
	head, err := b.Peek(8 << 10)
	if err != nil && err != io.EOF {
		return nil, err
	}
	switch {
	case bytes.HasPrefix(head, []byte{0xEF, 0xBB, 0xBF}):
		b.Discard(3)
		return b, nil
	case bytes.HasPrefix(head, []byte{0xFF, 0xFE}), bytes.HasPrefix(head, []byte{0xFE, 0xFF}):
		b.Discard(2)
		return bufio.NewReader(&wide{r: b, big: head[0] == 0xFE}), nil
	case bytes.IndexByte(head, 0) >= 0:
		return nil, ErrDamaged // something else that is only called so
	}
	if len(head) == 8<<10 { // a letter may be cut at the end
		for i := 0; i < 3 && !utf8.Valid(head); i++ {
			head = head[:len(head)-1]
		}
	}
	if utf8.Valid(head) {
		return b, nil
	}
	return bufio.NewReader(&latin{r: b}), nil
}

// wide reads UTF-16, as Windows likes to write it.
type wide struct {
	r    *bufio.Reader
	big  bool
	rest []byte
}

func (w *wide) unit() (rune, error) {
	a, err := w.r.ReadByte()
	if err != nil {
		return 0, err
	}
	b, err := w.r.ReadByte()
	if err != nil {
		return 0, err
	}
	if w.big {
		a, b = b, a
	}
	return rune(a) | rune(b)<<8, nil
}

func (w *wide) Read(p []byte) (n int, err error) {
	for n < len(p) {
		if len(w.rest) > 0 {
			k := copy(p[n:], w.rest)
			w.rest, n = w.rest[k:], n+k
			continue
		}
		r, e := w.unit()
		if e != nil {
			err = e
			break
		}
		if utf16.IsSurrogate(r) {
			r2, e := w.unit()
			if e != nil {
				err = e
				break
			}
			r = utf16.DecodeRune(r, r2)
		}
		w.rest = utf8.AppendRune(w.rest[:0], r)
	}
	if n > 0 {
		err = nil
	}
	return n, err
}

// latin reads what Windows wrote before that.
type latin struct {
	r    *bufio.Reader
	rest []byte
}

const cp1252 = "€\u0081‚ƒ„…†‡ˆ‰Š‹Œ\u008dŽ\u008f\u0090‘’“”•–—˜™š›œ\u009džŸ"

var high = []rune(cp1252)

func western(b byte) rune {
	if b >= 0x80 && b < 0xA0 {
		return high[b-0x80]
	}
	return rune(b)
}

func (l *latin) Read(p []byte) (n int, err error) {
	for n < len(p) {
		if len(l.rest) > 0 {
			k := copy(p[n:], l.rest)
			l.rest, n = l.rest[k:], n+k
			continue
		}
		b, e := l.r.ReadByte()
		if e != nil {
			err = e
			break
		}
		l.rest = utf8.AppendRune(l.rest[:0], western(b))
	}
	if n > 0 {
		err = nil
	}
	return n, err
}

func plain(p *page, r io.Reader) error {
	in, err := letters(r)
	if err != nil {
		return err
	}
	b := bufio.NewReader(in)
	zeros := 0
	for !p.full() {
		c, _, err := b.ReadRune()
		if err == io.EOF {
			return nil
		} else if err != nil {
			return err
		}
		if c == 0 {
			if zeros++; zeros > 100 {
				return ErrDamaged
			}
		}
		if c == Break {
			c = '\n' // here it isn't the end of a page anybody could turn to
		}
		p.add(c)
	}
	return nil
}

// ---- what has tags in it: HTML, and the XML inside of office files

// markup goes through it and says what comes: a piece of text, or a tag with what stands in it (at most the first 512 letters).
func markup(r io.Reader, text func(string), tag func(name, all string, end bool)) error {
	b, ok := r.(*bufio.Reader)
	if !ok {
		b = bufio.NewReaderSize(r, 32<<10)
	}
	bit := make([]byte, 0, 4<<10)
	flush := func() {
		if len(bit) > 0 {
			text(string(bit))
			bit = bit[:0]
		}
	}
	defer flush()
	for {
		c, err := b.ReadByte()
		if err == io.EOF {
			return nil
		} else if err != nil {
			return err
		}
		switch c {
		case '<':
			flush()
			if next, _ := b.Peek(8); bytes.HasPrefix(next, []byte("!--")) {
				if err := past(b, "-->"); err != nil {
					return end(err)
				}
				continue
			} else if string(next) == "![CDATA[" {
				b.Discard(8)
				var tail [2]byte // what is between, up to ]]>
				for {
					c, err := b.ReadByte()
					if err != nil {
						return end(err)
					}
					if c == '>' && tail == [2]byte{']', ']'} {
						bit = bit[:max(0, len(bit)-2)]
						break
					}
					tail[0], tail[1] = tail[1], c
					if bit = append(bit, c); len(bit) > 3<<10 && c < 0x80 && c != ']' {
						flush()
					}
				}
				flush()
				continue
			}
			in, quote := make([]byte, 0, 64), byte(0)
			for {
				c, err := b.ReadByte()
				if err != nil {
					return end(err)
				}
				if quote != 0 {
					if c == quote {
						quote = 0
					}
				} else if c == '"' || c == '\'' {
					quote = c
				} else if c == '>' {
					break
				}
				if len(in) < 512 {
					in = append(in, c)
				}
			}
			all := string(in)
			ending := strings.HasPrefix(all, "/")
			name := strings.TrimPrefix(all, "/")
			if i := strings.IndexAny(name, " \t\r\n/"); i >= 0 {
				name = name[:i]
			}
			name = strings.ToLower(name)
			tag(name, all, ending)
			if !ending && strings.HasSuffix(all, "/") {
				tag(name, all, true)
			} else if !ending && (name == "script" || name == "style") { // no tags in there, whatever it looks like
				if err := past(b, "</"+name); err != nil {
					return end(err)
				}
				tag(name, "/"+name, true)
				if err := past(b, ">"); err != nil {
					return end(err)
				}
			}
		case '&':
			ref, _ := b.Peek(32)
			if i := bytes.IndexByte(ref, ';'); i > 0 {
				if s := "&" + string(ref[:i+1]); html.UnescapeString(s) != s {
					bit = append(bit, html.UnescapeString(s)...)
					b.Discard(i + 1)
					continue
				}
			}
			bit = append(bit, c)
		default:
			if bit = append(bit, c); len(bit) > 3<<10 && c < 0x80 {
				flush()
			}
		}
	}
}

func end(err error) error {
	if err == io.EOF { // cut off in the middle: what was there is good
		return nil
	}
	return err
}

// past reads on until after the mark, in small or capital letters.
func past(b *bufio.Reader, mark string) error {
	at := 0
	for at < len(mark) {
		c, err := b.ReadByte()
		if err != nil {
			return err
		}
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		switch {
		case c == mark[at]:
			at++
		case at == 2 && c == '-': // three of them in a row
		case c == mark[0]:
			at = 1
		default:
			at = 0
		}
	}
	return nil
}

const inline = " a abbr b bdi bdo cite code data dfn em font i kbd mark q rp rt ruby s samp small span strong sub sup time tt u var wbr ins del big nobr "

func web(p *page, r io.Reader) error {
	skip := ""
	err := markup(&stopper{r, p}, func(s string) {
		if skip == "" {
			p.write(s)
		}
	}, func(name, all string, end bool) {
		switch {
		case skip != "":
			if end && name == skip {
				skip = ""
			}
		case !end && (name == "script" || name == "style" || name == "svg" || name == "template") && !strings.HasSuffix(all, "/"):
			skip = name
		case strings.Contains(inline, " "+name+" "):
		case name == "td" || name == "th":
			p.add(' ')
		default:
			p.add('\n')
		}
	})
	return err
}

// stopper ends the reading when there are enough words.
type stopper struct {
	io.Reader
	p *page
}

func (s *stopper) Read(b []byte) (int, error) {
	if s.p.full() {
		return 0, errFull
	}
	return s.Reader.Read(b)
}

// ---- RTF: words with commands between them

func rich(p *page, r io.Reader) error {
	b := bufio.NewReader(&stopper{r, p})
	if head, _ := b.Peek(5); string(head) != `{\rtf` {
		return ErrDamaged
	}
	depth, skip, after, left := 0, 0, 1, 0 // skip: the depth from which on nothing is for reading. after: how many letters stand in for a sign of Unicode
	var half rune
	say := func(r rune) {
		if left > 0 {
			left--
		} else if skip == 0 {
			p.add(r)
		}
	}
	for {
		c, err := b.ReadByte()
		if err != nil {
			return end(err)
		}
		switch c {
		case '{':
			depth++
		case '}':
			if depth == skip {
				skip = 0
			}
			if depth--; depth < 0 {
				return nil
			}
		case '\r', '\n':
		case '\\':
			if c, err = b.ReadByte(); err != nil {
				return end(err)
			}
			switch {
			case c == '\'':
				var two [2]byte
				if _, err := io.ReadFull(b, two[:]); err != nil {
					return nil
				}
				say(western(unhex(two[0])<<4 | unhex(two[1])))
			case c == '*': // a part others needn't understand
				if skip == 0 {
					skip = depth
				}
			case c == '~':
				say(' ')
			case c == '\\' || c == '{' || c == '}':
				say(rune(c))
			case c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z':
				word, n, minus, number := []byte{c}, 0, false, false
				for {
					if c, err = b.ReadByte(); err != nil {
						return end(err)
					}
					if (c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z') && !number && !minus {
						if len(word) < 32 {
							word = append(word, c)
						}
					} else if c == '-' && !number && !minus {
						minus = true
					} else if c >= '0' && c <= '9' {
						if number = true; n < 1<<20 {
							n = n*10 + int(c-'0')
						}
					} else {
						break
					}
				}
				if c != ' ' {
					b.UnreadByte()
				}
				if minus {
					n = -n
				}
				switch string(word) {
				case "par", "line", "sect", "row":
					left = 0
					say('\n')
				case "page":
					left = 0
					say('\n')
				case "tab", "cell":
					say(' ')
				case "uc":
					after = max(0, min(n, 10))
				case "u":
					if n < 0 {
						n += 1 << 16
					}
					left = 0
					if r := rune(n); utf16.IsSurrogate(r) {
						if half != 0 {
							say(utf16.DecodeRune(half, r))
							half = 0
						} else {
							half = r
						}
					} else {
						say(r)
					}
					left = after
				case "fonttbl", "colortbl", "stylesheet", "info", "pict", "object", "themedata", "listtable", "fldinst":
					if skip == 0 {
						skip = depth
					}
				case "bin":
					if n > 0 {
						if _, err := b.Discard(n); err != nil {
							return nil
						}
					}
				}
			}
		default:
			say(western(c))
		}
	}
}

func unhex(c byte) byte {
	switch {
	case c >= '0' && c <= '9':
		return c - '0'
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10
	}
	return 0
}
