// Package db opens the database and brings it up to date.
package db

import (
	"database/sql"
	"errors"
	"fmt"

	"modernc.org/sqlite"
)

// steps are only ever added to: a database remembers how many it has had.
var steps = []string{`
CREATE TABLE people (
  id INTEGER PRIMARY KEY, name TEXT NOT NULL, slug TEXT NOT NULL UNIQUE, role TEXT NOT NULL DEFAULT 'person',
  quota INTEGER NOT NULL DEFAULT 0, disabled INTEGER NOT NULL DEFAULT 0, created INTEGER NOT NULL,
  recovery TEXT NOT NULL DEFAULT '', handle BLOB NOT NULL UNIQUE);
CREATE TABLE passkeys (
  id INTEGER PRIMARY KEY, person INTEGER NOT NULL REFERENCES people(id) ON DELETE CASCADE, credential BLOB NOT NULL UNIQUE,
  data TEXT NOT NULL, name TEXT NOT NULL, created INTEGER NOT NULL, used INTEGER NOT NULL DEFAULT 0);
CREATE TABLE identities (
  issuer TEXT NOT NULL, subject TEXT NOT NULL, person INTEGER NOT NULL REFERENCES people(id) ON DELETE CASCADE, PRIMARY KEY (issuer, subject));
CREATE TABLE sessions (
  id INTEGER PRIMARY KEY, hash TEXT NOT NULL UNIQUE, person INTEGER NOT NULL REFERENCES people(id) ON DELETE CASCADE,
  kind TEXT NOT NULL DEFAULT 'web', name TEXT NOT NULL, ip TEXT NOT NULL, created INTEGER NOT NULL, seen INTEGER NOT NULL, fresh INTEGER NOT NULL DEFAULT 0);
CREATE TABLE invites (
  hash TEXT PRIMARY KEY, name TEXT NOT NULL, role TEXT NOT NULL, quota INTEGER NOT NULL, by INTEGER NOT NULL, created INTEGER NOT NULL, expires INTEGER NOT NULL);
CREATE TABLE files (
  space TEXT NOT NULL, path TEXT NOT NULL, dir TEXT NOT NULL, name TEXT NOT NULL, folded TEXT NOT NULL, folder INTEGER NOT NULL,
  size INTEGER NOT NULL, mtime INTEGER NOT NULL, added INTEGER NOT NULL, scan INTEGER NOT NULL DEFAULT 0, PRIMARY KEY (space, path)) WITHOUT ROWID;
CREATE INDEX files_added ON files (space, folder, added);
CREATE INDEX files_dir ON files (space, dir);
CREATE TABLE uploads (
  id TEXT PRIMARY KEY, person INTEGER NOT NULL, space TEXT NOT NULL, dir TEXT NOT NULL, name TEXT NOT NULL, size INTEGER NOT NULL,
  mtime INTEGER NOT NULL, how TEXT NOT NULL, at INTEGER NOT NULL DEFAULT 0, created INTEGER NOT NULL, touched INTEGER NOT NULL);
CREATE TABLE versions (
  id TEXT PRIMARY KEY, space TEXT NOT NULL, path TEXT NOT NULL, size INTEGER NOT NULL, mtime INTEGER NOT NULL, created INTEGER NOT NULL, by TEXT NOT NULL);
CREATE INDEX versions_path ON versions (space, path);
CREATE TABLE trash (
  id TEXT PRIMARY KEY, space TEXT NOT NULL, path TEXT NOT NULL, name TEXT NOT NULL, folder INTEGER NOT NULL, size INTEGER NOT NULL, created INTEGER NOT NULL, by TEXT NOT NULL);
CREATE TABLE favorites (person INTEGER NOT NULL REFERENCES people(id) ON DELETE CASCADE, space TEXT NOT NULL, path TEXT NOT NULL, PRIMARY KEY (person, space, path));
CREATE TABLE opened (person INTEGER NOT NULL REFERENCES people(id) ON DELETE CASCADE, space TEXT NOT NULL, path TEXT NOT NULL, at INTEGER NOT NULL, PRIMARY KEY (person, space, path));
CREATE TABLE activity (id INTEGER PRIMARY KEY, at INTEGER NOT NULL, person INTEGER NOT NULL, who TEXT NOT NULL, what TEXT NOT NULL, space TEXT NOT NULL, path TEXT NOT NULL, detail TEXT NOT NULL, ip TEXT NOT NULL);
CREATE TABLE settings (key TEXT PRIMARY KEY, value TEXT NOT NULL);
`, `
CREATE TABLE shares (
  id INTEGER PRIMARY KEY, token TEXT NOT NULL UNIQUE, kind TEXT NOT NULL, person INTEGER NOT NULL REFERENCES people(id) ON DELETE CASCADE,
  title TEXT NOT NULL, message TEXT NOT NULL, password TEXT NOT NULL, expires INTEGER NOT NULL, max_views INTEGER NOT NULL, views INTEGER NOT NULL DEFAULT 0, downloads INTEGER NOT NULL DEFAULT 0,
  notify INTEGER NOT NULL, off INTEGER NOT NULL DEFAULT 0, created INTEGER NOT NULL, seen INTEGER NOT NULL DEFAULT 0,
  space TEXT NOT NULL DEFAULT '', dir TEXT NOT NULL DEFAULT '', max_files INTEGER NOT NULL DEFAULT 0, max_bytes INTEGER NOT NULL DEFAULT 0, got_files INTEGER NOT NULL DEFAULT 0, got_bytes INTEGER NOT NULL DEFAULT 0);
CREATE INDEX shares_person ON shares (person);
CREATE TABLE share_items (id INTEGER PRIMARY KEY, share INTEGER NOT NULL REFERENCES shares(id) ON DELETE CASCADE, space TEXT NOT NULL, path TEXT NOT NULL);
CREATE INDEX share_items_share ON share_items (share);
CREATE INDEX share_items_path ON share_items (space, path);
ALTER TABLE uploads ADD COLUMN share INTEGER NOT NULL DEFAULT 0;
ALTER TABLE uploads ADD COLUMN visitor TEXT NOT NULL DEFAULT '';
ALTER TABLE people ADD COLUMN ntfy TEXT NOT NULL DEFAULT '';
`, `
CREATE TABLE sealed (id TEXT PRIMARY KEY, space TEXT NOT NULL, share INTEGER NOT NULL, meta TEXT NOT NULL, size INTEGER NOT NULL, created INTEGER NOT NULL);
CREATE INDEX sealed_share ON sealed (share);
`, `
CREATE TABLE pages (
  id INTEGER PRIMARY KEY, space TEXT NOT NULL, path TEXT NOT NULL, icon TEXT NOT NULL DEFAULT '', mtime INTEGER NOT NULL, size INTEGER NOT NULL,
  by INTEGER NOT NULL DEFAULT 0, began INTEGER NOT NULL DEFAULT 0, saved INTEGER NOT NULL DEFAULT 0, UNIQUE (space, path));
CREATE VIRTUAL TABLE page_text USING fts5(title, body, tokenize = 'unicode61 remove_diacritics 2', prefix = '2 3');
CREATE TRIGGER pages_gone AFTER DELETE ON pages BEGIN DELETE FROM page_text WHERE rowid = old.id; END;
CREATE TABLE page_links (page INTEGER NOT NULL REFERENCES pages(id) ON DELETE CASCADE, path TEXT NOT NULL, embed INTEGER NOT NULL, PRIMARY KEY (page, path)) WITHOUT ROWID;
CREATE INDEX page_links_path ON page_links (path);
CREATE TABLE page_order (space TEXT NOT NULL, path TEXT NOT NULL, pos INTEGER NOT NULL, PRIMARY KEY (space, path)) WITHOUT ROWID;
CREATE INDEX files_pages ON files (space, path) WHERE folder = 0 AND substr(folded, -3) = '.md';
`, `
CREATE TABLE servers (
  id INTEGER PRIMARY KEY, person INTEGER NOT NULL REFERENCES people(id) ON DELETE CASCADE, name TEXT NOT NULL, host TEXT NOT NULL, port INTEGER NOT NULL, user TEXT NOT NULL,
  dir TEXT NOT NULL DEFAULT '', public TEXT NOT NULL, key BLOB NOT NULL, known TEXT NOT NULL DEFAULT '', created INTEGER NOT NULL, used INTEGER NOT NULL DEFAULT 0);
ALTER TABLE sessions ADD COLUMN scope TEXT NOT NULL DEFAULT '';
ALTER TABLE sessions ADD COLUMN space TEXT NOT NULL DEFAULT '';
ALTER TABLE sessions ADD COLUMN dir TEXT NOT NULL DEFAULT '';
ALTER TABLE sessions ADD COLUMN home INTEGER NOT NULL DEFAULT 0;
ALTER TABLE sessions ADD COLUMN expires INTEGER NOT NULL DEFAULT 0;
ALTER TABLE activity ADD COLUMN via TEXT NOT NULL DEFAULT '';
CREATE TRIGGER keys_gone AFTER DELETE ON sessions WHEN old.kind = 'key' BEGIN UPDATE pages SET by = 0 WHERE by = -old.id; END;
`, `
ALTER TABLE sessions ADD COLUMN app INTEGER NOT NULL DEFAULT 0;
CREATE TRIGGER app_gone AFTER DELETE ON sessions WHEN old.kind = 'app' BEGIN DELETE FROM sessions WHERE app = old.id; END;
`, `
CREATE TABLE shorts (
  id INTEGER PRIMARY KEY, person INTEGER NOT NULL REFERENCES people(id) ON DELETE CASCADE, code TEXT NOT NULL UNIQUE, named INTEGER NOT NULL, url TEXT NOT NULL,
  share INTEGER REFERENCES shares(id) ON DELETE CASCADE, title TEXT NOT NULL, expires INTEGER NOT NULL, off INTEGER NOT NULL DEFAULT 0, opens INTEGER NOT NULL DEFAULT 0, seen INTEGER NOT NULL DEFAULT 0, created INTEGER NOT NULL);
CREATE INDEX shorts_person ON shorts (person);
CREATE INDEX shorts_share ON shorts (share);
`, `
ALTER TABLE servers ADD COLUMN kind TEXT NOT NULL DEFAULT 'sftp';
ALTER TABLE servers ADD COLUMN login TEXT NOT NULL DEFAULT 'key';
ALTER TABLE servers ADD COLUMN secret BLOB NOT NULL DEFAULT x'';
`, `
ALTER TABLE sessions ADD COLUMN presence BLOB NOT NULL DEFAULT x'';
`, `
CREATE TABLE comments (
  id INTEGER PRIMARY KEY, space TEXT NOT NULL, path TEXT NOT NULL, parent INTEGER REFERENCES comments(id) ON DELETE CASCADE,
  person INTEGER NOT NULL, name TEXT NOT NULL, via TEXT NOT NULL DEFAULT '', share INTEGER NOT NULL DEFAULT 0, visitor TEXT NOT NULL DEFAULT '', text TEXT NOT NULL,
  quote TEXT NOT NULL DEFAULT '', before TEXT NOT NULL DEFAULT '', after TEXT NOT NULL DEFAULT '', spot INTEGER NOT NULL DEFAULT 0,
  done INTEGER NOT NULL DEFAULT 0, done_by TEXT NOT NULL DEFAULT '', created INTEGER NOT NULL, edited INTEGER NOT NULL DEFAULT 0);
CREATE INDEX comments_path ON comments (space, path);
CREATE INDEX comments_parent ON comments (parent);
CREATE INDEX comments_share ON comments (share);
ALTER TABLE shares ADD COLUMN comments INTEGER NOT NULL DEFAULT 0;
`, `
CREATE TABLE page_props (page INTEGER NOT NULL REFERENCES pages(id) ON DELETE CASCADE, pos INTEGER NOT NULL, key TEXT NOT NULL, value TEXT NOT NULL, list INTEGER NOT NULL,
  low TEXT NOT NULL, folded TEXT NOT NULL, PRIMARY KEY (page, pos)) WITHOUT ROWID;
CREATE INDEX page_props_low ON page_props (low, folded);
UPDATE pages SET mtime = 0;
`, `
CREATE TABLE live (id TEXT PRIMARY KEY, space TEXT NOT NULL, path TEXT NOT NULL, v INTEGER NOT NULL DEFAULT 0, saved INTEGER NOT NULL DEFAULT 0, rev TEXT NOT NULL, text TEXT NOT NULL,
  fixes TEXT NOT NULL DEFAULT '[]', sum TEXT NOT NULL DEFAULT '', turn INTEGER NOT NULL DEFAULT 0, seen INTEGER NOT NULL) WITHOUT ROWID;
CREATE UNIQUE INDEX live_path ON live (space, path);
CREATE TABLE live_steps (live TEXT NOT NULL REFERENCES live(id) ON DELETE CASCADE, v INTEGER NOT NULL, n INTEGER NOT NULL, by TEXT NOT NULL, steps TEXT NOT NULL, PRIMARY KEY (live, v)) WITHOUT ROWID;
`, `
ALTER TABLE shares ADD COLUMN writing INTEGER NOT NULL DEFAULT 0;
ALTER TABLE pages ADD COLUMN guest TEXT NOT NULL DEFAULT '';
ALTER TABLE live ADD COLUMN guest INTEGER NOT NULL DEFAULT 0;
ALTER TABLE live ADD COLUMN load INTEGER NOT NULL DEFAULT 0;
CREATE TABLE guest_pages (space TEXT NOT NULL, path TEXT NOT NULL, began INTEGER NOT NULL, last INTEGER NOT NULL, PRIMARY KEY (space, path)) WITHOUT ROWID;
CREATE TABLE guest_links (space TEXT NOT NULL, path TEXT NOT NULL, dest TEXT NOT NULL, sure INTEGER NOT NULL, PRIMARY KEY (space, path, dest)) WITHOUT ROWID;
CREATE INDEX guest_links_dest ON guest_links (space, dest);
`, `
CREATE TABLE backup_files (space TEXT NOT NULL, path TEXT NOT NULL, size INTEGER NOT NULL, mtime INTEGER NOT NULL, parts BLOB NOT NULL, PRIMARY KEY (space, path)) WITHOUT ROWID;
`, `
CREATE TABLE page_tasks (page INTEGER NOT NULL REFERENCES pages(id) ON DELETE CASCADE, n INTEGER NOT NULL, text TEXT NOT NULL, under TEXT NOT NULL, due TEXT NOT NULL, done INTEGER NOT NULL, PRIMARY KEY (page, n)) WITHOUT ROWID;
CREATE INDEX page_tasks_due ON page_tasks (due) WHERE done = 0;
UPDATE pages SET mtime = 0;
`, `
CREATE TABLE circles (id INTEGER PRIMARY KEY AUTOINCREMENT, owner INTEGER NOT NULL REFERENCES people(id) ON DELETE CASCADE, space TEXT NOT NULL, path TEXT NOT NULL, created INTEGER NOT NULL);
CREATE UNIQUE INDEX circles_path ON circles (space, path);
CREATE INDEX circles_owner ON circles (owner);
CREATE TABLE circle_people (circle INTEGER NOT NULL REFERENCES circles(id) ON DELETE CASCADE, person INTEGER NOT NULL REFERENCES people(id) ON DELETE CASCADE, change INTEGER NOT NULL, since INTEGER NOT NULL, PRIMARY KEY (circle, person)) WITHOUT ROWID;
CREATE INDEX circle_people_person ON circle_people (person);
ALTER TABLE trash ADD COLUMN person INTEGER NOT NULL DEFAULT 0;
`, `
ALTER TABLE people ADD COLUMN password TEXT NOT NULL DEFAULT '';
`}

