package backup

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path"
	"time"
)

// folder is a place on another disk of this server.
type folder struct{ root *os.Root }

// Folder opens one. It has to be there already: a disk that isn't mounted looks like an empty folder that somebody would have to make.
func Folder(dir string) (Place, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, Final{err}
	}
	return folder{root}, nil
}

func (f folder) Close() { f.root.Close() }

func (f folder) Put(_ context.Context, name string, b []byte) error {
	if err := f.root.MkdirAll(path.Dir(name), 0o700); err != nil {
		return err
	}
	half := name + ".half"
	w, err := f.root.OpenFile(half, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = w.Write(b)
	if err == nil {
		err = w.Sync()
	}
	if cerr := w.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = f.root.Rename(half, name)
	}
	if err != nil {
		f.root.Remove(half)
	}
	return err
}

func (f folder) Get(_ context.Context, name string) ([]byte, error) { return f.root.ReadFile(name) }

func (f folder) List(ctx context.Context, dir string, each func(string, int64, time.Time)) error {
	err := fs.WalkDir(f.root.FS(), dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if i, err := d.Info(); err == nil && path.Ext(p) != ".half" {
			each(p, i.Size(), i.ModTime())
		}
		return ctx.Err()
	})
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

func (f folder) Delete(_ context.Context, name string) error { return f.root.Remove(name) }
