package app

import (
	"database/sql"
	"errors"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/pbarcio/attic/internal/disk"
	"github.com/pbarcio/attic/internal/page"
)

// Something shared with certain people who live here: a circle. The folder (or file, or page) stays where it is, in the files of
// whoever owns it. The others see it as a space of its own, "with-7", in which there is nothing but that one thing: they never hear in
// which folder it is, or what is beside it. So a path has two forms, the real one and theirs, and there are two rules:
//
//   - What comes in goes through where, or through look if somebody who may only look can do it too.
//   - What goes out goes through as (they have named the space themselves) or named (it is a list from everywhere). Lists out of the
//     database ask with sees.

const (
	circlePrefix = "with-"
	circleMost   = 100 // that somebody can be in; they are all looked at with every question
)

type circle struct {
	id        int64
	owner     int64
	by        string // the name of whoever it belongs to
	key, path string // where it really is
	change    bool   // whoever is asking may change it
}

func (g *circle) name() string { return circlePrefix + strconv.FormatInt(g.id, 10) }

// is says whether p is the very thing that is shared. The folder of a page is part of it.
func (g *circle) is(p string) bool {
	return p == g.path || page.Is(g.path) && p == page.Stem(g.path)
}

// holds says whether p is the thing, or in it.
func (g *circle) holds(p string) bool {
	return g.path != "" && (disk.Within(p, g.path) || page.Is(g.path) && disk.Within(p, page.Stem(g.path)))
}

// top is what stands in front of its name for the others: pages have to be in Documents to be pages, everything else is on top.
func (g *circle) top() string {
	if strings.HasPrefix(g.path, Documents+"/") {
		return Documents
	}
	return ""
}

// out makes the path somebody else sees out of the real one, and in goes the other way.
func (g *circle) out(p string) string {
	if d := disk.Dir(g.path); d != "" {
		p = strings.TrimPrefix(p, d+"/")
	}
	return disk.Join(g.top(), p)
}
func (g *circle) in(p string) (string, bool) {
	if t := g.top(); t != "" {
		var ok bool
		if p, ok = strings.CutPrefix(p, t+"/"); !ok {
			return "", false
		}
	}
	p = disk.Join(disk.Dir(g.path), p)
	return p, g.holds(p)
}

const circleRow = "SELECT g.id, g.owner, p.name, g.space, g.path, m.change FROM circle_people m JOIN circles g ON g.id = m.circle JOIN people p ON p.id = g.owner AND p.slug = g.space WHERE m.person = ? "

