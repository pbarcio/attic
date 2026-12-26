package backup

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"time"
)

// File is one line in the list of a day.
type File struct {
	Space string   `json:"s,omitempty"` // whose folder it is in; "": it belongs to Attic itself
	Path  string   `json:"p"`
	Dir   bool     `json:"d,omitempty"`
	Size  int64    `json:"z,omitempty"`
	Time  int64    `json:"t"` // nanoseconds
	Parts []string `json:"c,omitempty"`
}

// Day is one time it ran.
type Day struct {
	Name  string    `json:"-"`
	Time  time.Time `json:"time"`
	Files int       `json:"files"`
	Bytes int64     `json:"bytes"`
	Left  int       `json:"left,omitempty"` // files that couldn't be read
	Attic string    `json:"attic"`
	List  []string  `json:"list"`
}

// Item is something to take along.
type Item struct {
	File
	Open func() (Reader, error)
}

// Reader is a file on the disk.
type Reader interface {
	io.ReadCloser
	Stat() (fs.FileInfo, error)
}

// Memory remembers what a file was like the last time, so that only what has changed is read.
type Memory interface {
	Old(space, path string) (File, bool)
	Keep(File) error
}

// Progress is how far it is.
type Progress struct {
	Files int
	Bytes int64 // looked at
	Sent  int64 // of that, new and sent
	Kept  int64 // all the pieces there are over there now
}

const atOnce = 4 // so many pieces are on their way at the same moment. Each needs about 8 MB of memory

// Run makes a backup. each goes through everything there is.
func (b *Box) Run(ctx context.Context, attic string, now time.Time, each func(func(Item) error) error, old Memory, say func(Progress)) (Day, error) {
	day := Day{Time: now.UTC().Truncate(time.Second), Attic: attic}
	have, at := map[id]bool{}, Progress{}
	if _, err := again(ctx, func() (int, error) {
		clear(have)
		at.Kept = 0
		return 0, b.place.List(ctx, "data", func(name string, size int64, _ time.Time) {
			if i, err := parseID(name[strings.LastIndexByte(name, '/')+1:]); err == nil && i.file() == name && size > 0 {
				have[i] = true
				at.Kept += size
			}
		})
	}); err != nil {
		return day, err
	}

	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	var way sync.WaitGroup
	defer way.Wait()
	var mu sync.Mutex
	slots := make(chan struct{}, atOnce)
	put := func(plain []byte) (id, error) { // takes plain for itself
		i := b.name(plain)
		if have[i] {
			return i, nil
		}
		have[i] = true
		select {
		case slots <- struct{}{}:
		case <-ctx.Done():
			return i, context.Cause(ctx)
		}
		way.Add(1)
		go func() {
			defer func() { <-slots; way.Done() }()
			sealed := b.lock(i.file(), plain)
			if _, err := again(ctx, func() (int, error) { return 0, b.place.Put(ctx, i.file(), sealed) }); err != nil {
				stop(err)
				return
			}
			mu.Lock()
			at.Sent += int64(len(sealed))
			at.Kept += int64(len(sealed))
			mu.Unlock()
		}()
		return i, nil
	}

	list := bytes.Buffer{}
	flush := func(all bool) error {
		for list.Len() >= pieceIs || (all && list.Len() > 0) {
			i, err := put(slices.Clone(list.Next(pieceIs)))
			if err != nil {
				return err
			}
			day.List = append(day.List, i.String())
		}
		return nil
	}
	told := time.Now()
	err := each(func(x Item) error {
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
		f := x.File
		if !f.Dir {
			if o, ok := old.Old(f.Space, f.Path); ok && o.Size == f.Size && o.Time == f.Time && !slices.ContainsFunc(o.Parts, func(s string) bool { i, err := parseID(s); return err != nil || !have[i] }) {
				f.Parts = o.Parts
			} else {
				var err error
				if f, err = read(ctx, x, put); errors.Is(err, fs.ErrNotExist) {
					return nil // gone in the meantime
				} else if ctx.Err() != nil {
					return context.Cause(ctx)
				} else if err != nil {
					day.Left++
					return nil
				}
				if err := old.Keep(f); err != nil {
					return err
				}
			}
			day.Files++
			day.Bytes += f.Size
		}
		line, err := json.Marshal(f)
		if err != nil {
			return err
		}
		list.Write(append(line, '\n'))
		mu.Lock()
		at.Files, at.Bytes = day.Files, day.Bytes
		p := at
		mu.Unlock()
		if say != nil && time.Since(told) > 300*time.Millisecond {
			told = time.Now()
			say(p)
		}
		return flush(false)
	})
	if err == nil {
		err = flush(true)
	}
	way.Wait()
	if err == nil && ctx.Err() != nil {
		err = context.Cause(ctx)
	}
	if err != nil {
		return day, err
	}
	if say != nil {
		say(at)
	}
	// only now, when all of it is there, is there a new day
	day.Name = "days/" + day.Time.Format("20060102T150405Z") + "-" + NewKey()[:4]
	plain, err := json.Marshal(day)
	if err != nil {
		return day, err
	}
	sealed := b.lock(day.Name, plain)
	_, err = again(ctx, func() (int, error) { return 0, b.place.Put(ctx, day.Name, sealed) })
	return day, err
}

