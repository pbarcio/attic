package app

import (
	"context"
	"io"
	"sort"
	"sync"
	"time"

	"github.com/pbarcio/attic/internal/disk"
	"github.com/pbarcio/attic/internal/remote"
)

// Work that takes longer than an answer may: copying from a server, unpacking. It goes on when the browser is closed. What
// is going on is only known while Attic runs; a file that wasn't done then is tidied up like an upload that broke off.

const (
	jobsAtOnce = 2
	jobsKept   = 10 * time.Minute // after the end, so that somebody still sees how it went
	piece      = 32 << 20         // so much is written, checked and on the disk; what breaks off goes on after it
)

type job struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	What  string `json:"what"`
	State string `json:"state"` // wait, run, done, bad, stopped
	Code  string `json:"error,omitempty"`
	At    int64  `json:"at"`
	Size  int64  `json:"size"`
	Files int    `json:"files"`
	Of    int    `json:"of"`
	Left  int    `json:"left,omitempty"` // things that couldn't be taken along
	Space string `json:"space"`
	Path  string `json:"path"` // where it goes

	mu     sync.Mutex
	person int64
	stop   context.CancelFunc
	began  time.Time
	ended  time.Time
}

type jobs struct {
	mu   sync.Mutex
	all  map[string]*job
	turn chan struct{}
	run  sync.WaitGroup
	shut bool
}

func (j *job) change(f func()) { j.mu.Lock(); f(); j.mu.Unlock() }

// background starts something that goes on after the answer. do gets a context that ends when somebody stops it.
func (c *call) background(j *job, do func(context.Context, *job) error) error {
	a := c.a
	ctx, stop := context.WithCancel(context.Background())
	j.ID, j.State, j.person, j.stop, j.began = disk.NewID(), "wait", c.p.ID, stop, a.now()
	a.jobs.mu.Lock()
	n := 0
	for id, o := range a.jobs.all {
		o.mu.Lock()
		if o.ended.IsZero() {
			if o.person == j.person {
				n++
			}
		} else if a.now().Sub(o.ended) > jobsKept {
			delete(a.jobs.all, id)
		}
		o.mu.Unlock()
	}
	if n >= 20 || a.jobs.shut {
		a.jobs.mu.Unlock()
		stop()
		return no(429, "busy")
	}
	a.jobs.all[j.ID] = j
	a.jobs.run.Add(1)
	a.jobs.mu.Unlock()
	go func() {
		defer a.jobs.run.Done()
		defer stop()
		err := func() (err error) {
			defer func() {
				if x := recover(); x != nil { // here nobody else catches it, and one bad file shouldn't take everything down
					a.log.Printf("%s: %v", j.What, x)
					err = no(500, "trouble")
				}
			}()
			select {
			case a.jobs.turn <- struct{}{}:
			case <-ctx.Done():
				return ctx.Err()
			}
			defer func() { <-a.jobs.turn }()
			j.change(func() { j.State = "run" })
			return do(ctx, j)
		}()
		j.change(func() {
			j.ended = a.now()
			switch {
			case ctx.Err() != nil:
				j.State = "stopped"
			case err != nil:
				f := a.asFail(c.r, err)
				j.State, j.Code = "bad", f.Code
			default:
				j.State, j.At = "done", j.Size
			}
		})
	}()
	return c.json(map[string]any{"job": j.ID})
}

func (c *call) jobList() error {
	c.a.jobs.mu.Lock()
	defer c.a.jobs.mu.Unlock()
	out := []map[string]any{}
	var list []*job
	for _, j := range c.a.jobs.all {
		if j.person == c.p.ID {
			list = append(list, j)
		}
	}
	sort.Slice(list, func(i, k int) bool { return list[i].began.Before(list[k].began) })
	for _, j := range list {
		j.mu.Lock()
		if j.ended.IsZero() || c.a.now().Sub(j.ended) < jobsKept {
			out = append(out, map[string]any{"id": j.ID, "title": j.Title, "what": j.What, "state": j.State, "error": j.Code, "at": j.At, "size": j.Size, "files": j.Files, "of": j.Of, "left": j.Left, "space": j.Space, "path": j.Path})
		}
		j.mu.Unlock()
	}
	return c.json(map[string]any{"items": out})
}

