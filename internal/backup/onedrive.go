package backup

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/url"
	"path"
	"strings"
	"sync"
	"time"
)

// onedrive is the folder an app has in somebody's OneDrive (Apps/its name), or a folder in that.
type onedrive struct {
	*line
	dir  string
	mu   sync.Mutex
	made map[string]bool
}

const oneApp = "https://graph.microsoft.com/v1.0/me/drive/special/approot"

func newOneDrive(l *line, dir string) *onedrive {
	l.judge = func(status int, b []byte) (error, bool) {
		var e struct {
			Error struct{ Code, Message string }
		}
		json.Unmarshal(b, &e)
		why := fmt.Errorf("graph.microsoft.com: %d %s: %.300s", status, e.Error.Code, e.Error.Message)
		switch {
		case e.Error.Code == "itemNotFound", status == 404:
			return fmt.Errorf("%w: %w", fs.ErrNotExist, why), false
		case status == 507, e.Error.Code == "quotaLimitReached":
			return Final{errors.Join(ErrFull, why)}, false
		case e.Error.Code == "accessDenied":
			return Final{errors.Join(ErrScope, why)}, false
		case e.Error.Code == "nameAlreadyExists":
			return Final{fmt.Errorf("%w: %w", fs.ErrExist, why)}, false
		case status == 409, status == 412, status == 423: // two at once
			return why, true
		}
		return nil, status >= 500
	}
	return &onedrive{line: l, dir: strings.Trim(dir, "/"), made: map[string]bool{}}
}

func (o *onedrive) Close() { o.c.CloseIdleConnections() }

// at is the address of something in the folder; what: "content", "children" or "".
func (o *onedrive) at(name, what string) string {
	p := path.Join(o.dir, name)
	if what != "" {
		what = "/" + what
	}
	if p == "" || p == "." {
		return oneApp + what
	}
	if p = (&url.URL{Path: "/" + p}).EscapedPath(); what != "" {
		what = ":" + what
	}
	return oneApp + ":" + p + what
}

// dirs makes the folders above something. A drive that makes them itself never has to be asked for it.
func (o *onedrive) dirs(ctx context.Context, dir string) error {
	if dir == "" || dir == "." {
		return nil
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	up := ""
	for _, n := range strings.Split(dir, "/") {
		here := path.Join(up, n)
		if !o.made[here] {
			at := oneApp + "/children"
			if up != "" {
				at = oneApp + ":" + (&url.URL{Path: "/" + up}).EscapedPath() + ":/children"
			}
			if err := o.json(ctx, "POST", at, map[string]any{"name": n, "folder": map[string]any{}, "@microsoft.graph.conflictBehavior": "fail"}, nil); err != nil && !errors.Is(err, fs.ErrExist) {
				return err
			}
			o.made[here] = true
		}
		up = here
	}
	return nil
}

func (o *onedrive) Put(ctx context.Context, name string, b []byte) error {
	put := func() error {
		return nothing(o.ask(ctx, "PUT", o.at(name, "content"), map[string]string{"Content-Type": "application/octet-stream"}, b))
	}
	err := put()
	if errors.Is(err, fs.ErrNotExist) {
		if err = o.dirs(ctx, path.Join(o.dir, path.Dir(name))); err == nil {
			err = put()
		}
	}
	return err
}

func (o *onedrive) Get(ctx context.Context, name string) ([]byte, error) {
	return whole(o.ask(ctx, "GET", o.at(name, "content"), nil, nil))
}

func (o *onedrive) List(ctx context.Context, dir string, each func(string, int64, time.Time)) error {
	next := o.at(dir, "children") + "?$select=name,size,lastModifiedDateTime,folder&$top=1000"
	var dirs []string
	for next != "" {
		var l struct {
			Value []struct {
				Name     string
				Size     int64
				Modified time.Time `json:"lastModifiedDateTime"`
				Folder   *struct{}
			}
			Next string `json:"@odata.nextLink"`
		}
		err := o.json(ctx, http.MethodGet, next, nil, &l)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		} else if err != nil {
			return err
		}
		for _, e := range l.Value {
			if e.Folder != nil {
				dirs = append(dirs, e.Name)
			} else {
				each(dir+"/"+e.Name, e.Size, e.Modified)
			}
		}
		if next = l.Next; next != "" && !strings.HasPrefix(next, "https://graph.microsoft.com/") { // the token goes nowhere else
			return errors.New("graph.microsoft.com: the list goes on somewhere else")
		}
	}
	for _, d := range dirs {
		if err := o.List(ctx, dir+"/"+d, each); err != nil {
			return err
		}
	}
	return nil
}

func (o *onedrive) Delete(ctx context.Context, name string) error {
	return nothing(o.ask(ctx, "DELETE", o.at(name, ""), nil, nil))
}
