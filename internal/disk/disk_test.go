package disk

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func fresh(t *testing.T) (*Disk, *Space, string) {
	t.Helper()
	base := t.TempDir()
	d, err := Open(base)
	if err != nil {
		t.Fatal(err)
	}
	s, err := d.Space("sam")
	if err != nil {
		t.Fatal(err)
	}
	return d, s, base
}
func put(t *testing.T, s *Space, dir, name, body, how string) (string, string) {
	t.Helper()
	id := NewID()
	if err := s.UploadStart(id); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UploadWrite(id, 0, int64(len(body)), strings.NewReader(body), func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	p, v, err := s.Finish(id, dir, name, how, time.Unix(1700000000, 0))
	if err != nil {
		t.Fatal(err)
	}
	return p, v
}
func read(t *testing.T, s *Space, p string) string {
	t.Helper()
	f, _, err := s.Read(p)
	if err != nil {
		t.Fatalf("%s: %v", p, err)
	}
	defer f.Close()
	b, _ := io.ReadAll(f)
	return string(b)
}

func TestPathsThatLeadOutAreRefused(t *testing.T) {
	for _, p := range []string{"..", "../alex", "a/../../alex", "a/./b", "a//b", ".attic", ".attic/trash", ".ATTIC/uploads", "a\\..\\b", "a\x00b", "a\nb", "x‮gpj.exe", strings.Repeat("a", 256), "a/" + strings.Repeat("é", 200), "\xff\xfe"} {
		if got, err := Clean(p); err == nil {
			t.Errorf("Clean(%q) = %q, should be refused", p, got)
		}
	}
	for in, want := range map[string]string{"": "", "/": "", "/a/b/": "a/b", "a b/ç.txt": "a b/ç.txt", "...": "...", "a/.attic": "a/.attic", "..a": "..a"} {
		if got, err := Clean(in); err != nil || got != want {
			t.Errorf("Clean(%q) = %q, %v", in, got, err)
		}
	}
}

func TestLinksLeadNowhere(t *testing.T) {
	d, s, base := fresh(t)
	other, _ := d.Space("alex")
	put(t, other, "", "secret.txt", "secret", Ask)
	os.WriteFile(filepath.Join(base, "outside.txt"), []byte("outside"), 0o644)
	for name, to := range map[string]string{"up": "../alex", "file": "../alex/secret.txt", "abs": base + "/outside.txt", "etc": "/etc"} {
		if err := os.Symlink(to, filepath.Join(base, "sam", name)); err != nil {
			t.Fatal(err)
		}
		if _, _, err := s.Read(name); err == nil {
			t.Errorf("read through the link %s", name)
		}
		if _, _, err := s.Read(name + "/secret.txt"); err == nil {
			t.Errorf("read below the link %s", name)
		}
		if _, err := s.List(name); err == nil {
			t.Errorf("listed the link %s", name)
		}
		if _, err := s.Mkdir(name, "x"); err == nil {
			t.Errorf("made a folder through the link %s", name)
		}
		if _, err := s.Move(name, "", "stolen", false); err == nil {
			t.Errorf("moved the link %s", name)
		}
	}
	if list, _ := s.List(""); len(list) != 0 {
		t.Errorf("links are shown: %v", list)
	}
}

func TestReplaceKeepsTheOldOne(t *testing.T) {
	_, s, _ := fresh(t)
	put(t, s, "House/Plans", "plan.pdf", "one", Ask)
	p, v := put(t, s, "House/Plans", "plan.pdf", "two", Replace)
	if v == "" || read(t, s, p) != "two" {
		t.Fatal("not replaced")
	}
	if _, v2, err := s.VersionRestore(v, p); err != nil || v2 == "" || read(t, s, p) != "one" {
		t.Fatal("not restored", err)
	} else if _, _, err := s.VersionRestore(v2, p); err != nil || read(t, s, p) != "two" {
		t.Fatal("the newer one is lost", err)
	}
	if p, _ := put(t, s, "House/Plans", "plan.pdf", "three", KeepBoth); p != "House/Plans/plan (2).pdf" {
		t.Fatal(p)
	}
	id := NewID()
	s.UploadStart(id)
	if _, _, err := s.Finish(id, "House/Plans", "plan.pdf", Ask, time.Time{}); !errors.Is(err, ErrExists) {
		t.Fatal(err)
	}
	if read(t, s, "House/Plans/plan.pdf") != "two" {
		t.Fatal("overwritten without asking")
	}
}

func TestABrokenPieceLeavesNothing(t *testing.T) {
	_, s, _ := fresh(t)
	id := NewID()
	s.UploadStart(id)
	ok := func() error { return nil }
	if n, err := s.UploadWrite(id, 0, 10, strings.NewReader("hello"), ok); n != 5 || err != nil {
		t.Fatal(n, err)
	}
	if n, err := s.UploadWrite(id, 5, 10, strings.NewReader("wor"), func() error { return errors.New("broken") }); n != 5 || err == nil {
		t.Fatal(n, err)
	}
	if n, err := s.UploadWrite(id, 3, 10, strings.NewReader("x"), ok); n != 5 || !errors.Is(err, ErrOffset) {
		t.Fatal(n, err)
	}
	if _, err := s.UploadWrite(id, 5, 10, strings.NewReader("too long"), ok); err == nil {
		t.Fatal("took more than was announced")
	}
	if at, _ := s.UploadAt(id); at != 5 {
		t.Fatal(at)
	}
	s.UploadWrite(id, 5, 10, strings.NewReader("world"), ok)
	if p, _, err := s.Finish(id, "", "a.txt", Ask, time.Time{}); err != nil || read(t, s, p) != "helloworld" {
		t.Fatal(p, err)
	}
}

func TestTrashAndBack(t *testing.T) {
	_, s, _ := fresh(t)
	put(t, s, "Trips/Lake", "a.jpg", "a", Ask)
	id, e, err := s.Trash("Trips")
	if err != nil || !e.Dir {
		t.Fatal(err)
	}
	if list, _ := s.List(""); len(list) != 0 {
		t.Fatal("still there")
	}
	put(t, s, "Trips", "new.txt", "n", Ask)
	at, err := s.Untrash(id, "Trips")
	if err != nil || at != "Trips (2)" || read(t, s, "Trips (2)/Lake/a.jpg") != "a" {
		t.Fatal(at, err)
	}
	if _, _, err := s.Trash(""); err == nil {
		t.Fatal("threw everything away")
	}
	for _, bad := range []string{"", "..", "../../alex", "abc", strings.Repeat("g", 24)} {
		if err := s.TrashDrop(bad); err == nil {
			t.Errorf("dropped %q", bad)
		}
	}
}

func TestMoveAndCopy(t *testing.T) {
	d, s, _ := fresh(t)
	shared, _ := d.Space("Shared")
	put(t, s, "A/B", "f.txt", "f", Ask)
	if _, err := s.Move("A", "A/B", "A", false); !errors.Is(err, ErrInside) {
		t.Fatal(err)
	}
	if _, err := s.Move("A/B/f.txt", "", "../x", false); !errors.Is(err, ErrName) {
		t.Fatal(err)
	}
	if p, err := s.Move("A/B/f.txt", "A", "g.txt", false); err != nil || p != "A/g.txt" {
		t.Fatal(p, err)
	}
	any := func(int64) error { return nil }
	if p, err := s.Copy("A", shared, "", any); err != nil || p != "A" || read(t, shared, "A/g.txt") != "f" {
		t.Fatal(p, err)
	}
	if p, err := s.Copy("A", s, "", any); err != nil || p != "A (2)" {
		t.Fatal(p, err)
	}
	if _, err := s.Copy("A", s, "A/B", any); !errors.Is(err, ErrInside) {
		t.Fatal(err)
	}
	if _, err := s.Copy("A", shared, "", func(n int64) error { return errors.New("full") }); err == nil {
		t.Fatal("copied without room")
	}
	if left, _ := shared.Leftovers("uploads"); len(left) != 0 {
		t.Fatal("left something behind", left)
	}
}

// UMASK decides who else on the machine may change what Attic makes, and nothing here is stricter or looser than it says.
func TestRights(t *testing.T) {
	for mask, want := range map[int][2]os.FileMode{0o022: {0o644, 0o755}, 0o002: {0o664, 0o775}, 0o077: {0o600, 0o700}} {
		was := syscall.Umask(mask)
		d, s, base := fresh(t)
		shared, _ := d.Space("Shared")
		put(t, s, "A/B", "uploaded.txt", "f", Ask)
		_, _, err := s.Write("A", "written.txt", []byte("f"), Ask, time.Now())
		_, err1 := s.Mkdir("", "Empty")
		_, err2 := s.Copy("A", shared, "", func(int64) error { return nil })
		syscall.Umask(was)
		if err := errors.Join(err, err1, err2); err != nil {
			t.Fatal(err)
		}
		for p, m := range map[string]os.FileMode{"sam/A": want[1], "sam/A/B": want[1], "sam/A/B/uploaded.txt": want[0], "sam/A/written.txt": want[0], "sam/Empty": want[1], "Shared/A": want[1], "Shared/A/B/uploaded.txt": want[0]} {
			if i, err := os.Stat(filepath.Join(base, p)); err != nil || i.Mode().Perm() != m {
				t.Errorf("with %03o %s: %v %v, not %v", mask, p, i.Mode().Perm(), err, m)
			}
		}
	}
}

// On FUSE and NFS a folder can't go while somebody still reads a file in it. It is gone for its person all the same.
func TestDeletingWhatIsStillOpen(t *testing.T) {
	was := removeAll
	defer func() { removeAll = was }()
	_, s, base := fresh(t)
	put(t, s, "A/B", "f.txt", "f", Ask)
	id, _, err := s.Trash("A")
	if err != nil {
		t.Fatal(err)
	}
	removeAll = func(*os.Root, string) error { return &fs.PathError{Op: "RemoveAll", Path: "x", Err: syscall.ENOTEMPTY} }
	if err := s.TrashDrop(id); err != nil {
		t.Fatal(err)
	}
	if l, _ := s.Leftovers("trash"); len(l) != 0 {
		t.Fatal("it is still in the trash: ", l)
	}
	l, _ := s.Leftovers("uploads")
	if len(l) != 1 {
		t.Fatal("it is nowhere: ", l)
	}
	removeAll = was
	if err := s.Sweep(l[0].Name); err != nil {
		t.Fatal(err)
	}
	if l, _ := os.ReadDir(filepath.Join(base, "sam", Hidden, "uploads")); len(l) != 0 {
		t.Fatal("not swept: ", l)
	}
	removeAll = func(*os.Root, string) error { return fs.ErrPermission }
	put(t, s, "", "g.txt", "g", Ask)
	id, _, _ = s.Trash("g.txt")
	if err := s.TrashDrop(id); !errors.Is(err, fs.ErrPermission) {
		t.Fatal(err)
	}
}
