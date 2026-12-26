package backup

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strings"
	"time"
	"unicode/utf16"
)

// dropbox is the folder an app of its own has in somebody's Dropbox, or a folder in that.
type dropbox struct {
	*line
	dir string // "" or "/something"
}

const (
	boxAsk  = "https://api.dropboxapi.com/2/"
	boxData = "https://content.dropboxapi.com/2/"
)

func newDropbox(l *line, dir string) *dropbox {
	l.judge = func(status int, b []byte) (error, bool) {
		var e struct {
			Summary string `json:"error_summary"`
		}
		json.Unmarshal(b, &e)
		if e.Summary == "" {
			e.Summary = string(b)
		}
		why, is := fmt.Errorf("api.dropboxapi.com: %d %.300s", status, e.Summary), func(s string) bool { return strings.Contains(e.Summary, s) }
		switch {
		case is("not_found/"):
			return fmt.Errorf("%w: %w", fs.ErrNotExist, why), false
		case is("insufficient_space"):
			return Final{errors.Join(ErrFull, why)}, false
		case is("missing_scope"), is("not_permitted"), is("no_write_permission"):
			return Final{errors.Join(ErrScope, why)}, false
		case is("too_many_"):
			return why, true
		case is("invalid_client"), status == 400 && is("app key"), status == 401 && is("app_disabled"):
			return Final{errors.Join(ErrClient, why)}, false
		case status == 409 && is("reset"): // the list has to be begun anew
			return why, false
		}
		return nil, status >= 500
	}
	if dir = strings.Trim(dir, "/"); dir != "" {
		dir = "/" + dir
	}
	return &dropbox{line: l, dir: dir}
}

func (d *dropbox) Close() { d.c.CloseIdleConnections() }

func (d *dropbox) whose(ctx context.Context) string {
	var a struct{ Email string }
	d.json(ctx, "POST", boxAsk+"users/get_current_account", nil, &a)
	return a.Email
}

// head is what is asked for, as it has to be in a header: without a letter that isn't ASCII.
func (d *dropbox) head(q map[string]any) map[string]string {
	b, _ := json.Marshal(q)
	var s strings.Builder
	for _, r := range string(b) {
		if r < 127 {
			s.WriteRune(r)
		} else if r1, r2 := utf16.EncodeRune(r); r > 0xffff {
			fmt.Fprintf(&s, `\u%04x\u%04x`, r1, r2)
		} else {
			fmt.Fprintf(&s, `\u%04x`, r)
		}
	}
	return map[string]string{"Dropbox-API-Arg": s.String()}
}

func (d *dropbox) Put(ctx context.Context, name string, b []byte) error {
	h := d.head(map[string]any{"path": d.dir + "/" + name, "mode": "overwrite", "mute": true})
	h["Content-Type"] = "application/octet-stream"
	return nothing(d.ask(ctx, "POST", boxData+"files/upload", h, b))
}

func (d *dropbox) Get(ctx context.Context, name string) ([]byte, error) {
	return whole(d.ask(ctx, "POST", boxData+"files/download", d.head(map[string]any{"path": d.dir + "/" + name}), nil))
}

func (d *dropbox) List(ctx context.Context, dir string, each func(string, int64, time.Time)) error {
	at, how, in := d.dir+"/"+dir, "files/list_folder", any(map[string]any{"path": d.dir + "/" + dir, "recursive": true, "limit": 2000})
	for {
		var l struct {
			Entries []struct {
				Tag      string    `json:".tag"`
				Path     string    `json:"path_display"`
				Size     int64     `json:"size"`
				Modified time.Time `json:"server_modified"`
			}
			Cursor string
			More   bool `json:"has_more"`
		}
		err := d.json(ctx, "POST", boxAsk+how, in, &l)
		if errors.Is(err, fs.ErrNotExist) && how == "files/list_folder" {
			return nil
		} else if err != nil {
			return err
		}
		for _, e := range l.Entries { // of a path only the last part is sure to be written as it was given
			if parts := strings.Split(e.Path, "/"); e.Tag == "file" && len(parts) > strings.Count(at, "/")+1 {
				each(path.Join(dir, strings.ToLower(path.Join(parts[strings.Count(at, "/")+1:len(parts)-1]...)), parts[len(parts)-1]), e.Size, e.Modified)
			}
		}
		if !l.More {
			return nil
		}
		how, in = "files/list_folder/continue", map[string]any{"cursor": l.Cursor}
	}
}

func (d *dropbox) Delete(ctx context.Context, name string) error {
	return d.json(ctx, "POST", boxAsk+"files/delete_v2", map[string]any{"path": d.dir + "/" + name}, nil)
}
