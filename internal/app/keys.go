package app

import (
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/pbarcio/attic/internal/disk"
)

// Keys for apps and scripts: the Finder, a backup, Claude. A key can do less than its person, never more: only look, or also
// change; only in one folder; only from home. It never gets at accounts, other servers, or anything that asks for the passkey.

const keyMark = "attic_" // in front of every key, so that programs that look for lost keys find it

const (
	mayLook   = "look"
	mayChange = "change"
	mayShare  = "share"
)

// may says whether a session can use an address at all. A browser can use them all; what a key can do is in the list of routes.
func (s *Session) may(rt route) bool {
	if s.Kind != "key" {
		return !rt.dav
	}
	return rt.key != "" && strings.Contains(" "+s.Scope+" ", " "+rt.key+" ") && (s.Space == "" || !rt.wide)
}

// reach says whether a path is within what the key is for.
func (c *call) reach(key, p string) bool {
	return c.s == nil || c.s.Space == "" || (key == c.s.Space && disk.Within(p, c.s.Dir))
}

// loose says no to moving or throwing away the very folder a key is for, or the very thing somebody else shares.
func (c *call) loose(key, p string) error {
	if c.s != nil && c.s.Space == key && c.s.Dir == p {
		return no(403, "scope")
	}
	if c.theirs(key) == nil {
		return nil
	}
	for _, g := range c.circles() {
		if g.change && g.key == key && g.holds(p) && !g.is(p) {
			return nil
		}
	}
	return no(403, "owner")
}

// via is the name of the key something was done with; "" if it was the person.
func (c *call) via() string {
	if c.s != nil && c.s.Kind == "key" {
		return c.s.Name
	}
	return ""
}

// author is who writes a page. A program counts as somebody else: what it writes over is a version, also right after its person wrote.
func (c *call) author() int64 {
	if c.sh != nil {
		return 0
	}
	if c.s != nil && c.s.Kind == "key" {
		return -c.s.ID
	}
	return c.p.ID
}

func (c *call) keyList() error {
	rows, err := c.a.db.Query("SELECT id, name, scope, space, dir, home, expires, created, seen, ip FROM sessions WHERE person = ? AND kind = 'key' ORDER BY id DESC", c.p.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, expires, created, seen int64
		var name, scope, space, dir, ip string
		var home bool
		if err := rows.Scan(&id, &name, &scope, &space, &dir, &home, &expires, &created, &seen, &ip); err != nil {
			return err
		}
		m := map[string]any{"id": id, "name": name, "may": strings.Fields(scope), "home": home, "expires": expires, "created": created, "seen": seen, "ip": ip}
		if space != "" {
			if m["space"], m["path"] = c.named(space, dir); m["space"] == "" { // it was in something nobody shares with them any more
				m["lost"] = true
			}
		}
		out = append(out, m)
	}
	return c.json(map[string]any{"items": out})
}

func (c *call) keyNew() error {
	var q struct {
		Name string
		May  string // look, change or share; each can do what the one before can
		In   *place // only there
		Home bool
		Days int // 0: for good
	}
	if err := c.read(&q); err != nil {
		return err
	}
	name, err := personName(q.Name)
	if err != nil {
		return no(400, "name")
	}
	scope, ok := map[string]string{mayLook: mayLook, mayChange: mayLook + " " + mayChange, mayShare: mayLook + " " + mayChange + " " + mayShare}[q.May]
	if !ok || q.Days < 0 || q.Days > 3660 {
		return no(400, "question")
	}
	space, dir := "", ""
	if q.In != nil {
		s, p, err := c.look(q.In.Space, q.In.Path)
		if err != nil {
			return err
		}
		if e, err := s.Stat(p); err != nil {
			return err
		} else if !e.Dir {
			return no(400, "question")
		}
		space, dir = s.Key, p
	}
	now, key := c.a.now(), keyMark+token()
	var ends int64
	if q.Days > 0 {
		ends = now.AddDate(0, 0, q.Days).Unix()
	}
	res, err := c.a.db.Exec("INSERT INTO sessions (hash, person, kind, name, ip, created, seen, scope, space, dir, home, expires) VALUES (?, ?, 'key', ?, '', ?, 0, ?, ?, ?, ?, ?)", hash(key), c.p.ID, name, now.Unix(), scope, space, dir, q.Home, ends)
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	c.note("key", "", "", name)
	c.a.tell(c.p.ID, "A new key for an app", "“"+name+"” can use your Attic from now on. If that wasn’t you, remove it under Account.", c.a.cfg.Public.String()+"/#/account")
	return c.json(map[string]any{"id": id, "key": key})
}

func (c *call) keyEnd() error {
	_, err := c.a.db.Exec("DELETE FROM sessions WHERE id = ? AND person = ? AND kind = 'key'", c.id(), c.p.ID)
	return err
}

