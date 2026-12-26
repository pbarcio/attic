package disk

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"regexp"
	"strings"
	"syscall"
	"time"
)

// What Attic keeps in its hidden folder: uploads that are not done, old versions, the trash. Each has a random name; what
// it was is in the database.

func newID() string { b := make([]byte, 12); rand.Read(b); return hex.EncodeToString(b) }

var idShape = regexp.MustCompile(`^[0-9a-f]{24}$`)

// NewID makes a name for something in the hidden folder.
func NewID() string { return newID() }

func kept(kind, id string) (string, error) {
	if !idShape.MatchString(id) {
		return "", ErrName
	}
	return Hidden + "/" + kind + "/" + id, nil
}

// ErrOffset: a piece of an upload that doesn't go on where the last one ended.
var ErrOffset = errors.New("offset")

// UploadStart makes the empty file an upload is collected in.
func (s *Space) UploadStart(id string) error {
	p, err := kept("uploads", id)
	if err != nil {
		return err
	}
	f, err := s.root.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o666)
	if err != nil {
		return err
	}
	return f.Close()
}

// UploadOpen opens the file of an upload for writing at its end.
func (s *Space) UploadOpen(id string) (*os.File, error) {
	p, err := kept("uploads", id)
	if err != nil {
		return nil, err
	}
	return s.root.OpenFile(p, os.O_WRONLY|os.O_APPEND, 0)
}

// UploadTrim cuts off what is after at: the server was stopped in the middle of a piece, and nobody has checked that part.
func (s *Space) UploadTrim(id string, at int64) error {
	p, err := kept("uploads", id)
	if err != nil {
		return err
	}
	f, err := s.root.OpenFile(p, os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	if st, err := f.Stat(); err != nil || st.Size() <= at {
		return err
	}
	return f.Truncate(at)
}

// UploadAt is how long the file of an upload is.
func (s *Space) UploadAt(id string) (int64, error) {
	p, err := kept("uploads", id)
	if err != nil {
		return 0, err
	}
	st, err := s.root.Lstat(p)
	if err != nil {
		return 0, err
	}
	return st.Size(), nil
}

// UploadWrite adds a piece at the end. check is called when all of it is there; if it isn't as it should be, or the
// connection broke, the file is as long as before and the piece can come again.
func (s *Space) UploadWrite(id string, at, max int64, r io.Reader, check func() error) (int64, error) {
	p, err := kept("uploads", id)
	if err != nil {
		return 0, err
	}
	f, err := s.root.OpenFile(p, os.O_WRONLY, 0)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return 0, err
	}
	if st.Size() != at {
		return st.Size(), ErrOffset
	}
	if _, err := f.Seek(at, io.SeekStart); err != nil {
		return at, err
	}
	n, err := io.Copy(f, io.LimitReader(r, max-at+1))
	if err == nil && at+n > max {
		err = fs.ErrInvalid // more than was announced
	}
	if err == nil {
		err = check()
	}
	if err == nil {
		err = f.Sync() // what we say we have, we have, also after a power cut. And the end of a large file isn't a long wait
	}
	if err != nil {
		if terr := f.Truncate(at); terr != nil {
			return at, terr
		}
		return at, err
	}
	return at + n, nil
}

// How something new gets along with something of the same name.
const (
	KeepBoth = "both"    // the new one gets a free name
	Replace  = "replace" // the old one becomes a version
	Ask      = "ask"     // neither: say so
	Quietly  = "quietly" // the old one is gone: for a page that is saved every few seconds while somebody writes
)

// Finish puts an upload that is complete into its place. It returns the path, and the id of the version the old file became ("" if there was none).
func (s *Space) Finish(id, dir, name, how string, mtime time.Time) (string, string, error) {
	p, err := kept("uploads", id)
	if err != nil {
		return "", "", err
	}
	// all of it is on the disk before the old one goes
	f, err := s.root.OpenFile(p, os.O_WRONLY, 0)
	if err != nil {
		return "", "", err
	}
	err = f.Sync()
	f.Close()
	if err != nil {
		return "", "", err
	}
	if !mtime.IsZero() {
		if err := s.root.Chtimes(p, mtime, mtime); err != nil {
			return "", "", err
		}
	}
	return s.place(p, dir, name, how)
}

func (s *Space) place(from, dir, name, how string) (string, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.root.MkdirAll(or(dir), 0o777); err != nil {
		return "", "", err
	}
	to, version := Join(dir, name), ""
	if old, err := s.root.Lstat(to); err == nil {
		switch {
		case how == KeepBoth, how != Ask && !old.Mode().IsRegular():
			to = Join(dir, s.free(dir, name))
		case how == Replace:
			version = newID()
			v, _ := kept("versions", version)
			if err := s.root.Rename(to, v); err != nil {
				return "", "", err
			}
		case how == Quietly:
		default:
			return "", "", ErrExists
		}
	}
	if err := s.root.Rename(from, to); err != nil {
		if version != "" { // put the old one back
			v, _ := kept("versions", version)
			s.root.Rename(v, to)
		}
		return "", "", err
	}
	return to, version, nil
}

// Write puts a small file into its place, all of it or nothing: the one that is there stays until the new one is on the disk.
func (s *Space) Write(dir, name string, data []byte, how string, mtime time.Time) (string, string, error) {
	name, err := Name(name)
	if err != nil {
		return "", "", err
	}
	id := newID()
	p, _ := kept("uploads", id)
	f, err := s.root.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o666)
	if err != nil {
		return "", "", err
	}
	_, err = f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	var to, version string
	if err == nil {
		to, version, err = s.Finish(id, dir, name, how, mtime)
	}
	if err != nil {
		s.drop("uploads", id)
	}
	return to, version, err
}

