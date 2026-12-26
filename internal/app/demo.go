package app

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"strings"
	"time"

	"github.com/pbarcio/attic/internal/disk"
	"github.com/pbarcio/attic/internal/sample"
)

// The demo (DEMO=on): whoever comes gets an Attic of their own with a few things in it, and after some hours all of it is gone.
// Nobody meets anybody else there. It is a server of its own with folders of its own: it never runs beside people's real files.

const (
	demoFor   = 3 * time.Hour
	demoRoom  = 40 << 20 // for each of the two folders
	demoMost  = 200      // guests at a time
	demoGuest = "guest-"
)

// demoReady refuses to start a demo anywhere but in folders that were empty when it first started there. An Attic that isn't a demo
// takes the mark away again: from then on nobody can turn it into one.
func (a *App) demoReady() error {
	if !a.cfg.Demo {
		_, err := a.db.Exec("DELETE FROM settings WHERE key = 'demo'")
		return err
	}
	var marked, people int
	if err := a.db.QueryRow("SELECT (SELECT count(*) FROM settings WHERE key = 'demo'), (SELECT count(*) FROM people)").Scan(&marked, &people); err != nil {
		return err
	}
	if marked > 0 {
		return nil
	}
	if there, err := os.ReadDir(a.cfg.Files); err != nil {
		return err
	} else if people > 0 || len(there) > 0 {
		return errors.New("DEMO=on deletes what is in it after a few hours, and here is something already. Give the demo empty folders of its own")
	}
	_, err := a.db.Exec("INSERT INTO settings (key, value) VALUES ('demo', '1')")
	return err
}

// shared is the folder somebody shares with everybody else. In the demo everybody is alone.
func (a *App) shared(p *Person) string {
	if a.cfg.Demo {
		return Shared + "-" + p.Slug
	}
	return Shared
}

func isShared(key string) bool { return key == Shared || strings.HasPrefix(key, Shared+"-") }

func (c *call) demoStart() error {
	a := c.a
	if !a.cfg.Demo {
		return no(404, "gone")
	}
	if err := a.limit.try("demo "+c.from(), 12, a.now()); err != nil {
		return err
	}
	a.demoTidy()
	var n int
	if err := a.db.QueryRow("SELECT count(*) FROM people").Scan(&n); err != nil {
		return err
	} else if n >= demoMost {
		return no(503, "crowd")
	}
	slug := demoGuest + strings.ReplaceAll(words(12), "-", "")
	res, err := a.db.Exec("INSERT INTO people (name, slug, role, quota, created, recovery, handle) VALUES ('Sam Guest', ?, 'person', ?, ?, ?, ?)", slug, demoRoom, a.now().Unix(), hash(token()), newHandle())
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	p, err := a.personBy("p.id = ?", id)
	if err != nil {
		return err
	}
	if err := a.demoFill(p); err != nil {
		return err
	}
	return c.signIn(p)
}

func (a *App) demoFill(p *Person) error {
	files, n := sample.Files(), 0
	for top, key := range map[string]string{"My files": p.Slug, "Shared": a.shared(p)} {
		s, err := a.disk.Space(key)
		if err != nil {
			return err
		}
		err = fs.WalkDir(files, top, func(name string, e fs.DirEntry, err error) error {
			to := strings.TrimPrefix(strings.TrimPrefix(name, top), "/")
			if err != nil || to == "" {
				return err
			}
			if e.IsDir() {
				return s.Folders(to)
			}
			b, err := fs.ReadFile(files, name)
			if err != nil {
				return err
			}
			n++ // as if they had come one after the other
			_, _, err = s.Write(disk.Dir(to), path.Base(to), b, "ask", a.now().Add(-time.Duration(n*n)*7*time.Hour))
			return err
		})
		if err != nil {
			return err
		}
		if err := a.indexTree(s, ""); err != nil {
			return err
		}
	}
	a.readPages()
	for _, star := range []string{"Photos/Lake 2026", "Documents/House/Garden.md"} {
		if _, err := a.db.Exec("INSERT INTO favorites (person, space, path) VALUES (?, ?, ?)", p.ID, p.Slug, star); err != nil {
			return err
		}
	}
	for i, seen := range []string{"Photos/Lake 2026/Morning at the lake.jpg", "Documents/House/New bathroom.md", "House/Lease 2026.pdf", "Documents/Recipes/Bread.md"} {
		if _, err := a.db.Exec("INSERT INTO opened (person, space, path, at) VALUES (?, ?, ?, ?)", p.ID, p.Slug, seen, a.now().Unix()-int64(i*i*9000+600)); err != nil {
			return err
		}
	}
	return nil
}

// demoTidy lets everybody go whose time is over, with all that was theirs.
func (a *App) demoTidy() {
	if !a.cfg.Demo {
		return
	}
	rows, err := a.db.Query("SELECT id, slug FROM people WHERE created < ?", a.now().Add(-demoFor).Unix())
	if err != nil {
		a.log.Printf("demo: %v", err)
		return
	}
	gone := map[int64]string{}
	for rows.Next() {
		var id int64
		var slug string
		if rows.Scan(&id, &slug) == nil && strings.HasPrefix(slug, demoGuest) {
			gone[id] = slug
		}
	}
	rows.Close()
	for id, slug := range gone {
		err := func() error {
			if _, err := a.db.Exec("DELETE FROM people WHERE id = ?", id); err != nil {
				return err
			}
			if _, err := a.db.Exec("DELETE FROM activity WHERE person = ?", id); err != nil {
				return err
			}
			for _, key := range []string{slug, Shared + "-" + slug} {
				for _, table := range []string{"files", "pages", "page_order", "versions", "trash", "uploads", "sealed", "share_items", "comments", "live", "guest_pages", "guest_links"} {
					if _, err := a.db.Exec("DELETE FROM "+table+" WHERE space = ?", key); err != nil {
						return err
					}
				}
				if err := a.disk.Erase(key, demoGuest); err != nil {
					return err
				}
			}
			return nil
		}()
		if err != nil {
			a.log.Printf("demo: %v", err)
		}
	}
}

// demoLink says whether a link of the demo may be opened from here: only from where it was made. It isn't a place to put things for others.
func (c *call) demoLink(person int64) error {
	if !c.a.cfg.Demo {
		return nil
	}
	var n int
	if err := c.a.db.QueryRow("SELECT count(*) FROM sessions WHERE person = ? AND ip = ?", person, c.ip).Scan(&n); err != nil {
		return err
	} else if n == 0 {
		return no(403, "demolink")
	}
	return nil
}