// ---- a file in one go

// incoming is a file that is just being written, by a script or over WebDAV. Nobody sees it before it is finished.
type incoming struct {
	c         *call
	s         *disk.Space
	id        string
	dir, name string
	f         *os.File
	at, room  int64
}

const roomStep = 256 << 20 // when nobody says how much is coming, room for so much is looked for at a time

// incoming begins. size is what was announced, -1 for "nobody knows".
func (c *call) incoming(s *disk.Space, dir, name string, size int64) (*incoming, error) {
	name, err := disk.Name(name)
	if err != nil {
		return nil, err
	}
	if e, err := s.Stat(dir); err != nil {
		return nil, err
	} else if !e.Dir {
		return nil, no(404, "gone")
	}
	in := &incoming{c: c, s: s, id: disk.NewID(), dir: dir, name: name}
	if err := s.UploadStart(in.id); err != nil {
		return nil, err
	}
	now := c.a.now().Unix()
	_, err = c.a.db.Exec("INSERT INTO uploads (id, person, share, visitor, space, dir, name, size, mtime, how, created, touched) VALUES (?, ?, -1, '', ?, ?, ?, 0, 0, '', ?, ?)", in.id, c.p.ID, s.Key, dir, name, now, now)
	if err == nil && size > 0 {
		err = in.reserve(size)
	}
	if err == nil {
		in.f, err = s.UploadOpen(in.id)
	}
	if err != nil {
		in.drop()
		return nil, err
	}
	return in, nil
}

func (in *incoming) reserve(more int64) error {
	a := in.c.a
	a.roomMu.Lock()
	defer a.roomMu.Unlock()
	if err := a.room(in.c.p, in.s, more); err != nil {
		return err
	}
	in.room += more
	_, err := a.db.Exec("UPDATE uploads SET size = ?, touched = ? WHERE id = ?", in.room, a.now().Unix(), in.id)
	return err
}

func (in *incoming) Write(b []byte) (int, error) {
	if in.at+int64(len(b)) > in.room {
		if err := in.reserve(roomStep); err != nil {
			if in.room == 0 { // perhaps less is enough
				err = in.reserve(int64(len(b)))
			}
			if err != nil {
				return 0, err
			}
		}
	}
	n, err := in.f.Write(b)
	in.at += int64(n)
	return n, err
}

func (in *incoming) drop() {
	if in.f != nil {
		in.f.Close()
	}
	in.s.UploadDrop(in.id)
	in.c.a.db.Exec("DELETE FROM uploads WHERE id = ?", in.id)
}

func (in *incoming) finish(how string, mtime time.Time) (string, error) {
	if err := in.f.Close(); err != nil {
		in.drop()
		return "", err
	}
	if e, err := in.s.Stat(disk.Join(in.dir, in.name)); err == nil && !e.Dir && e.Size == 0 && how == disk.Replace {
		how = disk.Quietly // an empty file is what some programs make first, to hold the place. It is no version of anything
	}
	to, err := in.c.a.finish(in.s, in.id, in.dir, in.name, how, mtime, in.c.p.Name)
	if err != nil {
		in.drop()
		return "", err
	}
	_, err = in.c.a.db.Exec("DELETE FROM uploads WHERE id = ?", in.id)
	in.c.note("upload", in.s.Key, to, "")
	return to, err
}

// put takes a file in one question, for scripts: the whole file is the body.
func (c *call) put() error {
	s, p, err := c.where(c.query("space"), c.query("path"))
	if err != nil {
		return err
	}
	how := c.query("how")
	if how == "" {
		how = disk.Ask
	}
	if p == "" || (how != disk.Ask && how != disk.Replace && how != disk.KeepBoth) {
		return no(400, "question")
	}
	dir, name := disk.Dir(p), p[strings.LastIndex(p, "/")+1:]
	if e, err := s.Stat(p); err == nil && (how == disk.Ask || (e.Dir && how == disk.Replace)) {
		return no(409, "exists")
	}
	if c.query("folders") != "" { // make the ones that aren't there yet
		if err := s.Folders(dir); err != nil {
			return err
		}
	}
	in, err := c.incoming(s, dir, name, c.r.ContentLength)
	if err != nil {
		return err
	}
	if _, err := io.Copy(in, c.r.Body); err != nil {
		in.drop()
		return err
	}
	if c.r.ContentLength >= 0 && in.at != c.r.ContentLength {
		in.drop()
		return no(400, "broken")
	}
	var mtime time.Time
	if n, _ := strconv.ParseInt(c.query("time"), 10, 64); n > 0 {
		mtime = time.Unix(n, 0)
	}
	to, err := in.finish(how, mtime)
	if err != nil {
		return err
	}
	return c.json(map[string]any{"path": c.as(c.query("space"), to), "size": in.at})
}
