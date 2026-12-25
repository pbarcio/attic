package app

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/pbarcio/attic/internal/page"
)

// Tags and properties stand in the head of a page, in its file. They are in the database once more, for finding pages by them.

const (
	propMost  = 300 // values of one page that are looked at
	propLong  = 500 // letters of a value that can be found
	propIcon  = "icon"
	tagLength = 80
)

// propsIn writes down the properties of a page.
func propsIn(tx *sql.Tx, id int64, text string) error {
	if _, err := tx.Exec("DELETE FROM page_props WHERE page = ?", id); err != nil {
		return err
	}
	n := 0
	for _, p := range page.Props(text) {
		if p.Key == propIcon || p.Fixed {
			continue
		}
		key, low := p.Key, fold(p.Key)
		if page.IsTags(key) {
			key, low = page.Tags, page.Tags
		}
		for _, v := range p.Values {
			if n++; n > propMost {
				return nil
			}
			v = cut(v, propLong)
			if _, err := tx.Exec("INSERT INTO page_props (page, pos, key, value, list, low, folded) VALUES (?, ?, ?, ?, ?, ?, ?)", id, n, key, v, p.List, low, fold(v)); err != nil {
				return err
			}
		}
	}
	return nil
}

func cut(s string, n int) string {
	for i := range s {
		if n--; n < 0 {
			return s[:i]
		}
	}
	return s
}

// about is what the list of all pages says about one.
type about struct {
	Tags  []string       `json:"tags,omitempty"`
	Props map[string]any `json:"props,omitempty"`
}

func (a *about) add(key, value string, list bool) {
	if key == page.Tags {
		a.Tags = append(a.Tags, value)
		return
	}
	if a.Props == nil {
		a.Props = map[string]any{}
	}
	if !list {
		a.Props[key] = value
		return
	}
	have, _ := a.Props[key].([]string)
	a.Props[key] = append(have, value)
}

func (c *call) abouts(key string) (map[string]about, error) {
	rows, err := c.a.db.Query("SELECT p.path, x.key, x.value, x.list FROM page_props x JOIN pages p ON p.id = x.page WHERE p.space = ? ORDER BY x.page, x.pos", key)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]about{}
	for rows.Next() {
		var p, k, v string
		var list bool
		if err := rows.Scan(&p, &k, &v, &list); err != nil {
			return nil, err
		}
		x := out[p]
		x.add(k, v, list)
		out[p] = x
	}
	return out, rows.Err()
}

func tagsOf(text string) []string {
	for _, p := range page.Props(text) {
		if page.IsTags(p.Key) && !p.Fixed {
			return p.Values
		}
	}
	return []string{}
}

func propsOf(text string) map[string]any {
	a := about{Props: map[string]any{}}
	for _, p := range page.Props(text) {
		if p.Key == propIcon || page.IsTags(p.Key) || p.Fixed {
			continue
		}
		if p.List {
			a.Props[p.Key] = p.Values
		} else {
			a.Props[p.Key] = p.Values[0]
		}
	}
	return a.Props
}

// pageProps changes tags and properties of a page, and nothing else of it.
func (c *call) pageProps() error {
	var q struct {
		Space, Path string
		Tags        *[]string
		Add, Remove []string
		Props       map[string]json.RawMessage
	}
	if err := c.read(&q); err != nil {
		return err
	}
	s, p, err := c.where(q.Space, q.Path)
	if err != nil {
		return err
	}
	if len(q.Props) > 100 || len(q.Add)+len(q.Remove) > 200 || (q.Tags != nil && len(*q.Tags) > 200) {
		return no(400, "long")
	}
	set := make([]func(string) (string, error), 0, len(q.Props))
	for _, k := range slices.Sorted(maps.Keys(q.Props)) {
		name := page.PropName(k)
		if name == "" || page.IsTags(name) || name == propIcon {
			return no(400, "question")
		}
		values, list, err := given(q.Props[k])
		if err != nil {
			return err
		}
		set = append(set, func(t string) (string, error) {
			for _, x := range page.Props(t) {
				if x.Key == name && x.Fixed {
					return "", no(409, "fixed")
				}
			}
			return page.SetProp(t, name, values, list), nil
		})
	}
	c.a.pageMu.Lock()
	defer c.a.pageMu.Unlock()
	was, e, err := c.a.readPage(s, p)
	if err != nil {
		return err
	}
	text := was
	if q.Tags != nil || len(q.Add)+len(q.Remove) > 0 {
		tags := tagsOf(was)
		if q.Tags != nil {
			tags = *q.Tags
		}
		drop := page.CleanTags(q.Remove)
		tags = slices.DeleteFunc(page.CleanTags(append(slices.Clone(tags), q.Add...)), func(t string) bool {
			return slices.ContainsFunc(drop, func(x string) bool { return strings.EqualFold(x, t) })
		})
		for _, t := range tags {
			if len([]rune(t)) > tagLength {
				return no(400, "long")
			}
		}
		if text, err = newTags(text, tags); err != nil {
			return err
		}
	}
	for _, f := range set {
		if text, err = f(text); err != nil {
			return err
		}
	}
	at := e.Time.Unix()
	if text != was {
		if at, err = c.pagePut(s, p, e, text, false, 0); err != nil {
			return err
		}
	}
	return c.json(map[string]any{"rev": rev(text), "time": at, "tags": tagsOf(text), "props": propsOf(text)})
}

