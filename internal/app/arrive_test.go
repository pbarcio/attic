package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Somebody copies things into their folder over the network share.
func TestArrive(t *testing.T) {
	h := newHouse(t)
	sam := h.owner("Sam")
	now := time.Now()
	h.a.now = func() time.Time { return now }
	home := filepath.Join(h.a.cfg.Files, "sam")
	put := func(p, text string) {
		t.Helper()
		p = filepath.Join(home, p)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	found := func(q string) int { return len(sam.must("GET", "/api/search?q="+q, nil).m["items"].([]any)) }

	// into one that was empty: the start page asks
	put("Old computer/Letters/To grandma.txt", "Dear")
	if n := len(sam.must("GET", "/api/recent", nil).m["items"].([]any)); n != 0 {
		t.Fatalf("the start page knew %d already", n)
	}
	if h.a.arrive(); len(sam.must("GET", "/api/recent", nil).m["items"].([]any)) != 1 || found("grandma") != 1 {
		t.Error("what lay in the folder wasn't found")
	}
	now = now.Add(time.Minute)
	if h.a.arrive(); len(h.a.arrivals.list) != 0 {
		t.Errorf("nothing more came, and it is still being looked at: %+v", h.a.arrivals.list[0])
	}

	// and a new folder beside it, deep inside of which the copy is still going on
	put("Music/Blue/One.mp3", "x")
	if found("One.mp3") != 0 {
		t.Fatal("the search knew it already")
	}
	sam.must("GET", "/api/files?space=mine&path=", nil)
	if left := h.a.arrive(); found("One.mp3") != 1 || left != arriveAgain {
		t.Errorf("a folder that was seen wasn't read, or not again: %v", left)
	}
	put("Music/Blue/Two.mp3", "x")
	if h.a.arrive(); found("Two.mp3") != 0 {
		t.Error("it was read again at once")
	}
	now = now.Add(arriveAgain)
	if left := h.a.arrive(); found("Two.mp3") != 1 || left != 2*arriveAgain {
		t.Errorf("what came later wasn't found: %v", left)
	}
	now = now.Add(2 * arriveAgain)
	if h.a.arrive(); len(h.a.arrivals.list) != 0 {
		t.Error("it goes on for ever")
	}

	// what Attic does itself needs none of it
	sam.must("POST", "/api/folders", map[string]any{"space": "mine", "path": "", "name": "New"})
	sam.upload("mine", "New", "a.txt", "hello", "")
	sam.must("GET", "/api/files?space=mine&path=", nil)
	sam.must("GET", "/api/files?space=mine&path=New", nil)
	if len(h.a.arrivals.list) != 0 {
		t.Errorf("its own folder counts as one from elsewhere: %+v", h.a.arrivals.list[0])
	}

	// a disk that isn't there forgets nothing
	h.a.arrived("sam", "Music")
	if err := os.Rename(home, home+"-away"); err != nil {
		t.Fatal(err)
	}
	h.a.arrive()
	if err := os.Rename(home+"-away", home); err != nil {
		t.Fatal(err)
	}
	if found("One.mp3") != 1 {
		t.Error("a folder that was gone for a moment is forgotten")
	}
}
