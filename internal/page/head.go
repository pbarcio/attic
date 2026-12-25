package page

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The head of a page: tags and other properties, between two lines of --- at its beginning, written as other programs do it.
//
//	---
//	tags: [house, garden]
//	status: open
//	---
//
// Only the simple things of that way of writing are understood: a word, a number, a date, a list of them. What is more than
// that is Fixed: it is left exactly as it is. web/props.js does the same; testdata/heads.json holds both to it.

// Tags is the property that has the tags.
const Tags = "tags"

// Prop is one property.
type Prop struct {
	Key    string
	Values []string // one, or as many as the list has
	List   bool
	Fixed  bool // it can't be changed here
	block  bool // each value of the list has a line of its own
	a, b   int  // which lines
}

var (
	propLine = regexp.MustCompile(`^([^\s#:\-\[\]{}"'&*!|>%@` + "`" + `,?][^:]*?)[ \t]*:(?:[ \t]+(.*))?$`)
	propItem = regexp.MustCompile(`^[ \t]*-(?:[ \t]+(.*))?$`)
	propPair = regexp.MustCompile(`^[^\s"'{][^:]*:(?:\s|$)`)
	propNote = regexp.MustCompile(`\s#.*$`)
	field    = regexp.MustCompile(`^\{\{[^{}]*\}\}`) // of a template
	quoteIt  = regexp.MustCompile(`^[,\[\]{}#&*!|>'"%@` + "`" + `]|^[-?:](\s|$)|:(\s|$)|\s#|^(?i:null|~)$`)
)

// scalar is what one value says; ok is false if it is more than a value.
func scalar(s string) (v string, ok bool) {
	s = strings.TrimSpace(s)
	if s == "" || field.MatchString(s) {
		return s, true
	}
	switch s[0] {
	case '"', '\'':
		v, rest, ok := quoted(s)
		if rest = strings.TrimSpace(rest); !ok || (rest != "" && rest[0] != '#') {
			return "", false
		}
		return v, true
	case '[', ']', '{', '}', '&', '*', '!', '|', '>', '%', '@', '`', ',':
		return "", false
	}
	if s = strings.TrimSpace(propNote.ReplaceAllString(s, "")); s == "~" || strings.EqualFold(s, "null") {
		s = ""
	}
	return s, true
}

// quoted reads what stands in quotes at the beginning, and gives what comes after them.
func quoted(s string) (v, rest string, ok bool) {
	var b strings.Builder
	q := s[0]
	for i := 1; i < len(s); i++ {
		switch {
		case s[i] == q && q == '\'' && i+1 < len(s) && s[i+1] == q:
			b.WriteByte(q)
			i++
		case s[i] == q:
			return strings.TrimSpace(b.String()), s[i+1:], true
		case s[i] == '\\' && q == '"' && i+1 < len(s):
			if i++; strings.IndexByte("ntr", s[i]) >= 0 {
				b.WriteByte(' ')
			} else {
				b.WriteByte(s[i])
			}
		default:
			b.WriteByte(s[i])
		}
	}
	return "", "", false
}

// flow reads [a, b].
func flow(s string) (out []string, ok bool) {
	out = []string{}
	for s = strings.TrimSpace(s[1:]); ; {
		if s == "" {
			return nil, false
		}
		if s[0] == ']' {
			rest := strings.TrimSpace(s[1:])
			return out, rest == "" || rest[0] == '#'
		}
		v := ""
		if s[0] == '"' || s[0] == '\'' {
			if v, s, ok = quoted(s); !ok {
				return nil, false
			}
			s = strings.TrimSpace(s)
		} else {
			n := len(field.FindString(s))
			if i := strings.IndexAny(s[n:], ",]"); i >= 0 {
				v, s = strings.TrimSpace(s[:n+i]), s[n+i:]
			} else {
				return nil, false
			}
			if v, ok = scalar(v); !ok || propPair.MatchString(v) {
				return nil, false
			}
		}
		if s == "" || (s[0] != ',' && s[0] != ']') {
			return nil, false
		}
		if v != "" {
			out = append(out, v)
		}
		if s[0] == ',' {
			s = strings.TrimSpace(s[1:])
		}
	}
}

// split takes the head of a page apart: its lines without the two of ---, and what comes after it.
func split(text string) (lines []string, eol, rest string, has bool) {
	h := head.FindString(text)
	eol = "\n"
	if strings.Contains(h, "\r\n") {
		eol = "\r\n"
	}
	if h == "" {
		return nil, eol, text, false
	}
	lines = strings.Split(strings.ReplaceAll(strings.TrimSuffix(h, "\n"), "\r", ""), "\n")
	return lines[1 : len(lines)-1], eol, text[len(h):], true
}

// Props are the properties of a page, in their order. Tags are always a list, however they are written.
func Props(text string) []Prop {
	lines, _, _, _ := split(text)
	return props(lines)
}

