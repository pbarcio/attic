//go:build linux

package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

// The test starts itself again, locked in, as a shell that tries what it may not.
func TestCage(t *testing.T) {
	if dir := os.Getenv("ATTIC_CAGE"); dir != "" {
		t.Fatal(Cage(dir, "/bin/sh", []string{"-c", os.Getenv("ATTIC_TRY")}))
	}
	if _, _, no := unix.Syscall(unix.SYS_LANDLOCK_CREATE_RULESET, 0, 0, unix.LANDLOCK_CREATE_RULESET_VERSION); no != 0 {
		t.Skip("this system can't lock programs in:", no)
	}
	base := t.TempDir()
	in, out := filepath.Join(base, "in"), filepath.Join(base, "out")
	os.Mkdir(in, 0o700)
	os.Mkdir(out, 0o700)
	os.WriteFile(filepath.Join(out, "secret"), []byte("SECRET"), 0o600)
	try := func(what string) string {
		cmd := exec.Command(os.Args[0], "-test.run=^TestCage$")
		cmd.Env = append(os.Environ(), "ATTIC_CAGE="+in, "ATTIC_TRY="+what)
		b, _ := cmd.CombinedOutput()
		return string(b)
	}
	if s := try("echo hello > " + in + "/x && read a < " + in + "/x && echo got $a"); !strings.Contains(s, "got hello") {
		t.Errorf("it can't work in its own folder: %s", s)
	}
	for _, what := range []string{"read a < " + out + "/secret && echo got $a", "echo x > " + out + "/new && echo got", "read a < /etc/passwd && echo got $a", "for f in " + out + "/*; do [ -f $f ] && read a < $f && echo got $a; done"} {
		if s := try(what); strings.Contains(s, "got") {
			t.Errorf("%s: %s", what, s)
		}
	}
}
