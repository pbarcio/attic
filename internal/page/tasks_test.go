package page

import (
	"fmt"
	"strings"
	"testing"
)

const checks = `---
icon: 🌱
- [ ] not this
---
- [ ] Buy **seeds** by 2027-03-01
- [x] [Dig](Garden/Bed.md) the bed
  - [ ] nested, @2027-02-28!
    1. [X] deeper

# Later ##

* [ ]
+ [ ] Plant 12027-03-011 trees
- [y] no
- []  no
- [ ](x.md) no
- \[ ] no
> - [ ] in a quote

` + "```" + `
- [ ] in code
` + "```" + `

Text

    - [ ] code as well

- item

  ~~~
  - [ ] code in a list
  ~~~

    - [ ] a child after a gap
## Last
1) [ ] Windows` + "\r\n"

func TestTasks(t *testing.T) {
	var got []string
	for _, x := range Tasks(checks) {
		got = append(got, fmt.Sprintf("%s|%s|%s|%v", x.Text, x.Under, x.Due, x.Done))
		if c := checks[x.at]; c != ' ' && c != 'x' && c != 'X' || checks[x.at-1] != '[' || checks[x.at+1] != ']' {
			t.Errorf("%q isn't at %d", x.Text, x.at)
		}
	}
	want := []string{"Buy seeds by 2027-03-01||2027-03-01|false", "Dig the bed|||true", "nested, @2027-02-28!||2027-02-28|false", "deeper|||true", "|Later||false", "Plant 12027-03-011 trees|Later||false", "in a quote|Later||false", "a child after a gap|Later||false", "Windows|Last||false"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("%s\n\ninstead of\n\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	// done, and not done again: nothing else changes
	now, n, ok := Tick(checks, 0, "Buy seeds by 2027-03-01", true)
	if !ok || n != 0 || now != strings.Replace(checks, "- [ ] Buy", "- [x] Buy", 1) {
		t.Error(now)
	}
	if back, _, ok := Tick(now, 0, "Buy seeds by 2027-03-01", false); !ok || back != checks {
		t.Error(back)
	}
	if same, _, ok := Tick(checks, 1, "Dig the bed", true); !ok || same != checks {
		t.Error("it was done already")
	}
	// somebody has written something above it
	if now, n, ok := Tick("- [ ] new\n- [ ] old\n", 0, "old", true); !ok || n != 1 || now != "- [ ] new\n- [x] old\n" {
		t.Error(now, n, ok)
	}
	for _, c := range []struct {
		text string
		n    int
		says string
	}{{"- [ ] a\n- [ ] a\n", 5, "a"}, {"- [ ] a\n", 0, "b"}, {"", 0, "a"}, {"- [ ] a\n", -1, "b"}} {
		if now, _, ok := Tick(c.text, c.n, c.says, true); ok || now != c.text {
			t.Errorf("%q: %q", c.text, now)
		}
	}
	if _, n, ok := Tick("- [ ] a\n- [ ] a\n", 1, "a", true); !ok || n != 1 {
		t.Error("the second of two that say the same")
	}

	for _, c := range [][2]string{{"", "- [ ] x y\n"}, {"\n\n", "- [ ] x y\n"}, {"Text", "Text\n\n- [ ] x y\n"}, {"- [ ] a\n", "- [ ] a\n- [ ] x y\n"}, {"- a\n\n\n", "- a\n- [ ] x y\n"}, {"- [ ] a\n  - [ ] b", "- [ ] a\n  - [ ] b\n- [ ] x y\n"}, {"# Head\n", "# Head\n\n- [ ] x y\n"}} {
		if got := AddTask(c[0], " x\n y "); got != c[1] {
			t.Errorf("%q: %q", c[0], got)
		}
	}
	Tasks(strings.Repeat("- [ ] a\n", 100000))
}
