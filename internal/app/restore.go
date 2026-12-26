package app

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pbarcio/attic/internal/backup"
	"github.com/pbarcio/attic/internal/db"
	"github.com/pbarcio/attic/internal/disk"
	"github.com/pbarcio/attic/internal/remote"
)

// A whole Attic comes back: "attic restore", on a new server with empty folders. It asks for the kit, or for what is in it, one by one.

const (
	restoreMark = "restoring" // in /data, as long as not everything is there
	restoreMany = 8           // so many files at once: many small ones would take for ever one by one
)

type restoring struct {
	in  *bufio.Reader
	out io.Writer
}

func (r restoring) say(f string, a ...any) { fmt.Fprintf(r.out, f+"\n", a...) }

func (r restoring) ask(what, otherwise string) (string, error) {
	fmt.Fprint(r.out, what)
	if otherwise != "" {
		fmt.Fprintf(r.out, " [%s]", otherwise)
	}
	fmt.Fprint(r.out, ": ")
	s, err := r.in.ReadString('\n')
	if s = strings.TrimSpace(s); s == "" {
		if err != nil {
			return "", errors.New("nobody is answering. Start it with -it, so that it can ask")
		}
		return otherwise, nil
	}
	return s, nil
}

// Restore brings a whole Attic back.
func Restore(files, data, folder, port string, in io.Reader, out io.Writer) error {
	r, ctx := restoring{bufio.NewReader(in), out}, context.Background()
	if res, err := (&http.Client{Timeout: 3 * time.Second}).Get("http://127.0.0.1:" + port + "/api/health"); err == nil {
		res.Body.Close()
		return errors.New("Attic is running here. Stop it first, and run this in a container of its own: docker compose run --rm attic restore")
	}
	before, err := emptyEnough(files, data)
	if err != nil {
		return err
	}
	r.say("This brings a whole Attic back from its backup, into %s and %s.\n", files, data)
	t, err := r.target(folder)
	if err != nil {
		return err
	}
	b, err := r.open(ctx, &t)
	if err != nil {
		return err
	}
	defer b.Close()
	days, err := b.Days(ctx)
	if err != nil && len(days) == 0 {
		return err
	}
	if len(days) == 0 {
		return errors.New("the backup is there, but it hasn't run to its end once. There is nothing to bring back")
	}
	if err != nil {
		r.say("Some days can't be read any more: %v", err)
	}
	r.say("\nThere is:")
	pick := 0
	for i, d := range days {
		r.say("%4d   %s   %7d files   %s", i+1, d.Time.Local().Format("Mon 2 Jan 2006, 15:04"), d.Files, sized(d.Bytes))
		if before != "" && before == b.ID()+" "+d.Name {
			pick = i
		}
	}
	for {
		s, err := r.ask("\nWhich one", strconv.Itoa(pick+1))
		if err != nil {
			return err
		}
		if n, err := strconv.Atoi(s); err == nil && n >= 1 && n <= len(days) {
			pick = n - 1
			break
		}
	}
	d := days[pick]
	if now := b.ID() + " " + d.Name; before != "" && before != now {
		return errors.New("another day was begun here already. Empty both folders first, or take the same one again")
	} else if err := os.WriteFile(filepath.Join(data, restoreMark), []byte(now), 0o600); err != nil {
		return fmt.Errorf("Attic can't write into %s: %w", data, err)
	}
	if left, err := r.bring(ctx, b, d, files, data); err != nil {
		return fmt.Errorf("it isn't finished: %w\n\nRun the same again. It goes on where it was", err)
	} else if left > 0 {
		r.say("%d files couldn't be brought back, see above.", left)
	}
	r.say("\nEverything is back, as it was on %s.", d.Time.Local().Format("2 January 2006, 15:04"))
	r.say("Start Attic now: docker compose up -d\n\nThe backup rests until you turn it on again, under “This server”. Do that when the old server is really gone: two that write to the same place get in each other's way.")
	return nil
}

func sized(n int64) string {
	f, u := float64(n), "B"
	for _, x := range []string{"KB", "MB", "GB", "TB"} {
		if f < 1000 {
			break
		}
		f, u = f/1000, x
	}
	if u == "B" {
		return fmt.Sprintf("%d B", n)
	}
	return fmt.Sprintf("%.1f %s", f, u)
}

// emptyEnough says no if something could be written over. What it gives back is what was begun here before.
func emptyEnough(files, data string) (string, error) {
	if b, err := os.ReadFile(filepath.Join(data, restoreMark)); err == nil {
		return string(b), nil
	}
	if _, err := os.Stat(filepath.Join(data, "attic.db")); err == nil { // it may have been started once by mistake
		d, err := db.Open(filepath.Join(data, "attic.db"))
		if err != nil {
			return "", err
		}
		var n int
		err = d.QueryRow("SELECT count(*) FROM people").Scan(&n)
		d.Close()
		if err != nil || n > 0 {
			return "", fmt.Errorf("somebody lives in this Attic already. Take an empty folder for %s", data)
		}
	}
	err := filepath.WalkDir(files, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			return fmt.Errorf("there are files in %s already, such as %s. Take an empty folder: nothing is written over", files, p)
		}
		return nil
	})
	return "", err
}

