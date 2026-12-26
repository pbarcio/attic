package app

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"path"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/pbarcio/attic/internal/disk"
	"github.com/pbarcio/attic/internal/page"
)

// Pages are Markdown files. The documents are the ones in the folder "Documents" of a space: a page is "Bread.md", and the
// pages below it are in the folder "Bread" beside it, together with its pictures. So every other program can read them too.

// Documents is that folder.
const Documents = "Documents"

const pageMax = 3 << 20 // larger ones are files like any other

// pageRuns: what somebody saves in one go of writing is one version, not one every few seconds.
const (
	pagePause = 10 * time.Minute
	pageRun   = time.Hour
)

func rev(text string) string { h := sha256.Sum256([]byte(text)); return hex.EncodeToString(h[:10]) }

func (a *App) readPage(s *disk.Space, p string) (string, disk.Entry, error) {
	f, e, err := s.Read(p)
	if err != nil {
		return "", e, err
	}
	defer f.Close()
	if !page.Is(p) || e.Size > pageMax {
		return "", e, no(400, "nopage")
	}
	b, err := io.ReadAll(io.LimitReader(f, pageMax+1))
	if err != nil {
		return "", e, err
	}
	if !utf8.Valid(b) || strings.ContainsRune(string(b), 0) {
		return "", e, no(400, "nopage")
	}
	return string(b), e, nil
}

// ---- what is in the pages, once more in the database: for searching, and to know what points where

