package db

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"

	"modernc.org/sqlite"
)

// What is written in the files is in a file of its own: it can become large, and all of it can be read again from the files. So it
// is in no copy and no backup, and one that is damaged or from another version is simply thrown away. The other database is
// beside it under the name attic, only for looking.
const textVersion = 1

const textTables = `
CREATE TABLE texts (
  id INTEGER PRIMARY KEY, space TEXT NOT NULL, path TEXT NOT NULL, size INTEGER NOT NULL, mtime INTEGER NOT NULL, print TEXT NOT NULL,
  state INTEGER NOT NULL, langs TEXT NOT NULL, pages INTEGER NOT NULL, UNIQUE (space, path));
CREATE TABLE bodies (id INTEGER PRIMARY KEY, body BLOB NOT NULL);
CREATE INDEX texts_size ON texts (size, mtime);
CREATE VIRTUAL TABLE words USING fts5(name, body, content = '', contentless_delete = 1, tokenize = 'unicode61 remove_diacritics 2', prefix = '2 3');
CREATE TRIGGER texts_gone AFTER DELETE ON texts BEGIN DELETE FROM words WHERE rowid = old.id; DELETE FROM bodies WHERE id = old.id; END;
`

const beside = "attic_beside"

func init() {
	sqlite.RegisterConnectionHook(func(conn sqlite.ExecQuerierContext, dsn string) error {
		_, q, _ := strings.Cut(dsn, "?")
		v, err := url.ParseQuery(q)
		if err != nil || v.Get(beside) == "" {
			return nil // the other one
		}
		at := url.URL{Scheme: "file", Path: v.Get(beside), RawQuery: "mode=ro"}
		_, err = conn.ExecContext(context.Background(), "ATTACH DATABASE ? AS attic", []driver.NamedValue{{Ordinal: 1, Value: at.String()}})
		return err
	})
}

// OpenText opens it beside the other one, and makes a new one if this one is no good.
func OpenText(file, main string) (*sql.DB, error) {
	d, err := openText(file, main)
	if err == nil || !Broken(err) && !errors.Is(err, errOther) {
		return d, err
	}
	for _, end := range []string{"", "-wal", "-shm"} {
		if err := os.Remove(file + end); err != nil && !os.IsNotExist(err) {
			return nil, err
		}
	}
	return openText(file, main)
}

var errOther = errors.New("from another version")

func openText(file, main string) (*sql.DB, error) {
	d, err := sql.Open("sqlite", "file:"+file+"?_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=busy_timeout(10000)&_pragma=cache_size(-1024)&_pragma=journal_size_limit(8388608)&_txlock=immediate&"+beside+"="+url.QueryEscape(main))
	if err != nil {
		return nil, err
	}
	d.SetMaxOpenConns(2)
	var have int
	if err = d.QueryRow("PRAGMA user_version").Scan(&have); err == nil && have == 0 {
		var tx *sql.Tx
		if tx, err = d.Begin(); err == nil {
			if _, err = tx.Exec(textTables + fmt.Sprintf("PRAGMA user_version = %d", textVersion)); err == nil {
				err = tx.Commit()
			} else {
				tx.Rollback()
			}
		}
	} else if err == nil && have != textVersion {
		err = errOther
	}
	if err != nil {
		d.Close()
		return nil, err
	}
	return d, nil
}
