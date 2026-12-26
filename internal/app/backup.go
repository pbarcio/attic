package app

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/pbarcio/attic/internal/backup"
	"github.com/pbarcio/attic/internal/disk"
	"github.com/pbarcio/attic/internal/remote"
)

// The backup: every night an encrypted copy of everything goes to another place (internal/backup). Everything is all files of everybody, with
// trash and earlier versions, the database, and the key for what is encrypted in it. The owner sets it up and can bring back what is theirs
// or Shared; a whole Attic comes back with "attic restore" (restore.go).

const (
	backupAgain = time.Hour          // after it didn't work
	backupLate  = 30 * time.Hour     // since the last one that did: then the next hour is as good as the night, and somebody should know
	backupLook  = 7 * 24 * time.Hour // how often some of it is read back, and what nobody needs any more is deleted
	backupIdle  = 2 * time.Minute    // a connection for looking around is kept
	backupSmall = 1 << 20            // what else lies beside the database is taken along up to this size
	backupSome  = 25                 // so many pieces are read back
)

// target is where the backup goes, and all it takes to get there.
type target struct {
	Kind     string `json:"kind"` // folder, s3, sftp, webdav, google, dropbox or onedrive
	URL      string `json:"url,omitempty"`
	Bucket   string `json:"bucket,omitempty"`
	ID       string `json:"id,omitempty"`
	Secret   string `json:"secret,omitempty"`
	Host     string `json:"host,omitempty"`
	Port     int    `json:"port,omitempty"`
	User     string `json:"user,omitempty"`
	Password string `json:"password,omitempty"`
	Known    string `json:"known,omitempty"`
	Dir      string `json:"dir,omitempty"`
	Refresh  string `json:"refresh,omitempty"` // a drive: what its owner has said yes to. ID and Secret are those of the app, and User is whose it is
	Way      string `json:"way,omitempty"`     // OneDrive: which of its doors
	At       string `json:"at,omitempty"`      // Google: the id of the folder, for it may get another name
	Key      string `json:"key"`               // the recovery key
}

// drives ask their owner, on a page of their own, whether Attic may come in.
var drives = map[string]string{"google": "Google Drive", "dropbox": "Dropbox", "onedrive": "OneDrive"}

// open connects to it. keep: a drive has given another grant, and the old one ends some day.
func (t target) open(ctx context.Context, keep func(refresh string)) (backup.Place, error) {
	switch t.Kind {
	case "folder":
		p, err := backup.Folder(t.Dir)
		if errors.Is(err, fs.ErrNotExist) {
			err = no(409, "backupdisk")
		}
		return p, err
	case "s3":
		return backup.S3(t.URL, "", t.Bucket, t.Dir, t.ID, t.Secret)
	case "sftp":
		return backup.SFTP(ctx, remote.Login{Host: t.Host, Port: t.Port, User: t.User, Password: t.Password, Known: t.Known}, t.Dir)
	case "webdav":
		return backup.WebDAV(t.URL, t.Dir, t.User, t.Password)
	case "google", "dropbox", "onedrive":
		return backup.Drive(backup.Grant{Kind: t.Kind, Client: t.ID, Secret: t.Secret, Refresh: t.Refresh, At: t.Way}, t.Dir, t.At, keep)
	}
	return nil, no(400, "question")
}

func (t target) box(ctx context.Context, keep func(refresh string)) (*backup.Box, error) {
	p, err := t.open(ctx, keep)
	if err != nil {
		return nil, err
	}
	b, err := backup.Open(ctx, p, t.Key)
	if err != nil {
		p.Close()
		if errors.Is(err, fs.ErrNotExist) {
			err = no(409, "backupgone")
		}
		return nil, err
	}
	return b, nil
}

// name is what people call it.
func (t target) name() string {
	switch t.Kind {
	case "s3":
		u, _ := url.Parse(t.URL)
		return path.Join(t.Bucket, t.Dir) + " at " + u.Host
	case "sftp":
		return t.Dir + " on " + t.Host
	case "webdav":
		u, _ := url.Parse(t.URL)
		return t.Dir + " at " + u.Host
	case "google", "dropbox", "onedrive":
		s := drives[t.Kind]
		if t.User != "" {
			s += " (" + t.User + ")"
		}
		if t.Dir != "" {
			s = t.Dir + " at " + s
		}
		return s
	}
	return t.Dir
}

const kitMark = "attic-kit-1:"

// kit is everything somebody needs when this server is gone, in one line and in words.
func (t target) kit(from string, now time.Time) string {
	b, _ := json.Marshal(t)
	more := ""
	if drives[t.Kind] != "" {
		more = " If " + drives[t.Kind] + " doesn’t let Attic in any more, it says how to sign in again."
	}
	return strings.Join([]string{"ATTIC BACKUP KIT", "", "Keep this somewhere that isn’t this server: in your password manager, or printed in a drawer.",
		"Whoever has it can read the whole backup. Without the recovery key nobody can, not even you.", "",
		"Attic           " + from, "Made            " + now.Format("2 January 2006"), "The backup is   " + t.name(), "Recovery key    " + t.Key, "",
		"IF THE SERVER IS GONE", "",
		"1. Set up Attic on another one as you did the first time, with two empty folders, but don’t start it yet.",
		"2. Run this:  docker compose run --rm attic restore", "3. When it asks for it, paste the line below. It has the recovery key and the way to the backup in it." + more, "",
		kitMark + base64.RawURLEncoding.EncodeToString(b), ""}, "\n")
}

