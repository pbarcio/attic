package app

import (
	"archive/zip"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pbarcio/attic/internal/disk"
)

// item is one file or folder, as the website gets it.
type item struct {
	Space  string `json:"space"`
	Path   string `json:"path"`
	Name   string `json:"name"`
	Folder bool   `json:"folder,omitempty"`
	Size   int64  `json:"size"`
	Time   int64  `json:"time"`
	Star   bool   `json:"star,omitempty"`
	At     int64  `json:"at,omitempty"`
	Old    int    `json:"versions,omitempty"`
	Links  int    `json:"links,omitempty"`
	Icon   string `json:"icon,omitempty"`   // of a page
	People int    `json:"people,omitempty"` // with how many it is shared
	By     string `json:"by,omitempty"`     // whose it is, if somebody shares it with them (with.go)
	Look   bool   `json:"look,omitempty"`   // then: they may not change it
	Root   bool   `json:"root,omitempty"`   // and: it is the very thing that is shared
}

type place struct{ Space, Path string }

func (c *call) list() error {
	space := c.query("space")
	g := c.circle(space)
	if p := c.query("path"); g != nil && (p == "" || p == g.top()) { // above it there is only the thing itself
		items, err := c.rootItems([]circle{*g})
		if err == nil && len(items) == 0 {
			err = no(404, "gone")
		}
		return c.sayIf(err, map[string]any{"items": items})
	}
	s, p, err := c.where(space, c.query("path"))
	if err != nil {
		return err
	}
	list, err := s.List(p)
	if err != nil {
		return err
	}
	if err := c.a.indexFolder(s, p, list); err != nil {
		return err
	}
	stars, err := c.marks("SELECT path, 1 FROM favorites WHERE person = ? AND space = ?", c.p.ID, s.Key)
	if err != nil {
		return err
	}
	old, err := c.marks("SELECT path, count(*) FROM versions WHERE space = ? AND path > ? AND path < ? GROUP BY path", s.Key, disk.Join(p, "")+"", disk.Join(p, "\U0010FFFF"))
	if err != nil {
		return err
	}
	links, err := c.marks("SELECT i.path, count(*) FROM share_items i JOIN shares h ON h.id = i.share WHERE h.person = ? AND i.space = ? AND i.path > ? AND i.path < ? GROUP BY i.path", c.p.ID, s.Key, disk.Join(p, "")+"", disk.Join(p, "\U0010FFFF"))
	if err != nil {
		return err
	}
	people, away := map[string]int{}, c.theirs(s.Key) != nil
	if s.Key == c.p.Slug {
		if people, err = c.marks("SELECT g.path, count(*) FROM circles g JOIN circle_people m ON m.circle = g.id WHERE g.space = ? AND g.path > ? AND g.path < ? GROUP BY g.path", s.Key, disk.Join(p, ""), disk.Join(p, "\U0010FFFF")); err != nil {
			return err
		}
	}
	out := make([]item, 0, len(list))
	for _, e := range list {
		i := item{Space: space, Path: c.as(space, e.Path), Name: e.Name, Folder: e.Dir, Size: e.Size, Time: e.Time.Unix(), Star: stars[e.Path] > 0, Old: old[e.Path], Links: links[e.Path], People: people[e.Path]}
		if away {
			i.By, i.Look = g.by, !c.mayChange(s.Key, e.Path)
			if i.Look { // what it was before is for whoever may bring it back
				i.Old = 0
			}
		}
		out = append(out, i)
	}
	said := map[string]any{"items": out}
	if away {
		said["by"], said["look"], said["root"] = g.by, !c.mayChange(s.Key, p), g.is(p)
	} else if see, err := c.seenBy(s.Key, p); err != nil {
		return err
	} else if len(see) > 0 {
		said["people"] = see
	}
	if g != nil && !away { // their own, by the name others have for it
		said["mine"] = p
	}
	// What somebody shares with certain people is found in the same place. The part of the app in Apple's Files took everything in this list for a thing of Shared
	// itself until build 5, and would have changed another one with the same name: it hears of them only if it says that it knows better.
	early := strings.HasPrefix(c.r.UserAgent(), "AtticFiles/") && c.query("with") == ""
	if isShared(s.Key) && p == "" && !early && (c.s == nil || c.s.Space == "") {
		more, err := c.rootItems(c.circles())
		if err != nil {
			return err
		}
		said["items"] = append(out, more...)
	}
	return c.json(said)
}

