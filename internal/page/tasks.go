package page

import (
	"regexp"
	"strings"
)

// Task is an item of a checklist: "- [ ] Water the plants 2027-03-01".
type Task struct {
	Text  string // without signs
	Under string // the heading above it
	Due   string // the first date in it, as 2027-03-01
	Done  bool
	at    int // where its x or space stands in the text
}

var (
	task    = regexp.MustCompile(`^[ \t>]*(?:[-*+]|\d{1,9}[.)])[ \t]+\[([ xX])\](?:[ \t]+(.*))?$`)
	item    = regexp.MustCompile(`^[ \t>]*(?:[-*+]|\d{1,9}[.)])(?:[ \t]|$)`)
	heading = regexp.MustCompile(`^[ >]{0,6}#{1,6}[ \t]+(.*?)[ \t]*#*$`)
	date    = regexp.MustCompile(`(?:^|[^\d-])(\d{4}-(?:0[1-9]|1[0-2])-(?:0[1-9]|[12]\d|3[01]))(?:$|[^\d-])`)
)

// Tasks finds the items of all checklists of a page, in their order. What stands in code isn't one.
func Tasks(text string) (out []Task) {
	at := len(head.FindString(text))
	fence, under, list := "", "", false
	for at < len(text) {
		end := strings.IndexByte(text[at:], '\n')
		if end < 0 {
			end = len(text)
		} else {
			end += at
		}
		raw, from := strings.TrimSuffix(text[at:end], "\r"), at
		at = end + 1
		line := strings.TrimLeft(raw, " \t>")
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
		case strings.TrimSpace(line) == "":
		case !list && (strings.HasPrefix(raw, "    ") || strings.HasPrefix(raw, "\t")): // code as well, unless it belongs to a list
		default:
			if m := heading.FindStringSubmatch(raw); m != nil {
				under, list = Plain(m[1]), false
				continue
			}
			if m := task.FindStringSubmatchIndex(raw); m != nil {
				t := Task{Under: under, Done: raw[m[2]] != ' ', at: from + m[2]}
				if m[4] >= 0 {
					t.Text = Plain(raw[m[4]:m[5]])
					if d := date.FindStringSubmatch(t.Text); d != nil {
						t.Due = d[1]
					}
				}
				out = append(out, t)
			}
			if item.MatchString(raw) {
				list = true
			} else if raw[0] != ' ' && raw[0] != '\t' {
				list = false
			}
		}
	}
	return out
}

// Tick says that an item is done, or that it isn't after all. It is the one with the number n (from 0) if that one still says
// what it said; otherwise the only one that says so. ok is false if there is none, or more than one.
func Tick(text string, n int, says string, done bool) (out string, now int, ok bool) {
	all := Tasks(text)
	if n < 0 || n >= len(all) || all[n].Text != says {
		n = -1
		for i, t := range all {
			if t.Text != says {
				continue
			} else if n >= 0 {
				return text, 0, false
			}
			n = i
		}
	}
	if n < 0 {
		return text, 0, false
	}
	if all[n].Done == done {
		return text, n, true
	}
	sign := " "
	if done {
		sign = "x"
	}
	return text[:all[n].at] + sign + text[all[n].at+1:], n, true
}

// AddTask puts a new item at the end of a page.
func AddTask(text, says string) string {
	line := "- [ ] " + strings.Join(strings.Fields(says), " ") + "\n"
	was := strings.TrimRight(text, " \t\r\n")
	if was == "" {
		return line
	}
	last := was[strings.LastIndexByte(was, '\n')+1:]
	if item.MatchString(last) && !strings.HasPrefix(strings.TrimLeft(last, " \t"), ">") {
		return was + "\n" + line
	}
	return was + "\n\n" + line
}