func fromKit(s string) (t target, err error) {
	_, s, ok := strings.Cut(s, kitMark)
	if !ok {
		return t, errors.New("that isn't the line from the kit")
	}
	s = strings.Map(func(r rune) rune { // it may have been wrapped on its way
		if r <= ' ' {
			return -1
		}
		return r
	}, s)
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err == nil {
		err = json.Unmarshal(b, &t)
	}
	return t, err
}

// backupState is how it is going. It isn't secret.
type backupState struct {
	Paused  bool   `json:"paused,omitempty"`
	Saved   bool   `json:"saved,omitempty"` // somebody has said that they have the kit
	Hour    int    `json:"hour"`            // UTC
	Tried   int64  `json:"tried"`
	Done    int64  `json:"done"` // the last one that worked
	Took    int64  `json:"took"`
	Files   int    `json:"files"`
	Bytes   int64  `json:"bytes"`
	Sent    int64  `json:"sent"`
	Kept    int64  `json:"kept"`
	Left    int    `json:"left"` // files that couldn't be read
	Days    int    `json:"days"`
	Trouble string `json:"trouble,omitempty"`
	Told    bool   `json:"told,omitempty"`
	Looked  int64  `json:"looked"` // when some of it was read back
	Pieces  int    `json:"pieces"`
	Bad     int    `json:"bad"` // how many of them were damaged, and were sent again
}

type backups struct {
	mu    sync.Mutex
	stop  context.CancelFunc // nil: it isn't running
	done  chan struct{}
	step  string // copy, tidy
	began time.Time
	at    backup.Progress
	of    int64
	shut  bool
	soon  bool // once more at once: something damaged is to be sent again

	state sync.Mutex // around every change of backupState

	asking *backup.Asking // the question to the owner of a drive, and what we call it
	askID  string

	look sync.Mutex // the connection for looking around
	box  *backup.Box
	key  string
	idle *time.Timer
}

// ---- what is remembered

func (a *App) setting(key string) (v string, err error) {
	err = a.db.QueryRow("SELECT value FROM settings WHERE key = ?", key).Scan(&v)
	return v, err
}

func (a *App) settingSet(key, value string) error {
	_, err := a.db.Exec("INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT DO UPDATE SET value = excluded.value", key, value)
	return err
}

// backupTarget is sql.ErrNoRows as long as there is none.
func (a *App) backupTarget() (t target, err error) {
	s, err := a.setting("backup")
	if err != nil {
		return t, err
	}
	v, err := a.vault()
	if err != nil {
		return t, err
	}
	b, err := base64.StdEncoding.DecodeString(s)
	if n := v.NonceSize(); err == nil && len(b) > n {
		b, err = v.Open(nil, b[:n], b[n:], []byte("backup"))
	}
	if err != nil {
		return t, no(409, "backupvault") // the file with the key is another one now
	}
	return t, json.Unmarshal(b, &t)
}

func (a *App) backupTargetSet(t target) error {
	v, err := a.vault()
	if err != nil {
		return err
	}
	b, err := json.Marshal(t)
	if err != nil {
		return err
	}
	nonce := make([]byte, v.NonceSize())
	rand.Read(nonce)
	return a.settingSet("backup", base64.StdEncoding.EncodeToString(v.Seal(nonce, nonce, b, []byte("backup"))))
}

// backupKeep writes down what a drive has given us anew, unless the backup goes somewhere else by now.
func (a *App) backupKeep(t target) func(string) {
	return func(refresh string) {
		a.backups.state.Lock()
		defer a.backups.state.Unlock()
		now, err := a.backupTarget()
		if err != nil || now.Kind != t.Kind || now.ID != t.ID || now.Refresh != t.Refresh {
			return
		}
		now.Refresh, t.Refresh = refresh, refresh
		if err := a.backupTargetSet(now); err != nil {
			a.log.Printf("the backup: %v", err)
		}
	}
}

func (a *App) backupState() (s backupState) {
	v, _ := a.setting("backup_state")
	json.Unmarshal([]byte(v), &s)
	return s
}

// backupChange changes it: somebody may do so on the website while a backup is going on.
func (a *App) backupChange(f func(*backupState)) backupState {
	a.backups.state.Lock()
	defer a.backups.state.Unlock()
	s := a.backupState()
	f(&s)
	b, _ := json.Marshal(s)
	if err := a.settingSet("backup_state", string(b)); err != nil {
		a.log.Printf("the backup: %v", err)
	}
	return s
}

// memory is what each file was like when it was sent.
type memory struct{ a *App }

func (m memory) Old(space, p string) (f backup.File, ok bool) {
	var parts []byte
	if m.a.db.QueryRow("SELECT size, mtime, parts FROM backup_files WHERE space = ? AND path = ?", space, p).Scan(&f.Size, &f.Time, &parts) != nil {
		return f, false
	}
	for ; len(parts) >= 20; parts = parts[20:] {
		f.Parts = append(f.Parts, hex.EncodeToString(parts[:20]))
	}
	return f, true
}

func (m memory) Keep(f backup.File) error {
	parts := []byte{}
	for _, s := range f.Parts {
		b, err := hex.DecodeString(s)
		if err != nil {
			return err
		}
		parts = append(parts, b...)
	}
	_, err := m.a.db.Exec("INSERT INTO backup_files (space, path, size, mtime, parts) VALUES (?, ?, ?, ?, ?) ON CONFLICT DO UPDATE SET size = excluded.size, mtime = excluded.mtime, parts = excluded.parts", f.Space, f.Path, f.Size, f.Time, parts)
	return err
}