// indexPage writes down what is in a page.
func (a *App) indexPage(key string, e disk.Entry, text string) (id int64, err error) {
	tx, err := a.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var had map[string]bool
	if err := tx.QueryRow("SELECT id FROM pages WHERE space = ? AND path = ?", key, e.Path).Scan(&id); err == nil {
		had = map[string]bool{}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	if err := tx.QueryRow(`INSERT INTO pages (space, path, icon, mtime, size) VALUES (?, ?, ?, ?, ?) ON CONFLICT (space, path) DO UPDATE SET icon = excluded.icon, mtime = excluded.mtime, size = excluded.size RETURNING id`,
		key, e.Path, page.Icon(text), e.Time.Unix(), e.Size).Scan(&id); err != nil {
		return 0, err
	}
	if _, err := tx.Exec("DELETE FROM page_text WHERE rowid = ?", id); err != nil {
		return 0, err
	}
	if _, err := tx.Exec("INSERT INTO page_text (rowid, title, body) VALUES (?, ?, ?)", id, page.Stem(e.Name), page.Plain(text)); err != nil {
		return 0, err
	}
	rows, err := tx.Query("SELECT path, embed FROM page_links WHERE page = ?", id)
	if err != nil {
		return 0, err
	}
	for rows.Next() {
		var to string
		var embed bool
		if err := rows.Scan(&to, &embed); err != nil {
			rows.Close()
			return 0, err
		}
		had[to] = embed
	}
	if err := rows.Close(); err != nil {
		return 0, err
	}
	if _, err := tx.Exec("DELETE FROM page_links WHERE page = ?", id); err != nil {
		return 0, err
	}
	for _, l := range page.Links(text) {
		if to, ok := page.Resolve(disk.Dir(e.Path), l.Dest); ok {
			if _, err := tx.Exec("INSERT INTO page_links (page, path, embed) VALUES (?, ?, ?) ON CONFLICT DO UPDATE SET embed = max(embed, excluded.embed)", id, to, l.Embed); err != nil {
				return 0, err
			}
		}
	}
	if err := guestLinks(tx, id, key, e.Path, had, a.now()); err != nil {
		return 0, err
	}
	if err := propsIn(tx, id, text); err != nil {
		return 0, err
	}
	if err := tasksIn(tx, id, text); err != nil {
		return 0, err
	}
	return id, tx.Commit()
}

// look says that there may be pages and files nobody has read yet.
func (a *App) look() {
	a.reader.poke()
	select {
	case a.unread <- struct{}{}:
	default:
	}
}

const isPage = "f.folder = 0 AND substr(f.folded, -3) = '.md'"

// readPages reads the ones that are new or were changed, by Attic or by another program.
func (a *App) readPages() {
	a.readMu.Lock()
	defer a.readMu.Unlock()
	if _, err := a.db.Exec("DELETE FROM pages WHERE NOT EXISTS (SELECT 1 FROM files f WHERE f.space = pages.space AND f.path = pages.path)"); err != nil {
		a.log.Printf("pages: %v", err)
		return
	}
	for {
		rows, err := a.db.Query("SELECT f.space, f.path, f.name, f.mtime, f.size FROM files f LEFT JOIN pages p ON p.space = f.space AND p.path = f.path WHERE " + isPage + " AND (p.id IS NULL OR p.mtime <> f.mtime OR p.size <> f.size) LIMIT 100")
		if err != nil {
			if !errors.Is(err, sql.ErrConnDone) {
				a.log.Printf("pages: %v", err)
			}
			return
		}
		type one struct {
			key string
			e   disk.Entry
		}
		var list []one
		for rows.Next() {
			var o one
			var at int64
			if rows.Scan(&o.key, &o.e.Path, &o.e.Name, &at, &o.e.Size) == nil {
				o.e.Time = time.Unix(at, 0)
				list = append(list, o)
			}
		}
		rows.Close()
		for _, o := range list {
			text := ""
			if s, err := a.disk.Space(o.key); err == nil {
				text, _, _ = a.readPage(s, o.e.Path) // one that can't be read is found by its name
			}
			if _, err := a.indexPage(o.key, o.e, text); err != nil {
				a.log.Printf("reading the page %s: %v", o.e.Path, err)
				return
			}
		}
		if len(list) < 100 {
			return
		}
	}
}

// Read reads new pages when there are some, until stop is closed.
func (a *App) Read(stop <-chan struct{}) {
	for {
		select {
		case <-stop:
			return
		case <-a.unread:
		}
		select { // more may be on the way
		case <-stop:
			return
		case <-time.After(time.Second):
		}
		a.safely("reading the pages", a.readPages)
	}
}

// relink changes the links in pages after something has moved: in the pages that point to it, and in those that moved themselves.
func (a *App) relink(key, from, to string) {
	a.readPages() // the links have to be known
	a.pageMu.Lock()
	defer a.pageMu.Unlock()
	s, err := a.disk.Space(key)
	if err != nil {
		return
	}
	rows, err := a.db.Query("SELECT p.path FROM pages p WHERE p.space = ? AND EXISTS (SELECT 1 FROM page_links l WHERE l.page = p.id) AND ("+strings.ReplaceAll(below, "path", "p.path")+" OR p.id IN (SELECT l.page FROM page_links l WHERE "+strings.ReplaceAll(below, "path", "l.path")+"))", key, to, to, to, from, from, from)
	if err != nil {
		a.log.Printf("links to %s: %v", from, err)
		return
	}
	var list []string
	for rows.Next() {
		var p string
		if rows.Scan(&p) == nil {
			list = append(list, p)
		}
	}
	rows.Close()
	for _, q := range []string{ // they are the same links as before, and no new ones
		"UPDATE OR REPLACE guest_links SET dest = ? || substr(dest, length(?) + 1) WHERE space = ? AND " + strings.ReplaceAll(below, "path", "dest"),
		"UPDATE OR REPLACE page_links SET path = ? || substr(path, length(?) + 1) WHERE page IN (SELECT id FROM pages WHERE space = ?) AND " + below,
	} {
		if _, err := a.db.Exec(q, to, from, key, from, from, from); err != nil {
			a.log.Printf("links to %s: %v", from, err)
			return
		}
	}
	moved := func(p, from, to string) string {
		if p == from || strings.HasPrefix(p, from+"/") {
			return to + p[len(from):]
		}
		return p
	}
	for _, p := range list {
		text, e, err := a.readPage(s, p)
		if err != nil {
			continue
		}
		now := page.Rewrite(text, disk.Dir(moved(p, to, from)), disk.Dir(p), func(x string) string { return moved(x, from, to) })
		if now == text {
			if _, err := a.indexPage(key, e, text); err != nil { // what it points to is called something else, seen from the top
				a.log.Printf("links in %s: %v", p, err)
			}
			continue
		}
		// neither a version nor a new date: nobody has written anything
		if _, _, err := s.Write(disk.Dir(p), e.Name, []byte(now), disk.Quietly, e.Time); err != nil {
			a.log.Printf("links in %s: %v", p, err)
			continue
		}
		if err := a.pageWritten(s, p, now); err != nil {
			a.log.Printf("links in %s: %v", p, err)
		}
	}
}

func (a *App) pageWritten(s *disk.Space, p, text string) error {
	e, err := s.Stat(p)
	if err != nil {
		return err
	}
	if err := a.indexPut(a.db, s.Key, e, 0); err != nil {
		return err
	}
	_, err = a.indexPage(s.Key, e, text)
	return err
}

// ---- the documents

// pages is the tree: every page in Documents, and the folders that have some, or nothing at all, in them.
func (c *call) pages() error {
	type node struct {
		Space  string `json:"space"`
		Path   string `json:"path"`
		Folder bool   `json:"folder,omitempty"`
		Beside bool   `json:"beside,omitempty"` // a page with a folder: pictures, or pages below it
		Icon   string `json:"icon,omitempty"`
		Time   int64  `json:"time,omitempty"`
		Pos    int64  `json:"pos,omitempty"`
		People int    `json:"people,omitempty"`
		By     string `json:"by,omitempty"` // these three as in a list of files
		Look   bool   `json:"look,omitempty"`
		Root   bool   `json:"root,omitempty"`
		about
	}
	out := []node{}
	type part struct {
		name string
		s    *disk.Space
		g    *circle
	}
	parts := []part{}
	for _, name := range []string{"mine", "shared"} {
		s, err := c.space(name)
		if err != nil {
			return err
		}
		parts = append(parts, part{name: name, s: s})
	}
	for i := range c.circles() {
		if g := &c.around[i]; disk.Within(g.path, Documents) && c.through(g.key, g.path) == g { // one in another one is shown there
			s, err := c.a.disk.Space(g.key)
			if err != nil {
				return err
			}
			parts = append(parts, part{g.name(), s, g})
		}
	}
	for _, x := range parts {
		name, s, g := x.name, x.s, x.g
		c.a.freshen(s)
		with := map[string]bool{}
		rows, err := c.a.db.Query("SELECT f.path, f.folder, f.mtime, coalesce(p.icon, ''), coalesce(o.pos, 0) FROM files f LEFT JOIN pages p ON p.space = f.space AND p.path = f.path LEFT JOIN page_order o ON o.space = f.space AND o.path = iif(f.folder, f.path, substr(f.path, 1, length(f.path) - 3)) "+
			"WHERE f.space = ? AND f.path > ? AND f.path < ? AND (("+isPage+") OR f.folder = 1) ORDER BY f.folder", s.Key, Documents+"/", Documents+"0")
		if err != nil {
			return err
		}
		var folders []node
		for rows.Next() {
			n := node{Space: name}
			if err := rows.Scan(&n.Path, &n.Folder, &n.Time, &n.Icon, &n.Pos); err != nil {
				rows.Close()
				return err
			}
			if n.Folder {
				folders = append(folders, n)
				continue
			}
			if g != nil && !g.holds(n.Path) {
				continue
			}
			for d := disk.Dir(n.Path); d != "" && !with[d]; d = disk.Dir(d) {
				with[d] = true
			}
			out = append(out, n)
		}
		rows.Close()
		say, err := c.abouts(s.Key)
		if err != nil {
			return err
		}
		empty, err := c.marks("SELECT f.path, 1 FROM files f WHERE f.space = ? AND f.folder = 1 AND f.path > ? AND f.path < ? AND NOT EXISTS (SELECT 1 FROM files x WHERE x.space = f.space AND x.dir = f.path)", s.Key, Documents+"/", Documents+"0")
		if err != nil {
			return err
		}
		dirs := map[string]bool{}
		for _, n := range folders {
			dirs[n.Path] = true
		}
		for i := range out {
			if out[i].Space == name && !out[i].Folder {
				out[i].Beside, out[i].about = dirs[page.Stem(out[i].Path)], say[out[i].Path]
			}
		}
		people := map[string]int{}
		if name == "mine" {
			if people, err = c.marks("SELECT g.path, count(*) FROM circles g JOIN circle_people m ON m.circle = g.id WHERE g.space = ? GROUP BY g.path", s.Key); err != nil {
				return err
			}
		}
		for _, n := range folders {
			if (with[n.Path] || empty[n.Path] > 0) && (g == nil || g.holds(n.Path)) {
				n.Time = 0
				out = append(out, n)
			}
		}
		for i := range out {
			if out[i].Space != name {
				continue
			}
			if out[i].People = people[out[i].Path]; g != nil {
				out[i].By, out[i].Look, out[i].Root = g.by, !c.mayChange(g.key, out[i].Path), g.is(out[i].Path)
				out[i].Path = g.out(out[i].Path)
			}
		}
	}
	return c.json(map[string]any{"items": out})
}

// pagesBroken finds the links in the documents that lead to nothing.
func (c *call) pagesBroken() error {
	type one struct {
		Space   string   `json:"space"`
		Path    string   `json:"path"`
		Icon    string   `json:"icon,omitempty"`
		Missing []string `json:"missing"`
	}
	out := []one{}
	for _, name := range []string{"mine", "shared"} {
		s, err := c.space(name)
		if err != nil {
			return err
		}
		rows, err := c.a.db.Query("SELECT p.path, p.icon, l.path FROM pages p JOIN page_links l ON l.page = p.id WHERE p.space = ? AND p.path > ? AND p.path < ? AND NOT EXISTS (SELECT 1 FROM files f WHERE f.space = p.space AND f.path = l.path) ORDER BY p.path, l.path LIMIT 5000", s.Key, Documents+"/", Documents+"0")
		if err != nil {
			return err
		}
		for rows.Next() {
			o := one{Space: name}
			var to string
			if err := rows.Scan(&o.Path, &o.Icon, &to); err != nil {
				rows.Close()
				return err
			}
			if n := len(out); n > 0 && out[n-1].Space == name && out[n-1].Path == o.Path {
				out[n-1].Missing = append(out[n-1].Missing, to)
			} else if n < 500 {
				o.Missing = []string{to}
				out = append(out, o)
			}
		}
		if err := rows.Close(); err != nil {
			return err
		}
	}
	return c.json(map[string]any{"items": out})
}

// freshen compares the documents with the disk once in a while: they may have been changed by another program.
func (a *App) freshen(s *disk.Space) {
	a.readMu.Lock()
	ago := a.now().Sub(a.freshed[s.Key])
	if ago > 5*time.Minute {
		a.freshed[s.Key] = a.now()
	}
	a.readMu.Unlock()
	if ago > 5*time.Minute {
		go a.safely("reading the documents", func() {
			if err := a.indexTree(s, Documents); err != nil && !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, sql.ErrConnDone) {
				a.log.Printf("reading the documents: %v", err)
			}
		})
	}
}

