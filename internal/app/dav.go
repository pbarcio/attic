package app

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/webdav"

	"github.com/pbarcio/attic/internal/disk"
)

// WebDAV, so that the Finder, the Explorer and other programs can open Attic like a disk. Only with a key (as the password),
// never with the cookie of a browser. What is overwritten stays as a version, and what is deleted goes into the trash.

const davAt = "/dav"

// the names of the two folders on top; the same words as on the website
var davTops = []struct{ name, space string }{{"My files", "mine"}, {"Shared", "shared"}}

type davs struct {
	mu    sync.Mutex
	locks map[string]webdav.LockSystem
	junk  map[string]*junk
}

// junk is what a Mac writes beside every file ("._name", ".DS_Store"). The Finder wants to find it again and nobody else ever
// does, so it is kept in the memory for a while and never gets among the files.
type junk struct {
	data []byte
	time time.Time
}

const (
	junkMax  = 64 << 10
	junkMost = 200
)

func isJunk(name string) bool {
	b := path.Base(name)
	return strings.HasPrefix(b, "._") || b == ".DS_Store" || b == "Thumbs.db" || b == "desktop.ini" || strings.HasPrefix(b, ".Spotlight-") || b == ".Trashes" || b == ".fseventsd" || b == ".TemporaryItems" || b == ".metadata_never_index" || b == ".localized" || b == ".hidden"
}

func (c *call) dav() error {
	c.done = true
	h := c.w.Header()
	h.Set("Content-Security-Policy", filePolicy)
	d := &davFS{c: c, who: strconv.FormatInt(c.p.ID, 10)}
	if c.s.Space != "" {
		d.who += "/" + strconv.FormatInt(c.s.ID, 10)
	}
	name := path.Clean("/" + strings.TrimPrefix(c.r.URL.Path, davAt))
	switch c.r.Method {
	case "GET", "HEAD":
		return d.get(name)
	case "PROPFIND":
		if v := c.r.Header.Get("Depth"); v != "0" && v != "1" { // everything at once would be the whole house in one answer
			h.Set("Content-Type", "application/xml; charset=utf-8")
			c.w.WriteHeader(403)
			io.WriteString(c.w, `<?xml version="1.0" encoding="utf-8"?><D:error xmlns:D="DAV:"><D:propfind-finite-depth/></D:error>`)
			return nil
		}
	case "LOCK": // however long somebody asks for: a program that is still there asks again
		c.r.Header.Set("Timeout", "Second-600")
	}
	d.body = &counted{r: c.r.Body}
	c.r.Body = d.body
	hand := webdav.Handler{Prefix: davAt, FileSystem: d, LockSystem: c.a.davLocks(d.who), Logger: func(r *http.Request, err error) {
		if err != nil && d.err == nil && !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, fs.ErrExist) && !errors.Is(err, webdav.ErrLocked) && !errors.Is(err, webdav.ErrConfirmationFailed) {
			c.a.log.Printf("%s %s: %v", r.Method, r.URL.Path, err)
		}
	}}
	hand.ServeHTTP(&davAnswer{ResponseWriter: c.w, d: d}, c.r)
	return nil
}

func (a *App) davLocks(who string) webdav.LockSystem {
	a.davs.mu.Lock()
	defer a.davs.mu.Unlock()
	l := a.davs.locks[who]
	if l == nil {
		l = webdav.NewMemLS()
		a.davs.locks[who] = l
	}
	return l
}

// davAnswer says what went wrong in better words than the library, which knows only one.
type davAnswer struct {
	http.ResponseWriter
	d *davFS
}

func (w *davAnswer) WriteHeader(status int) {
	if err := w.d.err; err != nil && status >= 400 {
		status = w.d.c.a.asFail(w.d.c.r, err).Status
	}
	w.ResponseWriter.WriteHeader(status)
}

type counted struct {
	r   io.ReadCloser
	n   int64
	end bool
}

func (b *counted) Read(p []byte) (int, error) {
	n, err := b.r.Read(p)
	b.n += int64(n)
	b.end = b.end || err == io.EOF
	return n, err
}
func (b *counted) Close() error { return b.r.Close() }

// ---- Attic's files, as the library wants to see them

type davFS struct {
	c    *call
	who  string
	body *counted
	err  error // what really went wrong

	around []davOther // what others share, once it was asked for
}

func (d *davFS) said(err error) error {
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		d.err = err
	}
	return err
}

