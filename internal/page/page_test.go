package page

import (
	"strings"
	"testing"
)

func dests(text string) string {
	var out []string
	for _, l := range Links(text) {
		d := l.Dest
		if l.Embed {
			d = "!" + d
		}
		if got := strings.Trim(text[l.Start:l.End], "<>"); got != l.Dest {
			d += " AT " + got
		}
		out = append(out, d)
	}
	return strings.Join(out, " | ")
}

func TestLinks(t *testing.T) {
	for text, want := range map[string]string{
		"[a](b.md) and ![p](x/y.png \"T =300x\")":          "b.md | !x/y.png",
		"[a](<b c.md> \"t\") [z](a(b).md)":                 "b c.md | a(b).md",
		"`[a](b.md)` ``[a](`b.md)`` [c](d.md)":             "d.md",
		"```\n[a](b.md)\n```\n[c](d.md)":                   "d.md",
		"~~~ x\n[a](b.md)\n```\n[a](b.md)\n~~~\n[c](d.md)": "d.md",
		"> ```\n> [a](b.md)\n> ```\n> [c](d.md)":           "d.md",
		"\\[a](b.md) [c\\](x) [d](e.md)":                   "b.md | e.md",
		"[1]: some/file.md \"T\"\n[x][1]":                  "some/file.md",
		"[![pic](a.png)](b.md)":                            "!a.png | b.md",
		"[a]() [b](  c.md  ) [open](x":                     "c.md | x",
		"``` not a fence ``` [a](b.md)\n[c](d.md)":         "b.md | d.md",
		"no links ] ( here":                                "",
		"a[^1] b\n\n[^1]: see [c](d.md) x.md":              "d.md",
		"![p](x/y.png#right \"T =300x\")":                  "!x/y.png#right",
	} {
		if got := dests(text); got != want {
			t.Errorf("%q: %q, not %q", text, got, want)
		}
	}
}

func TestResolve(t *testing.T) {
	for _, x := range [][3]string{
		{"Documents", "Bread.md", "Documents/Bread.md"}, {"Documents/A", "../B/c%20d.md#x", "Documents/B/c d.md"}, {"", "K%C3%A4se.md", "Käse.md"}, {"", "Käse.md?x", "Käse.md"},
		{"A", "../../etc/passwd", ""}, {"A", "..", ""}, {"", "../x", ""}, {"A", "/etc/passwd", ""}, {"A", "https://example.com/a.md", ""}, {"A", "javascript:alert(1)", ""}, {"A", "mailto:a@b.c", ""}, {"A", "#here", ""},
		{"A", "%2e%2e/%2e%2e/x", ""}, {"A", "a%5Cb", ""}, {"A", "a%00b", ""}, {"A", "100%.md", "A/100%.md"}, {"A", "", ""}, {"A", "%ff.md", ""},
	} {
		if got, _ := Resolve(x[0], x[1]); got != x[2] {
			t.Errorf("%q in %q: %q, not %q", x[1], x[0], got, x[2])
		}
	}
	for _, p := range []string{"Documents/A/b c.md", "x.md", "Documents/A (1)/100% #1?.md", "Documents/Note: x.md", "Käse/日本 語.md", "Documents/<a> \"b\" [c].md"} {
		for _, dir := range []string{"", "Documents", "Documents/A", "Z/Y/X"} {
			a := Address(dir, p)
			if got, ok := Resolve(dir, a); !ok || got != p {
				t.Errorf("%q from %q is written %q, which means %q", p, dir, a, got)
			}
			if l := Links("[x](" + a + ")"); len(l) != 1 || l[0].Dest != a {
				t.Errorf("%q doesn't work in a link", a)
			}
		}
	}
}

