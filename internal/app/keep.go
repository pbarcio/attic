package app

import (
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"errors"
	stdhash "hash"
	"io/fs"
	"net/http"
	"path"
	"sync"
	"time"

	"github.com/pbarcio/attic/internal/disk"
)

func newSum() stdhash.Hash   { return sha256.New() }
func equal(a, b []byte) bool { return subtle.ConstantTimeCompare(a, b) == 1 }

// busy is a list of things somebody is working on.
type busy struct {
	mu  sync.Mutex
	set map[string]bool
}

func (b *busy) take(k string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.set[k] {
		return false
	}
	if b.set == nil {
		b.set = map[string]bool{}
	}
	b.set[k] = true
	return true
}
func (b *busy) give(k string) { b.mu.Lock(); delete(b.set, k); b.mu.Unlock() }

// ---- the trash

const (
	trashFor    = 30 * 24 * time.Hour
	versionsFor = 180 * 24 * time.Hour
	versionsMax = 30  // of one file
	historyMax  = 300 // of one page. They are small, and don't end by themselves
	uploadsFor  = 7 * 24 * time.Hour
)

// throwAway puts something into the trash and writes down what it was. It returns by which name it can be got back.
func (c *call) throwAway(s *disk.Space, p string) (string, error) {
	size, err := s.Size(p)
	if err != nil {
		return "", err
	}
	id, e, err := s.Trash(p)
	if err != nil {
		return "", err
	}
	if _, err := c.a.db.Exec("INSERT INTO trash (id, space, path, name, folder, size, created, by) VALUES (?, ?, ?, ?, ?, ?, ?, ?)", id, s.Key, p, e.Name, e.Dir, size, c.a.now().Unix(), c.p.Name); err != nil {
		s.Untrash(id, p) // better back where it was than somewhere nobody finds it
		return "", err
	}
	return id, c.a.indexDrop(c.a.db, s.Key, p)
}

func (c *call) trash() error {
	var q struct{ Items []place }
	if err := c.read(&q); err != nil {
		return err
	}
	if len(q.Items) == 0 || len(q.Items) > 1000 {
		return no(400, "question")
	}
	ids := []string{}
	for _, i := range q.Items {
		s, p, err := c.where(i.Space, i.Path)
		if err != nil {
			return err
		}
		if err := c.loose(s.Key, p); err != nil {
			return err
		}
		id, err := c.throwAway(s, p)
		if err != nil {
			return err
		}
		ids = append(ids, id)
		c.note("trash", s.Key, p, "")
	}
	return c.json(map[string]any{"ids": ids})
}

func (c *call) trashList() error {
	rows, err := c.a.db.Query("SELECT id, space, path, name, folder, size, created, by FROM trash WHERE space IN (?, ?) ORDER BY created DESC, name LIMIT 1000", c.p.Slug, c.a.shared(c.p))
	if err != nil {
		return err
	}
	defer rows.Close()
	type thing struct {
		ID, Space, Path, Name string
		Folder                bool
		Size, At              int64
		By                    string
	}
	out := []map[string]any{}
	for rows.Next() {
		var t thing
		if err := rows.Scan(&t.ID, &t.Space, &t.Path, &t.Name, &t.Folder, &t.Size, &t.At, &t.By); err != nil {
			return err
		}
		out = append(out, map[string]any{"id": t.ID, "space": c.spaceName(t.Space), "path": t.Path, "name": t.Name, "folder": t.Folder, "size": t.Size, "at": t.At, "by": t.By, "until": t.At + int64(trashFor.Seconds())})
	}
	if err := rows.Err(); err != nil {
		return err
	}
	return c.json(map[string]any{"items": out})
}

// inTrash finds something in the trash, if whoever asks may.
func (c *call) inTrash(id string) (*disk.Space, string, error) {
	var key, p string
	if err := c.a.db.QueryRow("SELECT space, path FROM trash WHERE id = ? AND space IN (?, ?)", id, c.p.Slug, c.a.shared(c.p)).Scan(&key, &p); err != nil {
		return nil, "", err
	}
	s, err := c.a.disk.Space(key)
	return s, p, err
}