// backupForget forgets the files that aren't there any more.
func (a *App) backupForget() error {
	var space, p string
	for {
		rows, err := a.db.Query("SELECT space, path FROM backup_files WHERE (space, path) > (?, ?) ORDER BY space, path LIMIT 500", space, p)
		if err != nil {
			return err
		}
		n, gone := 0, [][2]string{}
		for rows.Next() {
			if err := rows.Scan(&space, &p); err != nil {
				rows.Close()
				return err
			}
			if n++; space == "" || !a.disk.There(space, p) {
				gone = append(gone, [2]string{space, p})
			}
		}
		rows.Close()
		for _, g := range gone {
			if _, err := a.db.Exec("DELETE FROM backup_files WHERE space = ? AND path = ?", g[0], g[1]); err != nil {
				return err
			}
		}
		if n < 500 {
			return nil
		}
	}
}

// ---- doing it

// backupItems goes through all there is: first Attic's own files, then everybody's.
func (a *App) backupItems(copied string) func(func(backup.Item) error) error {
	return func(each func(backup.Item) error) error {
		give := func(space, p string, e disk.Entry, open func() (*os.File, error)) error {
			return each(backup.Item{File: backup.File{Space: space, Path: p, Dir: e.Dir, Size: e.Size, Time: e.Time.UnixNano()}, Open: func() (backup.Reader, error) {
				f, err := open()
				if err != nil {
					if !errors.Is(err, fs.ErrNotExist) {
						a.log.Printf("the backup leaves out a file: %v", err)
					}
					return nil, err
				}
				return f, nil
			}})
		}
		own := func(file, name string) error {
			st, err := os.Lstat(file)
			if err != nil || !st.Mode().IsRegular() {
				return err
			}
			return give("", name, disk.Entry{Size: st.Size(), Time: st.ModTime()}, func() (*os.File, error) { return os.Open(file) })
		}
		if err := own(copied, "attic.db"); err != nil {
			return err
		}
		list, err := os.ReadDir(a.cfg.Data)
		if err != nil {
			return err
		}
		for _, f := range list {
			i, err := f.Info()
			if err != nil || !i.Mode().IsRegular() || i.Size() > backupSmall || strings.HasPrefix(f.Name(), "attic.db") || backupNot(f.Name()) || strings.HasSuffix(f.Name(), ".tmp") {
				continue
			}
			if err := own(filepath.Join(a.cfg.Data, f.Name()), f.Name()); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
		}
		return a.disk.Everything(func(key string, e disk.Entry, err error) error {
			return give(key, e.Path, e, func() (*os.File, error) {
				if err != nil {
					return nil, err
				}
				return a.disk.Raw(key, e.Path)
			})
		})
	}
}

// backupNot: what was read in the files is only a help for looking things up. It is made again by itself, and copied while it is
// written to it wouldn't fit together.
func backupNot(name string) bool { return strings.HasPrefix(name, "text.db") }

// backupWhole says no when a folder that has to be there isn't: a disk that isn't mounted looks as if everybody had deleted everything.
func (a *App) backupWhole() error {
	rows, err := a.db.Query("SELECT DISTINCT space FROM files")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			return err
		}
		if !a.disk.Has(k) {
			return no(409, "backupfiles")
		}
	}
	return rows.Err()
}

func (a *App) backupDo(ctx context.Context) (err error) {
	b := &a.backups
	t, err := a.backupTarget()
	if err != nil {
		return err
	}
	if err := a.backupWhole(); err != nil {
		return err
	}
	box, err := t.box(ctx, a.backupKeep(t))
	if err != nil {
		return err
	}
	defer box.Close()
	defer debug.FreeOSMemory()
	copied := filepath.Join(a.cfg.Data, "backup.tmp")
	os.Remove(copied)
	defer os.Remove(copied)
	if _, err := a.db.ExecContext(ctx, "VACUUM INTO ?", copied); err != nil {
		return err
	}
	began := a.now()
	day, err := box.Run(ctx, a.cfg.Public.String(), began, a.backupItems(copied), memory{a}, func(p backup.Progress) { b.mu.Lock(); b.at = p; b.mu.Unlock() })
	if err != nil {
		return err
	}
	b.mu.Lock()
	b.step = "tidy"
	at := b.at
	b.mu.Unlock()
	a.backupChange(func(s *backupState) {
		s.Done, s.Took, s.Files, s.Bytes, s.Left, s.Sent, s.Kept, s.Days = began.Unix(), int64(a.now().Sub(began).Seconds()), day.Files, day.Bytes, day.Left, at.Sent, at.Kept, max(s.Days, 1)
		s.Trouble, s.Told = "", false
	})

	// from here on it is there. What comes now keeps it in order, and has time
	if err := a.backupTidy(ctx, box); err != nil {
		return fmt.Errorf("tidying up: %w", err)
	}
	return nil
}

