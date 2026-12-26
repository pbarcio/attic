package app

import (
	"database/sql"
	"errors"
	"io/fs"
	"strings"
	"sync"
	"time"
)

// What comes from elsewhere: somebody copies folders into Attic over the network share, or on the server itself. A folder nobody has
// heard of is read as soon as it shows up in a list, with all that is in it, and again for as long as it is growing. Without that the
// search and the start page would know nothing of what is in there before the next day.

type arrival struct {
	key, path string
	had       [3]int64 // what was in it when it was last looked at: how many, how much, and the latest change
	wait      time.Duration
	at        time.Time
}

type arrivals struct {
	mu   sync.Mutex
	list []*arrival
	ring chan struct{}
}

const (
	arriveAgain = 30 * time.Second
	arriveMost  = 30 * time.Minute // a copy can go on for days
)

func within(p, dir string) bool { return dir == "" || p == dir || strings.HasPrefix(p, dir+"/") }

// arrived notes folders to be read soon. An empty path is everything somebody has.
func (a *App) arrived(key string, paths ...string) {
	if a.cfg.Demo || len(paths) == 0 {
		return
	}
	x := &a.arrivals
	x.mu.Lock()
	defer x.mu.Unlock()
	if len(paths) > 100 {
		paths = []string{""}
	}
next:
	for _, p := range paths {
		for _, o := range x.list {
			if o.key == key && within(p, o.path) {
				continue next
			}
		}
		x.list = append(x.list, &arrival{key: key, path: p, had: [3]int64{-1}, at: a.now()})
	}
	select {
	case x.ring <- struct{}{}:
	default:
	}
}

// arrive reads what is due, and says how long there is nothing to do.
func (a *App) arrive() time.Duration {
	x := &a.arrivals
	x.mu.Lock()
	list := append([]*arrival(nil), x.list...)
	x.mu.Unlock()
	next := time.Hour
	for _, o := range list {
		if left := o.at.Sub(a.now()); left > 0 {
			next = min(next, left)
			continue
		}
		have, err := a.arriveLook(o)
		if err != nil && !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, sql.ErrConnDone) {
			a.log.Printf("reading %s/%s: %v", o.key, o.path, err)
		}
		x.mu.Lock()
		if err != nil || have == o.had { // it is all there
			for i := range x.list {
				if x.list[i] == o {
					x.list = append(x.list[:i], x.list[i+1:]...)
					break
				}
			}
		} else {
			o.had, o.wait = have, min(max(arriveAgain, 2*o.wait), arriveMost)
			o.at = a.now().Add(o.wait)
			next = min(next, o.wait)
		}
		x.mu.Unlock()
	}
	return next
}

func (a *App) arriveLook(o *arrival) (have [3]int64, err error) {
	if o.key != Shared && !a.disk.Has(o.key) {
		return have, fs.ErrNotExist
	}
	s, err := a.disk.Space(o.key)
	if err != nil {
		return have, err
	}
	if err := a.indexTree(s, o.path); err != nil {
		return have, err
	}
	q, args := "SELECT count(*), coalesce(sum(size), 0), coalesce(max(mtime), 0) FROM files WHERE space = ?", []any{o.key}
	if o.path != "" {
		q, args = q+" AND "+below, append(args, o.path, o.path, o.path)
	}
	return have, a.db.QueryRow(q, args...).Scan(&have[0], &have[1], &have[2])
}

func (a *App) arriveWork(stop <-chan struct{}) {
	wait := time.NewTimer(time.Hour)
	defer wait.Stop()
	for {
		select {
		case <-stop:
			return
		case <-wait.C:
		case <-a.arrivals.ring:
		}
		next := time.Hour
		a.safely("reading what is new", func() { next = a.arrive() })
		wait.Reset(next)
	}
}