func (c *call) trashBack() error {
	var q struct{ IDs []string }
	if err := c.read(&q); err != nil {
		return err
	}
	var back []string
	for _, id := range q.IDs {
		s, p, err := c.inTrash(id)
		if err != nil {
			return err
		}
		at, err := s.Untrash(id, p)
		if err != nil {
			return err
		}
		if _, err := c.a.db.Exec("DELETE FROM trash WHERE id = ?", id); err != nil {
			return err
		}
		if err := c.a.placed(s, at); err != nil {
			return err
		}
		if err := c.a.indexTree(s, at); err != nil {
			return err
		}
		c.note("restore", s.Key, at, "")
		back = append(back, at)
	}
	return c.json(map[string]any{"paths": back})
}

// trashEmpty deletes for good: what is named, or all of somebody's own.
func (c *call) trashEmpty() error {
	var q struct {
		IDs []string
		All bool
	}
	if err := c.read(&q); err != nil {
		return err
	}
	if q.All {
		rows, err := c.a.db.Query("SELECT id FROM trash WHERE space IN (?, ?)", c.p.Slug, c.a.shared(c.p))
		if err != nil {
			return err
		}
		q.IDs = nil
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return err
			}
			q.IDs = append(q.IDs, id)
		}
		rows.Close()
	}
	for _, id := range q.IDs {
		s, p, err := c.inTrash(id)
		if err != nil {
			return err
		}
		if err := s.TrashDrop(id); err != nil {
			return err
		}
		if _, err := c.a.db.Exec("DELETE FROM trash WHERE id = ?", id); err != nil {
			return err
		}
		c.note("delete", s.Key, p, "")
	}
	return nil
}

// ---- old versions

func (c *call) versions() error {
	s, p, err := c.where(c.query("space"), c.query("path"))
	if err != nil {
		return err
	}
	rows, err := c.a.db.Query("SELECT id, size, mtime, created, by FROM versions WHERE space = ? AND path = ? ORDER BY created DESC, mtime DESC, rowid DESC", s.Key, p)
	if err != nil {
		return err
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, by string
		var size, mtime, at int64
		if err := rows.Scan(&id, &size, &mtime, &at, &by); err != nil {
			return err
		}
		out = append(out, map[string]any{"id": id, "size": size, "time": mtime, "at": at, "by": by})
	}
	return c.json(map[string]any{"items": out})
}

func (c *call) version() (s *disk.Space, p string, mtime int64, err error) {
	var key string
	if err = c.a.db.QueryRow("SELECT space, path, mtime FROM versions WHERE id = ? AND space IN (?, ?)", c.r.PathValue("id"), c.p.Slug, c.a.shared(c.p)).Scan(&key, &p, &mtime); err != nil {
		return
	}
	s, err = c.a.disk.Space(key)
	return
}

func (c *call) versionRaw() error {
	s, p, mtime, err := c.version()
	if err != nil {
		return err
	}
	f, err := s.VersionRead(c.r.PathValue("id"))
	if err != nil {
		return err
	}
	defer f.Close()
	sendHeaders(c.w.Header(), path.Base(p), c.query("download") != "", c.query("text") != "")
	c.done = true
	http.ServeContent(c.w, c.r, "", time.Unix(mtime, 0), f)
	return nil
}

func (c *call) versionBack() error {
	s, p, _, err := c.version()
	if err != nil {
		return err
	}
	before, _ := s.Stat(p)
	at, now, err := s.VersionRestore(c.r.PathValue("id"), p)
	if err != nil {
		return err
	}
	if now != "" {
		if err := c.a.versionNote(now, s.Key, at, before, c.p.Name); err != nil {
			return err
		}
	}
	if _, err := c.a.db.Exec("DELETE FROM versions WHERE id = ?", c.r.PathValue("id")); err != nil {
		return err
	}
	c.note("version", s.Key, at, "")
	return c.a.placed(s, at)
}

// ---- tidying up, once an hour; the whole index, once a day