// read cuts a file into pieces. If somebody writes in it meanwhile, it is read once more; after that it is taken as it is.
func read(ctx context.Context, x Item, put func([]byte) (id, error)) (File, error) {
	for n := 0; ; n++ {
		f, err := x.Open()
		if err != nil {
			return x.File, err
		}
		out, err := func() (File, error) {
			defer f.Close()
			before, err := f.Stat()
			if err != nil {
				return x.File, err
			}
			out := x.File
			out.Size, out.Time, out.Parts = 0, before.ModTime().UnixNano(), nil
			for left := before.Size(); left > 0; left -= pieceIs { // no further, also if it grows
				buf := make([]byte, min(pieceIs, left))
				n, err := io.ReadFull(f, buf)
				if n > 0 {
					i, err := put(buf[:n])
					if err != nil {
						return out, err
					}
					out.Parts, out.Size = append(out.Parts, i.String()), out.Size+int64(n)
				}
				if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
					break
				} else if err != nil {
					return out, err
				}
			}
			after, err := f.Stat()
			if err == nil && (after.Size() != out.Size || !after.ModTime().Equal(before.ModTime())) {
				err = errChanged
			}
			return out, err
		}()
		if errors.Is(err, errChanged) {
			if n < 2 && ctx.Err() == nil {
				continue
			}
			out.Time-- // so it is read again the next time
			return out, nil
		}
		return out, err
	}
}

var errChanged = errors.New("it was changed while it was read")

// ---- looking at what is there

// Days are all of them, the newest first. If some of them can't be read, the others come all the same, together with ErrDamaged.
func (b *Box) Days(ctx context.Context) ([]Day, error) {
	good, bad, err := b.days(ctx)
	if err == nil && len(bad) > 0 {
		err = fmt.Errorf("%w: %s", ErrDamaged, strings.Join(bad, ", "))
	}
	return good, err
}

func (b *Box) days(ctx context.Context) (good []Day, bad []string, err error) {
	var names []string
	if _, err := again(ctx, func() (int, error) {
		names = nil
		return 0, b.place.List(ctx, "days", func(name string, _ int64, _ time.Time) { names = append(names, name) })
	}); err != nil {
		return nil, nil, err
	}
	slices.Sort(names)
	slices.Reverse(names)
	for _, n := range names {
		d, err := b.Day(ctx, n)
		if errors.Is(err, ErrDamaged) {
			bad = append(bad, n)
		} else if err != nil {
			return nil, nil, fmt.Errorf("%s: %w", n, err)
		} else {
			good = append(good, d)
		}
	}
	return good, bad, nil
}

// Day reads one.
func (b *Box) Day(ctx context.Context, name string) (d Day, err error) {
	if !strings.HasPrefix(name, "days/") || strings.Count(name, "/") != 1 || strings.Contains(name, "..") {
		return d, fs.ErrNotExist
	}
	sealed, err := again(ctx, func() ([]byte, error) { return b.place.Get(ctx, name) })
	if err != nil {
		return d, err
	}
	plain, err := b.unlock(name, sealed)
	if err == nil && json.Unmarshal(plain, &d) != nil {
		err = ErrDamaged
	}
	d.Name = name
	return d, err
}

// Each goes through the list of a day.
func (b *Box) Each(ctx context.Context, d Day, each func(File) error) error {
	r, w := io.Pipe()
	defer r.Close()
	go func() {
		w.CloseWithError(func() error {
			for _, s := range d.List {
				i, err := parseID(s)
				if err != nil {
					return err
				}
				plain, err := b.fetch(ctx, i)
				if err != nil {
					return err
				}
				if _, err := w.Write(plain); err != nil {
					return err
				}
			}
			return nil
		}())
	}()
	lines := json.NewDecoder(bufio.NewReader(r))
	for {
		var f File
		if err := lines.Decode(&f); errors.Is(err, io.EOF) {
			return nil
		} else if err != nil {
			return err
		}
		if err := each(f); err != nil {
			return err
		}
	}
}

// Write puts a file together again. Every piece is checked.
func (b *Box) Write(ctx context.Context, f File, w io.Writer) error {
	var n int64
	for _, s := range f.Parts {
		i, err := parseID(s)
		if err != nil {
			return err
		}
		plain, err := b.fetch(ctx, i)
		if err != nil {
			return err
		}
		if _, err := w.Write(plain); err != nil {
			return err
		}
		n += int64(len(plain))
	}
	if n != f.Size {
		return ErrDamaged
	}
	return nil
}

// ---- keeping it in order

