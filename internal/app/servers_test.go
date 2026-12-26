package app

import (
	"archive/zip"
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

// elsewhere is a server with SSH, for the tests. It takes the key it was given and nothing else.
type elsewhere struct {
	t      *testing.T
	l      net.Listener
	dir    string
	mu     sync.Mutex
	host   ssh.Signer
	takes  string       // the line somebody pasted into authorized_keys
	pass   string       // it takes a password too
	writes bool         // files can be written there
	breaks atomic.Int64 // the next connection breaks after so many bytes; 0: it doesn't
	tried  atomic.Int64 // how often somebody got as far as showing a key
}

type breaking struct {
	net.Conn
	left int64
}

func (b *breaking) Write(p []byte) (int, error) {
	if b.left -= int64(len(p)); b.left < 0 {
		b.Conn.Close()
		return 0, net.ErrClosed
	}
	return b.Conn.Write(p)
}

func newSigner(t *testing.T) ssh.Signer {
	_, k, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	s, err := ssh.NewSignerFromKey(k)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func newElsewhere(t *testing.T) *elsewhere {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	e := &elsewhere{t: t, l: l, dir: t.TempDir(), host: newSigner(t)}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go e.serve(c)
		}
	}()
	return e
}

func (e *elsewhere) port() int { return e.l.Addr().(*net.TCPAddr).Port }

func (e *elsewhere) serve(c net.Conn) {
	defer c.Close()
	if n := e.breaks.Swap(0); n > 0 {
		c = &breaking{c, n}
	}
	cfg := &ssh.ServerConfig{PublicKeyCallback: func(m ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
		e.tried.Add(1)
		e.mu.Lock()
		defer e.mu.Unlock()
		if m.User() == "sam" && strings.TrimSpace(string(ssh.MarshalAuthorizedKey(k))) == e.takes {
			return nil, nil
		}
		return nil, fmt.Errorf("no")
	}}
	if e.pass != "" {
		cfg.PasswordCallback = func(m ssh.ConnMetadata, p []byte) (*ssh.Permissions, error) {
			e.tried.Add(1)
			e.mu.Lock()
			defer e.mu.Unlock()
			if m.User() == "sam" && string(p) == e.pass {
				return nil, nil
			}
			return nil, fmt.Errorf("no")
		}
		cfg.KeyboardInteractiveCallback = func(ssh.ConnMetadata, ssh.KeyboardInteractiveChallenge) (*ssh.Permissions, error) { // as OpenSSH does it without PAM
			return nil, fmt.Errorf("no")
		}
	}
	e.mu.Lock()
	cfg.AddHostKey(e.host)
	e.mu.Unlock()
	_, chans, reqs, err := ssh.NewServerConn(c, cfg)
	if err != nil {
		return
	}
	go ssh.DiscardRequests(reqs)
	for n := range chans {
		ch, in, err := n.Accept()
		if err != nil {
			return
		}
		go func() {
			for r := range in {
				r.Reply(r.Type == "subsystem" && string(r.Payload[4:]) == "sftp", nil)
			}
		}()
		how := []sftp.ServerOption{sftp.WithServerWorkingDirectory(e.dir)}
		if !e.writes {
			how = append(how, sftp.ReadOnly())
		}
		s, err := sftp.NewServer(ch, how...)
		if err != nil {
			return
		}
		go func() { s.Serve(); ch.Close() }()
	}
}

func (e *elsewhere) put(name, body string) {
	p := filepath.Join(e.dir, name)
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		e.t.Fatal(err)
	}
	os.Chtimes(p, time.Unix(1600000000, 0), time.Unix(1600000000, 0))
}