func (a *App) backupTidy(ctx context.Context, box *backup.Box) error {
	days, err := box.Days(ctx)
	if err != nil && !errors.Is(err, backup.ErrDamaged) {
		return err
	}
	old := backup.Old(days)
	for _, d := range old {
		if err := box.Forget(ctx, d); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	s := a.backupChange(func(s *backupState) { s.Days = len(days) - len(old) })
	if err == nil && a.now().Unix()-s.Looked < int64(backupLook.Seconds()) {
		return nil
	}
	looked, bad, err := box.Check(ctx, backupSome)
	if err == nil && bad > 0 { // one that is damaged is seldom alone
		_, more, err2 := box.Check(ctx, 1<<30)
		bad, err = bad+more, err2
	}
	if err != nil {
		return err
	}
	a.backupChange(func(s *backupState) { s.Looked, s.Pieces, s.Bad = a.now().Unix(), looked, bad })
	if bad > 0 {
		a.log.Printf("the backup: %d pieces were damaged over there; they are sent again", bad)
		a.backupTell("The backup had damaged pieces", fmt.Sprintf("Attic has read some of it back: %d pieces were damaged where it is kept, and are sent again. If that happens more often, look for another place.", bad))
		a.backups.mu.Lock()
		a.backups.soon = true
		a.backups.mu.Unlock()
	}
	_, freed, err := box.Sweep(ctx, a.now())
	if err != nil {
		return err
	}
	a.backupChange(func(s *backupState) { s.Kept -= freed })
	return a.backupForget()
}

func (a *App) backupTell(title, message string) {
	rows, err := a.db.Query("SELECT id FROM people WHERE role = 'owner' AND ntfy <> ''")
	if err != nil {
		return
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil {
			defer a.tell(id, title, message, a.cfg.Public.String()+"/#/system")
		}
	}
}

// backupStart begins one, unless one is going on.
func (a *App) backupStart() bool {
	b := &a.backups
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.stop != nil || b.shut {
		return false
	}
	ctx, stop := context.WithCancel(context.Background())
	b.stop, b.done, b.step, b.began, b.at, b.soon = stop, make(chan struct{}), "copy", a.now(), backup.Progress{}, false
	a.db.QueryRow("SELECT (SELECT coalesce(sum(size), 0) FROM files WHERE folder = 0) + (SELECT coalesce(sum(size), 0) FROM versions) + (SELECT coalesce(sum(size), 0) FROM trash)").Scan(&b.of)
	go func() {
		err := func() (err error) {
			defer func() {
				if x := recover(); x != nil {
					err = fmt.Errorf("%v", x)
				}
			}()
			return a.backupDo(ctx)
		}()
		word, tell := "", false
		if err != nil && ctx.Err() == nil {
			word = a.backupWord(err)
		}
		s := a.backupChange(func(s *backupState) {
			if s.Tried = a.now().Unix(); word != "" {
				s.Trouble = word
				tell = s.Done > 0 && a.now().Sub(time.Unix(s.Done, 0)) > backupLate && !s.Told
				s.Told = s.Told || tell
			}
		})
		if tell {
			a.backupTell("The backup doesn’t work", "The last one that did is from "+time.Unix(s.Done, 0).Format("2 January, 15:04")+". “This server” in Attic says more.")
		}
		stop()
		b.mu.Lock()
		b.stop = nil
		close(b.done)
		b.mu.Unlock()
	}()
	return true
}

// backupWord is one word for what went wrong; the log has all of it.
func (a *App) backupWord(err error) string {
	var f fail
	var st remote.Stranger
	var net net.Error
	word := "trouble"
	switch {
	case errors.As(err, &f):
		return f.Code
	case errors.Is(err, backup.ErrKey):
		word = "backupkey"
	case errors.Is(err, backup.ErrOther):
		word = "backupother"
	case errors.Is(err, backup.ErrNewer):
		word = "backupnewer"
	case errors.Is(err, backup.ErrDamaged):
		word = "backupbroken"
	case errors.Is(err, backup.ErrBucket):
		word = "nobucket"
	case errors.Is(err, backup.ErrDenied):
		word = "nostorage"
	case errors.Is(err, backup.ErrNoDAV):
		word = "nodav"
	case errors.Is(err, backup.ErrRefuse):
		word = "backupno"
	case errors.Is(err, backup.ErrCode):
		word = "backupcode"
	case errors.Is(err, backup.ErrLate):
		word = "backuplate"
	case errors.Is(err, backup.ErrSignin):
		word = "backupsignin"
	case errors.Is(err, backup.ErrClient):
		word = "backupapp"
	case errors.Is(err, backup.ErrPublic):
		word = "backuppublic"
	case errors.Is(err, backup.ErrOff):
		word = "backupapi"
	case errors.Is(err, backup.ErrScope):
		word = "backupscope"
	case errors.As(err, &st):
		word = "stranger"
	case errors.Is(err, remote.ErrLogin):
		word = "badlogin"
	case errors.Is(err, remote.ErrFiles):
		word = "nosftp"
	case errors.Is(err, syscall.ENOSPC), errors.Is(err, syscall.EDQUOT), errors.Is(err, backup.ErrFull):
		word = "backupfull"
	case errors.Is(err, fs.ErrPermission), errors.Is(err, syscall.EROFS):
		word = "backupwrite"
	case errors.Is(err, fs.ErrNotExist):
		word = "backupgone"
	case errors.Is(err, remote.ErrReach), errors.As(err, &net), errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, io.EOF):
		word = "backupaway"
	}
	a.log.Printf("the backup: %v", err)
	return word
}

func (a *App) backupDue(s backupState) bool {
	now := a.now()
	since := now.Sub(time.Unix(s.Done, 0))
	return !s.Paused && now.Sub(time.Unix(s.Tried, 0)) > backupAgain && (since > backupLate || since > 4*time.Hour && now.UTC().Hour() == s.Hour)
}

// backupWork looks every few minutes whether it is time.
func (a *App) backupWork(stop <-chan struct{}) {
	tick := time.NewTicker(5 * time.Minute)
	defer tick.Stop()
	for {
		select {
		case <-stop:
			return
		case <-tick.C:
		}
		if _, err := a.setting("backup"); err != nil {
			continue
		}
		a.backups.mu.Lock()
		soon := a.backups.soon
		a.backups.mu.Unlock()
		if s := a.backupState(); a.backupDue(s) || soon && !s.Paused {
			a.backupStart()
		}
	}
}

// end stops it. What was sent already doesn't have to be sent again.
func (b *backups) end() {
	b.mu.Lock()
	b.shut = true
	done := b.done
	if b.stop == nil {
		done = nil
	} else {
		b.stop()
	}
	b.mu.Unlock()
	if done != nil {
		select {
		case <-done:
		case <-time.After(5 * time.Second):
		}
	}
	b.look.Lock()
	b.leave()
	b.look.Unlock()
}