func (c *call) marks(q string, args ...any) (map[string]int, error) {
	rows, err := c.a.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var p string
		var n int
		if err := rows.Scan(&p, &n); err != nil {
			return nil, err
		}
		out[p] = n
	}
	return out, rows.Err()
}

func (c *call) folderNew() error {
	var q struct{ Space, Path, Name string }
	if err := c.read(&q); err != nil {
		return err
	}
	s, p, err := c.where(q.Space, q.Path)
	if err != nil {
		return err
	}
	to, err := s.Mkdir(p, q.Name)
	if err != nil {
		return err
	}
	e, err := s.Stat(to)
	if err != nil {
		return err
	}
	c.note("folder", s.Key, to, "")
	if err := c.a.indexPut(c.a.db, s.Key, e, 0); err != nil {
		return err
	}
	return c.json(map[string]any{"path": c.as(q.Space, to)})
}

// move gives things another place; with a name, one thing another name.
func (c *call) move() error {
	var q struct {
		Items []place
		To    place
		Name  string
	}
	if err := c.read(&q); err != nil {
		return err
	}
	if len(q.Items) == 0 || len(q.Items) > 1000 || (q.Name != "" && len(q.Items) != 1) {
		return no(400, "question")
	}
	to, dir, err := c.where(q.To.Space, q.To.Path)
	if err != nil {
		return err
	}
	var paths []string
	for _, i := range q.Items {
		s, p, err := c.where(i.Space, i.Path)
		if err != nil {
			return err
		}
		name := q.Name
		if name == "" {
			name = path.Base(p)
		}
		if err := c.loose(s.Key, p); err != nil {
			return err
		}
		var at string
		if s == to {
			if at, err = c.a.move(s, p, dir, name, q.Name == ""); err != nil {
				return err
			}
		} else if at, err = c.across(s, p, to, dir, ""); err != nil {
			return err
		}
		c.note("move", to.Key, at, c.as(i.Space, p)) // whoever has done it reads that later
		paths = append(paths, c.as(q.To.Space, at))
	}
	return c.json(map[string]any{"paths": paths})
}

func (c *call) copy() error {
	var q struct {
		Items []place
		To    place
	}
	if err := c.read(&q); err != nil {
		return err
	}
	if len(q.Items) == 0 || len(q.Items) > 1000 {
		return no(400, "question")
	}
	to, dir, err := c.where(q.To.Space, q.To.Path)
	if err != nil {
		return err
	}
	var paths []string
	for _, i := range q.Items {
		s, p, err := c.look(i.Space, i.Path)
		if err != nil {
			return err
		}
		at, err := s.Copy(p, to, dir, func(n int64) error { return c.a.room(c.p, to, n) })
		if err != nil {
			return err
		}
		if err := c.a.guestsAlong(s.Key, p, to.Key, at); err != nil {
			return err
		}
		if err := c.a.indexTree(to, at); err != nil {
			return err
		}
		c.note("copy", to.Key, at, c.as(i.Space, p))
		paths = append(paths, c.as(q.To.Space, at))
	}
	return c.json(map[string]any{"paths": paths})
}

// ---- looking at files and taking them along

// shown are the kinds of files a browser may open by itself. Everything else, web pages and SVG pictures above all, is only
// ever a download: it could be a program that runs as whoever looks at it.
var shown = map[string]string{
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif", ".webp": "image/webp", ".avif": "image/avif", ".bmp": "image/bmp",
	".mp4": "video/mp4", ".m4v": "video/mp4", ".mov": "video/quicktime", ".webm": "video/webm",
	".mp3": "audio/mpeg", ".m4a": "audio/mp4", ".aac": "audio/aac", ".ogg": "audio/ogg", ".opus": "audio/ogg", ".wav": "audio/wav", ".flac": "audio/flac",
	".pdf": "application/pdf",
}

const (
	filePolicy = "default-src 'none'; sandbox; frame-ancestors 'none'"
	pdfPolicy  = "default-src 'none'; object-src 'self'; style-src 'unsafe-inline'; frame-ancestors 'none'" // a sandbox would keep the browser's own PDF viewer out
)