// Broken says whether the file itself is damaged.
func Broken(err error) bool {
	var e *sqlite.Error
	return errors.As(err, &e) && (e.Code()&0xff == 11 || e.Code()&0xff == 26) // SQLITE_CORRUPT, SQLITE_NOTADB
}

// Open opens the file, and makes it if need be.
func Open(file string) (*sql.DB, error) {
	d, err := sql.Open("sqlite", "file:"+file+"?_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=busy_timeout(10000)&_pragma=foreign_keys(1)&_pragma=cache_size(-1024)&_txlock=immediate")
	if err != nil {
		return nil, err
	}
	d.SetMaxOpenConns(3) // each has a cache of its own: few of them, and small
	d.SetMaxIdleConns(2)
	var have int
	if err := d.QueryRow("PRAGMA user_version").Scan(&have); err != nil {
		return nil, err
	}
	if have > len(steps) {
		return nil, fmt.Errorf("the database is from a newer Attic (%d, this one knows %d)", have, len(steps))
	}
	for i := have; i < len(steps); i++ {
		tx, err := d.Begin()
		if err != nil {
			return nil, err
		}
		if _, err = tx.Exec(steps[i]); err == nil {
			_, err = tx.Exec(fmt.Sprintf("PRAGMA user_version = %d", i+1))
		}
		if err != nil {
			tx.Rollback()
			return nil, fmt.Errorf("step %d: %w", i+1, err)
		}
		if err := tx.Commit(); err != nil {
			return nil, err
		}
	}
	return d, nil
}