func (c *call) page() error {
	s, p, err := c.where(c.query("space"), c.query("path"))
	if err != nil {
		return err
	}
	text, e, err := c.a.readPage(s, p)
	if err != nil {
		return err
	}
	var star bool
	var old, links, open int
	if err := c.a.db.QueryRow("SELECT EXISTS (SELECT 1 FROM favorites WHERE person = ?1 AND space = ?2 AND path = ?3), (SELECT count(*) FROM versions WHERE space = ?2 AND path = ?3), (SELECT count(*) FROM share_items i JOIN shares h ON h.id = i.share WHERE h.person = ?1 AND i.space = ?2 AND i.path = ?3), (SELECT count(*) FROM comments WHERE space = ?2 AND path = ?3 AND parent IS NULL AND done = 0)", c.p.ID, s.Key, p).Scan(&star, &old, &links, &open); err != nil {
		return err
	}
	rows, err := c.a.db.Query("SELECT DISTINCT p.path FROM page_links l JOIN pages p ON p.id = l.page WHERE l.path = ? AND p.space = ? AND p.path <> ? ORDER BY p.path LIMIT 100", p, s.Key, p)
	if err != nil {
		return err
	}
	defer rows.Close()
	from := []place{}
	for rows.Next() {
		var x place
		if err := rows.Scan(&x.Path); err != nil {
			return err
		}
		if g := c.circle(c.query("space")); !c.reach(s.Key, x.Path) || g != nil && !g.holds(x.Path) {
			continue
		}
		from = append(from, place{c.query("space"), c.as(c.query("space"), x.Path)})
	}
	back := make([]map[string]string, len(from))
	for i, x := range from {
		back[i] = map[string]string{"space": x.Space, "path": x.Path}
	}
	out := map[string]any{"text": text, "rev": rev(text), "time": e.Time.Unix(), "size": e.Size, "star": star, "versions": old, "links": links, "comments": open, "from": back, "tags": tagsOf(text), "props": propsOf(text)}
	if g := c.through(s.Key, p); g != nil && c.theirs(s.Key) != nil {
		if out["by"] = g.by; !g.change {
			out["look"], out["versions"], out["comments"] = true, 0, 0
		}
		out["root"] = g.is(p)
	} else if see, err := c.seenBy(s.Key, p); err != nil {
		return err
	} else if len(see) > 0 {
		out["people"] = see
	}
	if c.theirs(s.Key) == nil && c.circle(c.query("space")) != nil { // their own, by the name others have for it
		out["mine"] = p
	}
	return c.json(out)
}

