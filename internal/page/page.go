// Package page knows what is inside of a page: a Markdown file with links to other pages and to files, written the way they
// are seen from its own folder. It works on the text as it is and changes nothing but the links it is asked to.
package page

import (
	"path"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Ext is the ending of a page.
const Ext = ".md"

// Is says whether a file is a page.
func Is(p string) bool { return len(p) > len(Ext) && strings.EqualFold(path.Ext(p), Ext) }

// Stem is the path of a page without its ending. A folder of that name holds the pages below it, and its pictures.
func Stem(p string) string { return p[:len(p)-len(Ext)] }

// Link is one place in a page that points to something.
type Link struct {
	Start, End int    // where the address stands in the text
	Dest       string // the address
	Embed      bool   // it is shown in the page: a picture
	angle      bool   // written as <address>
	from, to   int    // where its words stand; both 0 if it has none
}

// Links finds the links of a page. What stands in code isn't one.
func Links(text string) []Link {
	var out []Link
	fence := ""
	for at := 0; at < len(text); {
		end := strings.IndexByte(text[at:], '\n')
		if end < 0 {
			end = len(text)
		} else {
			end += at + 1
		}
		line := strings.TrimLeft(text[at:end], " \t>")
		mark := ""
		for _, c := range []string{"`", "~"} {
			if n := len(line) - len(strings.TrimLeft(line, c)); n >= 3 {
				mark = line[:n]
			}
		}
		switch {
		case fence != "":
			if mark != "" && mark[0] == fence[0] && len(mark) >= len(fence) && strings.TrimSpace(line[len(mark):]) == "" {
				fence = ""
			}
		case mark != "" && (mark[0] == '~' || !strings.Contains(line[len(mark):], "`")):
			fence = mark
		default:
			if m := define.FindStringSubmatchIndex(text[at:end]); m != nil {
				if l, ok := address(text, at+m[1]); ok {
					out = append(out, l)
				}
			}
			out = inLine(text, at, end, out)
		}
		at = end
	}
	return out
}

var define = regexp.MustCompile(`^ {0,3}\[[^\]^\n][^\]\n]*\]:[ \t]*`) // not a footnote, which begins with [^

func inLine(text string, at, end int, out []Link) []Link {
	for i := at; i < end; i++ {
		switch text[i] {
		case '\\':
			i++
		case '`': // code: goes on to as many ` as it began with. (One that ends on another line isn't looked for.)
			n := i
			for n < end && text[n] == '`' {
				n++
			}
			ticks := text[i:n]
			for j := n; j < end; {
				k := strings.Index(text[j:end], ticks)
				if k < 0 {
					break
				}
				k += j
				e := k + len(ticks)
				if (e >= end || text[e] != '`') && text[k-1] != '`' {
					n = e
					break
				}
				for e < end && text[e] == '`' {
					e++
				}
				j = e
			}
			i = n - 1
		case ']':
			if i+1 < end && text[i+1] == '(' {
				if l, ok := address(text[:end], i+2); ok {
					if n := opening(text, at, i); n >= 0 {
						l.from, l.to, l.Embed = n+1, i, n > at && text[n-1] == '!'
					}
					out = append(out, l)
				}
			}
		}
	}
	return out
}

// opening is where the [ stands that belongs to the ] at i; -1 if there is none.
func opening(text string, from, i int) int {
	depth := 0
	for j := i; j >= from; j-- {
		if j > from && text[j-1] == '\\' {
			continue
		}
		switch text[j] {
		case ']':
			depth++
		case '[':
			if depth--; depth == 0 {
				return j
			}
		}
	}
	return -1
}

func address(text string, i int) (Link, bool) {
	for i < len(text) && (text[i] == ' ' || text[i] == '\t') {
		i++
	}
	if i < len(text) && text[i] == '<' {
		n := strings.IndexAny(text[i+1:], ">\n")
		if n < 0 || text[i+1+n] != '>' {
			return Link{}, false
		}
		return Link{Start: i, End: i + n + 2, Dest: text[i+1 : i+1+n], angle: true}, true
	}
	depth, j := 0, i
	for ; j < len(text); j++ {
		c := text[j]
		if c == '\\' && j+1 < len(text) {
			j++
			continue
		}
		if c <= ' ' || (c == ')' && depth == 0) {
			break
		}
		if c == '(' {
			depth++
		} else if c == ')' {
			depth--
		}
	}
	return Link{Start: i, End: min(j, len(text)), Dest: text[i:min(j, len(text))]}, j > i
}

// Resolve is the path an address means, seen from a page in dir. ok is false for everything that isn't a file here:
// other websites, places in the same page, paths that lead out.
func Resolve(dir, dest string) (p string, ok bool) {
	dest, _ = part(dest)
	if dest == "" || dest[0] == '/' || dest[0] == '\\' || scheme.MatchString(dest) {
		return "", false
	}
	p, ok = decode(dest)
	if !ok || strings.ContainsAny(p, "\x00\\") {
		return "", false
	}
	p = path.Join(dir, p)
	if p == "." || p == ".." || strings.HasPrefix(p, "../") || strings.HasPrefix(p, "/") {
		return "", false
	}
	return p, true
}

var scheme = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9+.-]*:`)

// part cuts off what comes after the file: "#heading", "?x"
func part(dest string) (string, string) {
	if i := strings.IndexAny(dest, "#?"); i >= 0 {
		return dest[:i], dest[i:]
	}
	return dest, ""
}

func decode(s string) (string, bool) {
	if !strings.Contains(s, "%") {
		return s, utf8.ValidString(s)
	}
	b := make([]byte, 0, len(s))
	hex := func(c byte) int { return strings.IndexByte("0123456789abcdef", c|0x20) }
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+2 < len(s) {
			if x, y := hex(s[i+1]), hex(s[i+2]); x >= 0 && y >= 0 {
				b = append(b, byte(x<<4|y))
				i += 2
				continue
			}
		}
		b = append(b, s[i])
	}
	return string(b), utf8.Valid(b)
}

// Address is how a page in dir writes the path p.
func Address(dir, p string) string {
	from, to := strings.Split(dir, "/"), strings.Split(p, "/")
	if dir == "" {
		from = nil
	}
	for len(from) > 0 && len(to) > 1 && from[0] == to[0] {
		from, to = from[1:], to[1:]
	}
	var b strings.Builder
	b.WriteString(strings.Repeat("../", len(from)))
	for i, s := range to {
		if i > 0 {
			b.WriteByte('/')
		}
		for _, r := range s { // letters of every language stay readable
			if r > 0x20 && (r >= 0x80 && !unicode.IsSpace(r) || strings.ContainsRune("-._~!$&'*+,;=@", r) || r < 0x80 && (unicode.IsLetter(r) || unicode.IsDigit(r))) {
				b.WriteRune(r)
			} else {
				for _, c := range []byte(string(r)) {
					b.WriteString("%" + string("0123456789ABCDEF"[c>>4]) + string("0123456789ABCDEF"[c&15]))
				}
			}
		}
	}
	return b.String()
}

// Rewrite changes the links of a page that was in the folder was and is now in the folder is. where says where something
// is now. Links that are right as they are stay letter for letter. A link that has the title of a page as its words gets the new
// one along with it; one with words of its own keeps them.
func Rewrite(text, was, is string, where func(string) string) string {
	var b strings.Builder
	at := 0
	for _, l := range Links(text) {
		if l.Start < at {
			continue
		}
		old, ok := Resolve(was, l.Dest)
		if !ok {
			continue
		}
		now := where(old)
		if same, ok := Resolve(is, l.Dest); ok && same == now {
			continue
		}
		_, rest := part(l.Dest)
		if l.from >= at && l.to > l.from && !l.Embed && Is(old) && Is(now) {
			if was, is := path.Base(Stem(old)), path.Base(Stem(now)); was != is && Name(escaped.ReplaceAllString(text[l.from:l.to], "$1")) == was {
				b.WriteString(text[at:l.from])
				b.WriteString(special.ReplaceAllString(is, `\$0`))
				at = l.to
			}
		}
		b.WriteString(text[at:l.Start])
		b.WriteString(Address(is, now) + rest) // nothing in it needs the < > any more
		at = l.End
	}
	if at == 0 {
		return text
	}
	return b.String() + text[at:]
}

var (
	escaped = regexp.MustCompile("\\\\([!-/:-@\\[-`{-~])")
	special = regexp.MustCompile("[\\\\`*_\\[\\]<>~$=|&]")
)