func sendHeaders(h http.Header, name string, download, asText bool) {
	h.Set("Content-Security-Policy", filePolicy)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "private, no-cache")
	kind := shown[strings.ToLower(path.Ext(name))]
	how := "inline"
	switch {
	case download || (kind == "" && !asText):
		kind, how = "application/octet-stream", "attachment"
	case asText:
		kind = "text/plain; charset=utf-8"
	case kind == "application/pdf":
		h.Set("Content-Security-Policy", pdfPolicy)
	}
	h.Set("Content-Type", kind)
	h.Set("Content-Disposition", disposition(how, name))
}

func disposition(how, name string) string {
	if v := mime.FormatMediaType(how, map[string]string{"filename": name}); v != "" {
		return v
	}
	return how + "; filename*=UTF-8''" + url.PathEscape(name)
}

func (c *call) raw() error {
	s, p, err := c.where(c.query("space"), c.query("path"))
	if err != nil {
		return err
	}
	return c.sendFile(s, p)
}

func (c *call) sendFile(s *disk.Space, p string) error {
	f, e, err := s.Read(p)
	if err != nil {
		return err
	}
	defer f.Close()
	sendHeaders(c.w.Header(), e.Name, c.query("download") != "", c.query("text") != "")
	c.w.Header().Set("ETag", tag(e, 0))
	c.done = true
	http.ServeContent(c.w, c.r, "", e.Time, f)
	return nil
}

// tag tells two states of a file apart, also when they are from the same second.
func tag(e disk.Entry, size int) string {
	return `"` + hash(fmt.Sprint(e.Time.UnixNano(), e.Size, size))[:16] + `"`
}

func (c *call) thumb() error {
	s, p, err := c.where(c.query("space"), c.query("path"))
	if err != nil {
		return err
	}
	size := 480
	if c.query("large") != "" {
		size = 2048
	}
	return c.sendThumb(s, p, size)
}

func (c *call) sendThumb(s *disk.Space, p string, size int) error {
	f, e, err := s.Read(p)
	if err != nil {
		return err
	}
	defer f.Close()
	pic, err := c.a.thumbs.get(c.r.Context(), f, s.Key, e, size)
	if err != nil {
		return err
	}
	defer pic.Close()
	h := c.w.Header()
	h.Set("Content-Type", "image/webp")
	h.Set("Content-Security-Policy", filePolicy)
	h.Set("Cache-Control", "private, no-cache")
	if c.query("v") != "" { // the address changes when the picture does
		h.Set("Cache-Control", "private, max-age=604800")
	}
	h.Set("ETag", tag(e, size))
	c.done = true
	http.ServeContent(c.w, c.r, "", e.Time, pic)
	return nil
}

// zip sends several things, or a folder, as one file that is made while it is sent.
func (c *call) zip() error {
	paths := c.r.URL.Query()["path"]
	if len(paths) == 0 || len(paths) > 1000 {
		return no(400, "question")
	}
	var s *disk.Space
	for i, p := range paths {
		var err error
		if s, paths[i], err = c.where(c.query("space"), p); err != nil {
			return err
		}
		if _, err := s.Stat(paths[i]); err != nil {
			return err
		}
	}
	name := "Attic.zip"
	if len(paths) == 1 && paths[0] != "" {
		name = path.Base(paths[0]) + ".zip"
	}
	spots := make([]spot, len(paths))
	for i, p := range paths {
		spots[i] = spot{here{s}, p}
	}
	return c.sendZip(spots, name)
}

// source is where the files of a ZIP come from.
type source interface {
	Stat(p string) (disk.Entry, error)
	Walk(p string, each func(disk.Entry) error) error
	Read(p string) (io.ReadCloser, disk.Entry, error)
}

type here struct{ *disk.Space }

func (h here) Read(p string) (io.ReadCloser, disk.Entry, error) {
	f, e, err := h.Space.Read(p)
	if err != nil {
		return nil, e, err
	}
	return f, e, nil
}

type spot struct {
	s source
	p string
}

