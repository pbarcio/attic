package app

import (
	"io"
	"net/http"
	"net/netip"
	"sync"
	"time"
)

// limiter counts what goes wrong, by address. Ten wrong codes in a quarter of an hour, and it waits.
type limiter struct {
	mu   sync.Mutex
	seen map[string][]time.Time
}

const (
	tries  = 10
	window = 15 * time.Minute
)

func newLimiter() *limiter { return &limiter{seen: map[string][]time.Time{}} }

func (l *limiter) recent(key string, now time.Time) []time.Time {
	var keep []time.Time
	for _, t := range l.seen[key] {
		if now.Sub(t) < window {
			keep = append(keep, t)
		}
	}
	return keep
}

// ok says whether this address may try again.
func (l *limiter) ok(key string, now time.Time) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.recent(key, now)) >= tries {
		return no(429, "wait")
	}
	return nil
}

// try counts a try before anybody looks whether it is right. Else a thousand at the same moment would all get through,
// because none of them has been wrong yet. right takes it back.
func (l *limiter) try(key string, tries int, now time.Time) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.recent(key, now)) >= tries {
		return no(429, "wait")
	}
	l.note(key, now)
	return nil
}
func (l *limiter) right(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if n := len(l.seen[key]); n > 0 {
		l.seen[key] = l.seen[key][:n-1]
	}
}

// wrong notes a wrong try.
func (l *limiter) wrong(key string, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.note(key, now)
}
func (l *limiter) note(key string, now time.Time) {
	if len(l.seen) > 5000 { // somebody with very many addresses: forget what is old, then everything
		for k := range l.seen {
			if len(l.recent(k, now)) == 0 {
				delete(l.seen, k)
			}
		}
		if len(l.seen) > 5000 {
			l.seen = map[string][]time.Time{}
		}
	}
	l.seen[key] = append(l.recent(key, now), now)
}

// steps are things that take more than one question: a passkey (start, finish), a trip to the sign-in page of somebody else.
// They are only in memory, and only for ten minutes.
type steps struct {
	mu   sync.Mutex
	list map[string]step
}
type step struct {
	until time.Time
	by    string
	value any
}

const (
	stepsEach = 50 // that one address can have open
	stepsAll  = 5000
)

func newSteps() *steps { return &steps{list: map[string]step{}} }

// put keeps something. Whoever begins very much and ends nothing loses what they began first, and doesn't keep anybody else out.
func (s *steps) put(v any, by string, now time.Time) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var mine int
	var first, mineFirst string
	for k, st := range s.list {
		if now.After(st.until) {
			delete(s.list, k)
			continue
		}
		if first == "" || st.until.Before(s.list[first].until) {
			first = k
		}
		if st.by == by {
			mine++
			if mineFirst == "" || st.until.Before(s.list[mineFirst].until) {
				mineFirst = k
			}
		}
	}
	if mine >= stepsEach {
		delete(s.list, mineFirst)
	} else if len(s.list) >= stepsAll {
		delete(s.list, first)
	}
	id := token()
	s.list[hash(id)] = step{now.Add(10 * time.Minute), by, v}
	return id
}

// take gives it back once.
func (s *steps) take(id string, now time.Time) any {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.list[hash(id)]
	delete(s.list, hash(id))
	if !ok || now.After(st.until) {
		return nil
	}
	return st.value
}

// from is who gets counted. With IPv6 everybody has more addresses than there are grains of sand, so there it is the whole connection of a house.
func (c *call) from() string {
	if a, err := netip.ParseAddr(c.ip); err == nil && a.Is6() {
		if p, err := a.WithZone("").Prefix(64); err == nil {
			return p.String()
		}
	}
	return c.ip
}

// patient is what somebody sends with their question. They have to get on with it: a minute, and another second for every 2 KB that
// have come. A line that is announced and never sent would hold its connection for good.
type patient struct {
	io.ReadCloser
	w     *http.ResponseController
	began time.Time
	got   int64
}

var patience = time.Minute

func patiently(w http.ResponseWriter, r *http.Request) {
	if r.ContentLength == 0 {
		return
	}
	p := &patient{ReadCloser: r.Body, w: http.NewResponseController(w), began: time.Now()}
	p.w.SetReadDeadline(p.began.Add(patience))
	r.Body = p
}
func (p *patient) Read(b []byte) (int, error) {
	n, err := p.ReadCloser.Read(b)
	p.got += int64(n)
	if err == io.EOF { // all of it is here, the answer may take as long as it likes
		p.w.SetReadDeadline(time.Time{})
	} else if err == nil {
		p.w.SetReadDeadline(p.began.Add(patience + time.Duration(p.got/2048)*time.Second))
	}
	return n, err
}
