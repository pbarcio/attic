package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/pbarcio/attic/internal/disk"
)

// thumbs makes the small pictures. A program of its own does it (vipsthumbnail), one picture at a time, and it is gone again
// afterwards: opening a large photo takes more memory than all of Attic. It gets the open file and no name, so it sees
// nothing else.
type thumbs struct {
	dir string
	log *log.Logger
	one sync.Mutex
	bad sync.Map // files that can't be opened, so nobody tries again and again
}

var pictures = map[string]bool{".jpg": true, ".jpeg": true, ".png": true, ".gif": true, ".webp": true, ".avif": true, ".heic": true, ".heif": true, ".tif": true, ".tiff": true, ".bmp": false, ".pdf": true}

const thumbsMax = 2 << 30

func (t *thumbs) get(ctx context.Context, f *os.File, key string, e disk.Entry, size int) (*os.File, error) {
	if !pictures[strings.ToLower(path.Ext(e.Name))] {
		return nil, no(404, "nopicture")
	}
	id := hash(fmt.Sprintf("%s\n%s\n%d\n%d\n%d", key, e.Path, e.Size, e.Time.UnixNano(), size))
	file := filepath.Join(t.dir, id[:2], id+".webp")
	if p, err := os.Open(file); err == nil {
		return p, nil
	}
	if _, bad := t.bad.Load(id); bad {
		return nil, no(404, "nopicture")
	}
	t.one.Lock()
	defer t.one.Unlock()
	if err := ctx.Err(); err != nil { // whoever wanted it has scrolled on
		return nil, err
	}
	if p, err := os.Open(file); err == nil {
		return p, nil
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return nil, err
	}
	end, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	tmp := file + ".tmp.webp"
	cmd := exec.CommandContext(end, "vipsthumbnail", "stdin", "--size", fmt.Sprintf("%dx%d>", size, size), "--rotate", "-o", tmp+"[Q=80,strip]")
	cmd.Stdin = f
	cmd.Dir = t.dir
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=/nonexistent", "VIPS_CONCURRENCY=1", "VIPS_DISC_THRESHOLD=64m", "TMPDIR=" + t.dir}
	out, err := cmd.CombinedOutput()
	if err != nil {
		os.Remove(tmp)
		if errors.Is(err, exec.ErrNotFound) {
			return nil, no(404, "nopicture")
		}
		t.bad.Store(id, true)
		t.log.Printf("no small picture of a %s file: %v %.200s", path.Ext(e.Name), err, strings.TrimSpace(string(out)))
		return nil, no(404, "nopicture")
	}
	if err := os.Rename(tmp, file); err != nil {
		return nil, err
	}
	return os.Open(file)
}

// tidy deletes the oldest pictures when there are too many. They can always be made again.
func (t *thumbs) tidy() {
	type pic struct {
		file string
		size int64
		at   time.Time
	}
	var all []pic
	var sum int64
	files, _ := filepath.Glob(filepath.Join(t.dir, "??", "*.webp"))
	for _, f := range files {
		if st, err := os.Stat(f); err == nil {
			all = append(all, pic{f, st.Size(), st.ModTime()})
			sum += st.Size()
		}
	}
	if sum <= thumbsMax {
		return
	}
	sort.Slice(all, func(i, j int) bool { return all[i].at.Before(all[j].at) })
	for _, p := range all {
		if sum <= thumbsMax*3/4 {
			break
		}
		if os.Remove(p.file) == nil {
			sum -= p.size
		}
	}
}