func (c *call) sendZip(spots []spot, name string) error {
	for _, sp := range spots { // once it has begun, there is no saying no any more
		if _, err := sp.s.Stat(sp.p); err != nil {
			return err
		}
	}
	c.w.Header().Set("Content-Type", "application/zip")
	c.w.Header().Set("Content-Disposition", disposition("attachment", name))
	c.done = true
	z := zip.NewWriter(c.w)
	used := map[string]int{}
	for _, sp := range spots {
		s, p := sp.s, sp.p
		e, err := s.Stat(p)
		if err != nil {
			return err
		}
		top := path.Base(p) // two things of the same name out of two folders
		if used[top]++; used[top] > 1 {
			ext := path.Ext(top)
			top = strings.TrimSuffix(top, ext) + " (" + strconv.Itoa(used[top]) + ")" + ext
		}
		add := func(e disk.Entry) error {
			if err := c.r.Context().Err(); err != nil {
				return err
			}
			// stored as it is: photos, films and PDFs don't get any smaller, and it costs nothing
			h := &zip.FileHeader{Name: top + strings.TrimPrefix(e.Path, p), Modified: e.Time, Method: zip.Store}
			if p == "" {
				h.Name = e.Path
			}
			if e.Dir {
				h.Name += "/"
				_, err := z.CreateHeader(h)
				return err
			}
			f, _, err := s.Read(e.Path)
			if err != nil {
				return err
			}
			defer f.Close()
			w, err := z.CreateHeader(h)
			if err != nil {
				return err
			}
			_, err = io.Copy(w, f)
			return err
		}
		if p != "" {
			if err := add(e); err != nil {
				return err
			}
		}
		if e.Dir {
			if err := s.Walk(p, add); err != nil {
				return err
			}
		}
	}
	return z.Close()
}

// ---- finding things again

const itemRow = "f.space, f.path, f.name, f.folder, f.size, f.mtime, coalesce((SELECT p.icon FROM pages p WHERE p.space = f.space AND p.path = f.path), '')"