func props(lines []string) []Prop {
	var out []Prop
	for i := 0; i < len(lines); {
		m := propLine.FindStringSubmatch(lines[i])
		if m == nil {
			i++
			continue
		}
		p := Prop{Key: m[1], a: i}
		var more []string
		for i++; i < len(lines); i++ { // what belongs to it stands further in, or is a list
			l := lines[i]
			if t := strings.TrimSpace(l); t == "" || (l[0] != ' ' && l[0] != '\t' && l != "-" && !strings.HasPrefix(l, "- ")) {
				break
			}
			more = append(more, l)
		}
		p.b = i
		v := strings.TrimSpace(m[2])
		if strings.HasPrefix(v, "#") && !IsTags(p.Key) { // a note
			v = ""
		}
		switch {
		case len(more) > 0:
			p.List, p.block = true, true
			if v != "" {
				p.Fixed = true
			}
			for _, l := range more {
				if t := strings.TrimSpace(l); t[0] == '#' {
					continue
				}
				x := propItem.FindStringSubmatch(l)
				if x == nil {
					p.Fixed = true
					break
				}
				s, ok := scalar(x[1])
				if t := strings.TrimSpace(x[1]); !ok || propPair.MatchString(t) && !field.MatchString(t) {
					p.Fixed = true
					break
				}
				if s != "" {
					p.Values = append(p.Values, s)
				}
			}
			if p.Fixed {
				p.List, p.Values = false, []string{strings.Join(strings.Fields(v+" "+strings.Join(more, " ")), " ")}
			}
		case v != "" && v[0] == '[':
			p.List = true
			var ok bool
			if p.Values, ok = flow(v); !ok {
				p.List, p.Fixed, p.Values = false, true, []string{v}
			}
		default:
			s, ok := scalar(v)
			if !ok || (IsTags(p.Key) && v != "" && v[0] != '"' && v[0] != '\'') { // "#a, #b" are two tags, not a note
				s = v
			}
			p.Fixed, p.Values = !ok, []string{s}
		}
		if IsTags(p.Key) && !p.Fixed {
			if !p.List {
				p.Values = strings.Split(p.Values[0], ",")
			}
			p.List, p.Values = true, CleanTags(p.Values)
		}
		if !slices.ContainsFunc(out, func(x Prop) bool { return x.Key == p.Key }) { // the first one counts
			out = append(out, p)
		}
	}
	return out
}

// IsTags says whether a property is the one with the tags.
func IsTags(key string) bool { return strings.EqualFold(key, "tags") || strings.EqualFold(key, "tag") }

// CleanTags makes tags of what was written: without the #, and none of them twice.
func CleanTags(list []string) []string {
	out := []string{}
	for _, t := range list {
		if t = strings.Join(strings.Fields(strings.TrimLeft(strings.TrimSpace(t), "#")), " "); t != "" && !slices.ContainsFunc(out, func(x string) bool { return strings.EqualFold(x, t) }) {
			out = append(out, t)
		}
	}
	return out
}

// PropName is a name one can give a property; "" if there is nothing left of it.
func PropName(s string) string {
	s = strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if r == ':' || r == '#' || unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)), " ")
	s = strings.TrimLeft(s, "-[]{}\"'&*!|>%@`,? ")
	for utf8.RuneCountInString(s) > 60 {
		_, n := utf8.DecodeLastRuneInString(s)
		s = strings.TrimSpace(s[:len(s)-n])
	}
	return s
}

func put(v string, list bool) string {
	v = strings.Join(strings.Fields(v), " ")
	if f := field.FindString(v); f != "" && len(f) == len(v) {
		return v
	}
	if quoteIt.MatchString(v) || (list && strings.ContainsAny(v, ",[]{}")) {
		return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(v) + `"`
	}
	return v
}

// SetProp gives a property another value, and leaves everything else as it is. With no values at all it is taken out. One that
// is Fixed isn't touched.
func SetProp(text, key string, values []string, list bool) string {
	lines, eol, rest, has := split(text)
	var old *Prop
	for _, p := range props(lines) {
		if p.Key == key || (IsTags(key) && IsTags(p.Key)) {
			old = &p
			break
		}
	}
	var now []string
	switch {
	case old != nil && old.Fixed:
		return text
	case values == nil || (IsTags(key) && len(values) == 0):
		if old == nil {
			return text
		}
	case !list:
		now = []string{strings.TrimRight(key+": "+put(values[0], false), " ")}
	default:
		if old != nil {
			key = old.Key
		}
		if old != nil && old.block && len(values) > 0 {
			now = []string{key + ":"}
			for _, v := range values {
				now = append(now, "  - "+put(v, false))
			}
			break
		}
		all := make([]string, len(values))
		for i, v := range values {
			all[i] = put(v, true)
		}
		now = []string{key + ": [" + strings.Join(all, ", ") + "]"}
	}
	if old != nil {
		lines = slices.Concat(lines[:old.a], now, lines[old.b:])
	} else {
		lines = append(slices.Clone(lines), now...)
	}
	if len(strings.TrimSpace(strings.Join(lines, ""))) == 0 {
		return strings.TrimPrefix(rest, eol)
	}
	h := "---" + eol + strings.Join(append(lines, "---"), eol) + eol
	if !has {
		h += eol
	}
	return h + rest
}
