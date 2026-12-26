package app

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"
	"golang.org/x/net/webdav"

	"github.com/pbarcio/attic/internal/db"
	"github.com/pbarcio/attic/internal/disk"
)

// Version is set when it is built.
var Version = "dev"

// App is a running Attic.
type App struct {
	cfg     Config
	db      *sql.DB
	disk    *disk.Disk
	web     fs.FS
	keys    atomic.Pointer[webauthn.WebAuthn] // passkeys, for the address of the front door; nil: there is none
	given   atomic.Pointer[url.URL]           // the address an owner has entered, if there is no PUBLIC_URL (athome.go)
	seen    atomic.Pointer[string]            // under which address somebody has come in at home last
	ask     *http.Client                      // for asking at such an address who is there
	oidc    *provider
	steps   *steps
	limit   *limiter
	thumbs  *thumbs
	busy    busy
	ended   endings
	strange map[string]time.Time // what lies in the hidden folders and nobody knows, and since when that is noticed
	roomMu  sync.Mutex
	secret  []byte // for the cookies of share links
	newsMu  sync.Mutex
	newsOf  map[string]*waiting
	quiet   time.Duration
	pageMu  sync.Mutex // one change of pages at a time
	treeMu  sync.Mutex // something gets another place on the disk and in the index, or the index forgets something: one at a time
	readMu  sync.Mutex
	unread  chan struct{}
	freshed map[string]time.Time
	began   time.Time
	setup   string // hash of the code for the first person, while there is nobody
	setupMu sync.Mutex
	now     func() time.Time
	log     *log.Logger

	jobs     jobs
	patience time.Duration // before something that broke off is tried again
	lines    lines
	opened   map[string]time.Time // which servers are open in which browsers; lines.mu guards it
	vaultMu  sync.Mutex
	davs     davs
	lives    lives
	backups  backups
	reader   reader
	arrivals arrivals
}

// writable says in plain words what is wrong with a folder. Docker makes one that isn't there, and then it belongs to root.
func writable(dir string) error {
	switch err := syscall.Access(dir, 2|1); {
	case errors.Is(err, syscall.EROFS):
		return fmt.Errorf("%s can only be read, and Attic has to write there", dir)
	case errors.Is(err, syscall.EACCES):
		owner := "somebody else"
		if i, err := os.Stat(dir); err == nil {
			if st, ok := i.Sys().(*syscall.Stat_t); ok {
				owner = fmt.Sprintf("%d:%d", st.Uid, st.Gid)
			}
		}
		me := fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid())
		return fmt.Errorf("Attic can't write into %s: it runs as %s, and the folder belongs to %s. On the machine itself, let the folder that is %s in here belong to %s: sudo chown -R %s <that folder>", dir, me, owner, dir, me, me)
	}
	return nil
}

// New opens the files and the database.
func New(cfg Config, web fs.FS) (*App, error) {
	if err := errors.Join(writable(cfg.Data), writable(cfg.Files)); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Join(cfg.Data, "thumbs"), 0o700); err != nil {
		return nil, err
	}
	if _, err := os.Stat(filepath.Join(cfg.Data, restoreMark)); err == nil {
		return nil, fmt.Errorf("a backup is being brought back here and isn't all there yet. Run it again (docker compose run --rm attic restore), it goes on where it was. To begin with an empty Attic instead, delete %s", filepath.Join(cfg.Data, restoreMark))
	}
	d, err := db.Open(filepath.Join(cfg.Data, "attic.db"))
	if err != nil {
		if all := (&App{cfg: cfg}).copies(); db.Broken(err) && len(all) > 0 {
			err = fmt.Errorf("the database is damaged: %w\n\nNobody's files are in it, they are all right. The newest whole copy is %s. To bring it back, put it in the place of attic.db and delete attic.db-wal and attic.db-shm", err, filepath.Join(cfg.Data, "copies", all[len(all)-1]))
		}
		return nil, err
	}
	files, err := disk.Open(cfg.Files)
	if err != nil {
		return nil, err
	}
	a := &App{cfg: cfg, db: d, disk: files, web: web, steps: newSteps(), limit: newLimiter(), now: time.Now, began: time.Now(), log: log.New(os.Stdout, "", log.LstdFlags)}
	a.newsOf, a.quiet = map[string]*waiting{}, time.Minute
	a.unread, a.freshed = make(chan struct{}, 1), map[string]time.Time{}
	a.arrivals.ring = make(chan struct{}, 1)
	a.jobs.all, a.jobs.turn, a.patience = map[string]*job{}, make(chan struct{}, jobsAtOnce), time.Second
	a.davs.locks, a.davs.junk = map[string]webdav.LockSystem{}, map[string]*junk{}
	a.lives.rooms, a.lives.tanks = map[string]*room{}, map[int64]*tank{}
	a.lines.open, a.opened = map[int64]*held{}, map[string]time.Time{}
	var secret string
	if err := d.QueryRow("INSERT INTO settings (key, value) VALUES ('secret', ?) ON CONFLICT DO UPDATE SET value = value RETURNING value", token()).Scan(&secret); err != nil {
		return nil, err
	}
	a.secret = []byte(secret)
	a.thumbs = &thumbs{dir: filepath.Join(cfg.Data, "thumbs"), log: a.log}
	a.reader.dir, a.reader.wake, a.reader.pass = filepath.Join(cfg.Data, "reading"), make(chan struct{}, 1), map[string]time.Time{}
	if err := os.MkdirAll(a.reader.dir, 0o700); err != nil {
		return nil, err
	}
	if a.reader.db, err = db.OpenText(filepath.Join(cfg.Data, "text.db"), filepath.Join(cfg.Data, "attic.db")); err != nil {
		return nil, fmt.Errorf("text.db: %w", err)
	}
	a.ask = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	if err := a.addresses(); err != nil {
		return nil, err
	}
	if cfg.OIDCIssuer != "" {
		a.oidc = &provider{cfg: cfg}
	}
	var n int
	if err := d.QueryRow("SELECT count(*) FROM people").Scan(&n); err != nil {
		return nil, err
	}
	if err := a.demoReady(); err != nil {
		d.Close()
		return nil, err
	}
	if cfg.Demo {
		a.log.Printf("This is a demo: what is in it is deleted after %d hours", int(demoFor.Hours()))
	} else if n == 0 {
		a.newSetupCode()
	}
	return a, nil
}