// ---- what the owner sees and does

func (c *call) backup() error {
	a := c.a
	_, err := os.Stat(a.cfg.Backup)
	out := map[string]any{"on": false, "folder": err == nil}
	t, err := a.backupTarget()
	var f fail
	if errors.As(err, &f) {
		out["on"], out["trouble"] = true, f.Code
		return c.json(out)
	} else if err != nil {
		return c.json(out)
	}
	b := &a.backups // first this and then the state: one that ends in between has written its state down before
	b.mu.Lock()
	if b.stop != nil {
		out["running"] = map[string]any{"step": b.step, "began": b.began.Unix(), "files": b.at.Files, "bytes": b.at.Bytes, "sent": b.at.Sent, "of": max(b.of, b.at.Bytes)}
	}
	b.mu.Unlock()
	s := a.backupState()
	out["on"], out["kind"], out["name"] = true, t.Kind, t.name()
	out["place"] = map[string]any{"kind": t.Kind, "url": t.URL, "bucket": t.Bucket, "id": t.ID, "host": t.Host, "port": t.Port, "user": t.User, "dir": t.Dir, "in": t.Refresh != ""} // without what is secret
	for k, v := range map[string]any{"paused": s.Paused, "hour": s.Hour, "saved": s.Saved, "done": s.Done, "tried": s.Tried, "took": s.Took, "files": s.Files, "bytes": s.Bytes, "sent": s.Sent, "kept": s.Kept, "left": s.Left, "days": s.Days, "trouble": s.Trouble, "looked": s.Looked, "pieces": s.Pieces, "bad": s.Bad, "late": a.backupLateNow(s)} {
		out[k] = v
	}
	return c.json(out)
}

// backupLateNow: it is set up, and hasn't worked for longer than it should.
func (a *App) backupLateNow(s backupState) bool {
	return !s.Paused && s.Trouble != "" && a.now().Sub(time.Unix(s.Done, 0)) > backupLate
}

// backupTry finds out whether a place works, and begins a backup there or goes on with the one that is there.
func (c *call) backupTry(t *target, trust string, key string) error {
	ctx, stop := context.WithTimeout(c.r.Context(), time.Minute)
	defer stop()
	keep := func(refresh string) { t.Refresh = refresh }
	p, err := t.open(ctx, keep)
	var st remote.Stranger
	if errors.As(err, &st) {
		before := remote.Mark(t.Known)
		if t.Known != "" {
			t.Known = ""
			if _, err = t.open(ctx, keep); !errors.As(err, &st) {
				return err
			}
		}
		if trust == "" || trust != st.Mark {
			return fail{Status: 409, Code: "stranger", Params: map[string]any{"mark": st.Mark, "known": before}}
		}
		t.Known = st.Key
		p, err = t.open(ctx, keep)
	}
	if err != nil {
		return err
	}
	defer p.Close()
	if drives[t.Kind] != "" {
		defer func() { t.At, t.User = backup.Where(p), backup.Whose(ctx, p) }()
	}
	_, err = backup.Open(ctx, p, t.Key)
	if errors.Is(err, fs.ErrNotExist) {
		if err = backup.Probe(ctx, p); err == nil {
			_, err = backup.Create(ctx, p, t.Key, c.a.now())
		}
		return err
	}
	if errors.Is(err, backup.ErrKey) && key == "" { // there is one, and it isn't ours: its key has to be known to go on with it
		return no(409, "backupother")
	}
	if errors.Is(err, backup.ErrKey) {
		if _, err = backup.Open(ctx, p, key); err == nil {
			t.Key = key
		}
	}
	if err == nil {
		err = backup.Probe(ctx, p)
	}
	return err
}