// addServer adds it as somebody would: the key goes onto the server, the fingerprint is looked at and trusted.
func (b *browser) addServer(e *elsewhere) string {
	b.h.t.Helper()
	m := b.must("POST", "/api/servers", map[string]any{"name": "Home", "host": "127.0.0.1", "port": e.port(), "user": "sam"}).m
	id := fmt.Sprint(m["id"])
	e.mu.Lock()
	e.takes = m["public"].(string)
	e.mu.Unlock()
	a := b.send("POST", "/api/servers/"+id+"/open", map[string]any{})
	if a.status != 409 || a.m["error"] != "stranger" {
		b.h.t.Fatalf("a server nobody knows was opened: %d %s", a.status, a.raw)
	}
	mark := a.m["params"].(map[string]any)["mark"].(string)
	if mark != ssh.FingerprintSHA256(e.host.PublicKey()) {
		b.h.t.Fatalf("the fingerprint is %s", mark)
	}
	b.must("POST", "/api/servers/"+id+"/open", map[string]any{"trust": mark})
	return id
}

func (b *browser) wait(job any) map[string]any {
	b.h.t.Helper()
	for range 400 {
		for _, i := range b.must("GET", "/api/jobs", nil).m["items"].([]any) {
			j := i.(map[string]any)
			if j["id"] == job && j["state"] != "run" && j["state"] != "wait" {
				return j
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	b.h.t.Fatal("the job doesn't end")
	return nil
}

func TestServer(t *testing.T) {
	h := newHouse(t)
	sam := h.owner("Sam")
	e := newElsewhere(t)
	e.put("manuals/Boiler.pdf", "%PDF boiler")
	e.put("manuals/car/Ölwechsel.txt", "every 15000 km")
	e.put("manuals/car/empty.txt", "")
	e.put("page.html", "<script>alert(1)</script>")
	os.MkdirAll(filepath.Join(e.dir, "manuals/none"), 0o755)
	os.Symlink("..", filepath.Join(e.dir, "manuals/round"))
	os.Symlink("nowhere", filepath.Join(e.dir, "manuals/dead"))
	os.Symlink("Boiler.pdf", filepath.Join(e.dir, "manuals/same.pdf"))
	id := sam.addServer(e)
	at := "/api/servers/" + id
	if tried := e.tried.Load(); tried == 0 {
		t.Error("nobody signed in over there")
	}

	list := sam.must("GET", at+"/files?path=manuals", nil)
	if n := names(list); !strings.Contains(n, "Boiler.pdf") || !strings.Contains(n, "round") || strings.Contains(n, "dead") || list.m["left"] != 1.0 {
		t.Errorf("the folder has %s (%v left out)", n, list.m["left"])
	}
	if a := sam.must("GET", at+"/raw?path=manuals/Boiler.pdf", nil); string(a.raw) != "%PDF boiler" || a.head.Get("Content-Type") != "application/pdf" {
		t.Errorf("the file is %q, %v", a.raw, a.head)
	}
	if a := sam.send("GET", at+"/raw?path=manuals/Boiler.pdf", nil, "Range", "bytes=5-8"); a.status != 206 || string(a.raw) != "boil" {
		t.Errorf("a part of it is %d %q", a.status, a.raw)
	}
	if a := sam.must("GET", at+"/raw?path=page.html", nil); a.head.Get("Content-Type") != "application/octet-stream" || !strings.HasPrefix(a.head.Get("Content-Disposition"), "attachment") {
		t.Errorf("somebody else's web page would run here: %v", a.head)
	}
	a := sam.must("GET", at+"/zip?path=manuals", nil)
	z, err := zip.NewReader(bytes.NewReader(a.raw), int64(len(a.raw)))
	if err != nil {
		t.Fatal(err)
	}
	var in []string
	for _, f := range z.File {
		in = append(in, f.Name)
	}
	if got := strings.Join(in, " "); !strings.Contains(got, "manuals/car/Ölwechsel.txt") || !strings.Contains(got, "manuals/same.pdf") || strings.Contains(got, "round/") {
		t.Errorf("in the ZIP: %s", got)
	}

	// into Attic: twice, so the second one gets a name of its own
	sam.must("POST", "/api/folders", map[string]any{"space": "mine", "path": "", "name": "Home"})
	for range 2 {
		j := sam.wait(sam.must("POST", at+"/copy", map[string]any{"paths": []string{"manuals", "page.html"}, "to": map[string]any{"space": "mine", "path": "Home"}}).m["job"])
		if j["state"] != "done" || j["files"] != 5.0 || j["left"] != 2.0 || j["at"] != j["size"] {
			t.Fatalf("it ended as %v\n%s", j, h.out)
		}
	}
	if n := names(sam.must("GET", "/api/files?space=mine&path=Home", nil)); n != "manuals,manuals (2),page (2).html,page.html" {
		t.Errorf("in Attic there is %s", n)
	}
	b, err := os.ReadFile(filepath.Join(h.dir, "files/sam/Home/manuals (2)/car/Ölwechsel.txt"))
	if st, _ := os.Stat(filepath.Join(h.dir, "files/sam/Home/manuals/Boiler.pdf")); err != nil || string(b) != "every 15000 km" || st == nil || st.ModTime().Unix() != 1600000000 {
		t.Errorf("the copy is %q %v %v", b, err, st)
	}
	if n := names(sam.must("GET", "/api/files?space=mine&path=Home/manuals", nil)); n != "car,none,Boiler.pdf,same.pdf" {
		t.Errorf("in the copy there is %s", n)
	}
	var left int
	if h.a.db.QueryRow("SELECT count(*) FROM uploads").Scan(&left); left != 0 {
		t.Errorf("%d uploads are left over", left)
	}

	// the whole server, from where the login begins
	j := sam.wait(sam.must("POST", at+"/copy", map[string]any{"paths": []string{""}, "to": map[string]any{"space": "mine", "path": ""}}).m["job"])
	if _, err := os.Stat(filepath.Join(h.dir, "files/sam/Home (2)/manuals/car/empty.txt")); j["state"] != "done" || err != nil {
		t.Errorf("all of it: %v %v", j, err)
	}
	sam.refused(400, "name", "GET", at+"/files?path=../..", nil)
	sam.refused(400, "name", "GET", at+"/raw?path=manuals/../../secret", nil)
	sam.refused(400, "name", "POST", at+"/copy", map[string]any{"paths": []string{"a/../.."}, "to": map[string]any{"space": "mine", "path": ""}})
	sam.refused(404, "gone", "GET", at+"/files?path=nothing", nil)
	sam.refused(400, "folder", "GET", at+"/raw?path=manuals", nil)
}

func TestServerIsClosedForOthers(t *testing.T) {
	h := newHouse(t)
	sam := h.owner("Sam")
	e := newElsewhere(t)
	e.put("a.txt", "a")
	id := sam.addServer(e)
	at := "/api/servers/" + id

	// another owner has nothing to do with it, and neither has somebody who isn't one
	link := sam.must("POST", "/api/invites", map[string]any{"name": "Kim", "role": "owner", "quota": 0}).m["link"].(string)
	kim := h.browser()
	kim.must("POST", "/api/invited", map[string]any{"token": link[strings.LastIndex(link, "/")+1:]})
	kim.join()
	alex := h.guest(sam, "Alex", 0)
	for _, rt := range routes {
		if !strings.HasPrefix(rt.path, "/api/servers/") {
			continue
		}
		p := strings.ReplaceAll(rt.path, "{id}", id)
		kim.refused(404, "gone", rt.method, p, map[string]any{})
		alex.refused(403, "owner", rt.method, p, map[string]any{})
		// Sam, but from somewhere on the internet
		for _, head := range [][]string{{"X-Forwarded-For", "203.0.113.9"}, {"X-Forwarded-For", "203.0.113.9, 192.168.1.2"}, {"X-Real-IP", "2001:db8::1"}, {"CF-Connecting-IP", "203.0.113.9"}, {"Forwarded", `for="[2001:db8::1]:4711";proto=https`}, {"X-Forwarded-For", "unknown"}} {
			sam.refused(403, "away", rt.method, p, map[string]any{}, head...)
		}
	}
	sam.refused(403, "away", "GET", "/api/servers", nil, "X-Forwarded-For", "203.0.113.9")
	sam.refused(403, "away", "POST", "/api/servers", map[string]any{}, "X-Forwarded-For", "203.0.113.9")
	if n := kim.must("GET", "/api/servers", nil); len(n.m["items"].([]any)) != 0 {
		t.Errorf("Kim sees %s", n.raw)
	}
	kim.refused(404, "gone", "DELETE", "/api/jobs/"+strings.Repeat("0", 24), nil)

	// Sam's other browser has to open it itself
	other := h.browser()
	other.key, other.id, other.handle = sam.key, sam.id, sam.handle
	other.count = 100
	if a := other.signIn(); a.status != 200 {
		t.Fatal(a.status, string(a.raw))
	}
	other.refused(409, "closed", "GET", at+"/files", nil)
	sam.must("GET", at+"/files", nil)

	// and after a while it closes, also while somebody is signed in
	h.at = h.at.Add(openFor - time.Minute)
	sam.must("GET", at+"/files", nil)
	h.at = h.at.Add(openFor + time.Minute)
	sam.refused(409, "closed", "GET", at+"/files", nil)
	sam.refused(403, "confirm", "POST", at+"/open", map[string]any{})
	sam.count = 200 // the same passkey was used elsewhere in the meantime
	if a := sam.signIn(); a.status != 200 {
		t.Fatal(a.status)
	}
	sam.must("POST", at+"/open", map[string]any{})
	sam.must("POST", at+"/close", map[string]any{})
	sam.refused(409, "closed", "GET", at+"/files", nil)

	// nothing in the database is any use without the other file, and nothing the browser gets has the key
	var key []byte
	h.a.db.QueryRow("SELECT key FROM servers").Scan(&key)
	if bytes.Contains(key, []byte("PRIVATE")) || len(key) < 60 {
		t.Errorf("the key is stored as %q", key)
	}
	if l := sam.must("GET", "/api/servers", nil); strings.Contains(string(l.raw), `"key":`) || strings.Contains(string(l.raw), "PRIVATE") || strings.Contains(string(l.raw), "known") {
		t.Errorf("the list has %s", l.raw)
	}
	if st, err := os.Stat(filepath.Join(h.dir, "data/servers.key")); err != nil || st.Mode().Perm() != 0o600 {
		t.Errorf("the file with the key: %v %v", st, err)
	}
	os.Remove(filepath.Join(h.dir, "data/servers.key"))
	h.a.hangUp(1)
	sam.refused(409, "nokey", "POST", at+"/open", map[string]any{})
	public := sam.must("POST", at+"/key", map[string]any{}).m["public"].(string)
	sam.refused(409, "nologin", "POST", at+"/open", map[string]any{})
	e.mu.Lock()
	e.takes = public
	e.mu.Unlock()
	sam.must("POST", at+"/open", map[string]any{})
	sam.must("DELETE", at, nil)
	sam.refused(404, "gone", "GET", at+"/files", nil)

	for _, q := range []map[string]any{{"host": "-oProxyCommand=x", "user": "sam"}, {"host": "a b", "user": "sam"}, {"host": "", "user": "sam"}, {"host": "a", "user": "sam", "port": 70000}} {
		sam.refused(400, "host", "POST", "/api/servers", q)
	}
	sam.refused(400, "user", "POST", "/api/servers", map[string]any{"host": "a", "user": "-l"})
}

func TestServerIsAnotherOne(t *testing.T) {
	h := newHouse(t)
	sam := h.owner("Sam")
	e := newElsewhere(t)
	e.put("a.txt", "a")
	at := "/api/servers/" + sam.addServer(e)
	first := ssh.FingerprintSHA256(e.host.PublicKey())
	e.mu.Lock()
	e.host = newSigner(t)
	second := ssh.FingerprintSHA256(e.host.PublicKey())
	e.mu.Unlock()
	h.a.hangUp(1)
	tried := e.tried.Load()
	sam.refused(409, "stranger", "GET", at+"/files", nil)
	a := sam.send("POST", at+"/open", map[string]any{"trust": first})
	if p := a.m["params"].(map[string]any); a.status != 409 || p["mark"] != second || p["known"] != first {
		t.Errorf("another server answers: %d %s", a.status, a.raw)
	}
	if e.tried.Load() != tried {
		t.Error("Attic showed its key to a server it doesn't know")
	}
	sam.must("POST", at+"/open", map[string]any{"trust": second})
	sam.must("GET", at+"/files", nil)

	// another address: ask again
	sam.must("PUT", at, map[string]any{"name": "Home", "host": "localhost", "port": e.port(), "user": "sam"})
	sam.refused(409, "stranger", "POST", at+"/open", map[string]any{})
	sam.must("PUT", at, map[string]any{"name": "Home", "host": "127.0.0.1", "port": 1, "user": "sam"})
	sam.refused(502, "noserver", "POST", at+"/open", map[string]any{})
}

func TestServerWithPassword(t *testing.T) {
	h := newHouse(t)
	sam := h.owner("Sam")
	e := newElsewhere(t)
	e.pass = "correct horse"
	e.put("a.txt", "a")
	q := map[string]any{"login": "password", "host": fmt.Sprintf("sftp://sam@127.0.0.1:%d", e.port())}
	sam.refused(400, "needpassword", "POST", "/api/servers", q)
	q["password"] = "wrong"
	made := sam.must("POST", "/api/servers", q)
	if made.m["public"] != "" || made.m["user"] != "sam" || made.m["host"] != "127.0.0.1" || made.m["port"] != float64(e.port()) || made.m["kind"] != "sftp" {
		t.Errorf("it is %s", made.raw)
	}
	at := fmt.Sprintf("/api/servers/%v", made.m["id"])
	mark := ssh.FingerprintSHA256(e.host.PublicKey())
	a := sam.send("POST", at+"/open", map[string]any{})
	if a.m["error"] != "stranger" || e.tried.Load() != 0 {
		t.Errorf("the password went to a server nobody knows: %d %s", a.status, a.raw)
	}
	sam.refused(409, "badlogin", "POST", at+"/open", map[string]any{"trust": mark})
	q["password"] = e.pass
	sam.must("PUT", at, q)
	sam.must("POST", at+"/open", map[string]any{"trust": mark})
	if n := names(sam.must("GET", at+"/files", nil)); n != "a.txt" {
		t.Errorf("there is %s", n)
	}
	sam.refused(400, "question", "POST", at+"/key", map[string]any{})

	// it is encrypted, and nobody gets to see it
	var secret []byte
	h.a.db.QueryRow("SELECT secret FROM servers").Scan(&secret)
	if len(secret) < 20 || bytes.Contains(secret, []byte("horse")) {
		t.Errorf("the password is stored as %q", secret)
	}
	if l := sam.must("GET", "/api/servers", nil); strings.Contains(string(l.raw), "horse") || strings.Contains(string(l.raw), "secret") {
		t.Errorf("the list has %s", l.raw)
	}
	// a new name for it needs no password, another server or another login does: the password must not go there
	delete(q, "password")
	q["name"] = "Tower"
	sam.must("PUT", at, q)
	sam.must("POST", at+"/open", map[string]any{})
	for _, x := range []map[string]any{{"host": "localhost", "port": e.port(), "user": "sam"}, {"host": "127.0.0.1", "port": 1, "user": "sam"}, {"host": "127.0.0.1", "port": e.port(), "user": "alex"}, {"kind": "smb", "host": "127.0.0.1", "port": e.port(), "user": "sam"}} {
		x["login"] = "password"
		sam.refused(400, "needpassword", "PUT", at, x)
	}
	// nor does it, when somebody writes another address into the database
	h.a.db.Exec("UPDATE servers SET host = 'localhost'")
	h.a.hangUp(1)
	tried := e.tried.Load()
	sam.refused(409, "badlogin", "POST", at+"/open", map[string]any{"trust": mark})
	if e.tried.Load() != tried {
		t.Error("the password went to another server")
	}
	// all in one: nothing is kept that doesn't work
	count := func() (n int) { h.a.db.QueryRow("SELECT COUNT(*) FROM servers").Scan(&n); return }
	x := map[string]any{"login": "password", "host": "127.0.0.1", "port": e.port(), "user": "sam", "password": "wrong", "connect": true}
	sam.refused(409, "stranger", "POST", "/api/servers", x)
	x["trust"] = mark
	sam.refused(409, "badlogin", "POST", "/api/servers", x)
	x["password"], x["dir"] = e.pass, "/nowhere"
	sam.refused(409, "nofolder", "POST", "/api/servers", x)
	if n := count(); n != 1 {
		t.Errorf("%d servers", n)
	}
	delete(x, "dir")
	other := fmt.Sprintf("/api/servers/%v", sam.must("POST", "/api/servers", x).m["id"])
	if n := names(sam.must("GET", other+"/files", nil)); n != "a.txt" {
		t.Errorf("there is %s", n)
	}
	x["password"] = "wrong"
	sam.refused(409, "badlogin", "PUT", other, x)
	sam.must("GET", other+"/files", nil) // still as it was
	x["host"], x["trust"] = "localhost", ""
	sam.refused(409, "stranger", "PUT", other, x)
	sam.must("DELETE", other, nil)

	// from the password to a key
	k := sam.must("PUT", at, map[string]any{"host": "127.0.0.1", "port": e.port(), "user": "sam"})
	h.a.db.QueryRow("SELECT secret FROM servers").Scan(&secret)
	if !strings.HasPrefix(k.m["public"].(string), "ssh-") || len(secret) != 0 {
		t.Errorf("now it has %s and %q", k.raw, secret)
	}
}

func TestServerAddress(t *testing.T) {
	for _, x := range []struct {
		in   serverSaid
		want serverSaid
		no   string
	}{
		{serverSaid{Host: "tower", User: "sam"}, serverSaid{Kind: "sftp", Login: "key", Host: "tower", Port: 22, User: "sam"}, ""},
		{serverSaid{Host: "sftp://sam@tower:2222/srv/x%20y", Login: "password"}, serverSaid{Kind: "sftp", Login: "password", Host: "tower", Port: 2222, User: "sam", Dir: "/srv/x y"}, ""},
		{serverSaid{Host: "smb://192.168.1.10/Media/Films/", Login: "guest", User: "x"}, serverSaid{Kind: "smb", Login: "guest", Host: "192.168.1.10", Port: 445, Dir: "Media/Films"}, ""},
		{serverSaid{Host: "SMB://sam:secret@tower", Kind: "sftp"}, serverSaid{Kind: "smb", Login: "password", Host: "tower", Port: 445, User: "sam"}, ""},
		{serverSaid{Host: `\\TOWER\Media`, User: `HOME\sam smith`}, serverSaid{Kind: "smb", Login: "password", Host: "TOWER", Port: 445, User: `HOME\sam smith`, Dir: "Media"}, ""},
		{serverSaid{Host: "tower.local:4450", Kind: "smb", Login: "guest"}, serverSaid{Kind: "smb", Login: "guest", Host: "tower.local", Port: 4450}, ""},
		{serverSaid{Host: "sam@tower/Media", Kind: "smb"}, serverSaid{Kind: "smb", Login: "password", Host: "tower", Port: 445, User: "sam", Dir: "Media"}, ""},
		{serverSaid{Host: "[fd12::1]", User: "sam"}, serverSaid{Kind: "sftp", Login: "key", Host: "fd12::1", Port: 22, User: "sam"}, ""},
		{serverSaid{Host: "fd12::1", Kind: "smb", Login: "guest"}, serverSaid{Kind: "smb", Login: "guest", Host: "fd12::1", Port: 445}, ""},
		{serverSaid{Host: "https://tower", User: "sam"}, serverSaid{}, "host"},
		{serverSaid{Host: "tower/Media", User: "sam"}, serverSaid{}, "host"},
		{serverSaid{Host: "sam@tower", User: "sam"}, serverSaid{}, "host"},
		{serverSaid{Host: "smb://", Login: "guest"}, serverSaid{}, "host"},
		{serverSaid{Host: "smb://tower/../x", Login: "guest"}, serverSaid{}, "name"},
		{serverSaid{Host: "smb://tower"}, serverSaid{}, "user"},
		{serverSaid{Host: "smb://tower", Login: "key", User: "sam"}, serverSaid{}, "question"},
		{serverSaid{Host: "tower", Login: "guest"}, serverSaid{}, "question"},
		{serverSaid{Host: "tower", Kind: "ftp", User: "sam"}, serverSaid{}, "question"},
	} {
		got, err := x.in.check()
		var f fail
		if x.no != "" {
			if !errors.As(new(App).asFail(nil, err), &f) || f.Code != x.no {
				t.Errorf("%+v: %v, not %s", x.in, err, x.no)
			}
			continue
		}
		if x.want.Name == "" {
			x.want.Name = got.Name
		}
		if err != nil || got != x.want {
			t.Errorf("%+v is %+v, %v", x.in, got, err)
		}
	}
}

func TestServerBreaksOff(t *testing.T) {
	h := newHouse(t)
	h.a.patience = time.Millisecond
	sam := h.owner("Sam")
	e := newElsewhere(t)
	body := make([]byte, piece+piece/2)
	rand.Read(body)
	e.put("film.mp4", string(body))
	e.put("other.txt", "x")
	at := "/api/servers/" + sam.addServer(e)
	h.a.hangUp(1)
	e.breaks.Store(piece + piece/4)
	to := map[string]any{"space": "mine", "path": ""}
	j := sam.wait(sam.must("POST", at+"/copy", map[string]any{"paths": []string{"film.mp4", "other.txt"}, "to": to}).m["job"])
	got, _ := os.ReadFile(filepath.Join(h.dir, "files/sam/film.mp4"))
	if j["state"] != "done" || j["at"] != j["size"] || !bytes.Equal(got, body) {
		t.Errorf("after a break: %v, %d bytes", j, len(got))
	}
	// somebody stops it
	h.a.hangUp(1)
	e.breaks.Store(piece / 2)
	h.a.patience = time.Hour
	id := sam.must("POST", at+"/copy", map[string]any{"paths": []string{"film.mp4"}, "to": to}).m["job"].(string)
	time.Sleep(100 * time.Millisecond)
	alex := h.guest(sam, "Alex", 0)
	alex.refused(404, "gone", "DELETE", "/api/jobs/"+id, nil)
	if n := alex.must("GET", "/api/jobs", nil); len(n.m["items"].([]any)) != 0 {
		t.Errorf("Alex sees %s", n.raw)
	}
	sam.must("DELETE", "/api/jobs/"+id, nil)
	if j := sam.wait(id); j["state"] != "stopped" {
		t.Errorf("it was stopped, and is %v", j)
	}
	if n := names(sam.must("GET", "/api/files?space=mine&path=", nil)); n != "film.mp4,other.txt" {
		t.Errorf("there is %s", n)
	}
	if left, _ := os.ReadDir(filepath.Join(h.dir, "files/sam/.attic/uploads")); len(left) != 0 {
		t.Errorf("%d halves are left over", len(left))
	}
}

func TestHome(t *testing.T) {
	c := Config{Home: []netip.Prefix{netip.MustParsePrefix("2001:db8:1::/48")}}
	for _, x := range []struct {
		remote, name, value string
		want                bool
	}{
		{"192.168.1.20:4000", "", "", true}, {"100.101.102.103:4000", "", "", true}, {"127.0.0.1:1", "", "", true}, {"[fd12::1]:1", "", "", true}, {"[::ffff:10.0.0.1]:1", "", "", true},
		{"203.0.113.9:1", "", "", false}, {"[2001:db8::1]:1", "", "", false}, {"[2001:db8:1::5]:1", "", "", true},
		{"172.18.0.3:1", "X-Forwarded-For", "100.64.0.9", true}, {"172.18.0.3:1", "X-Forwarded-For", "10.0.0.1, 8.8.8.8", false}, {"172.18.0.3:1", "X-Forwarded-For", "8.8.8.8, 10.0.0.1", false},
		{"203.0.113.9:1", "X-Forwarded-For", "10.0.0.1", false}, {"10.0.0.1:1", "Forwarded", "for=8.8.8.8", false}, {"10.0.0.1:1", "Forwarded", "by=8.8.8.8;for=192.168.0.1:80", true}, {"10.0.0.1:1", "Forwarded", "For=_hidden", false},
	} {
		r := &http.Request{RemoteAddr: x.remote, Header: http.Header{}}
		if x.name != "" {
			r.Header.Set(x.name, x.value)
		}
		if got := c.home(r); got != x.want {
			t.Errorf("%s %s %q: %v", x.remote, x.name, x.value, got)
		}
	}
}