// circlesOf are the ones somebody is in. The best one comes first: where they may do more, and then the largest.
func (a *App) circlesOf(person int64) ([]circle, error) {
	rows, err := a.db.Query(circleRow+"ORDER BY m.change DESC, length(g.path), g.id LIMIT ?", person, circleMost)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []circle
	for rows.Next() {
		var g circle
		if err := rows.Scan(&g.id, &g.owner, &g.by, &g.key, &g.path, &g.change); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func (c *call) circles() []circle {
	if c.around == nil && c.p != nil {
		list, err := c.a.circlesOf(c.p.ID)
		if err != nil { // then they see nothing of it, which is the safe side
			c.a.log.Printf("what others share: %v", err)
		}
		c.around = append([]circle{}, list...)
	}
	return c.around
}

// circle finds one by the name somebody gave. Whoever it belongs to can use that name as well: a link others send them has it.
func (c *call) circle(name string) *circle {
	n, ok := strings.CutPrefix(name, circlePrefix)
	id, err := strconv.ParseInt(n, 10, 64)
	if !ok || err != nil {
		return nil
	}
	for i := range c.circles() {
		if c.around[i].id == id {
			return &c.around[i]
		}
	}
	g := circle{id: id, owner: c.p.ID, by: c.p.Name, key: c.p.Slug, change: true}
	if err := c.a.db.QueryRow("SELECT path FROM circles WHERE id = ? AND owner = ? AND space = ?", id, c.p.ID, c.p.Slug).Scan(&g.path); err != nil {
		return nil
	}
	return &g
}

// around is the circle through which somebody sees something of another person; nil if they don't, or if it is their own, or everybody's.
func (c *call) through(key, p string) *circle {
	for i, g := range c.circles() {
		if g.key == key && g.holds(p) {
			return &c.around[i]
		}
	}
	return nil
}

// mayChange says whether somebody may change what is there: their own, what everybody shares, and what somebody lets them change.
func (c *call) mayChange(key, p string) bool {
	if c.p != nil && (key == c.p.Slug || key == c.a.shared(c.p)) {
		return true
	}
	g := c.through(key, p) // the best comes first
	return g != nil && g.change
}

// theirs is for what only whoever something belongs to can do: links for everybody.
func (c *call) theirs(key string) error {
	if key != c.p.Slug && key != c.a.shared(c.p) {
		return no(403, "owner")
	}
	return nil
}

// as is the path of something in the space somebody has named.
func (c *call) as(space, p string) string {
	if g := c.circle(space); g != nil && g.holds(p) {
		return g.out(p)
	}
	return p
}

// named is what whoever is asking calls a place. If they don't see it, there is no name for it.
func (c *call) named(key, p string) (space, at string) {
	switch {
	case isShared(key):
		return "shared", p
	case c.p != nil && key == c.p.Slug:
		return "mine", p
	}
	if g := c.through(key, p); g != nil {
		return g.name(), g.out(p)
	}
	return "", ""
}

// sees is the condition for the rows of a table with space and path that somebody may see, or change.
func (c *call) sees(table string, change bool) (string, []any) {
	q, args := table+".space IN (?, ?)", []any{c.p.Slug, c.a.shared(c.p)}
	if q2, args2 := c.seesOthers(table, change); q2 != "" {
		return "(" + q + " OR " + q2 + ")", append(args, args2...)
	}
	return q, args
}

// seesOthers is the part of it that others share with them; "" if there is nothing.
func (c *call) seesOthers(table string, change bool) (string, []any) {
	var parts []string
	var args []any
	in := func(key, p string) {
		parts = append(parts, strings.ReplaceAll("(t.space = ? AND t.path = ?) OR (t.space = ? AND t.path > ? AND t.path < ?)", "t.", table+"."))
		args = append(args, key, p, key, p+"/", p+"0")
	}
	for _, g := range c.circles() {
		if change && !g.change {
			continue
		}
		if in(g.key, g.path); page.Is(g.path) {
			in(g.key, page.Stem(g.path))
		}
	}
	if parts == nil {
		return "", nil
	}
	return "(" + strings.Join(parts, " OR ") + ")", args
}

// shownRoots are the things others share with somebody, as they are on the disk now. A page may have a folder.
func (c *call) shownRoots(g *circle) (out []disk.Entry) {
	s, err := c.a.disk.Space(g.key)
	if err != nil {
		return nil
	}
	if e, err := s.Stat(g.path); err == nil {
		out = append(out, e)
	}
	if page.Is(g.path) {
		if e, err := s.Stat(page.Stem(g.path)); err == nil && e.Dir {
			out = append(out, e)
		}
	}
	return out
}

// rootItems are the same as things in a list.
func (c *call) rootItems(circles []circle) (out []item, err error) {
	for i := range circles {
		g := &circles[i]
		stars, err := c.marks("SELECT path, 1 FROM favorites WHERE person = ? AND space = ?", c.p.ID, g.key)
		if err != nil {
			return nil, err
		}
		for _, e := range c.shownRoots(g) {
			out = append(out, item{Space: g.name(), Path: g.out(e.Path), Name: e.Name, Folder: e.Dir, Size: e.Size, Time: e.Time.Unix(), Star: stars[e.Path] > 0, By: g.by, Look: !g.change, Root: true})
		}
	}
	return out, nil
}

// ---- who is in a circle

// seenBy are the names of everybody who sees something of one's own, because it is shared with them or lies in something that is.
func (c *call) seenBy(key, p string) (names []string, err error) {
	if c.p == nil || key != c.p.Slug {
		return nil, nil
	}
	rows, err := c.a.db.Query("SELECT g.path, m.person, p.name FROM circles g JOIN circle_people m ON m.circle = g.id JOIN people p ON p.id = m.person WHERE g.space = ? ORDER BY p.name, p.id", key)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	was := map[int64]bool{}
	for rows.Next() {
		var g circle
		var id int64
		var name string
		if err := rows.Scan(&g.path, &id, &name); err != nil {
			return nil, err
		}
		if g.holds(p) && !was[id] {
			was[id] = true
			names = append(names, name)
		}
	}
	return names, rows.Err()
}

type member struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Change bool   `json:"change"`
}

// with is what others share with somebody, what they share themselves, and who else there is.
func (c *call) with() error {
	type own struct {
		ID     int64    `json:"id"`
		Space  string   `json:"space"`
		Path   string   `json:"path"`
		Name   string   `json:"name"`
		Folder bool     `json:"folder"`
		Gone   bool     `json:"gone"`
		People []member `json:"people"`
	}
	theirs, err := c.rootItems(c.circles())
	if err != nil {
		return err
	}
	seen := map[string]bool{} // of a page only the page, not its folder as well
	theirs = slices.DeleteFunc(theirs, func(i item) bool { was := seen[i.Space]; seen[i.Space] = true; return was })
	rows, err := c.a.db.Query("SELECT g.id, g.path, m.person, p.name, m.change, coalesce(f.folder, 0), f.path IS NULL FROM circles g JOIN circle_people m ON m.circle = g.id JOIN people p ON p.id = m.person LEFT JOIN files f ON f.space = g.space AND f.path = g.path WHERE g.owner = ? AND g.space = ? ORDER BY g.created DESC, g.id DESC, p.name, p.id", c.p.ID, c.p.Slug)
	if err != nil {
		return err
	}
	defer rows.Close()
	mine := []own{}
	for rows.Next() {
		var o own
		var m member
		if err := rows.Scan(&o.ID, &o.Path, &m.ID, &m.Name, &m.Change, &o.Folder, &o.Gone); err != nil {
			return err
		}
		if n := len(mine); n == 0 || mine[n-1].ID != o.ID {
			o.Space, o.Name = "mine", path.Base(o.Path)
			mine = append(mine, o)
		}
		last := &mine[len(mine)-1]
		last.People = append(last.People, m)
	}
	if err := rows.Close(); err != nil {
		return err
	}
	rows, err = c.a.db.Query("SELECT id, name FROM people WHERE id <> ? AND disabled = 0 ORDER BY name, id", c.p.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	type person struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	}
	people := []person{}
	for rows.Next() {
		var p person
		if err := rows.Scan(&p.ID, &p.Name); err != nil {
			return err
		}
		people = append(people, p)
	}
	if theirs == nil {
		theirs = []item{}
	}
	return c.sayIf(rows.Err(), map[string]any{"with": theirs, "mine": mine, "people": people})
}

// withSet says who else sees something of one's own. Nobody: it is only one's own again.
func (c *call) withSet() error {
	var q struct {
		Space, Path string
		People      *[]struct {
			ID     int64
			Change bool
		}
	}
	if err := c.read(&q); err != nil {
		return err
	}
	s, p, err := c.where(q.Space, q.Path)
	if err != nil {
		return err
	}
	if s.Key != c.p.Slug { // what everybody shares has everybody in it already, and what is somebody else's is for them to share
		return no(403, "owner")
	}
	if p == "" {
		return no(400, "all")
	}
	if q.People == nil || len(*q.People) > 1000 {
		return no(400, "question")
	}
	e, err := s.Stat(p)
	if err != nil {
		return err
	} else if err := c.a.indexNew(s.Key, e); err != nil {
		return err
	}
	tx, err := c.a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := c.a.now().Unix()
	var id int64
	if err := tx.QueryRow("SELECT id FROM circles WHERE space = ? AND path = ?", s.Key, p).Scan(&id); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if len(*q.People) == 0 {
		if id != 0 {
			if _, err := tx.Exec("DELETE FROM circles WHERE id = ?", id); err != nil {
				return err
			}
		}
		if err := tx.Commit(); err != nil {
			return err
		}
		if id != 0 {
			c.a.lives.unseen(s.Key)
			c.note("withend", s.Key, p, "")
		}
		return c.json(map[string]any{"id": 0, "people": []member{}})
	}
	if id == 0 {
		res, err := tx.Exec("INSERT INTO circles (owner, space, path, created) VALUES (?, ?, ?, ?)", c.p.ID, s.Key, p, now)
		if err != nil {
			return err
		}
		id, _ = res.LastInsertId()
	}
	in := []member{}
	var fresh []member
	var ids []any
	for _, x := range *q.People {
		m := member{ID: x.ID, Change: x.Change}
		if x.ID == c.p.ID || slices.ContainsFunc(in, func(y member) bool { return y.ID == x.ID }) {
			return no(400, "question")
		}
		var was, many int
		if err := tx.QueryRow("SELECT name, (SELECT count(*) FROM circle_people WHERE circle = ?1 AND person = ?2), (SELECT count(*) FROM circle_people WHERE person = ?2) FROM people WHERE id = ?2 AND disabled = 0", id, x.ID).Scan(&m.Name, &was, &many); errors.Is(err, sql.ErrNoRows) {
			return no(404, "gone")
		} else if err != nil {
			return err
		}
		if was == 0 && many >= circleMost {
			return no(400, "long")
		}
		if _, err := tx.Exec("INSERT INTO circle_people (circle, person, change, since) VALUES (?, ?, ?, ?) ON CONFLICT DO UPDATE SET change = excluded.change", id, x.ID, x.Change, now); err != nil {
			return err
		}
		if in = append(in, m); was == 0 {
			fresh = append(fresh, m)
		}
		ids = append(ids, x.ID)
	}
	if _, err := tx.Exec("DELETE FROM circle_people WHERE circle = ? AND person NOT IN (?"+strings.Repeat(", ?", len(ids)-1)+")", append([]any{id}, ids...)...); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	c.a.lives.unseen(s.Key)
	called := e.Name
	if page.Is(p) {
		called = page.Stem(called)
	}
	for _, m := range fresh {
		c.note("with", s.Key, p, m.Name)
		what := "You can look at it. It is under Shared."
		if m.Change {
			what = "You can look at it and change it. It is under Shared."
		}
		c.a.tell(m.ID, c.p.Name+" shares “"+called+"” with you", what, c.a.circleAt(id, p, e.Dir))
	}
	return c.json(map[string]any{"id": id, "people": in})
}

// circleAt is the address at which the others find it.
func (a *App) circleAt(id int64, p string, folder bool) string {
	g := circle{id: id, path: p}
	at, kind := g.out(p), "files"
	switch {
	case page.Is(p):
		kind = "page"
	case folder && g.top() != "":
		kind = "docs"
	case !folder:
		return "/#/files/shared"
	}
	return "/#/" + kind + "/" + g.name() + escaped(at)
}

// withEnd: whoever it belongs to shares it with nobody any more, and whoever is in it goes.
func (c *call) withEnd() error {
	id := c.id()
	var p string
	if err := c.a.db.QueryRow("SELECT path FROM circles WHERE id = ? AND owner = ?", id, c.p.ID).Scan(&p); err == nil {
		if _, err := c.a.db.Exec("DELETE FROM circles WHERE id = ?", id); err != nil {
			return err
		}
		c.a.lives.unseen(c.p.Slug)
		c.note("withend", c.p.Slug, p, "")
		return nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	g := c.circle(circlePrefix + strconv.FormatInt(id, 10))
	if g == nil {
		return no(404, "gone")
	}
	if _, err := c.a.db.Exec("DELETE FROM circle_people WHERE circle = ? AND person = ?", id, c.p.ID); err != nil {
		return err
	}
	if _, err := c.a.db.Exec("DELETE FROM circles WHERE id = ? AND NOT EXISTS (SELECT 1 FROM circle_people m WHERE m.circle = circles.id)", id); err != nil {
		return err
	}
	c.a.lives.unseen(g.key)
	c.note("withleft", g.key, g.path, "")
	return nil
}

// ---- where the thing is

// circlesAway puts them aside with what is thrown away, circlesBack brings them back with it, and circlesEnd forgets the ones whose thing
// is gone for good. Something new at the same place is another thing, and nobody sees it by mistake.
func circlesAway(x execer, trash, key, p string) error {
	_, err := x.Exec("UPDATE circles SET space = '#' || ? WHERE space = ? AND "+below, trash, key, p, p, p)
	return err
}
func circlesBack(x execer, trash, key, from, to string) error {
	if _, err := x.Exec("UPDATE OR IGNORE circles SET space = ?, path = ? || substr(path, length(?) + 1) WHERE space = '#' || ?", key, to, from, trash); err != nil {
		return err
	}
	_, err := x.Exec("DELETE FROM circles WHERE space = '#' || ?", trash)
	return err
}
func circlesEnd(x execer) error {
	_, err := x.Exec("DELETE FROM circles WHERE substr(space, 1, 1) = '#' AND substr(space, 2) NOT IN (SELECT id FROM trash)")
	return err
}

// circleOwner is whoever shares something with certain people; 0 if nobody does.
func (a *App) circleOwner(key, p string) (owner int64) {
	rows, err := a.db.Query("SELECT owner, path FROM circles WHERE space = ?", key)
	if err != nil {
		a.log.Printf("who shares: %v", err)
		return 0
	}
	defer rows.Close()
	for rows.Next() {
		var g circle
		if rows.Scan(&g.owner, &g.path) == nil && g.holds(p) {
			owner = g.owner
		}
	}
	return owner
}

// called is what somebody else than whoever is asking calls a place; "" if they don't see it, or don't see it any more.
func (a *App) called(person int64, key, p string) (space, at string) {
	who, err := a.personBy("p.id = ?", person)
	if err != nil {
		return "", ""
	}
	return (&call{a: a, p: who}).named(key, p)
}