// at finds a place. top: it is above the two folders, and there is nothing else.
func (d *davFS) at(name string) (s *disk.Space, p string, top bool, err error) {
	name = strings.Trim(path.Clean("/"+name), "/")
	if in := d.c.s; in.Space != "" { // a key for one folder sees that folder and nothing around it
		if p, err = disk.Clean(name); err != nil {
			return nil, "", false, fs.ErrNotExist
		}
		if p != "" {
			p = disk.Join(in.Dir, p)
		} else {
			p = in.Dir
		}
		space, at := d.c.named(in.Space, p)
		if space == "" { // it was in something nobody shares with them any more
			return nil, "", false, fs.ErrNotExist
		}
		s, p, err = d.c.look(space, at)
		return s, p, false, err
	}
	if name == "" {
		return nil, "", true, nil
	}
	head, rest, _ := strings.Cut(name, "/")
	for _, t := range davTops {
		if t.name == head {
			space := t.space
			if first, more, _ := strings.Cut(rest, "/"); space == "shared" {
				for _, x := range d.others() {
					if x.name == first {
						space, rest = x.g.name(), x.g.out(disk.Join(x.Path, more))
						if more == "" {
							rest = x.g.out(x.Path)
						}
					}
				}
			}
			s, p, err = d.c.look(space, rest)
			if err != nil {
				err = errors.Join(fs.ErrNotExist, err)
			}
			return s, p, false, err
		}
	}
	return nil, "", false, fs.ErrNotExist
}

// free is a place that may be changed: not one of the folders everything hangs on.
func (d *davFS) free(name string) (*disk.Space, string, error) {
	s, p, top, err := d.at(name)
	if err != nil {
		return nil, "", err
	}
	if top || p == "" {
		return nil, "", d.said(no(403, "scope"))
	}
	if !d.c.mayChange(s.Key, p) {
		return nil, "", d.said(no(403, "looks"))
	}
	return s, p, d.said(d.c.loose(s.Key, p))
}

// davOther is something another person shares. It is found under Shared, with their name behind its own: "House (Kim)".
type davOther struct {
	disk.Entry
	g    *circle
	name string
}

