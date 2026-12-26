package app

import (
	"archive/zip"
	"compress/flate"
	"context"
	"errors"
	"io"
	"io/fs"
	"path"
	"strings"
	"sync/atomic"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"

	"github.com/pbarcio/attic/internal/disk"
)

// Unpacking ZIP files: one somebody has here, or the parts of an export of Google Drive, Dropbox or iCloud Drive. What is in
// a ZIP is somebody else's word, all of it: the names, the sizes and how many there are.

const (
	zipListMax = 24 << 20 // the list of what is in it; about 200,000 names
	zipMost    = 200000
	zipGrows   = 200 // more than that many times its size (and more than a gigabyte): nobody packs their files like that
)

// listOnly lets a ZIP be read while its list is looked at, but not without end: a made-up list would fill the memory.
type listOnly struct {
	io.ReaderAt
	left atomic.Int64
	open atomic.Bool
}

func (l *listOnly) ReadAt(b []byte, at int64) (int, error) {
	if !l.open.Load() && l.left.Add(-int64(len(b))) < 0 {
		return 0, no(413, "big")
	}
	return l.ReaderAt.ReadAt(b, at)
}

type packed struct {
	*zip.Reader
	io.Closer
}

func openZip(s *disk.Space, p string) (*packed, error) {
	f, e, err := s.Read(p)
	if err != nil {
		return nil, err
	}
	l := &listOnly{ReaderAt: f}
	l.left.Store(zipListMax)
	z, err := zip.NewReader(l, e.Size)
	l.open.Store(true)
	if err == nil && len(z.File) > zipMost {
		err = no(413, "big")
	}
	if err != nil {
		f.Close()
		var said fail
		if !errors.As(err, &said) {
			err = no(400, "nozip")
		}
		return nil, err
	}
	return &packed{z, f}, nil
}