func (c *call) pageNew() error {
	var q struct {
		Space, Dir, Title, Text string
		Time                    int64
	}
	if err := c.read(&q); err != nil {
		return err
	}
	s, dir, err := c.where(q.Space, q.Dir)
	if err != nil {
		return err
	}
	if len(q.Text) > pageMax {
		return no(413, "big")
	}
	if err := c.a.room(c.p, s, int64(len(q.Text))); err != nil {
		return err
	}
	if e, err := s.Stat(dir); err == nil && !e.Dir { // one that isn't there yet will be made
		return no(404, "gone")
	}
	c.a.pageMu.Lock()
	defer c.a.pageMu.Unlock()
	name := freePair(s, dir, page.Name(q.Title))
	var mtime time.Time
	if q.Time > 0 {
		mtime = time.Unix(q.Time, 0)
	}
	to, _, err := s.Write(dir, name+page.Ext, []byte(q.Text), disk.KeepBoth, mtime)
	if err != nil {
		return err
	}
	if err := c.a.placed(s, to); err != nil {
		return err
	}
	if err := c.pageSaved(s, to, q.Text, true); err != nil {
		return err
	}
	c.note("page", s.Key, to, "")
	return c.json(map[string]any{"path": c.as(q.Space, to), "rev": rev(q.Text)})
}