func (c *call) items(q string, args ...any) error {
	rows, err := c.a.db.Query(q, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	out := []item{}
	for rows.Next() {
		var i item
		if err := rows.Scan(&i.Space, &i.Path, &i.Name, &i.Folder, &i.Size, &i.Time, &i.Icon, &i.At, &i.Star); err != nil {
			return err
		}
		g := c.through(i.Space, i.Path)
		if i.Space, i.Path = c.named(i.Space, i.Path); i.Space == "" {
			continue
		} else if g != nil && i.Space == g.name() {
			i.By, i.Look, i.Root = g.by, !g.change, g.out(g.path) == i.Path
		}
		out = append(out, i)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	return c.json(map[string]any{"items": out})
}

const starred = "EXISTS (SELECT 1 FROM favorites v WHERE v.person = ? AND v.space = f.space AND v.path = f.path)"

func (c *call) search() error {
	words := strings.Fields(fold(c.query("q")))
	if len(words) == 0 || len(words) > 10 {
		return no(400, "question")
	}
	mine, args := c.sees("f", false)
	q, args := "SELECT "+itemRow+", f.added, "+starred+" FROM files f WHERE "+mine, append([]any{c.p.ID}, args...)
	for _, w := range words {
		q += ` AND f.folded LIKE ? ESCAPE '\'`
		args = append(args, "%"+strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(w)+"%")
	}
	return c.items(q+" ORDER BY f.folded LIKE ? DESC, f.folder DESC, f.mtime DESC LIMIT 200", append(args, words[0]+"%")...)
}

// What belongs to a page isn't news of its own: its pictures and files are in the folder beside it. Outside of the documents
// that folder may hold other things as well, so there only what the page shows or links to counts.
const ownThing = ` AND NOT EXISTS (SELECT 1 FROM pages g WHERE g.space = f.space AND g.path = f.dir || '.md' AND substr(f.folded, -3) <> '.md'
	AND (f.path LIKE 'Documents/%' OR EXISTS (SELECT 1 FROM page_links l WHERE l.page = g.id AND l.path = f.path)))`

func (c *call) recent() error {
	var n int
	if err := c.a.db.QueryRow("SELECT EXISTS (SELECT 1 FROM files WHERE space = ? AND folder = 0)", c.p.Slug).Scan(&n); err != nil {
		return err
	} else if n == 0 { // or did somebody just put things there on the server itself?
		c.a.arrived(c.p.Slug, "")
	}
	mine, args := c.sees("f", false)
	return c.items("SELECT "+itemRow+", f.added, "+starred+" FROM files f WHERE "+mine+" AND f.folder = 0"+ownThing+" ORDER BY f.added DESC, f.mtime DESC LIMIT 60", append([]any{c.p.ID}, args...)...)
}

func (c *call) openedList() error {
	mine, args := c.sees("o", false)
	return c.items("SELECT "+itemRow+", o.at, "+starred+" FROM opened o JOIN files f ON f.space = o.space AND f.path = o.path WHERE o.person = ? AND "+mine+ownThing+" ORDER BY o.at DESC LIMIT 8", append([]any{c.p.ID, c.p.ID}, args...)...)
}

func (c *call) favorites() error {
	mine, args := c.sees("v", false)
	return c.items("SELECT "+itemRow+", f.added, 1 FROM favorites v JOIN files f ON f.space = v.space AND f.path = v.path WHERE v.person = ? AND "+mine+" ORDER BY f.folder DESC, f.folded", append([]any{c.p.ID}, args...)...)
}

func (c *call) star() error {
	var q struct {
		Space, Path string
		On          bool
	}
	if err := c.read(&q); err != nil {
		return err
	}
	s, p, err := c.look(q.Space, q.Path)
	if err != nil {
		return err
	}
	if !q.On {
		_, err = c.a.db.Exec("DELETE FROM favorites WHERE person = ? AND space = ? AND path = ?", c.p.ID, s.Key, p)
		return err
	}
	if _, err := s.Stat(p); err != nil {
		return err
	}
	_, err = c.a.db.Exec("INSERT OR IGNORE INTO favorites (person, space, path) VALUES (?, ?, ?)", c.p.ID, s.Key, p)
	return err
}

func (c *call) openedNote() error {
	var q place
	if err := c.read(&q); err != nil {
		return err
	}
	s, p, err := c.look(q.Space, q.Path)
	if err != nil {
		return err
	}
	if e, err := s.Stat(p); err != nil {
		return err
	} else if e.Dir {
		return nil
	}
	_, err = c.a.db.Exec("INSERT INTO opened (person, space, path, at) VALUES (?, ?, ?, ?) ON CONFLICT DO UPDATE SET at = excluded.at", c.p.ID, s.Key, p, c.a.now().Unix())
	return err
}

// ---- uploads: announced, sent in pieces, put into place

// Piece is the largest piece. Proxies in front of Attic may refuse more than 100 MB at once.
const Piece = 16 << 20

// sender is who uploads: somebody who lives here, or somebody with a link who was asked for files.
type sender struct {
	p       *Person // whose room it takes
	share   int64   // 0: they live here
	visitor string
}

type announced struct {
	Space, Path, Folder, Name, How string
	Size, Time                     int64
}

func (c *call) uploadNew() error {
	var q announced
	if err := c.read(&q); err != nil {
		return err
	}
	s, dir, err := c.where(q.Space, q.Path)
	if err != nil {
		return err
	}
	if q.Folder == "" {
		if e, err := s.Stat(dir); err != nil {
			return err
		} else if !e.Dir {
			return no(404, "gone")
		}
	}
	return c.announce(sender{p: c.p}, s, dir, q, nil)
}

// announce begins an upload, or finds the one that broke off. fits says no if the sender has sent enough.
func (c *call) announce(from sender, s *disk.Space, dir string, q announced, fits func() error) error {
	if q.How == "" {
		q.How = disk.Ask
	}
	if q.Size < 0 || (q.How != disk.Ask && q.How != disk.Replace && q.How != disk.KeepBoth) {
		return no(400, "question")
	}
	name, err := disk.Name(q.Name)
	if err != nil {
		return err
	}
	if q.Folder != "" { // part of a folder that is sent as a whole
		if dir, err = disk.Clean(disk.Join(dir, strings.Trim(q.Folder, "/"))); err != nil {
			return err
		}
	}
	if e, err := s.Stat(disk.Join(dir, name)); err == nil && q.How == disk.Ask {
		return fail{Status: 409, Code: "exists", Params: map[string]any{"name": name, "size": e.Size, "time": e.Time.Unix(), "folder": e.Dir}}
	}
	now := c.a.now().Unix()
	// the same file again, and it wasn't done: go on where it stopped
	var id string
	var sure int64
	if c.a.db.QueryRow("SELECT id, at FROM uploads WHERE person = ? AND share = ? AND visitor = ? AND space = ? AND dir = ? AND name = ? AND size = ? AND mtime = ? ORDER BY touched DESC LIMIT 1", from.p.ID, from.share, from.visitor, s.Key, dir, name, q.Size, q.Time).Scan(&id, &sure) == nil {
		if at, err := s.UploadAt(id); err == nil {
			if _, err := c.a.db.Exec("UPDATE uploads SET how = ?, touched = ? WHERE id = ?", q.How, now, id); err != nil {
				return err
			}
			return c.json(map[string]any{"id": id, "at": min(at, sure), "piece": Piece})
		}
		c.a.db.Exec("DELETE FROM uploads WHERE id = ?", id)
	}
	c.a.roomMu.Lock() // many small ones at the same moment don't get around the limits
	defer c.a.roomMu.Unlock()
	if fits != nil {
		if err := fits(); err != nil {
			return err
		}
	}
	if err := c.a.room(from.p, s, q.Size); err != nil {
		return err
	}
	id = disk.NewID()
	if err := s.UploadStart(id); err != nil {
		return err
	}
	if _, err := c.a.db.Exec("INSERT INTO uploads (id, person, share, visitor, space, dir, name, size, mtime, how, created, touched) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)", id, from.p.ID, from.share, from.visitor, s.Key, dir, name, q.Size, q.Time, q.How, now, now); err != nil {
		s.UploadDrop(id)
		return err
	}
	return c.json(map[string]any{"id": id, "at": 0, "piece": Piece})
}

type upload struct {
	id, key, dir, name, how string
	size, mtime, at         int64 // at: how much has arrived and was checked
}

func (c *call) sender() sender {
	if c.sh != nil {
		return c.sh.sender()
	}
	return sender{p: c.p}
}

// upload finds an upload, if it is of whoever asks.
func (c *call) upload() (upload, *disk.Space, error) {
	u, from := upload{id: c.r.PathValue("id")}, c.sender()
	if err := c.a.db.QueryRow("SELECT space, dir, name, how, size, mtime, at FROM uploads WHERE id = ? AND person = ? AND share = ? AND visitor = ?", u.id, from.p.ID, from.share, from.visitor).Scan(&u.key, &u.dir, &u.name, &u.how, &u.size, &u.mtime, &u.at); err != nil {
		return u, nil, err
	}
	if !c.reach(u.key, u.dir) || c.sh == nil && !c.mayChange(u.key, u.dir) { // it may have been taken from them since it began
		return u, nil, no(404, "gone")
	}
	s, err := c.a.disk.Space(u.key)
	return u, s, err
}

func (c *call) uploadPiece() error {
	u, s, err := c.upload()
	if err != nil {
		return err
	}
	at, err := strconv.ParseInt(c.query("at"), 10, 64)
	if err != nil || at < 0 {
		return no(400, "question")
	}
	if !c.a.busy.take(u.id) { // two pieces of the same file at once would be mixed up
		return no(409, "busy")
	}
	defer c.a.busy.give(u.id)
	if u, s, err = c.upload(); err != nil { // the one before may have been done only now
		return err
	}
	if err := s.UploadTrim(u.id, u.at); err != nil {
		return err
	}
	sum := newSum()
	said, _ := hex.DecodeString(c.r.Header.Get("X-Piece-Sha256"))
	now, err := s.UploadWrite(u.id, at, u.size, io.TeeReader(c.r.Body, sum), func() error {
		if len(said) > 0 && !equal(sum.Sum(nil), said) {
			return no(400, "broken")
		}
		return nil
	})
	if errors.Is(err, disk.ErrOffset) {
		return fail{Status: 409, Code: "offset", Params: map[string]any{"at": now}}
	} else if errors.Is(err, fs.ErrInvalid) {
		return no(400, "size")
	} else if err != nil {
		return err
	}
	if _, err := c.a.db.Exec("UPDATE uploads SET at = ?, touched = ? WHERE id = ?", now, c.a.now().Unix(), u.id); err != nil {
		return err
	}
	return c.json(map[string]any{"at": now})
}

func (c *call) uploadAt() error {
	u, s, err := c.upload()
	if err != nil {
		return err
	}
	at, err := s.UploadAt(u.id)
	if err != nil {
		return err
	}
	return c.json(map[string]any{"at": min(at, u.at), "size": u.size, "piece": Piece})
}

// endings are how uploads ended, for an hour. A phone that falls asleep just then never hears the answer, and asks again.
type endings struct {
	mu   sync.Mutex
	list map[string]ending
}
type ending struct {
	from  sender
	said  map[string]any
	until time.Time
}

func (e *endings) keep(id string, x ending, now time.Time) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for k, old := range e.list {
		if now.After(old.until) || len(e.list) >= 2000 {
			delete(e.list, k)
		}
	}
	if e.list == nil {
		e.list = map[string]ending{}
	}
	e.list[id] = x
}
func (e *endings) of(id string, from sender) map[string]any {
	e.mu.Lock()
	defer e.mu.Unlock()
	if x, ok := e.list[id]; ok && x.from.p.ID == from.p.ID && x.from.share == from.share && x.from.visitor == from.visitor {
		return x.said
	}
	return nil
}

// ends says how an upload ended, and remembers it.
func (c *call) ends(id string, said map[string]any) error {
	c.a.ended.keep(id, ending{c.sender(), said, c.a.now().Add(time.Hour)}, c.a.now())
	return c.json(said)
}

func (c *call) uploadDone() error {
	u, s, err := c.upload()
	if errors.Is(err, sql.ErrNoRows) {
		if said := c.a.ended.of(u.id, c.sender()); said != nil {
			return c.json(said)
		}
	}
	if err != nil {
		return err
	}
	if !c.a.busy.take(u.id) {
		return no(409, "busy")
	}
	defer c.a.busy.give(u.id)
	if at, err := s.UploadAt(u.id); err != nil {
		return err
	} else if at != u.size || u.at != u.size {
		return fail{Status: 409, Code: "offset", Params: map[string]any{"at": min(at, u.at)}}
	}
	if id, ok := strings.CutPrefix(u.how, "sealed "); ok {
		return c.sealed(s, u, id)
	}
	var mtime time.Time
	if u.mtime > 0 {
		mtime = time.Unix(u.mtime, 0)
	}
	by := ""
	if c.p != nil {
		by = c.p.Name
	}
	to, err := c.a.finish(s, u.id, u.dir, u.name, u.how, mtime, by)
	if err != nil {
		return err
	}
	if _, err := c.a.db.Exec("DELETE FROM uploads WHERE id = ?", u.id); err != nil {
		return err
	}
	if c.sh != nil { // where it went is nothing for whoever sent it
		return c.received(u.id, s.Key, to, u.size)
	}
	c.note("upload", s.Key, to, "")
	space, at := c.named(s.Key, to)
	return c.ends(u.id, map[string]any{"space": space, "path": at})
}

// finish puts an upload into place and writes down what that did.
func (a *App) finish(s *disk.Space, id, dir, name, how string, mtime time.Time, by string) (string, error) {
	before, _ := s.Stat(disk.Join(dir, name))
	to, version, err := s.Finish(id, dir, name, how, mtime)
	if err != nil {
		return "", err
	}
	if version != "" {
		if err := a.versionNote(version, s.Key, to, before, by); err != nil {
			return "", err
		}
	}
	return to, a.placed(s, to)
}

// placed tells the index about a new file, with the folders that may have come along.
func (a *App) placed(s *disk.Space, p string) error {
	for ; p != ""; p = disk.Dir(p) {
		e, err := s.Stat(p)
		if err != nil {
			return err
		}
		if err := a.indexPut(a.db, s.Key, e, 0); err != nil {
			return err
		}
	}
	a.look()
	return nil
}

func (a *App) versionNote(id, key, p string, e disk.Entry, by string) error {
	_, err := a.db.Exec("INSERT INTO versions (id, space, path, size, mtime, created, by) VALUES (?, ?, ?, ?, ?, ?, ?)", id, key, p, e.Size, e.Time.Unix(), a.now().Unix(), by)
	return err
}

func (c *call) uploadDrop() error {
	u, s, err := c.upload()
	if err != nil {
		return err
	}
	if !c.a.busy.take(u.id) {
		return no(409, "busy")
	}
	defer c.a.busy.give(u.id)
	if err := s.UploadDrop(u.id); err != nil {
		return err
	}
	_, err = c.a.db.Exec("DELETE FROM uploads WHERE id = ?", u.id)
	return err
}