func (r restoring) target(folder string) (t target, err error) {
	s, err := r.ask("Paste the last line of your backup kit, or press Enter if you only have the recovery key", "")
	if err != nil {
		return t, err
	}
	if s != "" {
		if t, err = fromKit(s); err != nil {
			return t, fmt.Errorf("that isn't the line from the kit, or a part of it is missing. It begins with %s", kitMark)
		}
	} else {
		r.say("\nWhere is the backup?\n  1  in the cloud (S3)\n  2  on a server with SFTP\n  3  in the folder %s\n  4  in Google Drive\n  5  in Dropbox\n  6  in OneDrive\n  7  at something with WebDAV, such as Nextcloud\n", folder)
		how, err := r.ask("Which one", "1")
		if err != nil {
			return t, err
		}
		type q struct {
			what, otherwise string
			to              *string
		}
		var all []q
		var port string
		switch how {
		case "1":
			t.Kind = "s3"
			all = []q{{"Address, such as https://s3.us-west-004.backblazeb2.com", "", &t.URL}, {"Bucket", "", &t.Bucket}, {"Folder in it, if there is one", "", &t.Dir}, {"Key ID", "", &t.ID}, {"Secret key", "", &t.Secret}}
		case "2":
			t.Kind = "sftp"
			all = []q{{"Address", "", &t.Host}, {"Port", "22", &port}, {"Name", "", &t.User}, {"Password", "", &t.Password}, {"Folder", "attic-backup", &t.Dir}}
		case "3":
			t.Kind = "folder"
		case "4":
			t.Kind = "google"
			all = []q{{"Client ID", "", &t.ID}, {"Client secret", "", &t.Secret}, {"Folder", "Attic backup", &t.Dir}}
		case "5":
			t.Kind = "dropbox"
			all = []q{{"App key", "", &t.ID}, {"Folder in the one of the app, if there is one", "", &t.Dir}}
		case "6":
			t.Kind = "onedrive"
			all = []q{{"Application (client) ID", "", &t.ID}, {"Folder in the one of the app, if there is one", "", &t.Dir}}
		case "7":
			t.Kind = "webdav"
			all = []q{{"Address, such as https://cloud.example.com/remote.php/dav/files/sam", "", &t.URL}, {"Name", "", &t.User}, {"Password", "", &t.Password}, {"Folder", "attic-backup", &t.Dir}}
		default:
			return t, errors.New("a number from 1 to 7")
		}
		for _, x := range append(all, q{"Recovery key", "", &t.Key}) {
			if *x.to, err = r.ask(x.what, x.otherwise); err != nil {
				return t, err
			}
		}
		if port != "" {
			if t.Port, err = strconv.Atoi(port); err != nil {
				return t, err
			}
		}
		if t.URL != "" && !strings.Contains(t.URL, "://") {
			t.URL = "https://" + t.URL
		}
	}
	if t.Kind == "folder" {
		t.Dir = folder // on this server it may be somewhere else
	}
	return t, nil
}

func (r restoring) open(ctx context.Context, t *target) (*backup.Box, error) {
	asked := false
	for {
		b, err := t.box(ctx, nil)
		var st remote.Stranger
		var f fail
		if drives[t.Kind] != "" && errors.Is(err, backup.ErrSignin) && !asked {
			if err := r.signIn(ctx, t); err != nil {
				return nil, err
			}
			asked = true
			continue
		}
		if errors.As(err, &f) && f.Code == "backupgone" {
			if t.At != "" { // perhaps there is another folder of that name
				t.At = ""
				continue
			}
			return nil, fmt.Errorf("there is no backup in %s", t.name())
		}
		if !errors.As(err, &st) {
			return b, err
		}
		if t.Known != "" {
			r.say("\nThe server shows another fingerprint than it did when the backup was made.")
		}
		s, err := r.ask("\nThe server's fingerprint is "+st.Mark+"\nIs that your server? yes or no", "no")
		if err != nil {
			return nil, err
		}
		if s != "yes" && s != "y" {
			return nil, errors.New("stopped")
		}
		t.Known = st.Key
	}
}

