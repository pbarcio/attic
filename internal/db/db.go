// Package db opens the database and brings it up to date.
package db

import (
	"database/sql"
	"fmt"

	_ "modernc.org/sqlite"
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
`}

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