func (c *call) backupSet() error {
	a := c.a
	var q struct {
		Kind, URL, Bucket, ID, Secret string
		Host                          string
		Port                          int
		User, Password, Dir           string
		Trust                         string // the fingerprint somebody has said yes to
		Key                           string // of a backup that is there already
		Hour                          int
		Sign                          string // a drive: the question its owner has said yes to
	}
	if err := c.read(&q); err != nil {
		return err
	}
	old, err := a.backupTarget()
	had := err == nil
	t := target{Kind: q.Kind, Key: old.Key}
	if t.Key == "" {
		t.Key = backup.NewKey()
	}
	long := func(all ...string) bool {
		for _, s := range all {
			if len(s) > 1000 || strings.ContainsFunc(s, func(r rune) bool { return r < 32 || r == 127 }) {
				return true
			}
		}
		return false
	}
	if long(q.URL, q.Bucket, q.ID, q.Secret, q.Host, q.User, q.Password, q.Dir, q.Key, q.Sign) || q.Hour < 0 || q.Hour > 23 {
		return no(400, "long")
	}
	switch q.Kind {
	case "folder":
		t.Dir = a.cfg.Backup // and no other one: nobody should be able to write somewhere else on the server from here
	case "s3":
		u, err := url.Parse(strings.TrimRight(strings.TrimSpace(q.URL), "/"))
		if err == nil && u.Scheme == "" {
			u, err = url.Parse("https://" + strings.TrimRight(strings.TrimSpace(q.URL), "/"))
		}
		if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") || u.Path != "" || u.RawQuery != "" || u.User != nil {
			return no(400, "backupurl")
		}
		if u.Scheme == "http" && !c.nearby() {
			return no(403, "backuphome")
		}
		t.URL, t.Bucket, t.ID, t.Secret = u.String(), strings.TrimSpace(q.Bucket), strings.TrimSpace(q.ID), strings.TrimSpace(q.Secret)
		if t.Dir, err = disk.Clean(strings.Trim(strings.TrimSpace(q.Dir), "/")); err != nil {
			return err
		}
		if t.Secret == "" && old.Kind == "s3" && old.URL == t.URL && old.ID == t.ID { // as it was: only for the same place
			t.Secret = old.Secret
		}
		if t.Bucket == "" || strings.ContainsAny(t.Bucket, "/ ") || t.ID == "" || t.Secret == "" {
			return no(400, "backupempty")
		}
	case "sftp":
		if !c.nearby() {
			return no(403, "backuphome")
		}
		said := serverSaid{Kind: "sftp", Login: "password", Host: q.Host, Port: q.Port, User: q.User, Dir: q.Dir}
		if said, err = said.check(); err != nil {
			return err
		}
		t.Host, t.Port, t.User, t.Password, t.Dir = said.Host, said.Port, said.User, q.Password, said.Dir
		if t.Dir == "" {
			t.Dir = "attic-backup"
		}
		if old.Kind == "sftp" && old.Host == t.Host && old.Port == t.Port {
			t.Known = old.Known
			if t.Password == "" && old.User == t.User {
				t.Password = old.Password
			}
		}
		if t.Password == "" {
			return no(400, "needpassword")
		}
	case "webdav":
		u, err := webAddress(q.URL)
		if err != nil {
			return no(400, "backupdav")
		}
		if u.Scheme == "http" && !c.nearby() {
			return no(403, "backuphome")
		}
		t.URL, t.User, t.Password = u.String(), strings.TrimSpace(q.User), q.Password
		if t.Dir, err = disk.Clean(strings.Trim(strings.TrimSpace(q.Dir), "/")); err != nil {
			return err
		}
		if t.Dir == "" {
			t.Dir = "attic-backup"
		}
		if t.Password == "" && old.Kind == "webdav" && old.URL == t.URL && old.User == t.User {
			t.Password = old.Password
		}
		if t.User == "" || t.Password == "" {
			return no(400, "needpassword")
		}
	case "google", "dropbox", "onedrive":
		if t.Dir, err = disk.Clean(strings.Trim(strings.TrimSpace(q.Dir), "/")); err != nil {
			return err
		}
		if t.Dir == "" && t.Kind == "google" { // the others give the app a folder of its own
			t.Dir = "Attic backup"
		}
		if old.Kind == t.Kind && old.Dir == t.Dir {
			t.At = old.At
		}
		if q.Sign != "" {
			g, ok, err := c.backupAsked(q.Sign, "")
			if err != nil {
				return err
			} else if !ok || g.Kind != t.Kind {
				return no(409, "backupwait")
			}
			t.ID, t.Secret, t.Refresh, t.Way = g.Client, g.Secret, g.Refresh, g.At
		} else if old.Kind == t.Kind && old.Refresh != "" {
			t.ID, t.Secret, t.Refresh, t.Way = old.ID, old.Secret, old.Refresh, old.Way
		} else {
			return no(409, "backupwait")
		}
	default:
		return no(400, "question")
	}
	a.backups.mu.Lock()
	running := a.backups.stop != nil
	a.backups.mu.Unlock()
	if running {
		return no(409, "busy")
	}
	err = c.backupTry(&t, q.Trust, backup.Plain(q.Key))
	if errors.Is(err, fs.ErrNotExist) && old.At != "" && drives[t.Kind] != "" { // the folder isn't there any more, or it is somebody else's drive
		t.At = ""
		err = c.backupTry(&t, q.Trust, backup.Plain(q.Key))
	}
	if err != nil {
		var f fail
		if errors.As(err, &f) {
			return err
		}
		return no(409, a.backupWord(err))
	}
	if t.Key == backup.Plain(q.Key) { // as it is written on the kit
		t.Key = spaced(t.Key)
	}
	s := backupState{Hour: q.Hour}
	if same := t; had {
		same.Secret, same.Password, same.Known, same.Refresh, same.Way, same.ID = old.Secret, old.Password, old.Known, old.Refresh, old.Way, old.ID
		if same == old {
			s = a.backupState()
			s.Hour, s.Paused, s.Saved, s.Trouble = q.Hour, false, false, ""
		}
	}
	if s.Done == 0 {
		if _, err := a.db.Exec("DELETE FROM backup_files"); err != nil {
			return err
		}
	}
	if err := a.backupTargetSet(t); err != nil {
		return err
	}
	a.backupChange(func(x *backupState) { *x = s })
	a.backupLeave()
	a.backups.mu.Lock()
	a.backups.asking, a.backups.askID = nil, ""
	a.backups.mu.Unlock()
	c.note("backup", "", "", t.name())
	if had {
		a.backupTell("The backup goes somewhere else now", c.p.Name+" has changed it: "+t.name())
	}
	a.backupStart()
	return c.json(map[string]any{"key": t.Key, "kit": t.kit(a.cfg.Public.String(), a.now())})
}

// webAddress is what somebody has typed as an address, with https if they left that out.
func webAddress(s string) (*url.URL, error) {
	s = strings.TrimRight(strings.TrimSpace(s), "/")
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err == nil && (u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") || u.RawQuery != "" || u.Fragment != "" || u.User != nil) {
		err = errors.New("that isn't an address")
	}
	return u, err
}

