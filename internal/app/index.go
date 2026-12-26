package app

import (
	"database/sql"
	"errors"
	"io/fs"
	"slices"
	"strings"
	"time"

	"golang.org/x/text/unicode/norm"

	"github.com/pbarcio/attic/internal/disk"
	"github.com/pbarcio/attic/internal/page"
)

// The index: what is on the disk, once more in the database, so that searching and adding up don't wake the disks. The disk
// is always right. A folder that is looked at is compared, and once a day everything is.

// fold makes "Café" and "cafe" the same for the search.
func fold(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 0x300 && r <= 0x36F { // accents, once they are apart from their letters
			return -1
		}
		return r
	}, norm.NFD.String(strings.ToLower(s)))
}

type execer interface {
	Exec(string, ...any) (sql.Result, error)
}

func (a *App) indexPut(x execer, key string, e disk.Entry, scan int64) error {
	_, err := x.Exec(`INSERT INTO files (space, path, dir, name, folded, folder, size, mtime, added, scan) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (space, path) DO UPDATE SET folder = excluded.folder, size = excluded.size, mtime = excluded.mtime, scan = max(scan, excluded.scan)`,
		key, e.Path, disk.Dir(e.Path), e.Name, fold(e.Name), e.Dir, e.Size, e.Time.Unix(), a.now().Unix(), scan)
	if err == nil && !e.Dir {
		a.changedOutside(key, e.Path)
	}
	return err
}

// indexNew writes down what somebody gives to others by its address, before the folder it is in was ever looked at.
func (a *App) indexNew(key string, e disk.Entry) error {
	var n int
	if err := a.db.QueryRow("SELECT count(*) FROM files WHERE space = ? AND path = ?", key, e.Path).Scan(&n); err != nil || n > 0 {
		return err
	}
	return a.indexPut(a.db, key, e, 0)
}

// below is the part of a question that means "this path and everything in it". "0" is the letter after "/".
const below = "(path = ? OR (path > ? || '/' AND path < ? || '0'))"

func (a *App) indexDrop(x execer, key, p string) error {
	for _, table := range []string{"files", "favorites", "opened", "pages", "page_order"} {
		if _, err := x.Exec("DELETE FROM "+table+" WHERE space = ? AND "+below, key, p, p, p); err != nil {
			return err
		}
	}
	return nil
}

// indexLost is for what a look at the disk hasn't met. The look is a moment old, and by now it may be there: so the disk is asked again,
// before anything is forgotten and after.
func (a *App) indexLost(s *disk.Space, p string) error {
	a.treeMu.Lock()
	_, err := s.Stat(p)
	if !errors.Is(err, fs.ErrNotExist) {
		a.treeMu.Unlock()
		return err
	}
	err = a.indexDrop(a.db, s.Key, p)
	a.treeMu.Unlock()
	if err != nil {
		return err
	}
	if _, err := s.Stat(p); err == nil {
		return a.indexTree(s, p)
	}
	return nil
}

// move gives something another place in the same space, and says which one it is.
func (a *App) move(s *disk.Space, from, dir, name string, both bool) (string, error) {
	a.treeMu.Lock()
	to, err := s.Move(from, dir, name, both)
	if err == nil {
		err = a.indexMove(s.Key, from, to)
	}
	a.treeMu.Unlock()
	if err == nil && from != to {
		a.lives.moved(s.Key, from, to)
		a.relink(s.Key, from, to)
	}
	return to, err
}

// indexMove follows something to its new place, with what hangs on it: versions, favorites, share links, what was opened.
func (a *App) indexMove(key, from, to string) error {
	if from == to {
		return nil
	}
	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, table := range []string{"files", "favorites", "opened", "pages", "page_order", "live", "guest_pages", "guest_links", "circles", "versions", "share_items", "comments"} {
		if !slices.Contains([]string{"versions", "share_items", "comments"}, table) { // something the index still had in the new place
			if _, err := tx.Exec("DELETE FROM "+table+" WHERE space = ? AND "+below, key, to, to, to); err != nil {
				return err
			}
		}
		if _, err := tx.Exec("UPDATE "+table+" SET path = ? || substr(path, length(?) + 1) WHERE space = ? AND "+below, to, from, key, from, from, from); err != nil {
			return err
		}
	}
	if _, err := tx.Exec("UPDATE sessions SET dir = ? || substr(dir, length(?) + 1) WHERE space = ? AND "+strings.ReplaceAll(below, "path", "dir"), to, from, key, from, from, from); err != nil { // keys that are for a folder in there
		return err
	}
	if page.Is(from) && page.Is(to) { // its place among the others is kept under its name without the ending
		if _, err := tx.Exec("UPDATE OR REPLACE page_order SET path = ? WHERE space = ? AND path = ?", page.Stem(to), key, page.Stem(from)); err != nil {
			return err
		}
	}
	name := to[strings.LastIndexByte(to, '/')+1:]
	if _, err := tx.Exec("UPDATE files SET dir = ? || substr(dir, length(?) + 1) WHERE space = ? AND path > ? || '/' AND path < ? || '0'", to, from, key, to, to); err != nil {
		return err
	}
	if _, err := tx.Exec("UPDATE files SET dir = ?, name = ?, folded = ? WHERE space = ? AND path = ?", disk.Dir(to), name, fold(name), key, to); err != nil {
		return err
	}
	return tx.Commit()
}