// signIn asks the owner of a drive once more whether Attic may come in: after a while without a backup most of them forget it.
func (r restoring) signIn(ctx context.Context, t *target) error {
	name := drives[t.Kind]
	as, err := backup.Ask(ctx, t.Kind, t.ID, t.Secret)
	if err != nil {
		return err
	}
	if as.Code != "" {
		r.say("\n%s wants to know whether Attic may come in. Open this on any device:\n\n    %s\n\nand type in:\n\n    %s\n\nWaiting …", name, as.URL, as.Code)
	} else {
		r.say("\n%s wants to know whether Attic may come in. Open this on any device, say yes, and copy the code it shows:\n\n    %s\n", name, as.URL)
	}
	for {
		code := ""
		if as.Code == "" {
			if code, err = r.ask("The code", ""); err != nil {
				return err
			}
		}
		g, ok, err := as.Done(ctx, code)
		if errors.Is(err, backup.ErrCode) {
			r.say("%s doesn't know that code.", name)
			continue
		} else if err != nil {
			return err
		}
		if ok {
			t.Refresh, t.Way = g.Refresh, g.At
			r.say("%s lets Attic in.", name)
			return nil
		}
		if as.Code != "" {
			time.Sleep(signPause)
		}
	}
}

// signPause is how often it is looked whether somebody has said yes. Tests make it short.
var signPause = time.Second

func (r restoring) bring(ctx context.Context, b *backup.Box, d backup.Day, files, data string) (left int, err error) {
	to, err := os.OpenRoot(files)
	if err != nil {
		return 0, err
	}
	defer to.Close()
	own, err := os.OpenRoot(data)
	if err != nil {
		return 0, err
	}
	defer own.Close()
	if dd, err := disk.Open(files); err == nil {
		if free, _ := dd.Free(); free >= 0 && free < d.Bytes {
			r.say("\nThere may not be enough room: %s are free, and it is %s.", sized(free), sized(d.Bytes))
		}
	}
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	type one struct {
		root *os.Root
		at   string
		f    backup.File
		mode fs.FileMode
	}
	todo := make(chan one)
	var way sync.WaitGroup
	var mu sync.Mutex
	var done int
	var bytes int64
	told := time.Now()
	r.say("")
	for range restoreMany {
		way.Add(1)
		go func() {
			defer way.Done()
			for x := range todo {
				err := place1(ctx, b, x.root, x.at, x.f, x.mode)
				mu.Lock()
				switch {
				case err == nil:
				case errors.Is(err, backup.ErrDamaged), errors.Is(err, fs.ErrInvalid):
					left++
					r.say("  not possible: %s (%v)", x.at, err)
				default:
					stop(fmt.Errorf("%s: %w", x.at, err))
				}
				done++
				if bytes += x.f.Size; time.Since(told) > 2*time.Second {
					told = time.Now()
					r.say("  %d of %d files, %s of %s", done, d.Files, sized(bytes), sized(d.Bytes))
				}
				mu.Unlock()
			}
		}()
	}
	give := func(x one) error {
		select {
		case todo <- x:
			return nil
		case <-ctx.Done():
			return context.Cause(ctx)
		}
	}
	var base *backup.File
	err = b.Each(ctx, d, func(f backup.File) error {
		switch {
		case f.Space == "" && f.Path == "attic.db":
			base = &f
			return nil
		case f.Space == "" && backupNot(f.Path): // from before it was left out
			return nil
		case f.Space == "":
			return give(one{own, f.Path, f, 0o600})
		}
		at := path.Join(f.Space, f.Path)
		if f.Dir {
			return to.MkdirAll(at, 0o755)
		}
		if err := to.MkdirAll(path.Dir(at), 0o755); err != nil {
			return err
		}
		return give(one{to, at, f, 0o644})
	})
	close(todo)
	way.Wait()
	if cause := context.Cause(ctx); cause != nil {
		err = cause
	}
	if err != nil {
		return left, err
	}
	if base == nil {
		return left, errors.New("the database isn't in it")
	}
	// the database comes last: with it, it is an Attic again
	for _, n := range []string{"attic.db", "attic.db-wal", "attic.db-shm"} {
		if err := own.Remove(n); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return left, err
		}
	}
	if err := place1(ctx, b, own, "attic.db", *base, 0o600); err != nil {
		return left, err
	}
	base2, err := db.Open(filepath.Join(data, "attic.db"))
	if err != nil {
		return left, err
	}
	defer base2.Close()
	(&App{db: base2, log: log.New(r.out, "", 0)}).backupChange(func(s *backupState) { s.Paused, s.Trouble, s.Done, s.Tried = true, "", d.Time.Unix(), 0 })
	return left, own.Remove(restoreMark)
}

// place1 writes one file, unless it is there already.
func place1(ctx context.Context, b *backup.Box, root *os.Root, at string, f backup.File, mode fs.FileMode) error {
	when := time.Unix(0, f.Time)
	if st, err := root.Lstat(at); err == nil && st.Mode().IsRegular() && st.Size() == f.Size && st.ModTime().Equal(when) {
		return nil
	}
	w, err := root.OpenFile(at, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	err = b.Write(ctx, f, w)
	if err == nil {
		err = w.Sync()
	}
	if cerr := w.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		root.Remove(at)
		return err
	}
	return root.Chtimes(at, when, when) // last: a file with the right time is whole
}
