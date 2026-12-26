package app

import (
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net/http"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/pbarcio/attic/internal/disk"
	"github.com/pbarcio/attic/internal/page"
)

// Share links. There are two kinds: "files" lets somebody see and take along what is behind the link, "request" lets somebody
// send files in. Whoever has a link gets nothing but that: they name a thing of the share by its number and a path inside of it.

type share struct {
	id                                    int64
	token, kind, title, message, password string
	p                                     *Person // whose it is
	expires, maxViews, views, downloads   int64
	notify, off, comments, writing        bool
	created, seen                         int64
	space, dir                            string // request: where the files go
	maxFiles, maxBytes, gotFiles, gotSize int64
	visitor                               string // who is looking, once they are in
}

const (
	shareFiles   = "files"
	shareRequest = "request"
	shareSealed  = "sealed" // the browser encrypts the files; the key is in the part of the link that no browser sends
	visitFor     = 12 * time.Hour
)

const shareRow = "h.id, h.token, h.kind, h.title, h.message, h.password, h.expires, h.max_views, h.views, h.downloads, h.notify, h.off, h.created, h.seen, h.space, h.dir, h.max_files, h.max_bytes, h.got_files, h.got_bytes, h.comments, h.writing"

func (h *share) row() []any {
	return []any{&h.id, &h.token, &h.kind, &h.title, &h.message, &h.password, &h.expires, &h.maxViews, &h.views, &h.downloads, &h.notify, &h.off, &h.created, &h.seen, &h.space, &h.dir, &h.maxFiles, &h.maxBytes, &h.gotFiles, &h.gotSize, &h.comments, &h.writing}
}

func (h *share) sender() sender { return sender{p: h.p, share: h.id, visitor: h.visitor} }

// link is the address somebody gets.
func (c *call) link(token string) string {
	return c.linksAt() + "/s/" + token
}

// ---- for whoever shares

type wish struct {
	Title, Message, Name string
	Password             *string // nil: as it is
	Expires, Views       int64
	Notify, Off          bool
	Comments             *bool // may whoever has it comment on pages; nil: as it is
	Writing              *bool // and write on them
	MaxFiles, MaxBytes   int64
	Kind                 string
	Items                []place
	To                   place
}

