package backup

import (
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	dav "golang.org/x/net/webdav"

	"github.com/pbarcio/attic/internal/backup/pretend"
	"github.com/pbarcio/attic/internal/remote"
)

func drives(t *testing.T) *pretend.Drives {
	d := pretend.New()
	Through, pause = d, time.Millisecond
	t.Cleanup(func() { Through, pause = nil, time.Second })
	return d
}

// signIn goes through the whole question, as an owner would.
func signIn(t *testing.T, d *pretend.Drives, kind string) Grant {
	t.Helper()
	secret := map[string]string{"google": pretend.Secret}[kind]
	a, err := Ask(ctx, kind, pretend.App, secret)
	if err != nil {
		t.Fatal(kind, err)
	}
	a.every = 0
	if _, ok, err := a.Done(ctx, ""); ok || err != nil {
		t.Fatal(kind, "nobody has said yes:", ok, err)
	}
	code := ""
	if kind == "dropbox" {
		if a.Code != "" {
			t.Fatal(a.Code)
		}
		res, err := client().Get(a.URL)
		if err != nil || res.StatusCode != 200 {
			t.Fatal(res, err)
		}
		if _, _, err := a.Done(ctx, "something else"); !errors.Is(err, ErrCode) || !errors.As(err, new(Final)) {
			t.Fatal(err)
		}
		code = " " + pretend.Paste + " "
	} else if a.Code != pretend.Code || !strings.HasPrefix(a.URL, "https://www.") {
		t.Fatal(a.Code, a.URL)
	} else {
		d.Yes(kind)
	}
	g, ok, err := a.Done(ctx, code)
	if !ok || err != nil || g.Refresh == "" || g.Kind != kind || g.Secret != secret {
		t.Fatal(kind, g, ok, err)
	}
	if again, ok, err := a.Done(ctx, ""); !ok || err != nil || again != g {
		t.Fatal("asked twice:", again, ok, err)
	}
	return g
}

func TestDrives(t *testing.T) {
	for _, x := range []struct {
		name, kind, dir string
		how             func(*pretend.Drives)
	}{
		{"google", "google", "Attic backup", nil},
		{"google with odd names", "google", `Sam's \ "backup" ü`, func(d *pretend.Drives) { d.Page = 3 }},
		{"google, busy", "google", "Attic backup", func(d *pretend.Drives) { d.Busy, d.Lasts = 5, 7 }},
		{"dropbox", "dropbox", "", nil},
		{"dropbox in a folder", "dropbox", "Säfe 😀/At Home", func(d *pretend.Drives) { d.Busy, d.Lasts, d.Page = 5, 7, 2 }},
		{"onedrive", "onedrive", "", nil},
		{"onedrive in a folder", "onedrive", "My Attic/100% + #1", func(d *pretend.Drives) { d.Busy, d.Lasts, d.Page, d.Shy = 5, 7, 2, true }},
		{"onedrive, personal", "onedrive", "", func(d *pretend.Drives) { d.Own, d.Shy = true, true }},
	} {
		t.Run(x.name, func(t *testing.T) {
			d := drives(t)
			if x.how != nil {
				x.how(d)
			}
			g := signIn(t, d, x.kind)
			var kept []string
			at := ""
			rounds(t, func() Place {
				p := must(Drive(g, x.dir, at, func(s string) { kept = append(kept, s); g.Refresh = s }))
				if p, ok := p.(*google); ok && at == "" {
					must(p.folder(ctx, "", true))
					at = Where(p)
				}
				return p
			})
			if at == "" && x.kind == "google" {
				t.Error("nobody knows where it is")
			}
			if (len(kept) > 0) != (x.kind == "onedrive") {
				t.Error("new ones to keep:", kept)
			}
			p := must(Drive(g, x.dir, at, nil))
			if w := Whose(ctx, p); (w == pretend.Owner) != (x.kind != "onedrive") {
				t.Errorf("whose: %q", w)
			}

			d.Set(func(d *pretend.Drives) { d.Full = true })
			if err := p.Put(ctx, "data/ab/x", []byte("x")); !errors.Is(err, ErrFull) || !errors.As(err, new(Final)) {
				t.Error("full:", err)
			}
			d.Set(func(d *pretend.Drives) { d.Full = false })
			d.Forget()
			if _, err := p.Get(ctx, about); !errors.Is(err, ErrSignin) || !errors.As(err, new(Final)) {
				t.Error("taken back:", err)
			}
		})
	}
}

func TestDriveSigningIn(t *testing.T) {
	d := drives(t)
	for _, kind := range []string{"google", "onedrive"} {
		if _, err := Ask(ctx, kind, "another", "x"); !errors.Is(err, ErrClient) {
			t.Error(kind, err)
		}
		a := must(Ask(ctx, kind, pretend.App, pretend.Secret))
		a.every = 0
		d.No()
		if _, _, err := a.Done(ctx, ""); !errors.Is(err, ErrRefuse) {
			t.Error(kind, err)
		}
		a.Until = time.Now().Add(-time.Second)
		if _, _, err := a.Done(ctx, ""); !errors.Is(err, ErrLate) {
			t.Error(kind, err)
		}
	}
	a := must(Ask(ctx, "google", pretend.App, "wrong"))
	d.Yes("google")
	if _, _, err := a.Done(ctx, ""); !errors.Is(err, ErrClient) {
		t.Error(err)
	}
	a = must(Ask(ctx, "google", pretend.App, pretend.Secret))
	if a.every != time.Second {
		t.Error(a.every)
	}
	d.Yes("google")
	a.last = time.Now() // it was asked just now, so it isn't asked again
	if _, ok, err := a.Done(ctx, ""); ok || err != nil {
		t.Error(ok, err)
	}
	if _, err := Ask(ctx, "icloud", pretend.App, ""); err == nil {
		t.Error("there is no such drive")
	}
	if _, err := Drive(Grant{Kind: "google", Client: pretend.App}, "", "", nil); !errors.Is(err, ErrSignin) {
		t.Error(err)
	}
}

