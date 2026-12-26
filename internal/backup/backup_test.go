package backup

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/md5"
	"crypto/rand"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	mrand "math/rand/v2"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"

	"github.com/pbarcio/attic/internal/remote"
)

func init() {
	waits = []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond}
}

var ctx = context.Background()

// shelf is a place in the memory.
type shelf struct {
	mu    sync.Mutex
	m     map[string][]byte
	at    map[string]time.Time
	now   time.Time
	puts  int
	fails func(what, name string) error
}

func newShelf() *shelf {
	return &shelf{m: map[string][]byte{}, at: map[string]time.Time{}, now: time.Now()}
}

func (s *shelf) trouble(what, name string) error {
	if s.fails != nil {
		return s.fails(what, name)
	}
	return nil
}

func (s *shelf) Put(_ context.Context, name string, b []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.trouble("put", name); err != nil {
		return err
	}
	s.puts++
	s.m[name], s.at[name] = slices.Clone(b), s.now
	return nil
}

func (s *shelf) Get(_ context.Context, name string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.trouble("get", name); err != nil {
		return nil, err
	}
	b, ok := s.m[name]
	if !ok {
		return nil, fs.ErrNotExist
	}
	return slices.Clone(b), nil
}

func (s *shelf) List(_ context.Context, dir string, each func(string, int64, time.Time)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.trouble("list", dir); err != nil {
		return err
	}
	for n, b := range s.m {
		if strings.HasPrefix(n, dir+"/") {
			each(n, int64(len(b)), s.at[n])
		}
	}
	return nil
}

func (s *shelf) Delete(_ context.Context, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.trouble("delete", name); err != nil {
		return err
	}
	delete(s.m, name)
	return nil
}

func (s *shelf) Close() {}

type notes map[string]File

func (n notes) Old(space, path string) (File, bool) { f, ok := n[space+"\x00"+path]; return f, ok }
func (n notes) Keep(f File) error                   { n[f.Space+"\x00"+f.Path] = f; return nil }

// tree goes through a folder on the disk.
func tree(t *testing.T, dir string, opened *int) func(func(Item) error) error {
	return func(each func(Item) error) error {
		return filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil || p == dir {
				return err
			}
			i, err := d.Info()
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(dir, p)
			f := File{Space: "sam", Path: rel, Dir: d.IsDir(), Time: i.ModTime().UnixNano()}
			if !d.IsDir() {
				f.Size = i.Size()
			}
			return each(Item{f, func() (Reader, error) {
				if opened != nil {
					*opened++
				}
				return os.Open(p)
			}})
		})
	}
}