// zipName is the path of something in a ZIP, checked; "" if it is nothing for here.
func zipName(f *zip.File) string {
	n := f.Name
	if f.NonUTF8 || !utf8.ValidString(n) {
		if s, err := charmap.CodePage437.NewDecoder().String(n); err == nil && !utf8.ValidString(n) {
			n = s
		}
	}
	if !strings.Contains(n, "/") {
		n = strings.ReplaceAll(n, `\`, "/") // some programs on Windows
	}
	n = strings.Trim(n, "/")
	if n == "" || !fs.ValidPath(n) {
		return ""
	}
	if n, err := disk.Clean(n); err == nil {
		return n
	}
	return ""
}

// zipJunk is what a Mac and Windows put in and nobody misses.
func zipJunk(n string) bool {
	base := path.Base(n)
	return n == "__MACOSX" || strings.HasPrefix(n, "__MACOSX/") || base == ".DS_Store" || base == "Thumbs.db" || base == "desktop.ini" || n == "Takeout/archive_browser.html"
}

func (c *call) unpack() error {
	var q struct {
		Items []place
		To    *place // a folder that is there; without it one is made beside the ZIP
		Drop  bool   // the ZIP goes into the trash afterwards
	}
	if err := c.read(&q); err != nil {
		return err
	}
	if len(q.Items) == 0 || len(q.Items) > 200 || (q.To == nil && len(q.Items) != 1) {
		return no(400, "question")
	}
	type one struct {
		s *disk.Space
		p string
	}
	var zips []one
	for _, i := range q.Items {
		find := c.where
		if q.To != nil && !q.Drop {
			find = c.look
		}
		s, p, err := find(i.Space, i.Path)
		if err != nil {
			return err
		}
		if e, err := s.Stat(p); err != nil {
			return err
		} else if e.Dir {
			return no(400, "nozip")
		}
		zips = append(zips, one{s, p})
	}
	to, dir, space := zips[0].s, disk.Dir(zips[0].p), q.Items[0].Space
	stem := strings.TrimSuffix(path.Base(zips[0].p), path.Ext(zips[0].p))
	if q.To != nil {
		var err error
		if to, dir, err = c.where(q.To.Space, q.To.Path); err != nil {
			return err
		}
		if e, err := to.Stat(dir); err != nil {
			return err
		} else if !e.Dir {
			return no(404, "gone")
		}
		space, stem = q.To.Space, path.Base(dir)
	}
	return c.background(&job{What: "unpack", Title: stem, Space: space, Path: c.as(space, dir)}, func(ctx context.Context, j *job) error {
		// first what is in all of them together
		tops := [2]map[string]bool{{}, {}} // the folders on top, and those one level below
		flat := [2]bool{}                  // whether there are files beside them
		var size, small int64
		files := 0
		for _, one := range zips {
			z, err := openZip(one.s, one.p)
			if err != nil {
				return err
			}
			if e, err := one.s.Stat(one.p); err == nil {
				small += e.Size
			}
			for _, f := range z.File {
				n := zipName(f)
				if n == "" || zipJunk(n) {
					continue
				}
				if f.Flags&1 != 0 {
					z.Close()
					return no(409, "locked")
				}
				parts := strings.SplitN(n, "/", 3)
				for i := range tops {
					if len(parts) > i+1 || (len(parts) == i+1 && f.Mode().IsDir()) {
						tops[i][parts[i]] = true
					} else if len(parts) == i+1 {
						flat[i] = true
					}
				}
				if f.Mode().IsRegular() {
					if f.UncompressedSize64 <= 1<<50 {
						size += int64(f.UncompressedSize64)
					}
					if f.UncompressedSize64 > 1<<50 || size > 1<<50 { // looked at each time: very many of them would be more than a number can hold
						z.Close()
						return no(409, "bomb")
					}
					files++
				}
			}
			z.Close()
			if size > 1<<30 && size/zipGrows > small {
				return no(409, "bomb")
			}
		}
		// Takeout/Drive/… : folders with nothing beside them that say nothing
		var strip string
		for i := range tops {
			if flat[i] || len(tops[i]) != 1 {
				break
			}
			for name := range tops[i] {
				if q.To == nil && name != stem {
					i = len(tops)
				} else {
					strip = disk.Join(strip, name)
				}
			}
			if q.To == nil || i == len(tops) {
				break
			}
		}
		j.change(func() { j.Size, j.Of = size, files })
		if err := c.a.room(c.p, to, size); err != nil {
			return err
		}
		into := dir
		if q.To == nil {
			var err error
			if into, err = to.MkdirFree(dir, stem); err != nil {
				return err
			}
			if err := c.a.placed(to, into); err != nil {
				return err
			}
		}
		c.note("unpack", to.Key, into, path.Base(zips[0].p))
		for _, one := range zips {
			left := 0
			if err := func() error {
				z, err := openZip(one.s, one.p)
				if err != nil {
					return err
				}
				defer z.Close()
				for _, f := range z.File {
					if err := ctx.Err(); err != nil {
						return err
					}
					ok, err := c.unpackOne(ctx, j, f, to, into, strip)
					if err != nil {
						return err
					}
					if !ok {
						left++
						j.change(func() { j.Left++ })
					}
				}
				return nil
			}(); err != nil {
				return err
			}
			if q.Drop && left == 0 {
				if _, err := c.throwAway(one.s, one.p); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// unpackOne takes one thing out. false: it can't be taken out, and the others can.
func (c *call) unpackOne(ctx context.Context, j *job, f *zip.File, to *disk.Space, into, strip string) (bool, error) {
	n := zipName(f)
	if n == "" {
		return strings.Trim(f.Name, "/") == "", nil // (Dropbox packs a folder without a name)
	}
	if zipJunk(n) {
		return true, nil
	}
	if strip != "" {
		if n == strip || !strings.HasPrefix(n, strip+"/") {
			return true, nil // one of the folders that are left out
		}
		n = n[len(strip)+1:]
	}
	at := disk.Join(into, n)
	if at, err := disk.Clean(at); err != nil || at == "" {
		return false, nil
	}
	switch m := f.Mode(); {
	case m.IsDir():
		if err := to.Folders(at); err != nil {
			return false, nil // there is a file of that name
		}
		return true, c.a.placed(to, at)
	case !m.IsRegular(): // a link leads who knows where
		return false, nil
	}
	name, err := disk.Name(path.Base(at))
	if err != nil {
		return false, nil
	}
	size := int64(f.UncompressedSize64)
	_, err = c.a.bring(ctx, c.p, to, coming{dir: disk.Dir(at), name: name, size: size, time: f.Modified, open: func(int64) (io.ReadCloser, error) { return f.Open() }}, j)
	var bad flate.CorruptInputError
	switch {
	case errors.Is(err, zip.ErrChecksum), errors.Is(err, zip.ErrFormat), errors.Is(err, zip.ErrAlgorithm), errors.Is(err, io.ErrUnexpectedEOF), errors.As(err, &bad), errors.Is(err, fs.ErrExist):
		j.change(func() { j.Size -= size })
		return false, nil
	case err != nil:
		return false, err
	}
	j.change(func() { j.Files++ })
	return true, nil
}