// What Google does that no other place does: two of one name, another name for the folder, and an interface that has to be turned on.
func TestGoogle(t *testing.T) {
	d := drives(t)
	g := signIn(t, d, "google")
	d.Set(func(d *pretend.Drives) { d.Off = true })
	if _, err := Open(ctx, must(Drive(g, "Attic", "", nil)), NewKey()); !errors.Is(err, ErrOff) {
		t.Fatal(err)
	}
	d.Set(func(d *pretend.Drives) { d.Off = false })

	key, dir, files := NewKey(), t.TempDir(), map[string][]byte{"a": noise(9000), "b": noise(pieceIs + 5), "c": []byte("c")}
	fill(t, dir, files)
	p := must(Drive(g, "Attic", "", nil))
	if _, err := Open(ctx, p, key); !errors.Is(err, fs.ErrNotExist) || Where(p) != "" {
		t.Fatal("looking makes nothing:", err, Where(p))
	}
	b := must(Create(ctx, p, key, time.Now()))
	lists := d.Asked["list"]
	day := must(b.Run(ctx, "", time.Now(), tree(t, dir, nil), notes{}, nil))
	if n := d.Asked["list"] - lists; n > 16 { // one for each folder, and not one more for each piece
		t.Error("so many questions:", n)
	}
	n := d.Count("google")
	if n != 1+1+4+1 { // what it is, the day, the pieces, the list
		t.Error(n)
	}

	// a line that broke at the wrong moment
	d.Twice()
	p = must(Drive(g, "Attic", "", nil))
	b = must(Open(ctx, p, key))
	same(t, back(t, b, must(b.Days(ctx))[0]), files)
	if err := p.Put(ctx, about, must(p.Get(ctx, about))); err != nil {
		t.Fatal(err)
	}
	if left := d.Count("google"); left != 2*n-1 {
		t.Error("what is written again is there once:", left)
	}
	if err := b.Forget(ctx, day); err != nil {
		t.Fatal(err)
	}
	if left := d.Count("google"); left != 2*n-3 {
		t.Error("what is deleted is gone:", left)
	}

	// somebody gives the folder another name, and then throws it away
	at := Where(p)
	d.Rename("Old things")
	if _, err := Open(ctx, must(Drive(g, "Attic", at, nil)), key); err != nil {
		t.Error("with another name:", err)
	}
	d.Bin()
	if _, err := Open(ctx, must(Drive(g, "Attic", at, nil)), key); !errors.Is(err, fs.ErrNotExist) {
		t.Error("in the bin:", err)
	}
	if err := must(Drive(g, "Attic", "gone for good", nil)).Put(ctx, about, []byte("x")); !errors.Is(err, fs.ErrNotExist) {
		t.Error("deleted for good:", err)
	}
}

func TestDropboxScope(t *testing.T) {
	d := drives(t)
	g := signIn(t, d, "dropbox")
	d.Set(func(d *pretend.Drives) { d.Off = true })
	if err := Probe(ctx, must(Drive(g, "", "", nil))); !errors.Is(err, ErrScope) {
		t.Fatal(err)
	}
}

func TestWebDAV(t *testing.T) {
	pause = time.Millisecond
	defer func() { pause = time.Second }()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "sam ü"), 0o755); err != nil {
		t.Fatal(err)
	}
	h, k, halves := &dav.Handler{Prefix: "/remote.php/dav", FileSystem: dav.Dir(dir), LockSystem: dav.NewMemLS()}, 0, true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, p, _ := r.BasicAuth(); u != "sam" || p != "pass:wörd" {
			w.WriteHeader(401)
			return
		}
		if k++; k%6 == 0 {
			w.WriteHeader(503)
			return
		}
		if halves = halves && (r.Method != "PUT" || strings.HasSuffix(r.URL.Path, ".half")); r.URL.Path == "/moved" {
			http.Redirect(w, r, "https://example.com/", http.StatusMovedPermanently)
			return
		}
		h.ServeHTTP(w, r)
	}))
	defer srv.Close()
	at := srv.URL + "/remote.php/dav/sam%20%C3%BC/"
	open := func() Place { return must(WebDAV(at, "Backups/At home (+ä%&)", "sam", "pass:wörd")) }
	rounds(t, open)
	rounds(t, func() Place { return must(WebDAV(at, "", "sam", "pass:wörd")) })
	if !halves {
		t.Error("something was written under its own name at once")
	}
	filepath.WalkDir(dir, func(p string, _ fs.DirEntry, _ error) error {
		if strings.HasSuffix(p, ".half") {
			t.Error("left over:", p)
		}
		return nil
	})
	if _, err := Open(ctx, must(WebDAV(at, "", "sam", "wrong")), NewKey()); !errors.Is(err, remote.ErrLogin) || !errors.As(err, new(Final)) {
		t.Error(err)
	}
	if err := Probe(ctx, must(WebDAV(srv.URL+"/moved", "", "sam", "pass:wörd"))); err == nil {
		t.Error("it went on somewhere else")
	}
	if _, err := must(WebDAV(srv.URL+"/moved", "", "sam", "pass:wörd")).Get(ctx, ""); !errors.Is(err, ErrNoDAV) {
		t.Error(err)
	}
	for _, bad := range []string{"", "nonsense", "ftp://x", "https://a:b@host", "https://host?x=y"} {
		if _, err := WebDAV(bad, "", "a", "b"); err == nil {
			t.Error(bad)
		}
	}
}
