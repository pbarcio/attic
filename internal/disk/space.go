package disk

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Disk is the folder with everybody's files: one folder in it for each person, and one they share.
type Disk struct {
	base string
	top  *os.Root
	mu   sync.Mutex
	open map[string]*Space
}

// Space is one of those folders. Nothing in here can name anything outside of it.
type Space struct {
	Key  string // the name of the folder
	root *os.Root
	mu   sync.Mutex // one change of names at a time, so "is it free?" is still true a moment later
}

// Entry is one thing in a folder.
type Entry struct {
	Name string
	Path string
	Dir  bool
	Size int64
	Time time.Time
}

// Open opens the folder with the files.
func Open(base string) (*Disk, error) {
	top, err := os.OpenRoot(base)
	if err != nil {
		return nil, err
	}
	return &Disk{base: base, top: top, open: map[string]*Space{}}, nil
}

// Space opens the folder of a person, and makes it when it is not there. The key comes from the database, never from a request.
func (d *Disk) Space(key string) (*Space, error) {
	if _, err := Name(key); err != nil || key == "" {
		return nil, ErrName
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if s := d.open[key]; s != nil {
		return s, nil
	}
	if err := d.top.Mkdir(key, 0o755); err != nil && !errors.Is(err, fs.ErrExist) {
		return nil, err
	}
	// a link in the place of the folder would lead somewhere else
	if st, err := d.top.Lstat(key); err != nil {
		return nil, err
	} else if !st.IsDir() {
		return nil, ErrName
	}
	root, err := d.top.OpenRoot(key)
	if err != nil {
		return nil, err
	}
	for _, sub := range []string{"uploads", "versions", "trash", "sealed"} {
		if err := root.MkdirAll(Hidden+"/"+sub, 0o755); err != nil {
			root.Close()
			return nil, err
		}
	}
	s := &Space{Key: key, root: root}
	d.open[key] = s
	return s, nil
}

// Free is the room left on the disk.
func (d *Disk) Free() (free, total int64) {
	var st syscall.Statfs_t
	if syscall.Statfs(d.base, &st) != nil {
		return -1, -1
	}
	return int64(st.Bavail) * int64(st.Bsize), int64(st.Blocks) * int64(st.Bsize)
}

func or(p string) string {
	if p == "" {
		return "."
	}
	return p
}

// List is what is in a folder: folders first, then by name. Links are left out, Attic makes none.
func (s *Space) List(dir string) ([]Entry, error) {
	f, err := s.root.Open(or(dir))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []Entry
	for {
		batch, err := f.ReadDir(256)
		for _, e := range batch {
			if (dir == "" && strings.EqualFold(e.Name(), Hidden)) || (!e.IsDir() && !e.Type().IsRegular()) || checkName(e.Name()) != nil {
				continue
			}
			info, err := e.Info()
			if err != nil {
				continue // gone since
			}
			out = append(out, entry(dir, info))
		}
		if err != nil {
			if !errors.Is(err, io.EOF) {
				return nil, err
			}
			break
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Dir != out[j].Dir {
			return out[i].Dir
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out, nil
}

func entry(dir string, info fs.FileInfo) Entry {
	e := Entry{Name: info.Name(), Path: Join(dir, info.Name()), Dir: info.IsDir(), Time: info.ModTime()}
	if !e.Dir {
		e.Size = info.Size()
	}
	return e
}

// Stat looks at one thing. A link counts as not there.
func (s *Space) Stat(p string) (Entry, error) {
	if p == "" {
		return Entry{Dir: true}, nil
	}
	info, err := s.root.Lstat(p)
	if err != nil {
		return Entry{}, err
	}
	if !info.IsDir() && !info.Mode().IsRegular() {
		return Entry{}, fs.ErrNotExist
	}
	return entry(Dir(p), info), nil
}

// Read opens a file.
func (s *Space) Read(p string) (*os.File, Entry, error) {
	e, err := s.Stat(p)
	if err != nil {
		return nil, e, err
	}
	if e.Dir {
		return nil, e, ErrFolder
	}
	f, err := s.root.Open(p)
	return f, e, err
}

// Walk goes through everything below dir, without Attic's own folder. It goes on when a folder can't be read.
func (s *Space) Walk(dir string, each func(Entry) error) error {
	list, err := s.List(dir)
	if err != nil {
		return err
	}
	for _, e := range list {
		if err := each(e); err != nil {
			return err
		}
		if e.Dir {
			if err := s.Walk(e.Path, each); err != nil && !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, fs.ErrPermission) {
				return err
			}
		}
	}
	return nil
}

// Size is how much is in a folder, or the size of a file.
func (s *Space) Size(p string) (int64, error) {
	e, err := s.Stat(p)
	if err != nil || !e.Dir {
		return e.Size, err
	}
	var sum int64
	err = s.Walk(p, func(e Entry) error { sum += e.Size; return nil })
	return sum, err
}

func (s *Space) exists(p string) bool { _, err := s.root.Lstat(p); return err == nil }

// free finds a name nobody has: "plan.pdf", "plan (2).pdf", "plan (3).pdf"
func (s *Space) free(dir, name string) string {
	if !s.exists(Join(dir, name)) {
		return name
	}
	stem, ext := split(name)
	for i := 2; ; i++ {
		tail := fmt.Sprintf(" (%d)%s", i, ext)
		cut := stem
		for len(cut)+len(tail) > 255 { // a letter can be several bytes: take whole ones off
			r := []rune(cut)
			cut = string(r[:len(r)-1])
		}
		if n := cut + tail; !s.exists(Join(dir, n)) {
			return n
		}
	}
}

// Mkdir makes a folder in a folder that is there.
func (s *Space) Mkdir(dir, name string) (string, error) {
	name, err := Name(name)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p := Join(dir, name)
	if err := s.root.Mkdir(p, 0o755); errors.Is(err, fs.ErrExist) {
		return "", ErrExists
	} else if err != nil {
		return "", err
	}
	return p, nil
}

// Touch gives a file another time.
func (s *Space) Touch(p string, t time.Time) error {
	if e, err := s.Stat(p); err != nil {
		return err
	} else if e.Dir {
		return fs.ErrInvalid
	}
	return s.root.Chtimes(p, t, t)
}

// MkdirFree makes a folder that isn't there yet: with a number behind its name if need be.
func (s *Space) MkdirFree(dir, name string) (string, error) {
	name, err := Name(name)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p := Join(dir, s.free(dir, name))
	return p, s.root.Mkdir(p, 0o755)
}

// Folders makes all the folders of a path (for a folder that is uploaded as a whole).
func (s *Space) Folders(p string) error {
	if p == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.root.MkdirAll(p, 0o755)
}

// Move gives something another name or another place in the same space. keep: take a free name when there is one of that name.
func (s *Space) Move(from, dir, name string, keep bool) (string, error) {
	name, err := Name(name)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	e, err := s.Stat(from)
	if err != nil {
		return "", err
	}
	if from == "" || (e.Dir && Within(dir, from)) {
		return "", ErrInside
	}
	if d, err := s.Stat(dir); err != nil {
		return "", err
	} else if !d.Dir {
		return "", fs.ErrNotExist
	}
	to := Join(dir, name)
	if to == from {
		return to, nil
	}
	if s.exists(to) && !s.same(from, to) {
		if !keep {
			return "", ErrExists
		}
		to = Join(dir, s.free(dir, name))
	}
	return to, s.root.Rename(from, to)
}

// same: on a disk that doesn't tell "Plan" from "plan", the new name is the thing itself
func (s *Space) same(a, b string) bool {
	x, err1 := s.root.Lstat(a)
	y, err2 := s.root.Lstat(b)
	return err1 == nil && err2 == nil && strings.EqualFold(a, b) && os.SameFile(x, y)
}

// Copy puts a copy of a file or folder into a folder of this or another space, under a free name. It copies through a
// small buffer, however large the file is. room: called with what is coming, before it comes.
func (s *Space) Copy(from string, dst *Space, dir string, room func(int64) error) (string, error) {
	e, err := s.Stat(from)
	if err != nil {
		return "", err
	}
	if from == "" || (s == dst && e.Dir && Within(dir, from)) {
		return "", ErrInside
	}
	if d, err := dst.Stat(dir); err != nil {
		return "", err
	} else if !d.Dir {
		return "", fs.ErrNotExist
	}
	size, err := s.Size(from)
	if err != nil {
		return "", err
	}
	if err := room(size); err != nil {
		return "", err
	}
	// first into the hidden folder: half a copy is never seen
	tmp := Hidden + "/uploads/copy-" + newID()
	if err := s.copyTo(from, e, dst, tmp); err != nil {
		dst.root.RemoveAll(tmp)
		return "", err
	}
	dst.mu.Lock()
	defer dst.mu.Unlock()
	to := Join(dir, dst.free(dir, e.Name))
	if err := dst.root.Rename(tmp, to); err != nil {
		dst.root.RemoveAll(tmp)
		return "", err
	}
	return to, nil
}

func (s *Space) copyTo(from string, e Entry, dst *Space, to string) error {
	if e.Dir {
		if err := dst.root.Mkdir(to, 0o755); err != nil {
			return err
		}
		list, err := s.List(from)
		if err != nil {
			return err
		}
		for _, c := range list {
			if err := s.copyTo(c.Path, c, dst, Join(to, c.Name)); err != nil {
				return err
			}
		}
		return nil
	}
	in, err := s.root.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := dst.root.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err = io.Copy(out, in); err == nil {
		err = out.Sync()
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return dst.root.Chtimes(to, e.Time, e.Time)
}

// Has says whether there is a folder of that name.
func (d *Disk) Has(key string) bool { _, err := d.top.Lstat(key); return err == nil }

// Everything goes through all there is on the disk, for the backup: also the hidden folders (but not what is still being uploaded), and also
// names Attic itself wouldn't take. key is the folder of a person, or "." for what lies beside them. err: something couldn't be looked at.
func (d *Disk) Everything(each func(key string, e Entry, err error) error) error {
	return fs.WalkDir(d.top.FS(), ".", func(p string, x fs.DirEntry, err error) error {
		if p == "." {
			return err
		}
		key, rest, below := strings.Cut(p, "/")
		if !below {
			if x == nil || !x.IsDir() {
				key, rest = ".", p
			} else if err == nil {
				return nil
			}
		}
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil // gone since
			}
			return each(key, Entry{Path: rest}, err)
		}
		if rest == Hidden+"/uploads" {
			return fs.SkipDir
		}
		if !x.IsDir() && !x.Type().IsRegular() {
			return nil
		}
		info, err := x.Info()
		if err != nil {
			return nil
		}
		return each(key, entry(Dir(rest), info), nil)
	})
}

// Raw opens a file that Everything has found.
func (d *Disk) Raw(key, p string) (*os.File, error) { return d.top.Open(key + "/" + p) }

// There says whether it still is.
func (d *Disk) There(key, p string) bool { _, err := d.top.Lstat(key + "/" + p); return err == nil }
