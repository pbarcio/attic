package app

import (
	"bytes"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/webdav"

	"github.com/pbarcio/attic/internal/backup"
	"github.com/pbarcio/attic/internal/backup/pretend"
)

// The places that ask their owner: signing in, going on without it, being thrown out, and bringing everything back with a kit that is too old.
func TestBackupInADrive(t *testing.T) {
	signPause = 20 * time.Millisecond
	for _, kind := range []string{"google", "dropbox", "onedrive"} {
		t.Run(kind, func(t *testing.T) {
			d := pretend.New()
			backup.Through = d
			defer func() { backup.Through = nil }()
			h := newHouse(t)
			sam := h.owner("Sam")
			kim := h.guest(sam, "Kim", 0)
			sam.upload("mine", "", "one.txt", "zebra", "")
			app := obj{"kind": kind, "id": " " + pretend.App + " ", "secret": map[string]string{"google": pretend.Secret}[kind]}

			kim.refused(403, "owner", "POST", "/api/backup/sign", app)
			sam.refused(400, "question", "POST", "/api/backup/sign", obj{"kind": "s3", "id": "x"})
			sam.refused(400, "backupapp", "POST", "/api/backup/sign", obj{"kind": kind})
			sam.refused(409, "backupwait", "PUT", "/api/backup", obj{"kind": kind})
			sam.refused(409, "backuplate", "PUT", "/api/backup", obj{"kind": kind, "sign": "nonsense"})
			if kind != "dropbox" { // that one only says so on its own page
				sam.refused(409, "backupapp", "POST", "/api/backup/sign", obj{"kind": kind, "id": "another", "secret": "x"})
			}

			// yes answers the question as somebody does on the page of the drive
			yes := func() string {
				t.Helper()
				a := sam.must("POST", "/api/backup/sign", app).m
				id, code := a["id"].(string), ""
				if strings.Contains(string(sam.must("GET", "/api/backup", nil).raw), id) {
					t.Error("the question is nobody else's business")
				}
				if kind == "dropbox" {
					r := httptest.NewRequest("GET", a["url"].(string), nil)
					d.ServeHTTP(httptest.NewRecorder(), r)
					sam.refused(409, "backupcode", "POST", "/api/backup/sign/"+id, obj{"code": "nonsense"})
					code = pretend.Paste
				} else {
					if a["code"] != pretend.Code || a["until"].(float64) < float64(time.Now().Unix()) {
						t.Error(a)
					}
					if a := sam.must("POST", "/api/backup/sign/"+id, obj{}).m; a["done"] != false {
						t.Error(a)
					}
					sam.refused(409, "backupwait", "PUT", "/api/backup", obj{"kind": kind, "sign": id})
					d.Yes(kind)
				}
				kim.refused(403, "owner", "POST", "/api/backup/sign/"+id, obj{"code": code})
				for range 100 {
					if sam.must("POST", "/api/backup/sign/"+id, obj{"code": code}).m["done"] == true {
						return id
					}
					time.Sleep(50 * time.Millisecond)
				}
				t.Fatal("it doesn't hear the yes")
				return ""
			}
			id := yes()
			other := map[string]string{"google": "dropbox", "dropbox": "onedrive", "onedrive": "google"}[kind]
			sam.refused(409, "backupwait", "PUT", "/api/backup", obj{"kind": other, "sign": id})
			kit := sam.must("PUT", "/api/backup", obj{"kind": kind, "sign": id}).m
			sam.refused(409, "backuplate", "PUT", "/api/backup", obj{"kind": kind, "sign": id}) // it is good for once
			a := sam.must("GET", "/api/backup", nil)
			s := sam.rested()
			if s["trouble"] != "" || s["days"].(float64) != 1 {
				t.Fatal(s, h.out)
			}
			if x := string(a.raw); strings.Contains(x, "refresh") || strings.Contains(x, pretend.Secret) || !strings.Contains(x, pretend.App) {
				t.Error("what is secret isn't shown:", x)
			}
			want := map[string]string{"google": "Attic backup at Google Drive (sam@example.com)", "dropbox": "Dropbox (sam@example.com)", "onedrive": "OneDrive"}[kind]
			if s["name"] != want {
				t.Error(s["name"])
			}
			old, err := fromKit(kit["kit"].(string))
			if err != nil || old.Refresh == "" || (old.At == "") != (kind != "google") {
				t.Fatal(old, err)
			}

			// the hour is changed: nobody has to sign in for that, and it is still the same backup
			sam.must("PUT", "/api/backup", obj{"kind": kind, "hour": 5})
			if s := sam.rested(); s["trouble"] != "" || s["days"].(float64) != 2 || s["hour"].(float64) != 5 {
				t.Fatal(s, h.out)
			}
			now, err := h.a.backupTarget()
			if err != nil || (now.Refresh == old.Refresh) != (kind != "onedrive") {
				t.Error("what the drive gives anew is kept:", old.Refresh, now.Refresh, err)
			}
			if kind == "google" { // it is found under any name
				d.Rename("Something else")
				sam.must("POST", "/api/backup/now", obj{"do": "start"})
				if s := sam.rested(); s["trouble"] != "" || s["days"].(float64) != 3 {
					t.Fatal(s, h.out)
				}
			}

			// Attic is thrown out
			d.Forget()
			sam.must("POST", "/api/backup/now", obj{"do": "start"})
			if s := sam.rested(); s["trouble"] != "backupsignin" {
				t.Fatal(s, h.out)
			}
			sam.refused(409, "backupsignin", "PUT", "/api/backup", obj{"kind": kind})
			sam.must("PUT", "/api/backup", obj{"kind": kind, "sign": yes()})
			if s := sam.rested(); s["trouble"] != "" || s["days"].(float64) < 3 {
				t.Fatal("it goes on where it was:", s, h.out)
			}
			if d.Count(kind) < 5 {
				t.Error(d.Count(kind))
			}

			// the server is gone, and what is in the kit isn't good any more
			d.Forget()
			said := kitMark + strings.SplitN(kit["kit"].(string), kitMark, 2)[1] + "\n"
			if kind == "dropbox" {
				said += "nonsense\n" + pretend.Paste + "\n"
			} else {
				go func() { time.Sleep(100 * time.Millisecond); d.Yes(kind) }()
			}
			files, data := t.TempDir(), t.TempDir()
			var out bytes.Buffer
			if err := Restore(files, data, "", "1", strings.NewReader(said+"\n"), &terminal{d: d, b: &out}); err != nil {
				t.Fatal(err, out.String())
			}
			if b, err := os.ReadFile(filepath.Join(files, "sam", "one.txt")); err != nil || string(b) != "zebra" {
				t.Fatal(string(b), err)
			}
			if kind != "dropbox" && !strings.Contains(out.String(), pretend.Code) {
				t.Error(out.String())
			}

			// and with nothing but the recovery key
			typed := map[string]string{"google": "4\n" + pretend.App + "\n" + pretend.Secret + "\nSomething else\n", "dropbox": "5\n" + pretend.App + "\n\n", "onedrive": "6\n" + pretend.App + "\n\n"}[kind]
			said = "\n" + typed + kit["key"].(string) + "\n"
			if kind == "dropbox" {
				said += pretend.Paste + "\n"
			} else {
				d.Yes(kind)
			}
			if err := Restore(t.TempDir(), t.TempDir(), "", "1", strings.NewReader(said+"\n"), &terminal{d: d, b: &out}); err != nil {
				t.Fatal(err, out.String())
			}
		})
	}
}