func (d *davFS) others() []davOther {
	if d.around == nil {
		d.around = []davOther{}
		s, err := d.c.space("shared")
		if err != nil {
			return nil
		}
		used := map[string]bool{}
		for i := range d.c.circles() {
			g := &d.c.around[i]
			for _, e := range d.c.shownRoots(g) {
				stem, ext := e.Name, ""
				if !e.Dir {
					ext = path.Ext(e.Name)
					stem = strings.TrimSuffix(e.Name, ext)
				}
				name := stem + " (" + strings.NewReplacer("/", "-", `\`, "-").Replace(g.by) + ")"
				if _, err := s.Stat(name + ext); err == nil || used[name+ext] {
					name += " " + strconv.FormatInt(g.id, 10)
				}
				used[name+ext] = true
				d.around = append(d.around, davOther{e, g, name + ext})
			}
		}
	}
	return d.around
}

type davInfo struct {
	disk.Entry
	name string
}

func (i davInfo) Name() string       { return i.name }
func (i davInfo) Size() int64        { return i.Entry.Size }
func (i davInfo) ModTime() time.Time { return i.Time }
func (i davInfo) IsDir() bool        { return i.Dir }
func (i davInfo) Sys() any           { return nil }
func (i davInfo) Mode() fs.FileMode {
	if i.Dir {
		return fs.ModeDir | 0o755
	}
	return 0o644
}

// The library would open every file of a folder to find these out.
func (i davInfo) ContentType(context.Context) (string, error) {
	if t := mime.TypeByExtension(path.Ext(i.name)); t != "" {
		return t, nil
	}
	return "application/octet-stream", nil
}
func (i davInfo) ETag(context.Context) (string, error) { return tag(i.Entry, 0), nil }

func (d *davFS) Stat(_ context.Context, name string) (os.FileInfo, error) {
	if isJunk(name) {
		if j := d.junk(name); j != nil {
			return davInfo{disk.Entry{Size: int64(len(j.data)), Time: j.time}, path.Base(name)}, nil
		}
		return nil, fs.ErrNotExist
	}
	s, p, top, err := d.at(name)
	if err != nil {
		return nil, err
	}
	if top {
		return davInfo{disk.Entry{Dir: true}, "/"}, nil
	}
	e, err := s.Stat(p)
	if err != nil {
		return nil, err
	}
	return davInfo{e, path.Base(path.Clean("/" + name))}, nil
}

func (d *davFS) Mkdir(_ context.Context, name string, _ os.FileMode) error {
	if isJunk(name) {
		return d.said(no(403, "name"))
	}
	s, p, err := d.free(name)
	if err != nil {
		return err
	}
	if e, err := s.Stat(disk.Dir(p)); err != nil || !e.Dir {
		return fs.ErrNotExist
	}
	to, err := s.Mkdir(disk.Dir(p), path.Base(p))
	if errors.Is(err, disk.ErrExists) {
		return fs.ErrExist
	} else if err != nil {
		return d.said(err)
	}
	d.c.note("folder", s.Key, to, "")
	return d.said(d.c.a.placed(s, to))
}

func (d *davFS) RemoveAll(_ context.Context, name string) error {
	if isJunk(name) {
		d.junkPut(name, nil)
		return nil
	}
	s, p, err := d.free(name)
	if err != nil {
		return err
	}
	e, err := s.Stat(p)
	if err != nil {
		return err
	}
	id, err := d.c.throwAway(s, p)
	if err != nil {
		return d.said(err)
	}
	if !e.Dir && e.Size == 0 { // the empty file some programs make first
		if err := s.TrashDrop(id); err != nil {
			return d.said(err)
		}
		_, err := d.c.a.db.Exec("DELETE FROM trash WHERE id = ?", id)
		return d.said(err)
	}
	d.c.note("trash", s.Key, p, "")
	return nil
}

func (d *davFS) Rename(_ context.Context, from, to string) error {
	if isJunk(from) || isJunk(to) {
		if j := d.junk(from); j != nil && isJunk(to) {
			d.junkPut(to, j.data)
		}
		d.junkPut(from, nil)
		return nil
	}
	s, p, err := d.free(from)
	if err != nil {
		return err
	}
	t, q, err := d.free(to)
	if err != nil {
		return err
	}
	var at string
	if s == t {
		at, err = d.c.a.move(s, p, disk.Dir(q), path.Base(q), false)
	} else {
		at, err = d.c.across(s, p, t, disk.Dir(q), path.Base(q))
	}
	if err != nil {
		return d.said(err)
	}
	_, was := d.c.named(s.Key, p)
	d.c.note("move", t.Key, at, was)
	return nil
}

func (d *davFS) OpenFile(_ context.Context, name string, flag int, _ os.FileMode) (webdav.File, error) {
	if isJunk(name) {
		if flag&os.O_CREATE != 0 {
			return &davJunk{d: d, name: name, new: true}, nil
		}
		if j := d.junk(name); j != nil {
			return &davJunk{d: d, name: name, r: bytes.NewReader(j.data)}, nil
		}
		return nil, fs.ErrNotExist
	}
	if flag&os.O_CREATE == 0 {
		i, err := d.Stat(context.Background(), name)
		if err != nil {
			return nil, err
		}
		s, p, top, err := d.at(name)
		return &davFile{d: d, s: s, p: p, top: top, info: i.(davInfo)}, err
	}
	s, p, err := d.free(name)
	if err != nil {
		return nil, err
	}
	if e, err := s.Stat(p); err == nil && e.Dir {
		return nil, d.said(no(409, "folder"))
	}
	size := int64(-1)
	if d.c.r.Method == "PUT" {
		size = d.c.r.ContentLength
		if n, err := strconv.ParseInt(d.c.r.Header.Get("X-Expected-Entity-Length"), 10, 64); err == nil && size < 0 { // the Finder
			size = n
		}
	}
	in, err := d.c.incoming(s, disk.Dir(p), path.Base(p), size)
	if err != nil {
		return nil, d.said(err)
	}
	return &davNew{d: d, in: in}, nil
}

func (d *davFS) get(name string) error {
	if isJunk(name) {
		j := d.junk(name)
		if j == nil {
			d.c.done = false
			return no(404, "gone")
		}
		sendHeaders(d.c.w.Header(), path.Base(name), true, false)
		http.ServeContent(d.c.w, d.c.r, "", j.time, bytes.NewReader(j.data))
		return nil
	}
	s, p, top, err := d.at(name)
	if err != nil {
		d.c.done = false
		return err
	}
	if top || p == d.c.s.Dir {
		d.c.w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		d.c.w.WriteHeader(200)
		io.WriteString(d.c.w, "This address is for programs that open Attic like a disk (WebDAV).\n")
		return nil
	}
	f, e, err := s.Read(p)
	if err != nil {
		d.c.done = false
		if errors.Is(err, fs.ErrInvalid) {
			return no(405, "folder")
		}
		return err
	}
	defer f.Close()
	sendHeaders(d.c.w.Header(), e.Name, true, false) // a download, whatever it is: nothing in here may run as this website
	d.c.w.Header().Set("ETag", tag(e, 0))
	http.ServeContent(d.c.w, d.c.r, "", e.Time, f)
	return nil
}

// davFile is something that is there already. The file itself is only opened when somebody reads it.
type davFile struct {
	d    *davFS
	s    *disk.Space
	p    string
	top  bool
	info davInfo
	f    *os.File
	list []fs.FileInfo
	read bool
}

func (f *davFile) Stat() (os.FileInfo, error) { return f.info, nil }
func (f *davFile) Close() error {
	if f.f != nil {
		return f.f.Close()
	}
	return nil
}
func (f *davFile) open() (err error) {
	if f.f == nil {
		f.f, _, err = f.s.Read(f.p)
	}
	return f.d.said(err)
}
func (f *davFile) Read(b []byte) (int, error) {
	if err := f.open(); err != nil {
		return 0, err
	}
	n, err := f.f.Read(b)
	if err != nil && err != io.EOF {
		f.d.said(err)
	}
	return n, err
}
func (f *davFile) Seek(to int64, from int) (int64, error) {
	if err := f.open(); err != nil {
		return 0, err
	}
	return f.f.Seek(to, from)
}
func (f *davFile) Write([]byte) (int, error) { return 0, fs.ErrPermission }

func (f *davFile) Readdir(n int) ([]fs.FileInfo, error) {
	if !f.read {
		f.read = true
		if f.top {
			for _, t := range davTops {
				f.list = append(f.list, davInfo{disk.Entry{Dir: true}, t.name})
			}
		} else {
			list, err := f.s.List(f.p)
			if err != nil {
				return nil, err
			}
			for _, e := range list {
				f.list = append(f.list, davInfo{e, e.Name})
			}
			if f.p == "" && isShared(f.s.Key) && f.d.c.s.Space == "" {
				for _, x := range f.d.others() {
					f.list = append(f.list, davInfo{x.Entry, x.name})
				}
			}
		}
	}
	out := f.list
	if n > 0 {
		if len(out) == 0 {
			return nil, io.EOF
		}
		out = out[:min(n, len(out))]
	}
	f.list = f.list[len(out):]
	return out, nil
}

// DeadProps has the room that is left, which a program asks for before it copies something.
func (f *davFile) DeadProps() (map[xml.Name]webdav.Property, error) {
	if !f.info.Dir {
		return nil, nil
	}
	c := f.d.c
	whose := c.p
	if f.s != nil {
		var err error
		if whose, err = c.a.payer(c.p, f.s.Key); err != nil {
			return nil, err
		}
	}
	used, err := c.a.used(whose.Slug)
	if err != nil {
		return nil, err
	}
	left, _ := c.a.disk.Free()
	left = max(left-spare, 0)
	if whose.Quota > 0 && (f.s == nil || f.s.Key != Shared) {
		left = min(left, max(whose.Quota-used, 0))
	}
	out := map[xml.Name]webdav.Property{}
	for name, n := range map[string]int64{"quota-available-bytes": left, "quota-used-bytes": used} {
		x := xml.Name{Space: "DAV:", Local: name}
		out[x] = webdav.Property{XMLName: x, InnerXML: []byte(strconv.FormatInt(n, 10))}
	}
	return out, nil
}

// Patch: Windows and some others set the time of a file this way. Everything else isn't kept, and they are told.
func (f *davFile) Patch(list []webdav.Proppatch) ([]webdav.Propstat, error) {
	yes, not := webdav.Propstat{Status: 200}, webdav.Propstat{Status: 403}
	for _, l := range list {
		for _, p := range l.Props {
			if p.XMLName.Space == "urn:schemas-microsoft-com:" && strings.HasPrefix(p.XMLName.Local, "Win32") && f.s != nil {
				if t, err := http.ParseTime(string(p.InnerXML)); err == nil && p.XMLName.Local == "Win32LastModifiedTime" && !f.info.Dir {
					if err := f.s.Touch(f.p, t); err != nil {
						return nil, err
					}
					if err := f.d.c.a.placed(f.s, f.p); err != nil {
						return nil, err
					}
				}
				yes.Props = append(yes.Props, p)
			} else {
				not.Props = append(not.Props, p)
			}
		}
	}
	var out []webdav.Propstat
	for _, s := range []webdav.Propstat{yes, not} {
		if len(s.Props) > 0 {
			out = append(out, s)
		}
	}
	return out, nil
}

// davNew is a file that is being written. It gets into its place when it is closed, if all of it has come.
type davNew struct {
	d  *davFS
	in *incoming
}

func (f *davNew) Write(b []byte) (int, error) { n, err := f.in.Write(b); return n, f.d.said(err) }
func (f *davNew) Read([]byte) (int, error)    { return 0, fs.ErrPermission }
func (f *davNew) Seek(int64, int) (int64, error) {
	return 0, fs.ErrPermission
}
func (f *davNew) Readdir(int) ([]fs.FileInfo, error) { return nil, fs.ErrInvalid }
func (f *davNew) Stat() (os.FileInfo, error) {
	if f.in == nil {
		return nil, fs.ErrClosed
	}
	return &davLater{f, f.in.at}, nil
}

func (f *davNew) Close() error {
	r, said := f.d.c.r, f.d.err
	if said == nil && r.Method == "PUT" {
		if want := r.ContentLength; !f.d.body.end && want != 0 || want >= 0 && f.d.body.n != want {
			said = no(400, "broken")
		}
		if n, err := strconv.ParseInt(r.Header.Get("X-Expected-Entity-Length"), 10, 64); err == nil && n != f.d.body.n {
			said = no(400, "broken")
		}
	}
	if said != nil {
		f.in.drop()
		return f.d.said(said)
	}
	var mtime time.Time
	if n, err := strconv.ParseFloat(r.Header.Get("X-OC-Mtime"), 64); err == nil && n > 0 && n < 1e11 && r.Method == "PUT" { // rclone and the apps for Nextcloud
		mtime = time.Unix(int64(n), 0)
		f.d.c.w.Header().Set("X-OC-Mtime", "accepted")
	}
	_, err := f.in.finish(disk.Replace, mtime)
	return f.d.said(err)
}

// davLater is asked for before the file is closed, and answers afterwards.
type davLater struct {
	f    *davNew
	size int64
}

func (i *davLater) entry() disk.Entry {
	e, _ := i.f.in.s.Stat(disk.Join(i.f.in.dir, i.f.in.name))
	return e
}
func (i *davLater) Name() string                         { return i.f.in.name }
func (i *davLater) Size() int64                          { return i.size }
func (i *davLater) Mode() fs.FileMode                    { return 0o644 }
func (i *davLater) ModTime() time.Time                   { return i.entry().Time }
func (i *davLater) IsDir() bool                          { return false }
func (i *davLater) Sys() any                             { return nil }
func (i *davLater) ETag(context.Context) (string, error) { return tag(i.entry(), 0), nil }
func (i *davLater) ContentType(context.Context) (string, error) {
	return "application/octet-stream", nil
}

// ---- what a Mac leaves everywhere

func (d *davFS) junk(name string) *junk {
	a := d.c.a
	a.davs.mu.Lock()
	defer a.davs.mu.Unlock()
	return a.davs.junk[d.who+name]
}

// junkPut keeps it; nil forgets it. The oldest goes when there is too much.
func (d *davFS) junkPut(name string, data []byte) {
	a := d.c.a
	a.davs.mu.Lock()
	defer a.davs.mu.Unlock()
	if data == nil {
		delete(a.davs.junk, d.who+name)
		return
	}
	a.davs.junk[d.who+name] = &junk{data, a.now()}
	if len(a.davs.junk) > junkMost {
		var old string
		for k, j := range a.davs.junk {
			if old == "" || j.time.Before(a.davs.junk[old].time) {
				old = k
			}
		}
		delete(a.davs.junk, old)
	}
}

type davJunk struct {
	d    *davFS
	name string
	r    *bytes.Reader
	new  bool
	data []byte
	time time.Time
}

func (f *davJunk) Write(b []byte) (int, error) {
	if len(f.data)+len(b) <= junkMax {
		f.data = append(f.data, b...)
	}
	return len(b), nil
}
func (f *davJunk) Read(b []byte) (int, error) {
	if f.r == nil {
		return 0, io.EOF
	}
	return f.r.Read(b)
}
func (f *davJunk) Seek(to int64, from int) (int64, error) {
	if f.r == nil {
		return 0, nil
	}
	return f.r.Seek(to, from)
}
func (f *davJunk) Readdir(int) ([]fs.FileInfo, error) { return nil, fs.ErrInvalid }
func (f *davJunk) Stat() (os.FileInfo, error) {
	n := int64(len(f.data))
	if f.r != nil {
		n = f.r.Size()
	}
	return davInfo{disk.Entry{Size: n, Time: f.d.c.a.now()}, path.Base(f.name)}, nil
}
func (f *davJunk) Close() error {
	if f.new {
		if f.data == nil {
			f.data = []byte{}
		}
		f.d.junkPut(f.name, f.data)
	}
	return nil
}