func TestRewrite(t *testing.T) {
	move := func(from, to string) func(string) string {
		return func(p string) string {
			if p == from || strings.HasPrefix(p, from+"/") {
				return to + p[len(from):]
			}
			return p
		}
	}
	text := "# T\n[b](Bread.md) ![p](<Bread/a b.png> \"x\") `[b](Bread.md)` [o](Other.md#h) [w](https://x.org/Bread.md)\n"
	if got := Rewrite(text, "D", "D", move("D/Bread.md", "D/Käse (alt).md")); got != strings.Replace(text, "[b](Bread.md)", "[b](Käse%20%28alt%29.md)", 1) {
		t.Error(got)
	}
	if got := Rewrite(text, "D", "D", move("D/Bread", "D/Käse")); got != strings.Replace(text, "<Bread/a b.png>", "Käse/a%20b.png", 1) {
		t.Error(got)
	}
	if got := Rewrite(text, "D", "E/F", move("D/T.md", "E/F/T.md")); got != "# T\n[b](../../D/Bread.md) ![p](../../D/Bread/a%20b.png \"x\") `[b](Bread.md)` [o](../../D/Other.md#h) [w](https://x.org/Bread.md)\n" {
		t.Error(got)
	}
	if got := Rewrite(text, "D", "E", move("D", "E")); got != text {
		t.Error("a folder moved as a whole changes nothing inside of it: ", got)
	}
	for in, want := range map[string]string{
		"[Bread](Bread.md) [the Bread](Bread.md#top) [**Bread**](Bread.md)": `[Käse \[alt\]](Käse%20%5Balt%5D.md) [the Bread](Käse%20%5Balt%5D.md#top) [**Bread**](Käse%20%5Balt%5D.md)`,
		"![Bread](Bread.md) `[Bread](Bread.md)`":                            "![Bread](Käse%20%5Balt%5D.md) `[Bread](Bread.md)`",
		"[Bread](Bread/Rye.md) [Bread](Other.md)":                           "[Bread](Bread/Rye.md) [Bread](Other.md)",
		"[![Bread](Bread.md)](Bread.md)":                                    "[![Bread](Käse%20%5Balt%5D.md)](Käse%20%5Balt%5D.md)",
		"![x](Bread.md#right)":                                              "![x](Käse%20%5Balt%5D.md#right)", "[Bread]: Bread.md": "[Bread]: Käse%20%5Balt%5D.md",
		"Bread](Bread.md)": "Bread](Käse%20%5Balt%5D.md)",
	} {
		if got := Rewrite(in, "D", "D", move("D/Bread.md", "D/Käse [alt].md")); got != want {
			t.Errorf("%s: %s", in, got)
		}
	}
	if got := Rewrite(`[Salt \& Pepper \(old\)](Salt%20&%20Pepper%20%28old%29.md)`, "D", "D", move("D/Salt & Pepper (old).md", "D/Salt.md")); got != "[Salt](Salt.md)" {
		t.Error(got)
	}
	if got := Rewrite("[Bread](Bread.md)", "D", "D", move("D/Bread.md", "D/E/Bread.md")); got != "[Bread](E/Bread.md)" {
		t.Error(got)
	}
}

func TestPlain(t *testing.T) {
	text := "---\nicon: 🍞\ntags: x\n---\n# **Bread** and [butter](b.md)\n\n- [x] done\n> [!NOTE] quiet\n\n| a | b |\n|---|:-:|\n| 1 | 2 |\n\n```js\nlet x\n```\n![A pic](x.png \"t\") \\*star\\*"
	if got := Plain(text); got != "Bread and butter done quiet a b 1 2 let x A pic *star*" {
		t.Errorf("%q", got)
	}
	if got := Plain("[TOC]\n\nOne[^1].\n\n<details open>\n<summary>More</summary>\n\nInside\n\n</details>\n\n[^1]: Note"); got != "One . More Inside Note" && got != "One. More Inside Note" {
		t.Errorf("%q", got)
	}
	if Icon(text) != "🍞" || Icon("icon: x") != "" || Icon("---\nicon: \"🧀\"\n---") != "🧀" {
		t.Error("the icon")
	}
}

func TestName(t *testing.T) {
	for in, want := range map[string]string{"a/b": "a⁄b", " x\ty ": "x y", "": "Untitled", "..": "Untitled", ".env": "env", "a‮b": "ab", strings.Repeat("ä", 300): strings.Repeat("ä", 115)} {
		if got := Name(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}