// terminal is one with somebody in front of it who opens the address that is shown.
type terminal struct {
	d *pretend.Drives
	b *bytes.Buffer
}

func (o *terminal) Write(b []byte) (int, error) {
	for _, s := range strings.Fields(string(b)) {
		if strings.HasPrefix(s, "https://www.dropbox.com/") {
			o.d.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", s, nil))
		}
	}
	return o.b.Write(b)
}

func TestBackupOverWebDAV(t *testing.T) {
	dir := t.TempDir()
	srv := httptest.NewServer(&webdav.Handler{FileSystem: webdav.Dir(dir), LockSystem: webdav.NewMemLS()})
	defer srv.Close()
	h := newHouse(t)
	sam := h.owner("Sam")
	sam.upload("mine", "", "one.txt", "zebra", "")
	for want, q := range map[string]obj{
		"backupdav":    {"kind": "webdav", "url": "https://x/?y=z", "user": "sam", "password": "x"},
		"needpassword": {"kind": "webdav", "url": srv.URL, "user": "sam"},
	} {
		sam.refused(400, want, "PUT", "/api/backup", q)
	}
	sam.refused(409, "backupaway", "PUT", "/api/backup", obj{"kind": "webdav", "url": "http://127.0.0.1:1", "user": "sam", "password": "x"})
	kit := sam.must("PUT", "/api/backup", obj{"kind": "webdav", "url": srv.URL + "/", "user": "sam", "password": "secret"}).m
	s := sam.rested()
	if s["trouble"] != "" || !strings.HasPrefix(s["name"].(string), "attic-backup at 127.0.0.1") || s["place"].(obj)["password"] != nil {
		t.Fatal(s, h.out)
	}
	sam.must("PUT", "/api/backup", obj{"kind": "webdav", "url": srv.URL, "user": "sam"}) // as it was
	if s := sam.rested(); s["trouble"] != "" || s["days"].(float64) != 2 {
		t.Fatal(s, h.out)
	}
	files, data := t.TempDir(), t.TempDir()
	if err := Restore(files, data, "", "1", strings.NewReader("\n7\n"+srv.URL+"\nsam\nsecret\n\n"+kit["key"].(string)+"\n\n"), &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(files, "sam", "one.txt")); err != nil || string(b) != "zebra" {
		t.Fatal(string(b), err)
	}
	if _, err := os.Stat(filepath.Join(h.dir, "data", "text.db")); err != nil {
		t.Fatal(err)
	}
	if old, _ := filepath.Glob(filepath.Join(data, "text.db*")); len(old) > 0 {
		t.Fatal("what was read in the files came along, half of it: ", old)
	}
}