// freePair finds a name that neither a page nor the folder of one has.
func freePair(s *disk.Space, dir, name string) string {
	has := func(n string) bool {
		_, err := s.Stat(disk.Join(dir, n+page.Ext))
		_, err2 := s.Stat(disk.Join(dir, n))
		return err == nil || err2 == nil
	}
	for i, n := 2, name; ; i++ {
		if !has(n) {
			return n
		}
		n = name + " (" + itoa(i) + ")"
	}
}

// pageSaved writes down who wrote, and since when.
func (c *call) pageSaved(s *disk.Space, p, text string, begins bool) error {
	if err := c.a.pageWritten(s, p, text); err != nil {
		return err
	}
	now := c.a.now().Unix()
	if c.sh != nil { // who of those that live here wrote last stays there: it is them who hear of comments
		_, err := c.a.db.Exec("UPDATE pages SET guest = ?, saved = ?, began = iif(?, ?, began) WHERE space = ? AND path = ?", c.guest, now, begins, now, s.Key, p)
		return err
	}
	_, err := c.a.db.Exec("UPDATE pages SET by = ?, guest = '', saved = ?, began = iif(?, ?, began) WHERE space = ? AND path = ?", c.author(), now, begins, now, s.Key, p)
	return err
}

func (c *call) pageSave() error {
	var q struct {
		Space, Path, Text string
		Base              string // what the page was when the writing began: if it is something else by now, somebody else wrote too
		Time              int64  // for pages from elsewhere
		Keep              bool   // what was there becomes a version in any case
	}
	if err := c.read(&q); err != nil {
		return err
	}
	s, p, err := c.where(q.Space, q.Path)
	if err != nil {
		return err
	}
	if len(q.Text) > pageMax {
		return no(413, "big")
	}
	c.a.pageMu.Lock()
	defer c.a.pageMu.Unlock()
	was, e, err := c.a.readPage(s, p)
	if err != nil {
		return err
	}
	if was == q.Text {
		return c.json(map[string]any{"rev": rev(was), "time": e.Time.Unix()})
	}
	if rev(was) != q.Base {
		who, by, err := c.lastBy(s.Key, p)
		if err != nil {
			return err
		}
		return fail{Status: 409, Code: "changed", Params: map[string]any{"by": who, "me": by == c.author(), "time": e.Time.Unix()}}
	}
	at, err := c.pagePut(s, p, e, q.Text, q.Keep, q.Time)
	return c.sayIf(err, map[string]any{"rev": rev(q.Text), "time": at})
}

