package backup

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"

	"github.com/pbarcio/attic/internal/remote"
)

// server is a place on a server somewhere else, over SFTP. If the line breaks, the next question makes a new one.
type server struct {
	l   remote.Login
	dir string

	mu   sync.Mutex
	ssh  *ssh.Client
	ftp  *sftp.Client
	made map[string]bool
}

// SFTP connects to one. Errors are those of remote: a Stranger if the server shows another key than the one that is known.
func SFTP(ctx context.Context, l remote.Login, dir string) (Place, error) {
	s := &server{l: l, dir: dir}
	if _, err := s.line(ctx); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *server) line(ctx context.Context) (*sftp.Client, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ftp != nil {
		return s.ftp, nil
	}
	c, err := remote.Shell(ctx, s.l)
	if err != nil {
		if errors.Is(err, remote.ErrLogin) || errors.As(err, new(remote.Stranger)) {
			err = Final{err}
		}
		return nil, err
	}
	ftp, err := sftp.NewClient(c)
	if err != nil {
		c.Close()
		return nil, Final{errors.Join(remote.ErrFiles, err)}
	}
	if err := ftp.MkdirAll(s.dir); err != nil {
		c.Close()
		return nil, Final{err}
	}
	s.ssh, s.ftp, s.made = c, ftp, map[string]bool{}
	go func() { // whoever waits for an answer that never comes would wait for ever
		for {
			time.Sleep(20 * time.Second)
			gone := make(chan bool, 1)
			go func() { _, _, err := c.SendRequest("keepalive@openssh.com", true, nil); gone <- err != nil }()
			select {
			case x := <-gone:
				if x {
					s.drop(ftp)
					return
				}
			case <-time.After(30 * time.Second):
				s.drop(ftp)
				return
			}
		}
	}()
	return ftp, nil
}

func (s *server) drop(ftp *sftp.Client) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ftp == ftp && ftp != nil {
		s.ssh.Close()
		s.ftp, s.ssh = nil, nil
	}
}

func (s *server) Close() { s.mu.Lock(); ftp := s.ftp; s.mu.Unlock(); s.drop(ftp) }

// with does something over the line, and gives it up if it broke.
func (s *server) with(ctx context.Context, f func(*sftp.Client) error) error {
	ftp, err := s.line(ctx)
	if err != nil {
		return err
	}
	stop := context.AfterFunc(ctx, func() { s.drop(ftp) })
	defer stop()
	err = f(ftp)
	var st *sftp.StatusError
	if err != nil && !errors.As(err, &st) && !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, fs.ErrPermission) {
		s.drop(ftp)
	}
	if errors.Is(err, fs.ErrPermission) {
		err = Final{err}
	}
	return err
}

func (s *server) at(name string) string { return path.Join(s.dir, name) }

func (s *server) Put(ctx context.Context, name string, b []byte) error {
	return s.with(ctx, func(c *sftp.Client) error {
		dir := path.Dir(s.at(name))
		s.mu.Lock()
		made := s.made[dir]
		s.mu.Unlock()
		if !made {
			if err := c.MkdirAll(dir); err != nil {
				return err
			}
			s.mu.Lock()
			s.made[dir] = true
			s.mu.Unlock()
		}
		half := s.at(name) + ".half"
		f, err := c.Create(half)
		if err != nil {
			return err
		}
		_, err = f.ReadFromWithConcurrency(strings.NewReader(string(b)), 16)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err == nil {
			if st, serr := c.Stat(half); serr != nil {
				err = serr
			} else if st.Size() != int64(len(b)) { // a full disk isn't always said
				err = io.ErrShortWrite
			}
		}
		if err == nil {
			if err = c.PosixRename(half, s.at(name)); err != nil { // not every server knows that one
				c.Remove(s.at(name))
				err = c.Rename(half, s.at(name))
			}
		}
		if err != nil {
			c.Remove(half)
		}
		return err
	})
}

func (s *server) Get(ctx context.Context, name string) (out []byte, err error) {
	err = s.with(ctx, func(c *sftp.Client) error {
		f, err := c.Open(s.at(name))
		if err != nil {
			return err
		}
		defer f.Close()
		out, err = io.ReadAll(io.LimitReader(f, largest))
		return err
	})
	return out, err
}

func (s *server) List(ctx context.Context, dir string, each func(string, int64, time.Time)) error {
	return s.with(ctx, func(c *sftp.Client) error {
		var walk func(string) error
		walk = func(dir string) error {
			list, err := c.ReadDirContext(ctx, s.at(dir))
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			} else if err != nil {
				return err
			}
			for _, e := range list {
				if p := path.Join(dir, e.Name()); e.IsDir() {
					if err := walk(p); err != nil {
						return err
					}
				} else if path.Ext(p) != ".half" {
					each(p, e.Size(), e.ModTime())
				}
			}
			return nil
		}
		return walk(dir)
	})
}

func (s *server) Delete(ctx context.Context, name string) error {
	return s.with(ctx, func(c *sftp.Client) error { return c.Remove(s.at(name)) })
}

// largest is more than any piece can be; whoever keeps the backup shouldn't be able to fill the memory.
const largest = 32 << 20