func newTags(text string, tags []string) (string, error) {
	for _, x := range page.Props(text) {
		if page.IsTags(x.Key) && x.Fixed {
			return "", no(409, "fixed")
		}
	}
	return page.SetProp(text, page.Tags, tags, true), nil
}

// given reads a value out of a question: words, a number, yes or no, a list of words, or null for "take it away".
func given(raw json.RawMessage) (values []string, list bool, err error) {
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return nil, false, no(400, "question")
	}
	one := func(v any) (string, bool) {
		switch v := v.(type) {
		case string:
			return v, len(v) <= 4*propLong
		case bool:
			return strconv.FormatBool(v), true
		case float64:
			return strconv.FormatFloat(v, 'f', -1, 64), true
		}
		return "", false
	}
	switch v := v.(type) {
	case nil:
		return nil, false, nil
	case []any:
		out := []string{}
		for _, x := range v {
			s, ok := one(x)
			if !ok || len(out) == propMost {
				return nil, false, no(400, "question")
			}
			if s = strings.TrimSpace(s); s != "" {
				out = append(out, s)
			}
		}
		return out, true, nil
	default:
		s, ok := one(v)
		if !ok {
			return nil, false, no(400, "question")
		}
		return []string{s}, false, nil
	}
}

// tags are all tags with how many pages have them, and all other properties with what they say.
func (c *call) tags() error {
	type value struct {
		Value string `json:"value"`
		Pages int    `json:"pages"`
	}
	type prop struct {
		Name   string  `json:"name"`
		Pages  int     `json:"pages"`
		List   bool    `json:"list,omitempty"`
		Values []value `json:"values"`
	}
	rows, err := c.a.db.Query("SELECT max(x.key), x.low, max(x.value), count(DISTINCT x.page), max(x.list) FROM page_props x JOIN pages p ON p.id = x.page WHERE p.space IN (?, ?) GROUP BY x.low, x.folded ORDER BY count(DISTINCT x.page) DESC, x.folded", c.p.Slug, c.a.shared(c.p))
	if err != nil {
		return err
	}
	defer rows.Close()
	all, order := map[string]*prop{}, []string{}
	for rows.Next() {
		var key, low string
		var v value
		var list bool
		if err := rows.Scan(&key, &low, &v.Value, &v.Pages, &list); err != nil {
			return err
		}
		p := all[low]
		if p == nil {
			p = &prop{Name: key, Values: []value{}}
			all[low] = p
			order = append(order, low)
		}
		p.List = p.List || list
		if v.Value != "" && (low == page.Tags || len(p.Values) < 100) {
			p.Values = append(p.Values, v)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	many, err := c.marks("SELECT x.low, count(DISTINCT x.page) FROM page_props x JOIN pages p ON p.id = x.page WHERE p.space IN (?, ?) GROUP BY x.low", c.p.Slug, c.a.shared(c.p))
	if err != nil {
		return err
	}
	tags, others := []value{}, []*prop{}
	for _, low := range order {
		all[low].Pages = many[low]
		if low == page.Tags {
			tags = all[low].Values
		} else {
			others = append(others, all[low])
		}
	}
	return c.json(map[string]any{"tags": tags, "props": others})
}

// tagChange gives a tag another name on all pages, or takes it away.
func (c *call) tagChange() error {
	var q struct{ From, To string }
	if err := c.read(&q); err != nil {
		return err
	}
	from, to := page.CleanTags([]string{q.From}), page.CleanTags([]string{q.To})
	if len(from) == 0 {
		return no(400, "question")
	}
	if len(to) > 0 && len([]rune(to[0])) > tagLength {
		return no(400, "long")
	}
	rows, err := c.a.db.Query("SELECT DISTINCT p.space, p.path FROM page_props x JOIN pages p ON p.id = x.page WHERE p.space IN (?, ?) AND x.low = ? AND x.folded = ? ORDER BY p.space, p.path", c.p.Slug, c.a.shared(c.p), page.Tags, fold(from[0]))
	if err != nil {
		return err
	}
	var where []place
	for rows.Next() {
		var x place
		if err := rows.Scan(&x.Space, &x.Path); err != nil {
			rows.Close()
			return err
		}
		where = append(where, x)
	}
	rows.Close()
	n := 0
	for _, x := range where {
		done, err := c.tagOn(x, from[0], to)
		if err != nil {
			return err
		}
		if done {
			n++
		}
	}
	return c.json(map[string]any{"pages": n})
}

func (c *call) tagOn(x place, from string, to []string) (bool, error) {
	s, err := c.a.disk.Space(x.Space)
	if err != nil {
		return false, err
	}
	c.a.pageMu.Lock()
	defer c.a.pageMu.Unlock()
	was, e, err := c.a.readPage(s, x.Path)
	if f := (fail{}); errors.Is(err, fs.ErrNotExist) || errors.As(err, &f) { // thrown away a moment ago
		return false, nil
	} else if err != nil {
		return false, err
	}
	var tags []string
	for _, t := range tagsOf(was) {
		if fold(t) == fold(from) {
			tags = append(tags, to...)
		} else {
			tags = append(tags, t)
		}
	}
	text, err := newTags(was, page.CleanTags(tags))
	if err != nil || text == was {
		return false, nil
	}
	_, err = c.pagePut(s, x.Path, e, text, false, 0)
	return err == nil, err
}

// ---- searching

// A question can say more than words: tag:house, #house, status:open, due:<2027-03-01, "two words":x, and each of them with a - in
// front for the pages where it isn't so.
var askedFor = regexp.MustCompile(`(?:^|\s)(-?)(?:#([^\s#]+)|(?:"([^"]+)"|([\p{L}\p{N}_][\p{L}\p{N}\p{M}_-]*)):(<=|>=|<|>)?(?:"([^"]*)"|(\S*)))`)

// filter takes those parts out of a question. What is left are words. A name no page has isn't one: "Note: this" is only words.
func (c *call) filter(q string) (words string, sqls []string, args []any, err error) {
	known, err := c.marks("SELECT DISTINCT x.low, 1 FROM page_props x JOIN pages p ON p.id = x.page WHERE p.space IN (?, ?)", c.p.Slug, c.a.shared(c.p))
	if err != nil {
		return "", nil, nil, err
	}
	at := 0
	var left strings.Builder
	for at < len(q) {
		m := askedFor.FindStringSubmatchIndex(q[at:])
		if m == nil {
			break
		}
		get := func(i int) string {
			if m[2*i] < 0 {
				return ""
			}
			return q[at+m[2*i] : at+m[2*i+1]]
		}
		low, op, v := fold(get(3)+get(4)), get(5), fold(get(6)+get(7))
		short, not := get(2) != "", ""
		if get(1) != "" {
			not = "NOT "
		}
		if short {
			low, v = page.Tags, fold(get(2))
		} else if page.IsTags(low) {
			low, v = page.Tags, strings.TrimLeft(v, "#")
		}
		begun := false // somebody is still writing it: "#hou"
		if low == page.Tags && op == "" && v != "" && v != "*" {
			n, err := c.marks("SELECT iif(x.folded = ?1 OR substr(x.folded, 1, length(?1) + 1) = ?1 || '/', 'is', 'begins'), 1 FROM page_props x JOIN pages p ON p.id = x.page WHERE p.space IN (?2, ?3) AND x.low = ?4 AND substr(x.folded, 1, length(?1)) = ?1", v, c.p.Slug, c.a.shared(c.p), page.Tags)
			if err != nil {
				return "", nil, nil, err
			}
			begun = n["is"] == 0
			short = short && len(n) == 0
		} else {
			short = false
		}
		if short || (known[low] == 0 && low != page.Tags) || (op+v == "" && at+m[1] < len(q)) { // "#5", "Note: this", "Status: unknown"
			left.WriteString(q[at : at+m[1]])
			at += m[1]
			continue
		}
		left.WriteString(q[at:at+m[0]] + " ")
		at += m[1]
		one, a := "x.low = ?", []any{low}
		switch n, isNumber := strconv.ParseFloat(v, 64); {
		case op != "" && isNumber == nil:
			one, a = one+" AND x.folded <> '' AND x.folded NOT GLOB '*[^0-9.-]*' AND x.folded NOT LIKE '%-%-%' AND CAST(x.folded AS REAL) "+op+" ?", append(a, n)
		case op != "":
			one, a = one+" AND x.folded <> '' AND x.folded "+op+" ?", append(a, v)
		case v == "" || v == "*": // it has one
			one += " AND x.folded <> ''"
		case low == page.Tags && !begun: // the tag, or one below it: house, house/garden
			one, a = one+" AND (x.folded = ? OR substr(x.folded, 1, length(?) + 1) = ? || '/')", append(a, v, v, v)
		default:
			one, a = one+" AND substr(x.folded, 1, length(?)) = ?", append(a, v, v)
		}
		sqls, args = append(sqls, " AND "+not+"EXISTS (SELECT 1 FROM page_props x WHERE x.page = p.id AND "+one+")"), append(args, a...)
	}
	left.WriteString(q[at:])
	return left.String(), sqls, args, nil
}

// inside searches what is written in the pages, and by their tags and properties.
func (c *call) inside() error {
	words, sqls, args, err := c.filter(c.query("q"))
	if err != nil {
		return err
	}
	var ask []string
	for _, w := range strings.FieldsFunc(words, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !unicode.Is(unicode.M, r) }) {
		ask = append(ask, `"`+w+`"*`) // only letters and digits: nothing in it means anything to the search
	}
	if len(ask)+len(sqls) == 0 || len(ask) > 10 || len(sqls) > 10 {
		return c.json(map[string]any{"items": []any{}})
	}
	q := "SELECT p.id, p.space, p.path, p.icon, p.mtime, substr(t.body, 1, 200) FROM pages p JOIN page_text t ON t.rowid = p.id WHERE p.space IN (?, ?)" + strings.Join(sqls, "") + " ORDER BY p.mtime DESC, p.path LIMIT 200"
	args = append([]any{c.p.Slug, c.a.shared(c.p)}, args...)
	if len(ask) > 0 {
		q = "SELECT p.id, p.space, p.path, p.icon, p.mtime, snippet(page_text, 1, char(2), char(3), '…', 24) FROM page_text JOIN pages p ON p.id = page_text.rowid WHERE page_text MATCH ? AND p.space IN (?, ?)" + strings.Join(sqls, "") + " ORDER BY bm25(page_text, 8.0, 1.0) LIMIT 50"
		args = append([]any{strings.Join(ask, " ")}, args...)
	}
	rows, err := c.a.db.Query(q, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	out, ids := []map[string]any{}, []int64{}
	for rows.Next() {
		var key, p, icon, bit string
		var id, at int64
		if err := rows.Scan(&id, &key, &p, &icon, &at, &bit); err != nil {
			return err
		}
		ids = append(ids, id)
		out = append(out, map[string]any{"space": c.spaceName(key), "path": p, "name": path.Base(p), "icon": icon, "time": at, "text": bit})
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows.Close()
	for i, id := range ids {
		tags, err := c.a.tagsOn(id)
		if err != nil {
			return err
		}
		if len(tags) > 0 {
			out[i]["tags"] = tags
		}
	}
	return c.json(map[string]any{"items": out})
}

func (a *App) tagsOn(id int64) (out []string, err error) {
	rows, err := a.db.Query("SELECT value FROM page_props WHERE page = ? AND low = ? ORDER BY pos", id, page.Tags)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var t string
		if err := rows.Scan(&t); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}