// backupSign asks a drive whether Attic may come in. Its owner says yes there, on a page of the drive.
func (c *call) backupSign() error {
	a := c.a
	var q struct{ Kind, ID, Secret string }
	if err := c.read(&q); err != nil {
		return err
	}
	if q.ID, q.Secret = strings.TrimSpace(q.ID), strings.TrimSpace(q.Secret); len(q.ID) > 1000 || len(q.Secret) > 1000 {
		return no(400, "long")
	}
	if old, err := a.backupTarget(); err == nil && q.Secret == "" && old.Kind == q.Kind && old.ID == q.ID {
		q.Secret = old.Secret
	}
	if drives[q.Kind] == "" {
		return no(400, "question")
	} else if q.ID == "" || q.Kind == "google" && q.Secret == "" {
		return no(400, "backupapp")
	}
	ctx, stop := context.WithTimeout(c.r.Context(), time.Minute)
	defer stop()
	as, err := backup.Ask(ctx, q.Kind, q.ID, q.Secret)
	if err != nil {
		return no(409, a.backupWord(err))
	}
	id, b := token(), &a.backups
	b.mu.Lock()
	b.asking, b.askID = as, id
	b.mu.Unlock()
	return c.json(map[string]any{"id": id, "url": as.URL, "code": as.Code, "until": as.Until.Unix()})
}

// backupSigned: has somebody said yes? The website asks that every other second.
func (c *call) backupSigned() error {
	var q struct{ Code string }
	if err := c.read(&q); err != nil {
		return err
	}
	if len(q.Code) > 2000 {
		return no(400, "long")
	}
	_, ok, err := c.backupAsked(c.r.PathValue("id"), q.Code)
	if err != nil {
		return err
	}
	return c.json(map[string]any{"done": ok})
}

func (c *call) backupAsked(id, code string) (g backup.Grant, ok bool, err error) {
	b := &c.a.backups
	b.mu.Lock()
	as := b.asking
	if b.askID != id || id == "" {
		as = nil
	}
	b.mu.Unlock()
	if as == nil {
		return g, false, no(409, "backuplate")
	}
	ctx, stop := context.WithTimeout(c.r.Context(), time.Minute)
	defer stop()
	if g, ok, err = as.Done(ctx, code); err != nil {
		err = no(409, c.a.backupWord(err))
	}
	return g, ok, err
}

