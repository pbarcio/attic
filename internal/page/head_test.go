package page

import (
	"encoding/json"
	"os"
	"slices"
	"testing"
)

// The same file holds web/props.js to it: node tools/test/markdown.mjs
func TestHeads(t *testing.T) {
	b, err := os.ReadFile("testdata/heads.json")
	if err != nil {
		t.Fatal(err)
	}
	var all []struct {
		Text  string
		Props []Prop
		Set   []struct {
			Key    string
			Values []string
			List   bool
			Text   string
		}
	}
	if err := json.Unmarshal(b, &all); err != nil {
		t.Fatal(err)
	}
	for _, c := range all {
		got := Props(c.Text)
		if !slices.EqualFunc(got, c.Props, func(a, b Prop) bool {
			return a.Key == b.Key && a.List == b.List && a.Fixed == b.Fixed && slices.Equal(a.Values, b.Values)
		}) {
			t.Errorf("%q:\n got %+v\nwant %+v", c.Text, got, c.Props)
		}
		for _, s := range c.Set {
			if got := SetProp(c.Text, s.Key, s.Values, s.List); got != s.Text {
				t.Errorf("%q, %s = %q:\n got %q\nwant %q", c.Text, s.Key, s.Values, got, s.Text)
			} else if s.Values != nil && !(IsTags(s.Key) && len(s.Values) == 0) {
				if p := Props(got); !slices.ContainsFunc(p, func(p Prop) bool { return p.Fixed || slices.Equal(p.Values, s.Values) }) {
					t.Errorf("%q isn't read as %q again: %+v", got, s.Values, p)
				}
			}
		}
	}
	for in, want := range map[string]string{" Due: date ": "Due date", "#tag": "tag", "- x": "x", "a\nb": "a b", "[]": "", "Größe": "Größe"} {
		if got := PropName(in); got != want {
			t.Errorf("name %q: %q, want %q", in, got, want)
		}
	}
}