func fill(t *testing.T, dir string, files map[string][]byte) {
	t.Helper()
	for n, b := range files {
		p := filepath.Join(dir, n)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func noise(n int) []byte { b := make([]byte, n); rand.Read(b); return b }

// back puts everything of a day together again.
func back(t *testing.T, b *Box, d Day) map[string][]byte {
	t.Helper()
	out := map[string][]byte{}
	if err := b.Each(ctx, d, func(f File) error {
		if f.Dir {
			return nil
		}
		var w bytes.Buffer
		if err := b.Write(ctx, f, &w); err != nil {
			return fmt.Errorf("%s: %w", f.Path, err)
		}
		out[f.Path] = slices.Clone(w.Bytes())
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

func same(t *testing.T, got, want map[string][]byte) {
	t.Helper()
	if !maps.EqualFunc(got, want, func(a, b []byte) bool { return bytes.Equal(a, b) }) {
		t.Fatalf("not the same: %d files, should be %d", len(got), len(want))
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func TestThereAndBack(t *testing.T) {
	dir, p, key := t.TempDir(), newShelf(), NewKey()
	big := noise(2*pieceIs + 12345)
	files := map[string][]byte{
		"empty": {}, "a/b/c.txt": []byte("hello"), "text": bytes.Repeat([]byte("the same again and again. "), 400000), "film": big, "a/copy of the film": big, "exact": noise(pieceIs),
		"with \"quotes\" and\nlines": []byte("x"), "Übergrößen/日本語.md": []byte("ä"),
	}
	fill(t, dir, files)
	b, err := Create(ctx, p, key, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	n, opened := notes{}, 0
	var last Progress
	d, err := b.Run(ctx, "test", time.Now(), tree(t, dir, &opened), n, func(p Progress) { last = p })
	if err != nil || d.Files != len(files) || d.Left != 0 || opened != len(files) || last.Files != len(files) || last.Bytes != d.Bytes {
		t.Fatal(d, err, opened, last)
	}
	if last.Sent > int64(len(big)+pieceIs+400<<10) {
		t.Fatal("the film went out twice, or the text wasn't packed:", last.Sent)
	}
	for name, x := range p.m { // nobody there can read anything
		if bytes.Contains(x, []byte("hello")) || bytes.Contains(x, []byte("film")) || strings.Contains(name, "film") || bytes.Contains(x, big[:64]) || bytes.Contains(x, []byte(Plain(key))) {
			t.Fatal("something can be read in", name)
		}
	}

	// somebody else, later, with only the key, typed badly
	b, err = Open(ctx, p, " "+strings.ToUpper(strings.ReplaceAll(key, "-", " "))+"\n")
	if err != nil {
		t.Fatal(err)
	}
	days, err := b.Days(ctx)
	if err != nil || len(days) != 1 || days[0].Name != d.Name || days[0].Files != len(files) || days[0].Attic != "test" {
		t.Fatal(days, err)
	}
	same(t, back(t, b, days[0]), files)

	// nothing has changed: nothing is read and nothing but the list goes out
	opened, p.puts = 0, 0
	if _, err := b.Run(ctx, "test", time.Now(), tree(t, dir, &opened), n, nil); err != nil || opened != 0 || p.puts != 1 {
		t.Fatal(err, opened, p.puts)
	}
	// one is changed, one is gone, one moved
	p.puts = 0
	fill(t, dir, map[string][]byte{"a/b/c.txt": []byte("hello again")})
	os.Remove(filepath.Join(dir, "empty"))
	os.Rename(filepath.Join(dir, "exact"), filepath.Join(dir, "moved"))
	d2, err := b.Run(ctx, "test", time.Now(), tree(t, dir, &opened), n, nil)
	if err != nil || opened != 2 || p.puts != 3 { // the text, the list, the day
		t.Fatal(err, opened, p.puts)
	}
	now := maps.Clone(files)
	delete(now, "empty")
	delete(now, "exact")
	now["a/b/c.txt"], now["moved"] = []byte("hello again"), files["exact"]
	same(t, back(t, b, d2), now)
	same(t, back(t, b, d), files) // and the day before is as it was
	if looked, bad, err := b.Check(ctx, 100); err != nil || looked == 0 || bad != 0 {
		t.Fatal(looked, bad, err)
	}
	// a memory that is empty (a new place, or a new server) only means it reads everything again
	p.puts = 0
	if _, err := b.Run(ctx, "test", time.Now(), tree(t, dir, nil), notes{}, nil); err != nil || p.puts != 1 {
		t.Fatal(err, p.puts)
	}
	// a memory of pieces that aren't there any more doesn't count
	for name := range p.m {
		if strings.HasPrefix(name, "data/") {
			delete(p.m, name)
		}
	}
	d3, err := b.Run(ctx, "test", time.Now(), tree(t, dir, nil), n, nil)
	if err != nil {
		t.Fatal(err)
	}
	same(t, back(t, b, d3), now)
}

func TestKeys(t *testing.T) {
	seen := map[string]bool{}
	for range 200 {
		k := NewKey()
		if len(k) != 39 || len(Plain(k)) != 32 || seen[k] {
			t.Fatal(k)
		}
		seen[k] = true
	}
	p := newShelf()
	if _, err := Create(ctx, p, "too short", time.Now()); !errors.Is(err, ErrKey) {
		t.Fatal(err)
	}
	if _, err := Open(ctx, p, NewKey()); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	key := NewKey()
	must(Create(ctx, p, key, time.Now()))
	if _, err := Create(ctx, p, key, time.Now()); !errors.Is(err, ErrOther) {
		t.Fatal(err)
	}
	if _, err := Open(ctx, p, NewKey()); !errors.Is(err, ErrKey) {
		t.Fatal(err)
	}
	was := p.m[about]
	p.m[about] = bytes.Replace(was, []byte(`"format": 1`), []byte(`"format": 2`), 1)
	if _, err := Open(ctx, p, key); !errors.Is(err, ErrNewer) {
		t.Fatal(err)
	}
	p.m[about] = []byte("{}")
	if _, err := Open(ctx, p, key); !errors.Is(err, ErrDamaged) {
		t.Fatal(err)
	}
}

func TestDamage(t *testing.T) {
	dir, p := t.TempDir(), newShelf()
	one, two := noise(5000), noise(5000)
	fill(t, dir, map[string][]byte{"one": one, "two": two})
	b := must(Create(ctx, p, NewKey(), time.Now()))
	n := notes{}
	d := must(b.Run(ctx, "", time.Now(), tree(t, dir, nil), n, nil))
	a, z := b.name(one).file(), b.name(two).file()
	was := maps.Clone(p.m)
	for what, f := range map[string]func(){
		"a bit":    func() { x := slices.Clone(was[a]); x[len(x)/2] ^= 1; p.m[a] = x },
		"swapped":  func() { p.m[a], p.m[z] = was[z], was[a] },
		"shorter":  func() { p.m[a] = was[a][:len(was[a])-1] },
		"nothing":  func() { p.m[a] = nil },
		"missing":  func() { delete(p.m, a) },
		"the list": func() { n := "data/" + d.List[0][:2] + "/" + d.List[0]; p.m[n] = was[a] },
	} {
		p.m = maps.Clone(was)
		f()
		if err := b.Each(ctx, d, func(f File) error { return b.Write(ctx, f, io.Discard) }); !errors.Is(err, ErrDamaged) {
			t.Error(what, err)
		}
		if _, bad, err := b.Check(ctx, 10); err != nil || bad == 0 {
			t.Error(what, bad, err)
		}
		// what was damaged is sent again, and then all is well
		d := must(b.Run(ctx, "", time.Now(), tree(t, dir, nil), n, nil))
		same(t, back(t, b, d), map[string][]byte{"one": one, "two": two})
		if _, bad, err := b.Check(ctx, 10); err != nil || bad != 0 {
			t.Error(what, bad, err)
		}
	}
	p.m = maps.Clone(was)
	p.m[d.Name] = slices.Clone(was[d.Name])
	p.m[d.Name][40] ^= 1
	if days, err := b.Days(ctx); !errors.Is(err, ErrDamaged) || len(days) != 0 {
		t.Error("a day", err)
	}
	// a day under the name of another one: somebody wants to sell an old state as the newest
	p.m = maps.Clone(was)
	p.m["days/20990101T000000Z-aaaa"] = was[d.Name]
	if days, err := b.Days(ctx); !errors.Is(err, ErrDamaged) || len(days) != 1 || days[0].Name != d.Name {
		t.Error("another day", err)
	}
}

func TestSweep(t *testing.T) {
	dir, p := t.TempDir(), newShelf()
	b := must(Create(ctx, p, NewKey(), time.Now()))
	n, now := notes{}, time.Now().Add(-400*24*time.Hour)
	states := map[string]map[string][]byte{}
	for i := range 40 {
		p.now = now
		fill(t, dir, map[string][]byte{"always": []byte("stays"), "one": noise(3000), fmt.Sprint("file ", i%7): noise(2000)})
		d := must(b.Run(ctx, "", now, tree(t, dir, nil), n, nil))
		states[d.Name] = back(t, b, d)
		if i%3 == 0 {
			days := must(b.Days(ctx))
			for _, o := range Old(days) {
				if err := b.Forget(ctx, o); err != nil {
					t.Fatal(err)
				}
			}
			if _, _, err := b.Sweep(ctx, now); err != nil {
				t.Fatal(err)
			}
			for _, d := range must(b.Days(ctx)) {
				same(t, back(t, b, d), states[d.Name]) // whatever is kept is whole
			}
		}
		now = now.Add(time.Duration(6+mrand.IntN(500)) * time.Hour)
	}
	before := len(p.m)
	// what no day needs goes, but not what is new
	p.now = now
	p.m["data/ab/"+"ab"+strings.Repeat("0", 38)], p.at["data/ab/"+"ab"+strings.Repeat("0", 38)] = []byte("x"), now
	p.m["data/readme"], p.at["data/readme"] = []byte("somebody else's"), now.Add(-9999*time.Hour)
	if gone, _, err := b.Sweep(ctx, now.Add(time.Hour)); err != nil || len(p.m) != before+2-gone || p.m["data/readme"] == nil {
		t.Fatal(gone, err)
	}
	if gone, freed, err := b.Sweep(ctx, now.Add(100*time.Hour)); err != nil || gone == 0 || freed == 0 || p.m["data/readme"] == nil || p.m["data/ab/"+"ab"+strings.Repeat("0", 38)] != nil {
		t.Fatal(gone, freed, err)
	}
	// one list can't be read: nothing goes
	days := must(b.Days(ctx))
	was := maps.Clone(p.m)
	p.m[days[1].Name] = []byte("damaged")
	if gone, _, err := b.Sweep(ctx, now.Add(9999*time.Hour)); err == nil || gone != 0 {
		t.Fatal(gone, err)
	}
	p.m = maps.Clone(was)
	delete(p.m, "data/"+days[1].List[0][:2]+"/"+days[1].List[0])
	if gone, _, err := b.Sweep(ctx, now.Add(9999*time.Hour)); err == nil || gone != 0 {
		t.Fatal(gone, err)
	}
	// no days at all: rather a mistake than a wish
	p.m = maps.Clone(was)
	for _, d := range days {
		delete(p.m, d.Name)
	}
	if gone, _, err := b.Sweep(ctx, now.Add(9999*time.Hour)); err != nil || gone != 0 {
		t.Fatal(gone, err)
	}
}

func TestOld(t *testing.T) {
	var all []Day
	at := time.Date(2026, 12, 26, 3, 0, 0, 0, time.Local)
	for i := range 800 {
		all = append(all, Day{Name: fmt.Sprint(i), Time: at.AddDate(0, 0, -i)})
	}
	old := Old(all)
	if kept := len(all) - len(old); kept < 18 || kept > 24 {
		t.Fatal(kept)
	}
	for _, d := range old {
		if n, _ := strconv.Atoi(d.Name); n < 7 {
			t.Fatal("too young to go", n)
		}
	}
	if len(Old(all[:3])) != 0 || len(Old(nil)) != 0 {
		t.Fatal("the last three stay")
	}
	// many on one day: the last three stay, and then one of them
	all = nil
	for i := range 20 {
		all = append(all, Day{Name: fmt.Sprint(i), Time: at.Add(-time.Duration(i) * time.Minute)})
	}
	if len(Old(all)) != 17 {
		t.Fatal(len(Old(all)))
	}
}

func TestTrouble(t *testing.T) {
	dir, p := t.TempDir(), newShelf()
	files := map[string][]byte{}
	for i := range 30 {
		files[fmt.Sprint(i)] = noise(3000)
	}
	fill(t, dir, files)
	b := must(Create(ctx, p, NewKey(), time.Now()))
	// the line is bad: everything gets through only the third time
	k, tried := 0, map[string]int{}
	p.fails = func(what, name string) error {
		if tried[what+name]++; tried[what+name]%3 != 0 {
			return errors.New("the line is bad")
		}
		return nil
	}
	n := notes{}
	d, err := b.Run(ctx, "", time.Now(), tree(t, dir, nil), n, nil)
	if err != nil {
		t.Fatal(err)
	}
	p.fails = nil
	same(t, back(t, b, d), files)

	// it breaks for good in the middle: no new day, and the next time goes on where it was
	more := map[string][]byte{}
	for i := range 30 {
		more[fmt.Sprint("more ", i)] = noise(3000)
	}
	fill(t, dir, more)
	k = 0
	p.fails = func(what, _ string) error {
		if k++; what == "put" && k > 12 {
			return errors.New("gone")
		}
		return nil
	}
	if _, err := b.Run(ctx, "", time.Now(), tree(t, dir, nil), n, nil); err == nil || err.Error() != "gone" {
		t.Fatal(err)
	}
	p.fails = nil
	if len(must(b.Days(ctx))) != 1 {
		t.Fatal("a day that isn't whole")
	}
	p.puts = 0
	d, err = b.Run(ctx, "", time.Now(), tree(t, dir, nil), n, nil)
	if err != nil || p.puts >= 32 || p.puts < 5 {
		t.Fatal(err, p.puts)
	}
	maps.Copy(more, files)
	same(t, back(t, b, d), more)

	// what won't get better isn't tried again
	k = 0
	fill(t, dir, map[string][]byte{"x": noise(10)})
	p.fails = func(what, _ string) error {
		if what == "put" {
			k++
			return Final{fs.ErrPermission}
		}
		return nil
	}
	if _, err := b.Run(ctx, "", time.Now(), tree(t, dir, nil), n, nil); !errors.Is(err, fs.ErrPermission) || k > 2 { // the list may be on its way already
		t.Fatal(err, k)
	}
	// and somebody can stop it
	p.fails = nil
	c, stop := context.WithCancel(ctx)
	stop()
	if _, err := b.Run(c, "", time.Now(), tree(t, dir, nil), notes{}, nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

// moving is a file somebody writes in while it is read.
type moving struct {
	*bytes.Reader
	n *int
}

func (m moving) Close() error { return nil }
func (m moving) Stat() (fs.FileInfo, error) {
	*m.n++
	return info{m.Reader.Size(), time.Unix(int64(*m.n/3), 0)}, nil // the third look sees something else
}

type info struct {
	size int64
	at   time.Time
}

func (i info) Name() string       { return "x" }
func (i info) Size() int64        { return i.size }
func (i info) Mode() fs.FileMode  { return 0o644 }
func (i info) ModTime() time.Time { return i.at }
func (i info) IsDir() bool        { return false }
func (i info) Sys() any           { return nil }

func TestChangedMeanwhile(t *testing.T) {
	p, n := newShelf(), notes{}
	b := must(Create(ctx, p, NewKey(), time.Now()))
	looks, opened := 1, 0
	d, err := b.Run(ctx, "", time.Now(), func(each func(Item) error) error {
		if err := each(Item{File{Space: "sam", Path: "x", Size: 3}, func() (Reader, error) { opened++; return moving{bytes.NewReader([]byte("abc")), &looks}, nil }}); err != nil {
			return err
		}
		if err := each(Item{File{Space: "sam", Path: "gone"}, func() (Reader, error) { return nil, fs.ErrNotExist }}); err != nil {
			return err
		}
		return each(Item{File{Space: "sam", Path: "locked"}, func() (Reader, error) { return nil, fs.ErrPermission }})
	}, n, nil)
	if err != nil || opened < 2 || d.Files != 1 || d.Left != 1 {
		t.Fatal(d, err, opened)
	}
	same(t, back(t, b, d), map[string][]byte{"x": []byte("abc")})
}

// everything there is, at a real place
func rounds(t *testing.T, open func() Place) {
	t.Helper()
	dir, key := t.TempDir(), NewKey()
	files := map[string][]byte{"big": noise(pieceIs + 77), "small": []byte("s"), "sub/x": noise(40000)}
	fill(t, dir, files)
	p := open()
	if err := Probe(ctx, p); err != nil {
		t.Fatal(err)
	}
	b, err := Create(ctx, p, key, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	n := notes{}
	if _, err := b.Run(ctx, "", time.Now(), tree(t, dir, nil), n, nil); err != nil {
		t.Fatal(err)
	}
	files["small"] = []byte("small")
	fill(t, dir, files)
	d, err := b.Run(ctx, "", time.Now().Add(time.Second), tree(t, dir, nil), n, nil)
	if err != nil {
		t.Fatal(err)
	}
	b.Close()
	p = open()
	if b, err = Open(ctx, p, key); err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	days, err := b.Days(ctx)
	if err != nil || len(days) != 2 || days[0].Name != d.Name {
		t.Fatal(days, err)
	}
	same(t, back(t, b, days[0]), files)
	if n, bad, err := b.Check(ctx, 50); err != nil || n < 4 || bad != 0 {
		t.Fatal(n, bad, err)
	}
	if err := b.Forget(ctx, days[1]); err != nil {
		t.Fatal(err)
	}
	if gone, _, err := b.Sweep(ctx, time.Now().Add(200*time.Hour)); err != nil || gone != 2 { // the "s" and the list of that day
		t.Fatal(gone, err)
	}
	if days, err = b.Days(ctx); err != nil || len(days) != 1 {
		t.Fatal(days, err)
	}
	same(t, back(t, b, days[0]), files)
	if _, err := p.Get(ctx, "data/ab/nothing"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	if err := p.List(ctx, "nowhere", func(string, int64, time.Time) { t.Error("?") }); err != nil {
		t.Fatal(err)
	}
}

func TestFolder(t *testing.T) {
	dir := t.TempDir()
	rounds(t, func() Place { return must(Folder(dir)) })
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, _ error) error {
		if strings.HasSuffix(p, ".half") {
			t.Error("left over:", p)
		}
		return nil
	})
	if _, err := Folder(filepath.Join(dir, "not there")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
}

// ---- a server with SFTP

func sshServer(t *testing.T) (port int, known string, cut func()) {
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	host := must(ssh.NewSignerFromKey(priv))
	conf := &ssh.ServerConfig{PasswordCallback: func(c ssh.ConnMetadata, pw []byte) (*ssh.Permissions, error) {
		if c.User() == "sam" && string(pw) == "right" {
			return nil, nil
		}
		return nil, errors.New("no")
	}}
	conf.AddHostKey(host)
	l := must(net.Listen("tcp", "127.0.0.1:0"))
	t.Cleanup(func() { l.Close() })
	var mu sync.Mutex
	var open []net.Conn
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			open = append(open, c)
			mu.Unlock()
			go func() {
				_, chans, reqs, err := ssh.NewServerConn(c, conf)
				if err != nil {
					return
				}
				go ssh.DiscardRequests(reqs)
				for n := range chans {
					ch, reqs, err := n.Accept()
					if err != nil {
						return
					}
					go func() {
						for r := range reqs {
							r.Reply(r.Type == "subsystem", nil)
							if r.Type == "subsystem" {
								s := must(sftp.NewServer(ch))
								go func() { s.Serve(); ch.Close() }()
							}
						}
					}()
				}
			}()
		}
	}()
	return l.Addr().(*net.TCPAddr).Port, host.PublicKey().Type() + " " + base64.StdEncoding.EncodeToString(host.PublicKey().Marshal()), func() {
		mu.Lock()
		defer mu.Unlock()
		for _, c := range open {
			c.Close()
		}
		open = nil
	}
}

func TestSFTP(t *testing.T) {
	port, known, cut := sshServer(t)
	l := remote.Login{Host: "127.0.0.1", Port: port, User: "sam", Password: "right", Known: known}
	dir := path.Join(t.TempDir(), "backups", "attic")
	rounds(t, func() Place { return must(SFTP(ctx, l, dir)) })

	p := must(SFTP(ctx, l, dir+"2"))
	defer p.Close()
	if err := p.Put(ctx, "data/aa/x", []byte("1")); err != nil {
		t.Fatal(err)
	}
	cut() // the line breaks: one question is lost, the next one makes a new line
	if _, err := again(ctx, func() (int, error) { return 0, p.Put(ctx, "data/aa/x", []byte("22")) }); err != nil {
		t.Fatal(err)
	}
	if b, err := p.Get(ctx, "data/aa/x"); err != nil || string(b) != "22" {
		t.Fatal(string(b), err)
	}
	l.Password = "wrong"
	if _, err := SFTP(ctx, l, dir); !errors.Is(err, remote.ErrLogin) {
		t.Fatal(err)
	}
	l.Password, l.Known = "right", ""
	var s remote.Stranger
	if _, err := SFTP(ctx, l, dir); !errors.As(err, &s) || s.Key != known {
		t.Fatal(err)
	}
	_, priv, _ := ed25519.GenerateKey(rand.Reader) // somebody else says they are that server
	other := must(ssh.NewSignerFromKey(priv)).PublicKey()
	l.Known = other.Type() + " " + base64.StdEncoding.EncodeToString(other.Marshal())
	if _, err := SFTP(ctx, l, dir); !errors.As(err, &s) {
		t.Fatal(err)
	}
}

// ---- a cloud

// cloud is a pretend S3 for one bucket that looks at the signatures.
func cloud(t *testing.T, region, key, secret string) (*httptest.Server, *shelf) {
	s := newShelf()
	fail := func(w http.ResponseWriter, status int, code, more string) {
		w.WriteHeader(status)
		fmt.Fprintf(w, `<?xml version="1.0"?><Error><Code>%s</Code><Message>no</Message>%s</Error>`, code, more)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got := r.Header.Get("Authorization")
		if !strings.Contains(got, "/"+region+"/s3/") {
			fail(w, 400, "AuthorizationHeaderMalformed", "<Region>"+region+"</Region>")
			return
		}
		at := must(time.Parse("20060102T150405Z", r.Header.Get("X-Amz-Date")))
		c := must(http.NewRequest(r.Method, "http://"+r.Host+r.URL.RequestURI(), nil))
		for _, n := range []string{"Content-Md5", "Content-Type"} {
			if v := r.Header.Get(n); v != "" {
				c.Header.Set(n, v)
			}
		}
		sign(c, body, region, key, secret, at)
		if c.Header.Get("Authorization") != got {
			fail(w, 403, "SignatureDoesNotMatch", "")
			return
		}
		if r.URL.EscapedPath() != strict(r.URL.Path) {
			fail(w, 403, "SignatureDoesNotMatch", "")
			return
		}
		rest, ok := strings.CutPrefix(r.URL.Path, "/things")
		if !ok {
			fail(w, 404, "NoSuchBucket", "")
			return
		}
		name := strings.TrimPrefix(rest, "/")
		switch {
		case r.Method == "GET" && name == "":
			q := r.URL.Query()
			var all []string
			s.mu.Lock()
			for n := range s.m {
				if strings.HasPrefix(n, q.Get("prefix")) && n > q.Get("continuation-token") {
					all = append(all, n)
				}
			}
			s.mu.Unlock()
			slices.Sort(all)
			type thing struct {
				Key          string
				Size         int
				LastModified time.Time
			}
			out := struct {
				XMLName               xml.Name `xml:"ListBucketResult"`
				IsTruncated           bool
				NextContinuationToken string
				Contents              []thing
			}{}
			for _, n := range all {
				if len(out.Contents) == 3 { // small pages, so that turning them is tried
					out.IsTruncated, out.NextContinuationToken = true, out.Contents[2].Key
					break
				}
				out.Contents = append(out.Contents, thing{n, len(s.m[n]), s.at[n].UTC()})
			}
			xml.NewEncoder(w).Encode(out)
		case r.Method == "GET":
			b, err := s.Get(ctx, name)
			if err != nil {
				fail(w, 404, "NoSuchKey", "")
				return
			}
			w.Write(b)
		case r.Method == "PUT":
			if sum := md5.Sum(body); base64.StdEncoding.EncodeToString(sum[:]) != r.Header.Get("Content-MD5") {
				fail(w, 400, "BadDigest", "")
				return
			}
			if err := s.Put(ctx, name, body); err != nil {
				fail(w, 503, "SlowDown", "")
			}
		case r.Method == "DELETE":
			s.Delete(ctx, name)
			w.WriteHeader(204)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, s
}

func TestS3(t *testing.T) {
	srv, s := cloud(t, "eu-central-003", "id", "secret")
	k := 0
	s.fails = func(what, _ string) error { // busy now and then
		if k++; what == "put" && k%4 == 0 {
			return errors.New("busy")
		}
		return nil
	}
	rounds(t, func() Place { return must(S3(srv.URL, "", "things", "my attic/at 100% home (+ä&=)", "id", "secret")) })
	for n := range s.m {
		if !strings.HasPrefix(n, "my attic/at 100% home (+ä&=)/") {
			t.Error(n)
		}
	}
	s.m = map[string][]byte{}
	rounds(t, func() Place { return must(S3(srv.URL+"/", "eu-central-003", "things", "", "id", "secret")) })
	if _, err := Open(ctx, must(S3(srv.URL, "", "things", "", "id", "wrong")), NewKey()); !errors.Is(err, ErrDenied) {
		t.Fatal(err)
	}
	if _, err := Open(ctx, must(S3(srv.URL, "", "other", "", "id", "secret")), NewKey()); !errors.Is(err, ErrBucket) {
		t.Fatal(err)
	}
	for _, bad := range []string{"", "nonsense", "ftp://x", "https://a:b@host", "https://host/path", "https://host?x=y"} {
		if _, err := S3(bad, "", "things", "", "id", "secret"); err == nil {
			t.Error(bad)
		}
	}
	for host, want := range map[string]string{
		"s3.us-west-004.backblazeb2.com": "us-west-004", "s3.eu-central-1.amazonaws.com": "eu-central-1", "s3.eu-central-2.wasabisys.com": "eu-central-2", "s3.wasabisys.com": "us-east-1",
		"0123abcd.r2.cloudflarestorage.com": "auto", "0123abcd.eu.r2.cloudflarestorage.com": "auto", "minio.lan": "us-east-1", "s3.us-gov-west-1.amazonaws.com": "us-gov-west-1", "s3.amazonaws.com": "us-east-1",
	} {
		if got := regionOf(host); got != want {
			t.Error(host, got, want)
		}
	}
}

// The example from Amazon's own description of Signature Version 4: a GET of one part of a file.
func TestSignature(t *testing.T) {
	r := must(http.NewRequest("GET", "https://examplebucket.s3.amazonaws.com/test.txt", nil))
	r.Header.Set("Range", "bytes=0-9")
	sign(r, nil, "us-east-1", "AKIAIOSFODNN7EXAMPLE", "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY", time.Date(2013, 5, 24, 0, 0, 0, 0, time.UTC))
	if a := r.Header.Get("Authorization"); !strings.HasSuffix(a, "Signature=f0e8bdb87c964420e857bd35b5d6ed310bd44f0170aba48dd91039c6036bdb41") {
		t.Fatal(a)
	}
	r = must(http.NewRequest("GET", "https://examplebucket.s3.amazonaws.com/?max-keys=2&prefix=J", nil))
	sign(r, nil, "us-east-1", "AKIAIOSFODNN7EXAMPLE", "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY", time.Date(2013, 5, 24, 0, 0, 0, 0, time.UTC))
	if a := r.Header.Get("Authorization"); !strings.HasSuffix(a, "Signature=34b48302e7b5fa45bde8084f4b7868a86f0a534bc59db6670ed5711ef69dc6f7") {
		t.Fatal(a)
	}
}

func TestPacking(t *testing.T) {
	b := must(Create(ctx, newShelf(), NewKey(), time.Now()))
	for _, plain := range [][]byte{nil, {1}, noise(63), noise(64), bytes.Repeat([]byte("ab"), 40000), append(bytes.Repeat([]byte("ab"), 40000), noise(pieceIs-80000)...), noise(pieceIs)} {
		sealed := b.lock("x", plain)
		out, err := b.unlock("x", sealed)
		if err != nil || !bytes.Equal(out, plain) || len(sealed) > len(plain)+60 {
			t.Fatal(len(plain), len(sealed), err)
		}
		if _, err := b.unlock("y", sealed); !errors.Is(err, ErrDamaged) {
			t.Fatal("under another name")
		}
	}
	for n := range 80 { // rubbish isn't a reason to fall over
		b.unlock("x", noise(n))
	}
}