func spaced(key string) string {
	var b strings.Builder
	for i, r := range key {
		if i > 0 && i%4 == 0 {
			b.WriteByte('-')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// nearby: somebody asks from home, or that doesn't matter here. Attic knocks at doors in its own network only for them.
func (c *call) nearby() bool { return c.a.cfg.Servers == "anywhere" || c.a.cfg.home(c.r) }

func (c *call) backupOff() error {
	if t, err := c.a.backupTarget(); err == nil {
		c.a.backupTell("The backup is turned off", c.p.Name+" has turned it off. What is at "+t.name()+" stays there.")
	}
	c.a.backupStop()
	c.a.backupLeave()
	c.note("backupoff", "", "", "")
	_, err := c.a.db.Exec("DELETE FROM settings WHERE key IN ('backup', 'backup_state')")
	if err == nil {
		_, err = c.a.db.Exec("DELETE FROM backup_files")
	}
	return err
}

func (a *App) backupStop() {
	b := &a.backups
	b.mu.Lock()
	done := b.done
	if b.stop != nil {
		b.stop()
	} else {
		done = nil
	}
	b.mu.Unlock()
	if done != nil {
		select {
		case <-done:
		case <-time.After(10 * time.Second):
		}
	}
}

// backupNow begins one, stops the one that is going on, or lets it rest.
func (c *call) backupNow() error {
	var q struct{ Do string }
	if err := c.read(&q); err != nil {
		return err
	}
	if _, err := c.a.backupTarget(); err != nil {
		return err
	}
	switch q.Do {
	case "start":
		c.a.backupChange(func(s *backupState) { s.Paused = false })
		c.a.backupStart()
	case "stop":
		c.a.backupStop()
	case "saved":
		c.a.backupChange(func(s *backupState) { s.Saved = true })
	default:
		return no(400, "question")
	}
	return nil
}

func (c *call) backupKey() error {
	t, err := c.a.backupTarget()
	if err != nil {
		return err
	}
	c.note("backupkey", "", "", "")
	return c.json(map[string]any{"key": t.Key, "kit": t.kit(c.a.cfg.Public.String(), c.a.now())})
}

// ---- looking into it, and bringing something back

func (b *backups) leave() {
	if b.box != nil {
		b.box.Close()
		b.box = nil
	}
}

func (a *App) backupLeave() { a.backups.look.Lock(); a.backups.leave(); a.backups.look.Unlock() }

// looking is around everything that reads in the backup. One at a time: it isn't done often, and the lists can be long.
func (c *call) looking(ctx context.Context, do func(context.Context, *backup.Box) error) error {
	a, b := c.a, &c.a.backups
	t, err := a.backupTarget()
	if err != nil {
		return err
	}
	b.look.Lock()
	defer b.look.Unlock()
	if b.box == nil {
		if b.box, err = t.box(ctx, a.backupKeep(t)); err != nil {
			return a.backupFail(err)
		}
	}
	if b.idle != nil {
		b.idle.Stop()
	}
	b.idle = time.AfterFunc(backupIdle, func() { b.look.Lock(); b.leave(); b.look.Unlock() })
	if err = do(ctx, b.box); err != nil {
		if !errors.As(err, new(fail)) {
			b.leave()
		}
		return a.backupFail(err)
	}
	return nil
}

func (a *App) backupFail(err error) error {
	var f fail
	if errors.As(err, &f) || errors.Is(err, context.Canceled) {
		return err
	}
	return no(409, a.backupWord(err))
}

func (c *call) backupDays() error {
	return c.looking(c.r.Context(), func(ctx context.Context, b *backup.Box) error {
		days, err := b.Days(ctx)
		if err != nil && !errors.Is(err, backup.ErrDamaged) {
			return err
		}
		out := []map[string]any{}
		for _, d := range days {
			out = append(out, map[string]any{"id": strings.TrimPrefix(d.Name, "days/"), "at": d.Time.Unix(), "files": d.Files, "bytes": d.Bytes, "left": d.Left})
		}
		return c.json(map[string]any{"items": out})
	})
}

func hiddenPath(p string) bool { return p == disk.Hidden || strings.HasPrefix(p, disk.Hidden+"/") }

func (c *call) backupFiles() error {
	s, dir, err := c.where(c.query("space"), c.query("path"))
	if err == nil {
		err = c.theirs(s.Key) // what others share comes back from their side
	}
	if err != nil {
		return err
	}
	q := fold(strings.TrimSpace(c.query("q")))
	return c.looking(c.r.Context(), func(ctx context.Context, b *backup.Box) error {
		d, err := b.Day(ctx, "days/"+c.r.PathValue("id"))
		if errors.Is(err, fs.ErrNotExist) {
			return no(404, "gone")
		} else if err != nil {
			return err
		}
		items, more, there := []map[string]any{}, false, dir == ""
		if err := b.Each(ctx, d, func(f backup.File) error {
			if f.Space != s.Key || hiddenPath(f.Path) || !disk.Within(f.Path, dir) {
				return nil
			}
			if f.Path == dir {
				there = there || f.Dir
				return nil
			}
			if q == "" && disk.Dir(f.Path) != dir || q != "" && !strings.Contains(fold(path.Base(f.Path)), q) {
				return nil
			}
			if len(items) >= 2000 {
				more = true
				return nil
			}
			items = append(items, map[string]any{"name": path.Base(f.Path), "path": f.Path, "space": c.query("space"), "folder": f.Dir, "size": f.Size, "time": time.Unix(0, f.Time).Unix()})
			return nil
		}); err != nil {
			return err
		}
		if !there {
			return no(404, "gone")
		}
		return c.json(map[string]any{"at": d.Time.Unix(), "items": items, "more": more})
	})
}

// backupBack brings something back. It goes into a folder of its own, so that nothing that is there now is written over.
func (c *call) backupBack() error {
	var q struct {
		Space string
		Paths []string
	}
	if err := c.read(&q); err != nil {
		return err
	}
	if len(q.Paths) == 0 || len(q.Paths) > 1000 {
		return no(400, "question")
	}
	var s *disk.Space
	var paths []string
	for _, p := range q.Paths {
		to, p, err := c.where(q.Space, p)
		if err == nil {
			err = c.theirs(to.Key)
		}
		if err != nil {
			return err
		}
		s, paths = to, append(paths, p)
	}
	name, a := "days/"+c.r.PathValue("id"), c.a
	title := "The whole folder"
	if len(paths) > 1 {
		title = fmt.Sprintf("%d things", len(paths))
	} else if paths[0] != "" {
		title = path.Base(paths[0])
	}
	return c.background(&job{What: "backup", Title: title, Space: q.Space}, func(ctx context.Context, j *job) error {
		t, err := a.backupTarget()
		if err != nil {
			return err
		}
		b, err := t.box(ctx, a.backupKeep(t))
		if err != nil {
			return a.backupFail(err)
		}
		defer b.Close()
		defer debug.FreeOSMemory()
		err = c.backupBring(ctx, j, b, name, s, paths)
		if err != nil && (errors.Is(err, backup.ErrDamaged) || errors.As(err, new(net.Error))) { // the rest is about the disk here, as with everything that comes in
			return a.backupFail(err)
		}
		return err
	})
}

func (c *call) backupBring(ctx context.Context, j *job, b *backup.Box, name string, s *disk.Space, paths []string) error {
	d, err := b.Day(ctx, name)
	if err != nil {
		return err
	}
	type back struct {
		backup.File
		to string
	}
	var list []back
	var size int64
	files := 0
	if err := b.Each(ctx, d, func(f backup.File) error {
		if f.Space != s.Key || hiddenPath(f.Path) {
			return nil
		}
		for _, p := range paths {
			if disk.Within(f.Path, p) {
				if len(list) >= 500000 {
					return no(413, "big")
				}
				list = append(list, back{f, strings.TrimPrefix(strings.TrimPrefix(f.Path, disk.Dir(p)), "/")})
				if !f.Dir {
					files++
					size += f.Size
				}
				break
			}
		}
		return nil
	}); err != nil {
		return err
	}
	if len(list) == 0 {
		return no(404, "gone")
	}
	if err := c.a.room(c.p, s, size); err != nil {
		return err
	}
	top, err := s.MkdirFree("", "Back from "+d.Time.In(time.Local).Format("2 January 2006"))
	if err != nil {
		return err
	}
	j.change(func() { j.Size, j.Of, j.Path = size, files, top })
	if err := c.a.placed(s, top); err != nil {
		return err
	}
	c.note("backupback", s.Key, top, "")
	for _, f := range list {
		if err := ctx.Err(); err != nil {
			return err
		}
		at := disk.Join(top, f.to)
		if _, err := disk.Clean(at); err != nil { // it was called something Attic itself doesn't take
			j.change(func() { j.Left++ })
			continue
		}
		dir := at
		if !f.Dir {
			dir = disk.Dir(at)
		}
		if err := s.Folders(dir); err != nil {
			return err
		}
		if f.Dir {
			if err := c.a.placed(s, at); err != nil {
				return err
			}
			continue
		}
		_, err := c.a.bring(ctx, c.p, s, coming{dir: dir, name: path.Base(at), size: f.Size, time: time.Unix(0, f.Time), open: func(int64) (io.ReadCloser, error) {
			r, w := io.Pipe()
			go func() { w.CloseWithError(b.Write(ctx, f.File, w)) }()
			return r, nil
		}}, j)
		if err != nil {
			return err
		}
		j.change(func() { j.Files++ })
	}
	return nil
}
