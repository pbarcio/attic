package backup

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"
)

// google is a folder in somebody's Google Drive. Nothing there has a path: everything has an id, and there may be two of the same name in a
// folder. So names are looked up, and the ids of the few folders are remembered. Attic sees only what it has made itself.
type google struct {
	*line
	dir string

	mu    sync.Mutex
	root  string
	dirs  map[string]string
	there map[uint64]struct{} // what is in data, since it was listed: what isn't, needs no looking up. Short, for there can be a million
}

const (
	driveFiles  = "https://www.googleapis.com/drive/v3/files"
	driveUpload = "https://www.googleapis.com/upload/drive/v3/files"
	driveFolder = "application/vnd.google-apps.folder"
)

type driveFile struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Size     string    `json:"size"`
	Type     string    `json:"mimeType"`
	Parents  []string  `json:"parents"`
	Modified time.Time `json:"modifiedTime"`
}

func newGoogle(l *line, dir, at string) *google {
	l.judge = func(status int, b []byte) (error, bool) {
		var e struct {
			Error struct {
				Message string
				Errors  []struct{ Reason string }
			}
		}
		json.Unmarshal(b, &e)
		why, reason := fmt.Errorf("www.googleapis.com: %d %.300s", status, e.Error.Message), ""
		if len(e.Error.Errors) > 0 {
			reason = e.Error.Errors[0].Reason
		}
		switch reason {
		case "userRateLimitExceeded", "rateLimitExceeded", "sharingRateLimitExceeded":
			return why, true
		case "storageQuotaExceeded", "quotaExceeded", "activeItemCreationLimitExceeded", "numChildrenInNonRootLimitExceeded":
			return Final{errors.Join(ErrFull, why)}, false
		case "accessNotConfigured":
			return Final{errors.Join(ErrOff, why)}, false
		case "insufficientPermissions", "appNotAuthorizedToFile", "insufficientFilePermissions":
			return Final{errors.Join(ErrScope, why)}, false
		}
		return nil, status >= 500
	}
	return &google{line: l, dir: dir, root: at, dirs: map[string]string{}}
}

func (g *google) Close() { g.c.CloseIdleConnections() }

func (g *google) top() string { g.mu.Lock(); defer g.mu.Unlock(); return g.root }

func (g *google) whose(ctx context.Context) string {
	var a struct{ User struct{ EmailAddress string } }
	g.json(ctx, "GET", "https://www.googleapis.com/drive/v3/about?fields=user(emailAddress)", nil, &a)
	return a.User.EmailAddress
}