var linkName = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{1,58})[a-z0-9]$`)

func line(s string, max int) (string, error) {
	if s = strings.TrimSpace(s); utf8.RuneCountInString(s) > max || !utf8.ValidString(s) {
		return "", no(400, "long")
	}
	return s, nil
}

func (c *call) shareNew() error {
	var q wish
	if err := c.read(&q); err != nil {
		return err
	}
	var err error
	if q.Title, err = line(q.Title, 120); err != nil {
		return err
	}
	if q.Message, err = line(q.Message, 2000); err != nil {
		return err
	}
	if q.Expires < 0 || q.Views < 0 || q.MaxFiles < 0 || q.MaxBytes < 0 || (q.Expires != 0 && q.Expires <= c.a.now().Unix()) {
		return no(400, "question")
	}
	password := ""
	if q.Password != nil && *q.Password != "" {
		password = lockUp(*q.Password)
	}
	tok := token()[:22] // 132 bits: nobody guesses it
	if q.Name = strings.ToLower(strings.TrimSpace(q.Name)); q.Name != "" {
		if !linkName.MatchString(q.Name) {
			return no(400, "linkname")
		}
		if q.Kind != shareRequest && password == "" { // a name can be guessed
			return no(400, "namepassword")
		}
		tok = q.Name
	}
	var keys []struct {
		s *disk.Space
		p string
	}
	dirSpace, dir := "", ""
	switch q.Kind {
	case shareFiles:
		if len(q.Items) == 0 || len(q.Items) > 500 {
			return no(400, "question")
		}
		for _, i := range q.Items {
			s, p, err := c.where(i.Space, i.Path)
			if err != nil {
				return err
			}
			if p == "" { // everything at once is hardly ever what somebody means
				return no(400, "all")
			}
			if err := c.theirs(s.Key); err != nil {
				return err
			}
			if e, err := s.Stat(p); err != nil {
				return err
			} else if err := c.a.indexNew(s.Key, e); err != nil {
				return err
			}
			keys = append(keys, struct {
				s *disk.Space
				p string
			}{s, p})
		}
		if q.Title == "" {
			if q.Title = path.Base(keys[0].p); page.Is(q.Title) {
				q.Title = page.Stem(q.Title)
			}
		}
	case shareRequest:
		if q.Title == "" {
			return no(400, "title")
		}
		s, p, err := c.where(q.To.Space, q.To.Path)
		if err != nil {
			return err
		}
		if err := c.theirs(s.Key); err != nil {
			return err
		}
		if e, err := s.Stat(p); err != nil {
			return err
		} else if !e.Dir {
			return no(400, "question")
		}
		dirSpace, dir = s.Key, p
		if q.MaxBytes == 0 {
			q.MaxBytes = 50e9
		}
		if q.MaxFiles == 0 {
			q.MaxFiles = 1000
		}
	case shareSealed:
		if q.Title == "" {
			q.Title = "Sealed files"
		}
	default:
		return no(400, "question")
	}
	tx, err := c.a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var there int
	if err := tx.QueryRow("SELECT count(*) FROM shares WHERE token = ?", tok).Scan(&there); err != nil {
		return err
	} else if there > 0 {
		return no(409, "linktaken")
	}
	res, err := tx.Exec("INSERT INTO shares (token, kind, person, title, message, password, expires, max_views, notify, created, space, dir, max_files, max_bytes, comments, writing) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
		tok, q.Kind, c.p.ID, q.Title, q.Message, password, q.Expires, q.Views, q.Notify, c.a.now().Unix(), dirSpace, dir, q.MaxFiles, q.MaxBytes, q.Comments != nil && *q.Comments && q.Kind == shareFiles, q.Writing != nil && *q.Writing && q.Kind == shareFiles)
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	for _, k := range keys {
		if _, err := tx.Exec("INSERT INTO share_items (share, space, path) VALUES (?, ?, ?)", id, k.s.Key, k.p); err != nil {
			return err
		}
	}
	c.note3(tx, "share", q.Title)
	if err := tx.Commit(); err != nil {
		return err
	}
	return c.json(map[string]any{"id": id, "link": c.link(tok)})
}

func (c *call) note3(tx *sql.Tx, what, detail string) {
	tx.Exec("INSERT INTO activity (at, person, who, what, space, path, detail, ip, via) VALUES (?, ?, ?, ?, '', '', ?, ?, ?)", c.a.now().Unix(), c.p.ID, c.p.Name, what, detail, c.ip, c.via())
}

func (c *call) shareList() error {
	rows, err := c.a.db.Query("SELECT "+shareRow+" FROM shares h WHERE h.person = ? ORDER BY h.created DESC, h.id DESC", c.p.ID)
	if err != nil {
		return err
	}
	var list []*share
	for rows.Next() {
		h := &share{}
		if err := rows.Scan(h.row()...); err != nil {
			rows.Close()
			return err
		}
		list = append(list, h)
	}
	rows.Close()
	out := []map[string]any{}
	for _, h := range list {
		m := map[string]any{"id": h.id, "kind": h.kind, "title": h.title, "message": h.message, "link": c.link(h.token), "password": h.password != "", "expires": h.expires, "maxViews": h.maxViews, "views": h.views, "downloads": h.downloads,
			"notify": h.notify, "off": h.off, "comments": h.comments, "writing": h.writing, "created": h.created, "seen": h.seen, "over": c.a.over(h) != nil}
		if h.kind == shareRequest {
			space, dir := c.named(h.space, h.dir)
			m["to"] = map[string]any{"space": space, "path": dir}
			m["maxFiles"], m["maxBytes"], m["files"], m["bytes"] = h.maxFiles, h.maxBytes, h.gotFiles, h.gotSize
		} else if h.kind == shareSealed {
			var n, size int64
			if err := c.a.db.QueryRow("SELECT count(*), coalesce(sum(size), 0) FROM sealed WHERE share = ?", h.id).Scan(&n, &size); err != nil {
				return err
			}
			m["files"], m["bytes"] = n, size
		} else {
			items := []map[string]any{}
			rows, err := c.a.db.Query("SELECT i.space, i.path, coalesce(f.folder, 0), f.path IS NULL FROM share_items i LEFT JOIN files f ON f.space = i.space AND f.path = i.path WHERE i.share = ? ORDER BY i.id", h.id)
			if err != nil {
				return err
			}
			for rows.Next() {
				var key, p string
				var folder, gone bool
				if err := rows.Scan(&key, &p, &folder, &gone); err != nil {
					rows.Close()
					return err
				}
				space, at := c.named(key, p)
				items = append(items, map[string]any{"space": space, "path": at, "name": path.Base(p), "folder": folder, "gone": gone})
			}
			rows.Close()
			m["items"] = items
		}
		out = append(out, m)
	}
	return c.json(map[string]any{"items": out})
}

func (c *call) shareChange() error {
	var q wish
	if err := c.read(&q); err != nil {
		return err
	}
	var err error
	if q.Title, err = line(q.Title, 120); err != nil {
		return err
	}
	if q.Message, err = line(q.Message, 2000); err != nil {
		return err
	}
	if q.Title == "" || q.Expires < 0 || q.Views < 0 || q.MaxFiles < 0 || q.MaxBytes < 0 {
		return no(400, "question")
	}
	h := &share{}
	if err := c.a.db.QueryRow("SELECT "+shareRow+" FROM shares h WHERE h.id = ? AND h.person = ?", c.id(), c.p.ID).Scan(h.row()...); err != nil {
		return err
	}
	if q.Password != nil {
		h.password = ""
		if *q.Password != "" {
			h.password = lockUp(*q.Password)
		} else if h.kind != shareRequest && len(h.token) != 22 {
			return no(400, "namepassword")
		} else if h.kind != shareRequest { // a short link with a name leads here: then the password is all there is
			var named int
			if err := c.a.db.QueryRow("SELECT count(*) FROM shorts WHERE share = ? AND (named = 1 OR length(code) < ?)", h.id, shortShare).Scan(&named); err != nil {
				return err
			} else if named > 0 {
				return no(400, "shortpassword")
			}
		}
	}
	if q.Comments != nil {
		h.comments = *q.Comments && h.kind == shareFiles
	}
	if q.Writing != nil {
		h.writing = *q.Writing && h.kind == shareFiles
	}
	_, err = c.a.db.Exec("UPDATE shares SET title = ?, message = ?, password = ?, expires = ?, max_views = ?, notify = ?, off = ?, max_files = ?, max_bytes = ?, comments = ?, writing = ? WHERE id = ?",
		q.Title, q.Message, h.password, q.Expires, q.Views, q.Notify, q.Off, q.MaxFiles, q.MaxBytes, h.comments, h.writing, h.id)
	c.a.lives.sent(h.id) // whoever may still come does so by themselves
	return err
}

func (c *call) shareDrop() error {
	res, err := c.a.db.Exec("DELETE FROM shares WHERE id = ? AND person = ?", c.id(), c.p.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		c.a.lives.sent(c.id())
		c.a.unseal()
	}
	return nil
}

// ---- sealed files: the server keeps them and can't read them

func (c *call) sealNew() error {
	var q struct {
		Size int64
		Meta string // name, size and date, encrypted
	}
	if err := c.read(&q); err != nil {
		return err
	}
	if q.Size < 0 || q.Meta == "" || len(q.Meta) > 4000 {
		return no(400, "question")
	}
	h := &share{}
	if err := c.a.db.QueryRow("SELECT "+shareRow+" FROM shares h WHERE h.id = ? AND h.person = ? AND h.kind = ?", c.id(), c.p.ID, shareSealed).Scan(h.row()...); err != nil {
		return err
	}
	s, err := c.a.disk.Space(c.p.Slug)
	if err != nil {
		return err
	}
	c.a.roomMu.Lock()
	defer c.a.roomMu.Unlock()
	if err := c.a.room(c.p, s, q.Size); err != nil {
		return err
	}
	id, now := disk.NewID(), c.a.now().Unix()
	if err := s.UploadStart(id); err != nil {
		return err
	}
	if _, err := c.a.db.Exec("INSERT INTO uploads (id, person, space, dir, name, size, mtime, how, created, touched) VALUES (?, ?, ?, '', ?, ?, 0, ?, ?, ?)", id, c.p.ID, s.Key, q.Meta, q.Size, "sealed "+itoa(int(h.id)), now, now); err != nil {
		s.UploadDrop(id)
		return err
	}
	return c.json(map[string]any{"id": id, "at": 0, "piece": Piece})
}

// sealed is the end of such an upload.
func (c *call) sealed(s *disk.Space, u upload, share string) error {
	if err := s.Seal(u.id); err != nil {
		return err
	}
	if _, err := c.a.db.Exec("INSERT INTO sealed (id, space, share, meta, size, created) VALUES (?, ?, ?, ?, ?, ?)", u.id, s.Key, share, u.name, u.size, c.a.now().Unix()); err != nil {
		return err
	}
	if _, err := c.a.db.Exec("DELETE FROM uploads WHERE id = ?", u.id); err != nil {
		return err
	}
	return c.ends(u.id, map[string]any{})
}

// unseal deletes sealed files whose link is gone. Without the link nobody can ever read them again.
func (a *App) unseal() {
	rows, err := a.db.Query("SELECT id, space FROM sealed WHERE share NOT IN (SELECT id FROM shares)")
	if err != nil {
		a.log.Printf("sealed files: %v", err)
		return
	}
	var list [][2]string
	for rows.Next() {
		var x [2]string
		if rows.Scan(&x[0], &x[1]) == nil {
			list = append(list, x)
		}
	}
	rows.Close()
	for _, x := range list {
		s, err := a.disk.Space(x[1])
		if err == nil {
			err = s.SealedDrop(x[0])
		}
		if err == nil {
			_, err = a.db.Exec("DELETE FROM sealed WHERE id = ?", x[0])
		}
		if err != nil {
			a.log.Printf("sealed files: %v", err)
		}
	}
}

func (c *call) sealedRaw() error {
	id := c.query("item")
	var key string
	if err := c.a.db.QueryRow("SELECT space FROM sealed WHERE id = ? AND share = ?", id, c.sh.id).Scan(&key); err != nil {
		return err
	}
	s, err := c.a.disk.Space(key)
	if err != nil {
		return err
	}
	f, err := s.SealedRead(id)
	if err != nil {
		return err
	}
	defer f.Close()
	c.taken()
	sendHeaders(c.w.Header(), "sealed", true, false)
	c.done = true
	http.ServeContent(c.w, c.r, "", time.Time{}, f)
	return nil
}

// shareQR is the link for a phone's camera.
func (c *call) shareQR() error {
	var tok string
	if err := c.a.db.QueryRow("SELECT token FROM shares WHERE id = ? AND person = ?", c.id(), c.p.ID).Scan(&tok); err != nil {
		return err
	}
	return c.picture(c.link(tok))
}

// ---- passwords of links, and those that people have at home (athome.go)

const rounds = 600_000

var hard = make(chan struct{}, 2) // looking at a password is work, on purpose. Not more than two at a time, so the rest goes on

func lockUp(password string) string {
	salt := make([]byte, 16)
	rand.Read(salt)
	key, _ := pbkdf2.Key(sha256.New, password, salt, rounds, 32)
	return base64.RawStdEncoding.EncodeToString(salt) + "." + base64.RawStdEncoding.EncodeToString(key)
}
func opens(password, locked string) bool {
	s, k, _ := strings.Cut(locked, ".")
	salt, err := base64.RawStdEncoding.DecodeString(s)
	want, err2 := base64.RawStdEncoding.DecodeString(k)
	if err != nil || err2 != nil || len(password) > 1000 {
		return false
	}
	hard <- struct{}{}
	defer func() { <-hard }()
	key, err := pbkdf2.Key(sha256.New, password, salt, rounds, 32)
	return err == nil && hmac.Equal(key, want)
}

// ---- for whoever has the link

// over says why a link doesn't work (any more). The visitor hears the same in every case.
func (a *App) over(h *share) error {
	if h.off || (h.expires != 0 && a.now().Unix() >= h.expires) {
		return no(404, "link")
	}
	return nil
}

func (c *call) shareBy() (*share, error) {
	h := &share{p: &Person{}}
	err := c.a.db.QueryRow("SELECT "+shareRow+", "+personRow+" FROM shares h JOIN people p ON p.id = h.person WHERE h.token = ?", c.r.PathValue("token")).Scan(append(h.row(), h.p.row()...)...)
	if err == sql.ErrNoRows || (err == nil && h.p.Disabled) {
		return nil, no(404, "link")
	} else if err != nil {
		return nil, err
	}
	if err := c.demoLink(h.p.ID); err != nil {
		return nil, err
	}
	return h, c.a.over(h)
}

// pass is what the cookie of somebody who is in holds. It ends by itself, and with every change of the password.
func (a *App) pass(h *share, until int64, visitor string) string {
	m := hmac.New(sha256.New, a.secret)
	fmt.Fprintf(m, "share\n%d\n%s\n%d\n%s", h.id, h.password, until, visitor)
	return fmt.Sprintf("%d.%s.%s", until, visitor, hex.EncodeToString(m.Sum(nil)))
}

func (h *share) cookie() string { return "attic-link-" + itoa(int(h.id)) }

// isIn says whether this browser has been let in already.
func (c *call) isIn(h *share) bool {
	v := c.cookie(h.cookie())
	part := strings.Split(v, ".")
	if len(part) != 3 {
		return false
	}
	until, err := strconv.ParseInt(part[0], 10, 64)
	if err != nil || c.a.now().Unix() > until || !same(v, c.a.pass(h, until, part[1])) {
		return false
	}
	h.visitor = part[1]
	return true
}

// visiting is around everything somebody with a link may ask. Who they are otherwise doesn't matter here: also the owner of Attic gets only what is in the share.
func visiting(kind string, do func(*call) error) func(*call) error {
	return func(c *call) error {
		h, err := c.shareBy()
		if err != nil {
			return err
		}
		if h.kind != kind {
			return no(404, "gone")
		}
		if !c.isIn(h) {
			return no(403, "password")
		}
		c.p, c.s, c.sh = nil, nil, h
		return do(c)
	}
}

func (c *call) shareOpen() error {
	var q struct{ Password string }
	if err := c.read(&q); err != nil {
		return err
	}
	h, err := c.shareBy()
	if err != nil {
		return err
	}
	if !c.isIn(h) {
		if h.maxViews > 0 && h.views >= h.maxViews {
			return no(404, "link")
		}
		if h.password != "" {
			if q.Password == "" {
				return no(403, "password")
			}
			one, all, now := fmt.Sprintf("link %d %s", h.id, c.from()), fmt.Sprintf("link %d", h.id), c.a.now()
			if err := c.a.limit.try(one, tries, now); err != nil {
				return err
			}
			if err := c.a.limit.try(all, 100, now); err != nil { // from very many addresses
				return err
			}
			if !opens(q.Password, h.password) {
				return no(403, "wrong")
			}
			c.a.limit.right(one)
			c.a.limit.right(all)
		}
		own := c.p != nil && c.p.ID == h.p.ID // looking at it oneself isn't a view
		if !own {
			res, err := c.a.db.Exec("UPDATE shares SET views = views + 1, seen = ? WHERE id = ? AND (max_views = 0 OR views < max_views)", c.a.now().Unix(), h.id)
			if err != nil {
				return err
			}
			if n, _ := res.RowsAffected(); n == 0 {
				return no(404, "link")
			}
		}
		b := make([]byte, 8)
		rand.Read(b)
		h.visitor = hex.EncodeToString(b)
		c.setCookie(h.cookie(), c.a.pass(h, c.a.now().Add(visitFor).Unix(), h.visitor), visitFor)
		if !own {
			c.noteShare(h, "opened", "")
			if h.notify {
				c.a.tell(h.p.ID, "“"+h.title+"” was opened", "Somebody has opened your link.", "/#/shares")
			}
		}
	}
	out := map[string]any{"kind": h.kind, "title": h.title, "message": h.message, "by": h.p.Name, "expires": h.expires, "password": h.password != ""}
	if h.kind == shareFiles {
		out["comments"], out["writing"] = h.comments, h.writing
	}
	if h.kind == shareRequest {
		out["maxFiles"], out["maxBytes"] = max(h.maxFiles-h.gotFiles, 0), max(h.maxBytes-h.gotSize, 0)
		return c.json(out)
	}
	if h.kind == shareSealed {
		rows, err := c.a.db.Query("SELECT id, meta, size FROM sealed WHERE share = ? ORDER BY created, rowid", h.id)
		if err != nil {
			return err
		}
		defer rows.Close()
		items := []map[string]any{}
		for rows.Next() {
			var id, meta string
			var size int64
			if err := rows.Scan(&id, &meta, &size); err != nil {
				return err
			}
			items = append(items, map[string]any{"item": id, "meta": meta, "size": size})
		}
		out["items"] = items
		return c.json(out)
	}
	rows, err := c.a.db.Query("SELECT i.id, i.space, i.path FROM share_items i WHERE i.share = ? ORDER BY i.id", h.id)
	if err != nil {
		return err
	}
	type one struct {
		id     int64
		key, p string
	}
	var list []one
	for rows.Next() {
		var o one
		if err := rows.Scan(&o.id, &o.key, &o.p); err != nil {
			rows.Close()
			return err
		}
		list = append(list, o)
	}
	rows.Close()
	items := []map[string]any{}
	for _, o := range list {
		s, err := c.a.disk.Space(o.key)
		if err != nil {
			return err
		}
		e, err := s.Stat(o.p)
		if err != nil { // it was deleted; the rest is still there
			continue
		}
		size := e.Size
		if e.Dir {
			if err := c.a.db.QueryRow("SELECT coalesce(sum(size), 0) FROM files WHERE space = ? AND "+below, o.key, o.p, o.p, o.p).Scan(&size); err != nil {
				return err
			}
		}
		items = append(items, map[string]any{"item": o.id, "path": "", "name": e.Name, "folder": e.Dir, "size": size, "time": e.Time.Unix()})
	}
	out["items"] = items
	return c.json(out)
}

// noteShare writes into the activity of whoever shares.
func (c *call) noteShare(h *share, what, detail string) {
	if detail == "" {
		detail = h.title
	}
	if _, err := c.a.db.Exec("INSERT INTO activity (at, person, who, what, space, path, detail, ip) VALUES (?, ?, '', ?, '', '', ?, ?)", c.a.now().Unix(), h.p.ID, what, detail, c.ip); err != nil {
		c.a.log.Printf("activity: %v", err)
	}
}

// within finds what a visitor means: a thing of this share, and for folders something inside of it.
func (c *call) within() (*disk.Space, string, string, error) { return c.inShare(c.query("link")) }

// inShare does the same, for something the page there points to if there is a link.
func (c *call) inShare(link string) (*disk.Space, string, string, error) {
	item, err := strconv.ParseInt(c.query("item"), 10, 64)
	if err != nil {
		return nil, "", "", no(400, "question")
	}
	inside, err := disk.Clean(c.query("path"))
	if err != nil {
		return nil, "", "", err
	}
	var key, p string
	if err := c.a.db.QueryRow("SELECT space, path FROM share_items WHERE id = ? AND share = ?", item, c.sh.id).Scan(&key, &p); err != nil {
		return nil, "", "", err
	}
	s, err := c.a.disk.Space(key)
	if err != nil {
		return nil, "", "", err
	}
	top := p
	if inside != "" {
		p = disk.Join(p, inside)
	}
	if link != "" { // something in the page p
		p, err = c.linked(key, top, p, link)
	}
	return s, p, inside, err
}

// linked finds what a page that is shared points to. The visitor gets the pictures that are shown in it and the files that
// belong to it. Other pages and files it only mentions were not shared with anybody.
func (c *call) linked(key, top, p, link string) (string, error) {
	to, ok := page.Resolve(disk.Dir(p), link)
	if !ok || !page.Is(p) {
		return "", no(404, "gone")
	}
	to, err := disk.Clean(to)
	if err != nil {
		return "", err
	}
	if top != p && disk.Within(to, top) { // the whole folder is shared
		return to, nil
	}
	var embed bool
	if err := c.a.db.QueryRow("SELECT l.embed FROM page_links l JOIN pages g ON g.id = l.page WHERE g.space = ? AND g.path = ? AND l.path = ?", key, p, to).Scan(&embed); err != nil {
		return "", err
	}
	if page.Is(to) || (!embed && !disk.Within(to, page.Stem(p))) {
		return "", no(404, "gone")
	}
	return to, c.a.guestSees(key, p, to)
}

func (c *call) sharedList() error {
	s, p, inside, err := c.within()
	if err != nil {
		return err
	}
	list, err := s.List(p)
	if err != nil {
		return err
	}
	out := []map[string]any{}
	for _, e := range list {
		out = append(out, map[string]any{"path": disk.Join(inside, e.Name), "name": e.Name, "folder": e.Dir, "size": e.Size, "time": e.Time.Unix()})
	}
	return c.json(map[string]any{"items": out})
}

func (c *call) taken() {
	if h := c.r.Header.Get("Range"); h != "" && !strings.HasPrefix(h, "bytes=0-") { // the next part of the same one
		return
	}
	c.a.db.Exec("UPDATE shares SET downloads = downloads + 1 WHERE id = ?", c.sh.id)
}

func (c *call) sharedRaw() error {
	s, p, _, err := c.within()
	if err != nil {
		return err
	}
	if err := c.sendFile(s, p); err != nil {
		return err
	}
	if c.query("download") != "" && c.r.Method == http.MethodGet {
		c.taken()
	}
	return nil
}

func (c *call) sharedThumb() error {
	s, p, _, err := c.within()
	if err != nil {
		return err
	}
	size := 480
	if c.query("large") != "" {
		size = 2048
	}
	return c.sendThumb(s, p, size)
}

// sharedZip is one folder of the share, or all there is.
func (c *call) sharedZip() error {
	if c.query("item") != "" {
		s, p, _, err := c.within()
		if err != nil {
			return err
		}
		return c.takenZip([]spot{{here{s}, p}}, path.Base(p)+".zip")
	}
	rows, err := c.a.db.Query("SELECT space, path FROM share_items WHERE share = ? ORDER BY id", c.sh.id)
	if err != nil {
		return err
	}
	var spots []spot
	for rows.Next() {
		var key, p string
		if err := rows.Scan(&key, &p); err != nil {
			rows.Close()
			return err
		}
		s, err := c.a.disk.Space(key)
		if err != nil {
			rows.Close()
			return err
		}
		if _, err := s.Stat(p); err == nil {
			spots = append(spots, spot{here{s}, p})
		}
	}
	rows.Close()
	if len(spots) == 0 {
		return no(404, "gone")
	}
	name := strings.Map(func(r rune) rune {
		if strings.ContainsRune(`/\:*?"<>|`, r) || r < 32 {
			return '-'
		}
		return r
	}, c.sh.title)
	return c.takenZip(spots, name+".zip")
}

