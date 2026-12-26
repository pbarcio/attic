package text

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// The signs around a word that was looked for.
const (
	open1  = "\x02"
	close1 = "\x03"
)

const (
	before = 70  // letters in front of the first word
	around = 240 // in all
	hits   = 3000
)

// Find gives the passage in which most of the words are, close together, and the page it is on (0 if there is only one). The
// words are folded, and so is what they are compared with; the beginning of a word is enough.
func Find(s string, words []string, fold func(string) string) (bit string, page int) {
	type hit struct{ at, end, word, page int }
	var all []hit
	paged := strings.IndexByte(s, Break) >= 0
	pages, count := 1, make([]int, len(words))
	for i := 0; i < len(s) && len(all) < hits; {
		r, n := utf8.DecodeRuneInString(s[i:])
		if !letter(r) {
			if r == Break {
				pages++
			}
			i += n
			continue
		}
		from, plain := i, true
		for i < len(s) {
			r, n = utf8.DecodeRuneInString(s[i:])
			if !letter(r) {
				break
			}
			plain = plain && r < 0x80
			i += n
		}
		w := s[from:i]
		if plain {
			c := w[0]
			if c >= 'A' {
				c |= 0x20
			}
			if !starts(words, c) {
				continue // most of them, without another look
			}
			w = strings.ToLower(w)
		} else {
			w = fold(w)
		}
		for k, x := range words {
			if strings.HasPrefix(w, x) {
				if count[k]++; count[k] <= hits/len(words) { // one that is everywhere doesn't hide the others
					all = append(all, hit{from, i, k, pages})
				}
				break
			}
		}
	}
	if len(all) == 0 {
		return "", 0
	}
	best, most := 0, 0
	for i := range all {
		seen, n := uint64(0), 0
		for j := i; j < len(all) && all[j].end-all[i].at <= around-before && all[j].page == all[i].page; j++ {
			if b := uint64(1) << all[j].word; seen&b == 0 {
				seen, n = seen|b, n+1
			}
		}
		if n > most {
			best, most = i, n
		}
	}
	h := all[best]
	from, to := max(0, h.at-before), min(len(s), h.at-min(h.at, before)+around)
	if i := strings.LastIndexByte(s[from:h.at], Break); i >= 0 {
		from += i + 1
	} else if from > 0 {
		if i := strings.IndexFunc(s[from:h.at], unicode.IsSpace); i >= 0 { // not through the middle of a word
			from += i + 1
		} else {
			from = h.at
		}
	}
	if i := strings.IndexByte(s[h.end:max(to, h.end)], Break); i >= 0 {
		to = h.end + i
	} else if to < len(s) {
		if i := strings.LastIndexFunc(s[h.end:max(to, h.end)], unicode.IsSpace); i >= 0 {
			to = h.end + i
		} else {
			to = h.end
		}
	}
	var b strings.Builder
	if from > 0 && s[from-1] != Break {
		b.WriteString("… ")
	}
	at := from
	for _, x := range all {
		if x.at < from {
			continue
		} else if x.end > to {
			break
		}
		b.WriteString(s[at:x.at] + open1 + s[x.at:x.end] + close1)
		at = x.end
	}
	b.WriteString(s[at:to])
	if to < len(s) && s[to] != Break {
		b.WriteString(" …")
	}
	if paged {
		page = h.page
	}
	return strings.NewReplacer("\n", " ", string(Break), " ").Replace(b.String()), page
}

func starts(words []string, c byte) bool {
	for _, w := range words {
		if w[0] == c {
			return true
		}
	}
	return false
}

func letter(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.Is(unicode.M, r)
}