// Prune removes a folder if it is empty.
func (s *Space) Prune(dir string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, err := s.Stat(dir)
	return dir != "" && err == nil && e.Dir && s.root.Remove(dir) == nil // the system refuses when there is something in it
}

// UploadDrop forgets an upload.
func (s *Space) UploadDrop(id string) error { return s.drop("uploads", id) }

func (s *Space) drop(kind, id string) error {
	p, err := kept(kind, id)
	if err != nil {
		return err
	}
	for n := 0; ; n++ {
		err := removeAll(s.root, p)
		if err == nil || errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if !errors.Is(err, syscall.ENOTEMPTY) {
			return err
		}
		// Somebody is still reading a file in there. On Unraid (FUSE), and over NFS, such a file stays under another name until it is
		// closed, and its folder can't go. It is out of the way at once, and Sweep takes the rest when nobody has it open any more.
		if n == 3 {
			return s.root.Rename(p, Hidden+"/uploads/"+newID())
		}
		time.Sleep(50 * time.Millisecond)
	}
}

var removeAll = (*os.Root).RemoveAll // a test has it fail

// VersionRead opens an old version.
func (s *Space) VersionRead(id string) (*os.File, error) {
	p, err := kept("versions", id)
	if err != nil {
		return nil, err
	}
	return s.root.Open(p)
}

// VersionRestore puts an old version back. What is there now becomes a version itself, so nothing is lost.
func (s *Space) VersionRestore(id, at string) (string, string, error) {
	p, err := kept("versions", id)
	if err != nil {
		return "", "", err
	}
	if _, err := s.root.Lstat(p); err != nil {
		return "", "", err
	}
	name := at
	if d := Dir(at); d != "" {
		name = at[len(d)+1:]
	}
	return s.place(p, Dir(at), name, Replace)
}

// VersionDrop deletes an old version for good.
func (s *Space) VersionDrop(id string) error { return s.drop("versions", id) }

// Trash moves something into the trash.
func (s *Space) Trash(p string) (string, Entry, error) {
	if p == "" {
		return "", Entry{}, ErrInside
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	e, err := s.Stat(p)
	if err != nil {
		return "", e, err
	}
	id := newID()
	to, _ := kept("trash", id)
	return id, e, s.root.Rename(p, to)
}

// Untrash puts something back where it was, under a free name if that one is taken, with the folders it needs.
func (s *Space) Untrash(id, at string) (string, error) {
	p, err := kept("trash", id)
	if err != nil {
		return "", err
	}
	if _, err := s.root.Lstat(p); err != nil {
		return "", err
	}
	dir, name := Dir(at), at
	if dir != "" {
		name = at[len(dir)+1:]
	}
	to, _, err := s.place(p, dir, name, KeepBoth)
	return to, err
}

// TrashDrop deletes something in the trash for good.
func (s *Space) TrashDrop(id string) error { return s.drop("trash", id) }

// Seal keeps an upload that is complete where only a share link finds it: it is encrypted, so in a folder it would be of no use to anybody.
func (s *Space) Seal(id string) error {
	from, err := kept("uploads", id)
	if err != nil {
		return err
	}
	to, _ := kept("sealed", id)
	return s.root.Rename(from, to)
}

// SealedRead opens it, and SealedDrop deletes it.
func (s *Space) SealedRead(id string) (*os.File, error) {
	p, err := kept("sealed", id)
	if err != nil {
		return nil, err
	}
	return s.root.Open(p)
}
func (s *Space) SealedDrop(id string) error { return s.drop("sealed", id) }

// Leftovers are the names in one of the hidden folders, to find what the database knows nothing about.
func (s *Space) Leftovers(kind string) ([]Entry, error) {
	f, err := s.root.Open(Hidden + "/" + kind)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	list, err := f.ReadDir(-1)
	var out []Entry
	for _, e := range list {
		if info, err := e.Info(); err == nil {
			out = append(out, entry("", info))
		}
	}
	return out, err
}

// Adopt takes such a thing into the trash, where its person sees it. Nobody knows what it was called; size and head (how it begins) are all there is to tell.
func (s *Space) Adopt(kind, id string) (e Entry, size int64, head []byte, err error) {
	from, err := kept(kind, id)
	if err != nil {
		return e, 0, nil, err
	}
	if e, err = s.Stat(from); err != nil {
		return e, 0, nil, err
	}
	if size, err = s.Size(from); err != nil {
		return e, 0, nil, err
	}
	if !e.Dir {
		f, _, err := s.Read(from)
		if err != nil {
			return e, 0, nil, err
		}
		head = make([]byte, 512)
		n, _ := io.ReadFull(f, head)
		head = head[:n]
		f.Close()
	}
	if kind == "trash" {
		return e, size, head, nil
	}
	to, _ := kept("trash", id)
	if s.exists(to) {
		return e, 0, nil, fs.ErrExist
	}
	return e, size, head, s.root.Rename(from, to)
}

// Sweep deletes what is left of an upload or of a copy that broke off.
func (s *Space) Sweep(name string) error {
	if !idShape.MatchString(strings.TrimPrefix(name, "copy-")) {
		return ErrName
	}
	return s.root.RemoveAll(Hidden + "/uploads/" + name)
}

// Erase deletes the whole folder of a guest of the demo, for good. mark is how the names of guests begin: anybody else's folder is refused.
func (d *Disk) Erase(key, mark string) error {
	if _, err := Name(key); err != nil || mark == "" || !(strings.HasPrefix(key, mark) || strings.HasPrefix(key, "Shared-"+mark)) {
		return ErrName
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if s := d.open[key]; s != nil {
		s.root.Close()
		delete(d.open, key)
	}
	return d.top.RemoveAll(key)
}