// Old says which days can go: kept are the last three in any case, then one for each of 7 days, 5 weeks and 12 months.
func Old(all []Day) (out []Day) {
	all = slices.Clone(all)
	slices.SortFunc(all, func(a, b Day) int { return b.Time.Compare(a.Time) })
	rules := []struct {
		n    int
		of   func(time.Time) string
		seen map[string]bool
	}{
		{7, func(t time.Time) string { return t.Format("2006-01-02") }, map[string]bool{}},
		{5, func(t time.Time) string { y, w := t.ISOWeek(); return fmt.Sprint(y, " ", w) }, map[string]bool{}},
		{12, func(t time.Time) string { return t.Format("2006-01") }, map[string]bool{}},
	}
	for n, d := range all {
		keep := n < 3
		for _, r := range rules {
			if k := r.of(d.Time.Local()); !r.seen[k] && len(r.seen) < r.n {
				r.seen[k] = true
				keep = true
			}
		}
		if !keep {
			out = append(out, d)
		}
	}
	return out
}

// Forget deletes a day. Its pieces go with the next Sweep.
func (b *Box) Forget(ctx context.Context, d Day) error {
	if !strings.HasPrefix(d.Name, "days/") {
		return fs.ErrNotExist
	}
	return b.place.Delete(ctx, d.Name)
}

// grace: a piece that nobody seems to need is left alone for a while, it may belong to a day that is just being made.
const grace = 72 * time.Hour

// Sweep deletes the pieces no day needs any more. If only one list can't be read, nothing is deleted.
func (b *Box) Sweep(ctx context.Context, now time.Time) (gone int, freed int64, err error) {
	days, err := b.Days(ctx)
	if err != nil {
		return 0, 0, err
	}
	if len(days) == 0 {
		return 0, 0, nil // rather nothing at all than everything
	}
	need := map[id]bool{}
	mark := func(s string) error {
		i, err := parseID(s)
		need[i] = true
		return err
	}
	for _, d := range days {
		for _, s := range d.List {
			if err := mark(s); err != nil {
				return 0, 0, err
			}
		}
		if err := b.Each(ctx, d, func(f File) error {
			for _, s := range f.Parts {
				if err := mark(s); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			return 0, 0, err
		}
	}
	type piece struct {
		name string
		size int64
	}
	var free []piece
	if err := b.place.List(ctx, "data", func(name string, size int64, at time.Time) {
		if i, err := parseID(name[strings.LastIndexByte(name, '/')+1:]); err == nil && i.file() == name && !need[i] && now.Sub(at) > grace {
			free = append(free, piece{name, size})
		}
	}); err != nil {
		return 0, 0, err
	}
	for _, p := range free {
		if err := b.place.Delete(ctx, p.name); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return gone, freed, err
		}
		gone++
		freed += p.size
	}
	return gone, freed, nil
}

// Check reads some pieces back and looks whether they are what they should be: up to n, by chance, and all the lists. What is damaged over
// there is good for nothing any more, so it is deleted: the next Run then sends it again, if it is still here.
func (b *Box) Check(ctx context.Context, n int) (looked, bad int, err error) {
	away := func(name string) error {
		bad++
		if err := b.place.Delete(ctx, name); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	try := func(s string) (good bool, err error) {
		looked++
		i, err := parseID(s)
		if err == nil {
			_, err = b.fetch(ctx, i)
		}
		if !errors.Is(err, ErrDamaged) {
			return err == nil, err
		}
		if _, err = b.fetch(ctx, i); errors.Is(err, ErrDamaged) { // it may have been the way here
			err = away(i.file())
			return false, err
		}
		return err == nil, err
	}
	days, broken, err := b.days(ctx)
	if err != nil {
		return 0, 0, err
	}
	for _, name := range broken {
		if err := away(name); err != nil {
			return looked, bad, err
		}
	}
	var some []string
	for k, d := range days {
		whole := true
		for _, s := range d.List {
			good, err := try(s)
			if err != nil {
				return looked, bad, err
			}
			whole = whole && good
		}
		if !whole { // nobody knows any more what there was on that day
			if err := away(d.Name); err != nil {
				return looked, bad, err
			}
			continue
		}
		if k > 0 {
			continue
		}
		seen := 0
		if err := b.Each(ctx, d, func(f File) error {
			for _, s := range f.Parts { // every piece has the same chance
				if seen++; len(some) < n {
					some = append(some, s)
				} else if k := rand.IntN(seen); k < n {
					some[k] = s
				}
			}
			return nil
		}); err != nil {
			return looked, bad, err
		}
	}
	slices.Sort(some)
	for _, s := range slices.Compact(some) {
		if _, err := try(s); err != nil {
			return looked, bad, err
		}
	}
	return looked, bad, nil
}

// Probe finds out whether everything works over there that a backup needs.
func Probe(ctx context.Context, p Place) error {
	const name = "data/attic-test" // not what a piece is called
	what := []byte(NewKey())
	if err := p.Put(ctx, name, what); err != nil {
		return err
	}
	if b, err := p.Get(ctx, name); err != nil {
		return err
	} else if !bytes.Equal(b, what) {
		return ErrDamaged
	}
	found := false
	if err := p.List(ctx, "data", func(n string, _ int64, _ time.Time) { found = found || n == name }); err != nil {
		return err
	} else if !found {
		return ErrDamaged
	}
	return p.Delete(ctx, name)
}
