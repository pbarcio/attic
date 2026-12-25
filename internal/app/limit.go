package app

import (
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
func (l *limiter) ok(key string, now time.Time) error { return l.okUpTo(key, tries, now) }
func (l *limiter) okUpTo(key string, tries int, now time.Time) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.recent(key, now)) >= tries {
		return no(429, "wait")
	}
	return nil
}

// wrong notes a wrong try.
func (l *limiter) wrong(key string, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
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
	value any
}

func newSteps() *steps { return &steps{list: map[string]step{}} }

func (s *steps) put(v any, now time.Time) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, st := range s.list {
		if now.After(st.until) {
			delete(s.list, k)
		}
	}
	if len(s.list) > 2000 {
		return "", no(429, "wait")
	}
	id := token()
	s.list[hash(id)] = step{now.Add(10 * time.Minute), v}
	return id, nil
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
