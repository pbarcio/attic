package app

import (
	"database/sql"
	"errors"
	"io/fs"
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
	return err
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
	for _, table := range []string{"files", "favorites", "opened", "pages", "page_order", "versions", "share_items"} {
		if table != "versions" && table != "share_items" { // something the index still had in the new place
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
	if err := tx.Commit(); err != nil {
		return err
	}
	a.relink(key, from, to)
	return nil
}

// indexFolder compares one folder that was just read with what the index has.
func (a *App) indexFolder(key, dir string, list []disk.Entry) error {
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
	for _, e := range list {
		if r, ok := have[e.Path]; !ok || r.folder != e.Dir || r.size != e.Size || r.mtime != e.Time.Unix() {
			put = append(put, e)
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
	for p := range have {
		if err := a.indexDrop(tx, key, p); err != nil {
			return err
		}
	}
	defer a.look()
	return tx.Commit()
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
		return a.indexDrop(a.db, s.Key, p)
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
	// what wasn't met is gone. (Unless it came in the meantime: then it has been added after the scan began.)
	began := time.Unix(0, scan).Unix()
	if p == "" {
		_, err = a.db.Exec("DELETE FROM files WHERE space = ? AND scan < ? AND added < ?", s.Key, scan, began)
	} else {
		_, err = a.db.Exec("DELETE FROM files WHERE space = ? AND scan < ? AND added < ? AND "+below, s.Key, scan, began, p, p, p)
	}
	return err
}

// used is how much of somebody's room is taken: files, old versions, the trash and what is just coming in.
func (a *App) used(key string) (int64, error) {
	var n int64
	err := a.db.QueryRow(`SELECT (SELECT coalesce(sum(size), 0) FROM files WHERE space = ?1) + (SELECT coalesce(sum(size), 0) FROM versions WHERE space = ?1) +
		(SELECT coalesce(sum(size), 0) FROM trash WHERE space = ?1) + (SELECT coalesce(sum(size), 0) FROM uploads WHERE space = ?1) +
		(SELECT coalesce(sum(size), 0) FROM sealed WHERE space = ?1)`, key).Scan(&n)
	return n, err
}

// spare stays free on the disk, whatever comes.
const spare = 2 << 30

// room says no when something doesn't fit any more.
func (a *App) room(p *Person, s *disk.Space, more int64) error {
	if free, _ := a.disk.Free(); free >= 0 && free-more < spare {
		return no(507, "full")
	}
	if s.Key == Shared || p.Quota == 0 {
		return nil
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