// lastBy says who has written on a page last. A visitor is nobody by number.
func (c *call) lastBy(key, p string) (who string, by int64, err error) {
	err = c.a.db.QueryRow("SELECT iif(p.guest = '', p.by, 0), iif(p.guest = '', coalesce(h.name, (SELECT k.name FROM sessions k WHERE k.id = -p.by), ''), p.guest) FROM pages p LEFT JOIN people h ON h.id = p.by WHERE p.space = ? AND p.path = ?", key, p).Scan(&by, &who)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return who, by, err
}

// pagePut writes a page that is there already, e, and keeps what was there as a version if a new go of writing begins (or keep says so).
// pageMu is held. It gives the time of the file.
func (c *call) pagePut(s *disk.Space, p string, e disk.Entry, text string, keep bool, at int64) (int64, error) {
	if len(text) > pageMax {
		return 0, no(413, "big")
	}
	who, by, err := c.lastBy(s.Key, p)
	if err != nil {
		return 0, err
	}
	var began, saved int64
	if err := c.a.db.QueryRow("SELECT began, saved FROM pages WHERE space = ? AND path = ?", s.Key, p).Scan(&began, &saved); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	if err := c.a.room(c.payer(), s, int64(len(text))); err != nil {
		return 0, err
	}
	now := c.a.now()
	begins := (by != c.author() || c.sh != nil && who != c.guest) && !c.together || now.Sub(time.Unix(saved, 0)) > pagePause || now.Sub(time.Unix(began, 0)) > pageRun
	how := disk.Quietly
	if begins || keep {
		how = disk.Replace
	}
	var mtime time.Time
	if at > 0 {
		mtime = time.Unix(at, 0)
	}
	_, version, err := s.Write(disk.Dir(p), e.Name, []byte(text), how, mtime)
	if err != nil {
		return 0, err
	}
	if version != "" {
		if err := c.a.versionNote(version, s.Key, p, e, who); err != nil {
			return 0, err
		}
	}
	if err := c.pageSaved(s, p, text, begins); err != nil {
		return 0, err
	}
	if begins && c.sh == nil { // for visitors guestNews does it
		c.note("write", s.Key, p, "")
	}
	e, err = s.Stat(p)
	return e.Time.Unix(), err
}

func (c *call) sayIf(err error, v any) error {
	if err != nil {
		return err
	}
	return c.json(v)
}

// pageMove gives a page another title or another place. The folder with what belongs to it comes along.
func (c *call) pageMove() error {
	var q struct {
		Space, Path string
		To          *place
		Title       string
	}
	if err := c.read(&q); err != nil {
		return err
	}
	s, p, err := c.where(q.Space, q.Path)
	if err != nil {
		return err
	}
	if err := c.loose(s.Key, p); err != nil {
		return err
	}
	e, err := s.Stat(p)
	if err != nil {
		return err
	}
	if !e.Dir && !page.Is(p) {
		return no(400, "nopage")
	}
	to, dir, space := s, disk.Dir(p), q.Space
	if q.To != nil {
		space = q.To.Space
		if to, dir, err = c.where(q.To.Space, q.To.Path); err != nil {
			return err
		}
	}
	stem := p
	if !e.Dir {
		stem = page.Stem(p)
	}
	if to == s && dir != "" && disk.Within(dir, stem) {
		return no(409, "inside")
	}
	name := path.Base(stem)
	if q.Title != "" {
		name = page.Name(q.Title)
	}
	if to == s && disk.Join(dir, name) == stem {
		return c.json(map[string]any{"path": c.as(space, p)})
	}
	free := freePair(to, dir, name)
	if free != name && (q.To == nil && !strings.EqualFold(disk.Join(dir, name), stem)) {
		return no(409, "exists")
	} else if free != name && q.To == nil {
		free = name // only small letters became large ones, on a disk where that is the same
	}
	if dir != "" {
		if _, err := to.Stat(dir); err != nil {
			if err := to.Folders(dir); err != nil {
				return err
			}
			if err := c.a.placed(to, dir); err != nil {
				return err
			}
		}
	}
	parts := []string{p}
	if !e.Dir {
		if f, err := s.Stat(stem); err == nil && f.Dir {
			parts = append(parts, stem)
		}
	}
	at := ""
	for i, from := range parts {
		n := free
		if !e.Dir && i == 0 {
			n += page.Ext
		}
		var now string
		if to == s {
			if now, err = c.a.move(s, from, dir, n, false); err != nil {
				return err
			}
		} else {
			if now, err = c.across(s, from, to, dir, n); err != nil {
				return err
			}
		}
		if i == 0 {
			at = now
		}
	}
	c.note("move", to.Key, at, c.as(q.Space, p))
	c.a.leftEmpty(s, disk.Dir(p))
	text := ""
	if !e.Dir {
		if text, _, err = c.a.readPage(to, at); err != nil {
			return err
		}
	}
	return c.json(map[string]any{"path": c.as(space, at), "text": text, "rev": rev(text)})
}