func quoted(s string) string {
	return "'" + strings.NewReplacer(`\`, `\\`, "'", `\'`).Replace(s) + "'"
}

// find goes through everything that is like that.
func (g *google) find(ctx context.Context, what string, each func(driveFile)) error {
	q := url.Values{"q": {what + " and trashed = false"}, "pageSize": {"1000"}, "spaces": {"drive"}, "fields": {"nextPageToken,files(id,name,size,mimeType,parents,modifiedTime)"}}
	for {
		var l struct {
			Next  string `json:"nextPageToken"`
			Files []driveFile
		}
		if err := g.json(ctx, "GET", driveFiles+"?"+q.Encode(), nil, &l); err != nil {
			return err
		}
		for _, f := range l.Files {
			each(f)
		}
		if l.Next == "" {
			return nil
		}
		q.Set("pageToken", l.Next)
	}
}

// folder is the id of a folder: "" for the top one, "data", "data/ab". Should there be two of a name, it is always the same one that is taken.
func (g *google) folder(ctx context.Context, name string, may bool) (string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.folderIn(ctx, name, may)
}

func (g *google) folderIn(ctx context.Context, name string, may bool) (string, error) {
	if name == "." {
		name = ""
	}
	if id := g.dirs[name]; id != "" {
		return id, nil
	}
	if name == "" && g.root != "" {
		return g.root, nil
	}
	called, up := g.dir, ""
	what := "mimeType = '" + driveFolder + "' and name = "
	if name != "" {
		var err error
		if up, err = g.folderIn(ctx, path.Dir(name), may); err != nil {
			return "", err
		}
		called = path.Base(name)
		what += quoted(called) + " and " + quoted(up) + " in parents"
	} else {
		what += quoted(called)
	}
	var id string
	var first driveFile
	if err := g.find(ctx, what, func(f driveFile) {
		if id == "" || f.ID < first.ID {
			id, first = f.ID, f
		}
	}); err != nil {
		return "", err
	}
	if id == "" {
		if !may {
			return "", fmt.Errorf("%s: %w", name, fs.ErrNotExist)
		}
		in := map[string]any{"name": called, "mimeType": driveFolder}
		if up != "" {
			in["parents"] = []string{up}
		}
		var f driveFile
		if err := g.json(ctx, "POST", driveFiles+"?fields=id", in, &f); err != nil {
			return "", err
		}
		id = f.ID
	}
	if name == "" {
		g.root = id
	} else {
		g.dirs[name] = id
	}
	return id, nil
}

// files are all of that name, the newest first: there should be one or none, but after a line that broke there may be two.
func (g *google) files(ctx context.Context, name string) (out []driveFile, err error) {
	dir, err := g.folder(ctx, path.Dir(name), false)
	if err != nil {
		return nil, err
	}
	err = g.find(ctx, "name = "+quoted(path.Base(name))+" and "+quoted(dir)+" in parents", func(f driveFile) {
		if len(out) > 0 && f.Modified.After(out[0].Modified) {
			out = append([]driveFile{f}, out...)
		} else {
			out = append(out, f)
		}
	})
	if err == nil && len(out) == 0 {
		err = fmt.Errorf("%s: %w", name, fs.ErrNotExist)
	}
	return out, err
}

func short(name string) (n uint64) { // the end of a piece's name is as good as any number
	if i, err := parseID(path.Base(name)); err == nil {
		return binary.LittleEndian.Uint64(i[:])
	}
	return 0
}

func (g *google) Put(ctx context.Context, name string, b []byte) error {
	dir, err := g.folder(ctx, path.Dir(name), true)
	if err != nil {
		return err
	}
	g.mu.Lock()
	_, listed := g.there[short(name)]
	fresh := g.there != nil && short(name) != 0 && !listed
	if g.there != nil { // if it goes wrong, the next try looks
		g.there[short(name)] = struct{}{}
	}
	g.mu.Unlock()
	if !fresh {
		old, err := g.files(ctx, name)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if len(old) > 0 {
			if err := nothing(g.ask(ctx, "PATCH", driveUpload+"/"+url.PathEscape(old[0].ID)+"?uploadType=media&fields=id", map[string]string{"Content-Type": "application/octet-stream"}, b)); err != nil {
				return err
			}
			for _, f := range old[1:] {
				if err := g.drop(ctx, f.ID); err != nil {
					return err
				}
			}
			return nil
		}
	}
	about, err := json.Marshal(map[string]any{"name": path.Base(name), "parents": []string{dir}})
	if err != nil {
		return err
	}
	cut := "attic-" + NewKey() // nothing of what is encrypted has that in it
	var body bytes.Buffer
	body.Grow(len(b) + len(about) + 400)
	body.WriteString("--" + cut + "\r\nContent-Type: application/json; charset=UTF-8\r\n\r\n")
	body.Write(about)
	body.WriteString("\r\n--" + cut + "\r\nContent-Type: application/octet-stream\r\n\r\n")
	body.Write(b)
	body.WriteString("\r\n--" + cut + "--\r\n")
	return nothing(g.ask(ctx, "POST", driveUpload+"?uploadType=multipart&fields=id", map[string]string{"Content-Type": "multipart/related; boundary=" + cut}, body.Bytes()))
}

func (g *google) Get(ctx context.Context, name string) ([]byte, error) {
	l, err := g.files(ctx, name)
	if err != nil {
		return nil, err
	}
	return whole(g.ask(ctx, "GET", driveFiles+"/"+url.PathEscape(l[0].ID)+"?alt=media", nil, nil))
}

// List: for data it is quicker to go through all there is than through 256 folders, one after the other.
func (g *google) List(ctx context.Context, dir string, each func(string, int64, time.Time)) error {
	at, err := g.folder(ctx, dir, false)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	names := map[string]string{at: dir}
	if err := g.find(ctx, "mimeType = '"+driveFolder+"' and "+quoted(at)+" in parents", func(f driveFile) { names[f.ID] = dir + "/" + f.Name }); err != nil {
		if errors.Is(err, fs.ErrNotExist) { // it is gone since it was looked up
			return nil
		}
		return err
	}
	there := map[uint64]struct{}{}
	seen := func(f driveFile) {
		for _, p := range f.Parents {
			if in, ok := names[p]; ok {
				n, _ := strconv.ParseInt(f.Size, 10, 64)
				there[short(f.Name)] = struct{}{}
				each(in+"/"+f.Name, n, f.Modified)
				return
			}
		}
	}
	what := "mimeType != '" + driveFolder + "'"
	if len(names) == 1 {
		what += " and " + quoted(at) + " in parents"
	}
	if err := g.find(ctx, what, seen); err != nil {
		return err
	}
	if dir == "data" {
		g.mu.Lock()
		g.there = there
		g.mu.Unlock()
	}
	return nil
}

func (g *google) drop(ctx context.Context, id string) error {
	err := nothing(g.ask(ctx, "DELETE", driveFiles+"/"+url.PathEscape(id), nil, nil))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

func (g *google) Delete(ctx context.Context, name string) error {
	l, err := g.files(ctx, name)
	if err != nil {
		return err
	}
	for _, f := range l {
		if err := g.drop(ctx, f.ID); err != nil {
			return err
		}
	}
	return nil
}