func (a *App) tidy() {
	now := a.now()
	old := func(d time.Duration) int64 { return now.Add(-d).Unix() }
	drop := func(table, where string, args []any, one func(*disk.Space, string) error) {
		rows, err := a.db.Query("SELECT id, space FROM "+table+" WHERE "+where, args...)
		if err != nil {
			a.log.Printf("tidying %s: %v", table, err)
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
				err = one(s, x[0])
			}
			if err == nil {
				_, err = a.db.Exec("DELETE FROM "+table+" WHERE id = ?", x[0])
			}
			if err != nil {
				a.log.Printf("tidying %s: %v", table, err)
			}
		}
	}
	drop("trash", "created < ?", []any{old(trashFor)}, (*disk.Space).TrashDrop)
	drop("uploads", "touched < ?", []any{old(uploadsFor)}, (*disk.Space).UploadDrop)
	drop("versions", "(lower(substr(path, -3)) <> '.md' AND created < ?1) OR id IN (SELECT id FROM (SELECT id, path, row_number() OVER (PARTITION BY space, path ORDER BY created DESC, mtime DESC) n FROM versions) WHERE n > iif(lower(substr(path, -3)) = '.md', ?3, ?2))", []any{old(versionsFor), versionsMax, historyMax}, (*disk.Space).VersionDrop)
	for _, q := range []struct {
		q   string
		arg int64
	}{{"DELETE FROM sessions WHERE kind = 'web' AND seen < ?", old(sessionFor)}, {"DELETE FROM sessions WHERE kind = 'app' AND seen < ?", old(appFor)}, {"DELETE FROM sessions WHERE app <> 0 AND expires < ?", now.Unix()}, {"DELETE FROM invites WHERE expires < ?", now.Unix()}, {"DELETE FROM activity WHERE at < ?", old(365 * 24 * time.Hour)}} {
		if _, err := a.db.Exec(q.q, q.arg); err != nil {
			a.log.Printf("tidying: %v", err)
		}
	}
	// sealed files go with their link, a week after it has ended; other links stay in the list until somebody deletes them
	if _, err := a.db.Exec("DELETE FROM shares WHERE kind = ? AND expires <> 0 AND expires < ?", shareSealed, old(7*24*time.Hour)); err != nil {
		a.log.Printf("tidying: %v", err)
	}
	a.unseal()
	a.thumbs.tidy()
}

func (a *App) scanAll() {
	keys := []string{Shared}
	rows, err := a.db.Query("SELECT slug FROM people")
	if err != nil {
		a.log.Printf("reading the files: %v", err)
		return
	}
	for rows.Next() {
		var k string
		if rows.Scan(&k) == nil {
			keys = append(keys, k)
		}
	}
	rows.Close()
	for _, k := range keys {
		if k != Shared && !a.disk.Has(k) {
			// a disk that isn't there looks like a folder that isn't there. Forgetting everything would be the wrong answer
			a.log.Printf("the folder %q is missing; its files stay in the index", k)
			continue
		}
		s, err := a.disk.Space(k)
		if err == nil {
			err = a.indexTree(s, "")
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, sql.ErrConnDone) {
			a.log.Printf("reading %s: %v", k, err)
		}
	}
}

// Work does what has to be done by itself, until stop is closed.
func (a *App) Work(stop <-chan struct{}) {
	every := time.Hour
	if a.cfg.Demo {
		every = 10 * time.Minute
	}
	tick := time.NewTicker(every)
	defer tick.Stop()
	wait := time.NewTimer(30 * time.Second)
	for n := 0; ; n++ {
		select {
		case <-stop:
			return
		case <-wait.C:
		case <-tick.C:
		}
		a.demoTidy()
		var people int
		if a.db.QueryRow("SELECT count(*) FROM people").Scan(&people); people == 0 {
			continue
		}
		a.tidy()
		if a.cfg.Demo {
			continue
		}
		if err := a.copyDB(); err != nil {
			a.log.Printf("copying the database: %v", err)
		}
		if n%24 == 0 {
			a.scanAll()
		}
	}
}