func (c *call) takenZip(spots []spot, name string) error {
	err := c.sendZip(spots, name)
	if err == nil {
		c.taken()
	}
	return err
}

// ---- files from people who were asked for them

func (c *call) sharedUpload() error {
	var q struct {
		announced
		From string // what they call themselves
	}
	if err := c.read(&q); err != nil {
		return err
	}
	h := c.sh
	s, err := c.a.disk.Space(h.space)
	if err != nil {
		return err
	}
	if e, err := s.Stat(h.dir); err != nil || !e.Dir {
		return no(404, "link")
	}
	dir := h.dir
	if from := strings.TrimSpace(strings.Map(func(r rune) rune {
		if r == '/' || r == '\\' || r < 32 {
			return ' '
		}
		return r
	}, q.From)); from != "" { // a folder for each of them
		name, err := disk.Name(from)
		if err != nil {
			return err
		}
		dir = disk.Join(dir, name)
	}
	q.How = disk.KeepBoth // nobody learns what is there, and nothing gets replaced
	return c.announce(h.sender(), s, dir, q.announced, func() error {
		var files, size int64
		if err := c.a.db.QueryRow("SELECT h.got_files + (SELECT count(*) FROM uploads WHERE share = h.id), h.got_bytes + (SELECT coalesce(sum(size), 0) FROM uploads WHERE share = h.id) FROM shares h WHERE h.id = ?", h.id).Scan(&files, &size); err != nil {
			return err
		}
		if files+1 > h.maxFiles || size+q.Size > h.maxBytes {
			return no(507, "enough")
		}
		return nil
	})
}

// received is the end of such an upload.
func (c *call) received(id, key, to string, size int64) error {
	h := c.sh
	if _, err := c.a.db.Exec("UPDATE shares SET got_files = got_files + 1, got_bytes = got_bytes + ?, seen = ? WHERE id = ?", size, c.a.now().Unix(), h.id); err != nil {
		return err
	}
	if _, err := c.a.db.Exec("INSERT INTO activity (at, person, who, what, space, path, detail, ip) VALUES (?, ?, '', 'received', ?, ?, ?, ?)", c.a.now().Unix(), h.p.ID, key, to, h.title, c.ip); err != nil {
		return err
	}
	if h.notify {
		c.a.tellFiles(h)
	}
	return c.ends(id, map[string]any{"path": path.Base(to)})
}
