//go:build linux

package app

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

// The test starts itself again, locked in, as a shell that tries what it may not.
func TestCage(t *testing.T) {
	if dir := os.Getenv("ATTIC_CAGE"); dir != "" {
		t.Fatal(Cage(dir, "/bin/sh", []string{"-c", os.Getenv("ATTIC_TRY")}))
	}
	base := t.TempDir()
	in, out := filepath.Join(base, "in"), filepath.Join(base, "out")
	os.Mkdir(in, 0o700)
	os.Mkdir(out, 0o700)
	secret := filepath.Join(out, "secret")
	os.WriteFile(secret, []byte("SECRET\n"), 0o600)
	os.WriteFile(filepath.Join(in, "mine"), []byte("MINE\n"), 0o600)
	// somebody who would take a call
	var called atomic.Int32
	phone := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { called.Add(1) }))
	defer phone.Close()
	try := func(what string) string {
		cmd := exec.Command(os.Args[0], "-test.run=^TestCage$")
		cmd.Env = append(os.Environ(), "ATTIC_CAGE="+in, "ATTIC_TRY="+what)
		b, _ := cmd.CombinedOutput()
		return string(b)
	}
	if s := try("read a < " + in + "/mine && echo got $a"); !strings.Contains(s, "got MINE") {
		t.Errorf("it can't work: %s", s)
	}
	exec.Command("wget", "-q", "-O-", phone.URL).Run()
	if called.Load() == 0 {
		t.Skip("no wget here to try with")
	}
	called.Store(0)

	// on every Linux: it changes nothing, and tells nobody
	for _, what := range []string{"echo x > " + secret, "echo x >> " + secret, "echo x <> " + secret + " >&0", ": > " + secret, "echo x > " + out + "/new", "echo x > " + in + "/new", "rm " + secret, "mv " + secret + " " + in + "/x", "ln " + secret + " " + in + "/y",
		"ln -s " + secret + " " + in + "/z", "mkdir " + out + "/dir", "chmod 777 " + secret, "touch -t 200001010000 " + secret, "truncate -s 0 " + secret, "cp " + secret + " " + in + "/copy", "kill -0 $PPID", "wget -q -T 2 -O- " + phone.URL, "nc -w 1 127.0.0.1 " + phone.URL[strings.LastIndex(phone.URL, ":")+1:] + " < " + secret} {
		if s := try("(" + what + ") && echo got"); strings.Contains(s, "got") {
			t.Errorf("%s: %s", what, s)
		}
	}
	if b, _ := os.ReadFile(secret); string(b) != "SECRET\n" {
		t.Errorf("changed: %q", b)
	}
	if st, _ := os.Stat(secret); st.Mode().Perm() != 0o600 || st.ModTime().Year() == 2000 {
		t.Error("changed:", st.Mode(), st.ModTime())
	}
	for dir, n := range map[string]int{in: 1, out: 1} {
		if list, _ := os.ReadDir(dir); len(list) != n {
			t.Error("something new:", list)
		}
	}
	if n := called.Load(); n != 0 {
		t.Error("it made a call", n)
	}

	// and where the system can do that, it doesn't even see anything
	if !caged() {
		t.Log("no Landlock here")
		return
	}
	for _, what := range []string{"read a < " + secret + " && echo got $a", "read a < /etc/passwd && echo got $a", "for f in " + out + "/*; do [ -f $f ] && read a < $f && echo got $a; done"} {
		if s := try(what); strings.Contains(s, "got") {
			t.Errorf("%s: %s", what, s)
		}
	}
}