func (c *call) jobStop() error {
	c.a.jobs.mu.Lock()
	j := c.a.jobs.all[c.r.PathValue("id")]
	c.a.jobs.mu.Unlock()
	if j == nil || j.person != c.p.ID {
		return no(404, "gone")
	}
	j.stop()
	return nil
}

// end stops everything that is going on and waits a moment for it.
func (js *jobs) end() {
	js.mu.Lock()
	js.shut = true
	for _, j := range js.all {
		j.stop()
	}
	js.mu.Unlock()
	done := make(chan struct{})
	go func() { js.run.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
	}
}

// coming is one file that is brought into Attic by a job.
type coming struct {
	dir, name string
	size      int64
	time      time.Time
	open      func(at int64) (io.ReadCloser, error) // from there on
	again     bool                                  // it can begin in the middle: worth trying again when it breaks off
}

// bring takes one file in, the way an upload comes in: it needs room, it is tidied up if it breaks off, and nobody sees half
// of it. When the connection breaks, it goes on where it stopped.
func (a *App) bring(ctx context.Context, p *Person, s *disk.Space, f coming, j *job) (string, error) {
	id, now := disk.NewID(), a.now().Unix()
	err := func() error {
		a.roomMu.Lock()
		defer a.roomMu.Unlock()
		if err := a.room(p, s, f.size); err != nil {
			return err
		}
		if err := s.UploadStart(id); err != nil {
			return err
		}
		_, err := a.db.Exec("INSERT INTO uploads (id, person, share, visitor, space, dir, name, size, mtime, how, created, touched) VALUES (?, ?, -1, '', ?, ?, ?, ?, ?, 'both', ?, ?)", id, p.ID, s.Key, f.dir, f.name, f.size, f.time.Unix(), now, now)
		return err
	}()
	if err == nil {
		err = a.fill(ctx, s, id, f, j)
	}
	var to string
	if err == nil {
		to, err = a.finish(s, id, f.dir, f.name, disk.KeepBoth, f.time, p.Name)
	}
	if err != nil {
		s.UploadDrop(id)
	}
	if _, derr := a.db.Exec("DELETE FROM uploads WHERE id = ?", id); err == nil {
		err = derr
	}
	return to, err
}

func (a *App) fill(ctx context.Context, s *disk.Space, id string, f coming, j *job) error {
	var in io.ReadCloser
	defer func() {
		if in != nil {
			in.Close()
		}
	}()
	var at int64
	for tries := 0; at < f.size; {
		var err error
		if in == nil {
			in, err = f.open(at)
		}
		if err == nil {
			want, got := min(piece, f.size-at), int64(0)
			before := at
			at, err = s.UploadWrite(id, at, f.size, reading{ctx, io.LimitReader(in, want), func(n int) { got += int64(n); j.change(func() { j.At += int64(n) }) }}, func() error {
				if got != want {
					return io.ErrUnexpectedEOF // shorter than it was said to be
				}
				if before+want == f.size { // and there is nothing after it. (Here a ZIP finds out whether it was all right.)
					if n, err := io.ReadFull(in, make([]byte, 1)); n > 0 {
						return io.ErrUnexpectedEOF
					} else if err != io.EOF {
						return err
					}
				}
				return nil
			})
			if err == nil {
				tries = 0
				a.db.Exec("UPDATE uploads SET at = ?, touched = ? WHERE id = ?", at, a.now().Unix(), id)
				continue
			}
			j.change(func() { j.At -= got - (at - before) })
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if tries++; tries > 5 || !f.again || !remote.Lost(err) {
			return err
		}
		if in != nil {
			in.Close()
			in = nil
		}
		select {
		case <-time.After(time.Duration(tries*tries) * a.patience):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}

// reading stops when it is told to, and counts.
type reading struct {
	ctx context.Context
	r   io.Reader
	got func(int)
}

func (r reading) Read(b []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := r.r.Read(b)
	if n > 0 {
		r.got(n)
	}
	return n, err
}
