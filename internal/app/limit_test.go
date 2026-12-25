package app

import (
	"io"
	"net"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Very many at the same moment are counted like one after the other.
func TestManyAtOnce(t *testing.T) {
	h := newHouse(t)
	sam := h.owner("Sam")
	sam.upload("mine", "", "a.txt", "hello", "")
	_, tok := sam.share(obj{"kind": "files", "items": one("mine", "a.txt"), "password": "open sesame"})
	var all sync.WaitGroup
	var looked, waits atomic.Int32
	for range 40 {
		all.Go(func() {
			switch a := h.browser().send("POST", "/api/s/"+tok, obj{"password": "guess"}); a.m["error"] {
			case "wrong":
				looked.Add(1)
			case "wait":
				waits.Add(1)
			}
		})
	}
	all.Wait()
	if looked.Load() != tries || waits.Load() != 40-tries {
		t.Errorf("%d passwords were looked at, %d had to wait", looked.Load(), waits.Load())
	}
	h.at = h.at.Add(window)
	for range 2 * tries { // who knows it can come as often as they like
		if a := h.browser().send("POST", "/api/s/"+tok, obj{"password": "open sesame"}); a.status != 200 {
			t.Fatalf("The right password: %d %s", a.status, a.raw)
		}
	}
}

// Somebody who begins to sign in again and again keeps nobody else out.
func TestStepsOfOthers(t *testing.T) {
	s, now := newSteps(), time.Now()
	sam := s.put("sam", "192.0.2.1", now)
	for range 3 * stepsAll {
		s.put("eve", "192.0.2.66", now.Add(time.Second))
	}
	if len(s.list) != stepsEach+1 {
		t.Errorf("%d are open", len(s.list))
	}
	if s.take(sam, now) != "sam" || s.take(sam, now) != nil {
		t.Error("Sam can’t go on, or more than once")
	}
	for i := range stepsAll + 10 {
		s.put("many", "192.0.2.66 "+itoa(i), now)
	}
	if len(s.list) != stepsAll {
		t.Errorf("%d are open", len(s.list))
	}
}

func TestFrom(t *testing.T) {
	for ip, want := range map[string]string{"192.0.2.7": "192.0.2.7", "2001:db8:1:2:3:4:5:6": "2001:db8:1:2::/64", "2001:db8:1:2::9": "2001:db8:1:2::/64", "": "", "fe80::1%eth0": "fe80::/64"} {
		if got := (&call{ip: ip}).from(); got != want {
			t.Errorf("%q: %q instead of %q", ip, got, want)
		}
	}
}

// A body that is announced and doesn't come ends the connection; one that comes slowly but steadily is waited for.
func TestSlowBody(t *testing.T) {
	was := patience
	patience = 700 * time.Millisecond
	defer func() { patience = was }()
	h := newHouse(t)
	h.owner("Sam")
	open := httptest.NewServer(h.srv.Config.Handler) // without TLS, to write into it by hand
	defer open.Close()
	plain := open.Listener.Addr().String()
	for _, path := range []string{"/api/auth/recovery", "/api/files", "/api/nothing", "/dav/mine/a.txt"} {
		c, err := net.Dial("tcp", plain)
		if err != nil {
			t.Fatal(err)
		}
		began := time.Now()
		io.WriteString(c, "POST "+path+" HTTP/1.1\r\nHost: localhost\r\nContent-Type: application/json\r\nContent-Length: 400\r\n\r\n{")
		c.SetReadDeadline(began.Add(8 * time.Second))
		if _, err := io.Copy(io.Discard, c); err != nil {
			t.Errorf("%s: still open after %v (%v)", path, time.Since(began), err)
		}
		c.Close()
	}
	// what has come buys time
	c, err := net.Dial("tcp", plain)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	body := `{"code":"` + strings.Repeat("x", 6000) + `"}`
	io.WriteString(c, "POST /api/auth/recovery HTTP/1.1\r\nHost: localhost\r\nConnection: close\r\nContent-Type: application/json\r\nContent-Length: "+itoa(len(body))+"\r\n\r\n"+body[:5000])
	time.Sleep(1200 * time.Millisecond)
	io.WriteString(c, body[5000:])
	c.SetReadDeadline(time.Now().Add(5 * time.Second))
	if b, _ := io.ReadAll(c); !strings.Contains(string(b), `"error":"code"`) {
		t.Errorf("It was cut off: %s", b)
	}
}

// The answer to "done" can get lost. Who asks again hears it again, and nobody else does.
func TestDoneTwice(t *testing.T) {
	h := newHouse(t)
	sam := h.owner("Sam")
	send := func(b *browser, at string, q obj) string {
		t.Helper()
		id := b.must("POST", at, q).m["id"].(string)
		b.must("PUT", at+"/"+id+"?at=0", []byte("hello"))
		return at + "/" + id + "/done"
	}
	done := send(sam, "/api/uploads", obj{"space": "mine", "path": "", "name": "a.txt", "size": 5})
	eve := h.guest(sam, "Eve", 0)
	for range 3 {
		if p := sam.must("POST", done, nil).m["path"]; p != "a.txt" {
			t.Errorf("It is at %v", p)
		}
	}
	eve.refused(404, "gone", "POST", done, nil)
	if n := names(sam.must("GET", "/api/files?"+at("mine", ""), nil)); n != "a.txt" {
		t.Errorf("There is now: %s", n)
	}
	id, tok := sam.share(obj{"kind": "request", "title": "Photos", "to": obj{"space": "mine", "path": ""}})
	uncle, aunt := h.browser(), h.browser()
	uncle.must("POST", "/api/s/"+tok, obj{})
	aunt.must("POST", "/api/s/"+tok, obj{})
	done = send(uncle, "/api/s/"+tok+"/uploads", obj{"name": "b.txt", "size": 5})
	for range 2 {
		uncle.must("POST", done, nil)
	}
	aunt.refused(404, "gone", "POST", done, nil)
	for _, s := range sam.must("GET", "/api/shares", nil).m["items"].([]any) {
		if s := s.(obj); itoa(int(s["id"].(float64))) == id && s["files"] != 1.0 {
			t.Errorf("%v files were counted", s["files"])
		}
	}
	h.at = h.at.Add(2 * time.Hour)
	send(sam, "/api/uploads", obj{"space": "mine", "path": "", "name": "c.txt", "size": 5})
}