// indexFolder compares one folder that was just read with what the index has.
func (a *App) indexFolder(s *disk.Space, dir string, list []disk.Entry) error {
	key := s.Key
	type row struct {
		folder      bool
		size, mtime int64
	}
	have := map[string]row{}
	rows, err := a.db.Query("SELECT path, folder, size, mtime FROM files WHERE space = ? AND dir = ?", key, dir)
	if err != nil {
		return err
	}
	for rows.Next() {
		var p string
		var r row
		if err := rows.Scan(&p, &r.folder, &r.size, &r.mtime); err != nil {
			rows.Close()
			return err
		}
		have[p] = r
	}
	rows.Close()
	var put []disk.Entry
	var look, came []string
	for _, e := range list {
		if r, ok := have[e.Path]; !ok || r.folder != e.Dir || r.size != e.Size || r.mtime != e.Time.Unix() {
			put = append(put, e)
			if !ok {
				look = append(look, e.Path) // it may have been moved on while we were looking
				if e.Dir {
					came = append(came, e.Path)
				}
			}
		}
		delete(have, e.Path)
	}
	if len(put) == 0 && len(have) == 0 {
		return nil
	}
	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, e := range put {
		if err := a.indexPut(tx, key, e, 0); err != nil {
			return err
		}
	}
	defer a.look()
	if err := tx.Commit(); err != nil {
		return err
	}
	for p := range have {
		look = append(look, p)
	}
	a.arrived(key, came...)
	for _, p := range look {
		if err := a.indexLost(s, p); err != nil {
			return err
		}
	}
	return nil
}

// indexTree reads a folder with everything in it.
func (a *App) indexTree(s *disk.Space, p string) error {
	scan := a.now().UnixNano()
	var batch []disk.Entry
	write := func() error {
		tx, err := a.db.Begin()
		if err != nil {
			return err
		}
		defer tx.Rollback()
		for _, e := range batch {
			if err := a.indexPut(tx, s.Key, e, scan); err != nil {
				return err
			}
		}
		batch = batch[:0]
		return tx.Commit()
	}
	add := func(e disk.Entry) error {
		if batch = append(batch, e); len(batch) >= 500 {
			return write()
		}
		return nil
	}
	e, err := s.Stat(p)
	if errors.Is(err, fs.ErrNotExist) {
		return a.indexLost(s, p)
	} else if err != nil {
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
	if err := write(); err != nil {
		return err
	}
	defer a.look()
	// what wasn't met is gone, unless it came or was moved in the meantime; and what is new may have been moved on already
	began := time.Unix(0, scan).Unix()
	q, args := "SELECT path FROM files WHERE space = ? AND ((scan < ? AND added <= ?) OR (scan = ? AND added >= ?))", []any{s.Key, scan, began, scan, began}
	if p != "" {
		q, args = q+" AND "+below, append(args, p, p, p)
	}
	rows, err := a.db.Query(q, args...)
	if err != nil {
		return err
	}
	var lost []string
	for rows.Next() {
		var x string
		if err := rows.Scan(&x); err != nil {
			rows.Close()
			return err
		}
		lost = append(lost, x)
	}
	rows.Close()
	for some := range slices.Chunk(lost, 500) {
		if err := a.forget(s, some); err != nil {
			return err
		}
	}
	return nil
}

// forget takes those out of the list that aren't on the disk.
func (a *App) forget(s *disk.Space, paths []string) error {
	a.treeMu.Lock()
	defer a.treeMu.Unlock()
	paths = slices.DeleteFunc(paths, func(x string) bool { _, err := s.Stat(x); return !errors.Is(err, fs.ErrNotExist) })
	if len(paths) == 0 {
		return nil
	}
	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, x := range paths {
		if _, err := tx.Exec("DELETE FROM files WHERE space = ? AND path = ?", s.Key, x); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	for _, x := range paths { // an upload may have put it there just now
		if e, err := s.Stat(x); err == nil {
			if err := a.indexPut(a.db, s.Key, e, 0); err != nil {
				return err
			}
		}
	}
	return nil
}

// used is how much of somebody's room is taken: files, old versions, the trash and what is just coming in.
func (a *App) used(key string) (int64, error) {
	var n int64
	err := a.db.QueryRow(`SELECT (SELECT coalesce(sum(size), 0) FROM files WHERE space = ?1) + (SELECT coalesce(sum(size), 0) FROM versions WHERE space = ?1) +
		(SELECT coalesce(sum(size), 0) FROM trash WHERE space = ?1) + (SELECT coalesce(sum(size), 0) FROM uploads WHERE space = ?1) +
		(SELECT coalesce(sum(size), 0) FROM sealed WHERE space = ?1)`, key).Scan(&n)
	return n, err
}

// payer is whose room it takes: who puts something into a folder somebody shares with them does it on that person's account.
func (a *App) payer(p *Person, key string) (*Person, error) {
	if key == p.Slug || isShared(key) {
		return p, nil
	}
	return a.personBy("p.slug = ?", key)
}

// spare stays free on the disk, whatever comes.
const spare = 2 << 30

// room says no when something doesn't fit any more.
func (a *App) room(p *Person, s *disk.Space, more int64) error {
	if free, _ := a.disk.Free(); free >= 0 && free-more < spare {
		return no(507, "full")
	}
	if s.Key == Shared {
		return nil
	}
	p, err := a.payer(p, s.Key)
	if err != nil || p.Quota == 0 {
		return err
	}
	used, err := a.used(s.Key)
	if err != nil {
		return err
	}
	if used+more > p.Quota {
		return no(507, "quota")
	}
	return nil
}