var head = regexp.MustCompile(`^---[ \t]*\r?\n(?s:.*?\n)?---[ \t]*(?:\r?\n|$)`)

// Icon is the picture a page has given itself, in its head.
func Icon(text string) string {
	for _, l := range strings.Split(head.FindString(text), "\n") {
		if v, ok := strings.CutPrefix(l, "icon:"); ok {
			if v = strings.Trim(strings.TrimSpace(v), `"'`); utf8.RuneCountInString(v) <= 12 {
				return v
			}
		}
	}
	return ""
}

var (
	links = regexp.MustCompile(`!?\[((?:[^\]\\]|\\.)*)\]\((?:<[^>\n]*>|[^)\s]*)(?:\s+"[^"\n]*")?\)`)
	lines = regexp.MustCompile("(?m)^[ \t>]*(?:#{1,6}[ \t]+|[-*+][ \t]+(?:\\[[ xX]\\][ \t]+)?|\\d+[.)][ \t]+|```.*$|~~~.*$|\\|?[ \t]*:?-{3,}:?[-|: \t]*$|:::.*$|\\[![A-Za-z]+\\][ \t]*|\\\\$)")
	extra = regexp.MustCompile(`(?i)</?details[^>\n]*>|<summary>(.*?)</summary>|\[\^[^\]\s]+\]:?|(?m:^[ \t]*\[_?toc_?\]\]?[ \t]*$)`) // folded parts, footnotes, the list of contents
	marks = strings.NewReplacer("**", "", "~~", "", "==", "", "`", "", "|", " ", "&nbsp;", " ", "<br>", " ", "\\", "")
)

// Plain is the text of a page without the signs, for searching in it.
func Plain(text string) string {
	text = text[len(head.FindString(text)):]
	text = links.ReplaceAllString(text, "$1")
	text = extra.ReplaceAllString(text, "$1 ")
	text = lines.ReplaceAllString(text, "")
	return strings.Join(strings.Fields(marks.Replace(text)), " ")
}

// Name makes a file's name out of a title: a title can have a / in it, a name can't.
func Name(title string) string {
	s := strings.Map(func(r rune) rune {
		switch {
		case r == '/':
			return '⁄'
		case r == '\\':
			return '＼'
		case unicode.IsSpace(r):
			return ' '
		case unicode.IsControl(r), r >= 0x202A && r <= 0x202E, r >= 0x2066 && r <= 0x2069, r == utf8.RuneError:
			return -1
		}
		return r
	}, title)
	s = strings.Join(strings.Fields(s), " ")
	for len(s) > 230 { // with ending and number it has to stay below 255 bytes
		_, n := utf8.DecodeLastRuneInString(s)
		s = strings.TrimSpace(s[:len(s)-n])
	}
	if s = strings.TrimLeft(s, "."); s == "" {
		return "Untitled"
	}
	return s
}
