package remote

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"reflect"
	"strconv"
	"testing"
	"time"

	"github.com/cloudsoda/go-smb2"

	"github.com/pbarcio/attic/internal/disk"
)

// TestGuestIsSeen looks whether the library still has what guest() reads. Otherwise nobody with a name would get in any more.
func TestGuestIsSeen(t *testing.T) {
	in, ok := reflect.TypeFor[smb2.Session]().FieldByName("s")
	if !ok || in.Type.Kind() != reflect.Pointer {
		t.Fatal("no session")
	}
	if f, ok := in.Type.Elem().FieldByName("sessionFlags"); !ok || f.Type.Kind() != reflect.Uint16 {
		t.Error("no sessionFlags")
	}
}

// TestSharedFolders needs a real server with shared folders: tools/samba.sh starts one and runs this against it.
func TestSharedFolders(t *testing.T) {
	host := os.Getenv("ATTIC_TEST_SMB")
	if host == "" {
		t.Skip("no ATTIC_TEST_SMB")
	}
	port, _ := strconv.Atoi(os.Getenv("ATTIC_TEST_SMB_PORT"))
	if port == 0 {
		port = 445
	}
	ctx := context.Background()
	names := func(l []Found) (s string) {
		for _, f := range l {
			s += f.Name + ","
		}
		return s
	}
	sam := Login{SMB: true, Host: host, Port: port, User: "sam smith", Password: "correct horse ü"}
	c, err := Dial(ctx, sam, "")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	top, _, err := c.List(ctx, "")
	if err != nil || names(top) != "Media,Private," && names(top) != "Private,Media," {
		t.Fatalf("at the top is %s %v", names(top), err)
	}
	in, left, err := c.List(ctx, "Media/Füße & Hände")
	if err != nil || len(in) != 2 || left != 0 {
		t.Errorf("in there is %s, %d left, %v", names(in), left, err)
	}
	f, e, err := c.Open("Media/big.bin")
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile(os.Getenv("ATTIC_TEST_SMB_BIG"))
	if err != nil {
		t.Fatal(err)
	}
	began := time.Now()
	got, err := io.ReadAll(f)
	if err != nil || !bytes.Equal(got, want) || e.Size != int64(len(want)) {
		t.Errorf("read %d of %d, %v", len(got), len(want), err)
	}
	t.Logf("%.0f MB/s", float64(len(got))/1e6/time.Since(began).Seconds())
	f.Seek(int64(len(want))-1000, io.SeekStart)
	if got, err = io.ReadAll(f); err != nil || !bytes.Equal(got, want[len(want)-1000:]) {
		t.Errorf("the end is %d bytes, %v", len(got), err)
	}
	f.Close()
	n := 0
	if left, err := c.Walk(ctx, "", func(disk.Entry) error { n++; return nil }); err != nil || n < 8 {
		t.Errorf("walked %d, left %d, %v", n, left, err)
	}
	for _, p := range []string{"Nothing", "Media/nothing", "Media/big.bin/x", "IPC$", "Media/nothing/x.txt"} {
		if _, err := c.Stat(p); !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, fs.ErrPermission) {
			t.Errorf("%s: %v", p, err)
		}
		if _, _, err := c.List(ctx, p); !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, fs.ErrPermission) {
			t.Errorf("%s: %v", p, err)
		}
	}
	if c.Dead() {
		t.Error("asking for what isn't there has ended the connection")
	}
	if err := c.alive(); err != nil {
		t.Error(err)
	}

	in1, err := Dial(ctx, sam, "Media/Füße & Hände")
	if err != nil {
		t.Fatal(err)
	}
	if l, _, err := in1.List(ctx, ""); err != nil || len(l) != 2 {
		t.Errorf("beginning in a folder: %s %v", names(l), err)
	}
	in1.Close()

	guest, err := Dial(ctx, Login{SMB: true, Host: host, Port: port}, "")
	if err != nil {
		t.Fatal(err)
	}
	defer guest.Close()
	if l, _, err := guest.List(ctx, "Media"); err != nil || len(l) == 0 {
		t.Errorf("a guest sees %s %v", names(l), err)
	}
	if _, _, err := guest.List(ctx, "Private"); !errors.Is(err, fs.ErrPermission) {
		t.Errorf("a guest in Private: %v", err)
	}
	for _, l := range []Login{{User: "sam smith", Password: "wrong"}, {User: "nobody at all", Password: "x"}, {User: "sam smith"}} { // the second one this server takes for a guest
		l.SMB, l.Host, l.Port = true, host, port
		if c, err := Dial(ctx, l, ""); !errors.Is(err, ErrLogin) {
			t.Errorf("%s with %q: %v", l.User, l.Password, err)
			if err == nil {
				c.Close()
			}
		}
	}
}