// across takes something into the other space: a copy, and the old one goes into the trash once all of it has arrived. name: "" for the one it has.
func (c *call) across(s *disk.Space, p string, to *disk.Space, dir, name string) (string, error) {
	at, err := s.Copy(p, to, dir, func(n int64) error { return c.a.room(c.p, to, n) })
	if err != nil {
		return "", err
	}
	if want := disk.Join(dir, name); name != "" && at != want {
		if at, err = c.a.move(to, at, dir, name, false); err != nil {
			return "", err
		}
	}
	if err := c.a.guestsAlong(s.Key, p, to.Key, at); err != nil {
		return "", err
	}
	if err := c.a.indexTree(to, at); err != nil {
		return "", err
	}
	for _, table := range []string{"share_items", "comments"} {
		if _, err := c.a.db.Exec("UPDATE "+table+" SET space = ?, path = ? || substr(path, length(?) + 1) WHERE space = ? AND "+below, to.Key, at, p, s.Key, p, p, p); err != nil {
			return "", err
		}
	}
	if to.Key != c.a.shared(c.p) { // a link of somebody else doesn't follow it into what isn't theirs
		if _, err := c.a.db.Exec("DELETE FROM share_items WHERE space = ? AND "+below+" AND share IN (SELECT h.id FROM shares h JOIN people p ON p.id = h.person WHERE p.slug <> ?)", to.Key, at, at, at, to.Key); err != nil {
			return "", err
		}
	}
	if _, err := c.a.db.Exec("DELETE FROM circles WHERE space = ? AND "+below, s.Key, p, p, p); err != nil { // it isn't in the files of whoever shared it any more
		return "", err
	}
	_, err = c.throwAway(s, p)
	return at, err
}

// leftEmpty removes the folder of a page when nothing is in it any more.
func (a *App) leftEmpty(s *disk.Space, dir string) {
	if _, err := s.Stat(dir + page.Ext); dir != "" && err == nil && s.Prune(dir) {
		a.indexDrop(a.db, s.Key, dir)
	}
}

func (c *call) pageTrash() error {
	var q place
	if err := c.read(&q); err != nil {
		return err
	}
	s, p, err := c.where(q.Space, q.Path)
	if err != nil {
		return err
	}
	if err := c.loose(s.Key, p); err != nil {
		return err
	}
	parts := []string{p}
	if page.Is(p) {
		if f, err := s.Stat(page.Stem(p)); err == nil && f.Dir {
			parts = append(parts, page.Stem(p))
		}
	}
	ids := []string{}
	for _, x := range parts {
		id, err := c.throwAway(s, x)
		if err != nil {
			return err
		}
		ids = append(ids, id)
	}
	c.note("trash", s.Key, p, "")
	c.a.leftEmpty(s, disk.Dir(p))
	return c.json(map[string]any{"ids": ids})
}

// pageOrder is how somebody has put the pages of one folder. The names come without the ending.
func (c *call) pageOrder() error {
	var q struct {
		Space, Dir string
		Names      []string
	}
	if err := c.read(&q); err != nil {
		return err
	}
	s, dir, err := c.where(q.Space, q.Dir)
	if err != nil {
		return err
	}
	if len(q.Names) > 5000 {
		return no(400, "question")
	}
	tx, err := c.a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for i, n := range q.Names {
		p, err := disk.Clean(disk.Join(dir, n))
		if err != nil {
			return err
		}
		if _, err := tx.Exec("INSERT INTO page_order (space, path, pos) VALUES (?, ?, ?) ON CONFLICT DO UPDATE SET pos = excluded.pos", s.Key, p, i+1); err != nil {
			return err
		}
	}
	return tx.Commit()
}