// Close ends it.
func (a *App) Close() {
	a.jobs.end()
	a.backups.end()
	a.reader.one.Lock() // it is through with the file it was at
	defer a.reader.one.Unlock()
	a.reader.db.Close()
	a.db.Close()
}

func (a *App) newSetupCode() {
	code := words(16)
	a.setup = hash(plain(code))
	if u := a.public(); u != nil {
		a.log.Printf("Nobody lives here yet. Open %s and use this code to become the owner:\n\n        %s\n", u, code)
	} else {
		a.log.Printf("Nobody lives here yet. Open the address of this machine, such as http://192.168.1.10:%s (on Unraid: click on Attic, then WebUI). For the next hour nothing else is needed at home. After that it asks for this code:\n\n        %s\n", a.cfg.Port, code)
	}
}

// token is a long random key; hash is what is kept of it.
func token() string {
	b := make([]byte, 32)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}
func hash(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }

// words is a code for people to type: no letters that look alike, in groups of four. Each letter is worth five bits.
func words(n int) string {
	const letters = "abcdefghjkmnpqrstuvwxyz23456789" // 31 of them
	out := make([]byte, 0, n+n/4)
	b := make([]byte, 1)
	for len(out)-len(out)/5 < n {
		if rand.Read(b); b[0] >= 248 {
			continue // 248 = 8 * 31: all letters equally likely
		}
		if (len(out)+1)%5 == 0 {
			out = append(out, '-')
		}
		out = append(out, letters[int(b[0])%31])
	}
	return string(out)
}

// plain is a typed code without what people put between the letters.
func plain(code string) string {
	return strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			return r
		}
		return -1
	}, strings.ToLower(code))
}

// fail is an answer that isn't what was asked for: a code the website has words for.
type fail struct {
	Status int            `json:"-"`
	Code   string         `json:"error"`
	Params map[string]any `json:"params,omitempty"`
}

func (f fail) Error() string { return f.Code }

func no(status int, code string) error { return fail{Status: status, Code: code} }

// asFail turns every error into something that can be said. What it can't, stays in the log.
func (a *App) asFail(r *http.Request, err error) fail {
	var f fail
	var big *http.MaxBytesError
	switch {
	case errors.As(err, &f):
		return f
	case errors.Is(err, disk.ErrName):
		return fail{Status: 400, Code: "name"}
	case errors.Is(err, disk.ErrExists):
		return fail{Status: 409, Code: "exists"}
	case errors.Is(err, disk.ErrInside):
		return fail{Status: 409, Code: "inside"}
	case errors.Is(err, disk.ErrFolder):
		return fail{Status: 400, Code: "folder"}
	case errors.Is(err, fs.ErrNotExist), errors.Is(err, sql.ErrNoRows), errors.Is(err, syscall.ENOTDIR): // the last: a file that was asked for what is in it
		return fail{Status: 404, Code: "gone"}
	case errors.As(err, &big):
		return fail{Status: 413, Code: "big"}
	case errors.Is(err, context.Canceled), errors.Is(err, io.ErrUnexpectedEOF):
		return fail{Status: 400, Code: "broken"}
	case strings.Contains(err.Error(), "no space left"):
		a.log.Printf("the disk is full: %v", err)
		return fail{Status: 507, Code: "full"}
	}
	a.log.Printf("%s %s: %v", r.Method, r.URL.Path, err)
	return fail{Status: 500, Code: "trouble"}
}

func say(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}
