package backup

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/pbarcio/attic/internal/remote"
)

// webdav is a folder at whatever speaks WebDAV: Nextcloud, a NAS, Koofr, a storage box, or another Attic.
type webdav struct {
	at             *url.URL // with the folder
	above          int      // how many folders of its path were there before
	user, password string
	c              *http.Client
	mu             sync.Mutex
	made           map[string]bool
}

// WebDAV is a folder there. address: such as https://cloud.example.com/remote.php/dav/files/sam
func WebDAV(address, dir, user, password string) (Place, error) {
	u, err := url.Parse(strings.TrimRight(address, "/"))
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, Final{errors.New("that isn't an address")}
	}
	c := client()
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse } // the password goes nowhere else
	return &webdav{at: under(u, dir), above: len(strings.FieldsFunc(u.Path, func(r rune) bool { return r == '/' })), user: user, password: password, c: c, made: map[string]bool{}}, nil
}

// under is something below an address. JoinPath would take "100%" for something that is written in signs already.
func under(u *url.URL, name string) *url.URL {
	x := *u
	x.Path, x.RawPath = path.Join("/", u.Path, name), ""
	return &x
}

func (w *webdav) Close() { w.c.CloseIdleConnections() }

func (w *webdav) ask(ctx context.Context, method string, u *url.URL, heads map[string]string, body []byte) (*http.Response, error) {
	for n := 0; ; n++ {
		res, err := w.once(ctx, method, u, heads, body)
		if !errors.Is(err, errBusy) || n == 3 {
			return res, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(pause << (2 * n)):
		}
	}
}

var errBusy = errors.New("busy")

func (w *webdav) once(ctx context.Context, method string, u *url.URL, heads map[string]string, body []byte) (*http.Response, error) {
	var in io.Reader
	if body != nil {
		in = bytes.NewReader(body)
	}
	r, err := http.NewRequestWithContext(ctx, method, u.String(), in)
	if err != nil {
		return nil, err
	}
	for k, v := range heads {
		r.Header.Set(k, v)
	}
	r.SetBasicAuth(w.user, w.password)
	res, err := w.c.Do(r)
	if err != nil {
		return nil, err
	}
	if res.StatusCode < 300 {
		return res, nil
	}
	some, _ := io.ReadAll(io.LimitReader(res.Body, 300))
	res.Body.Close()
	why := fmt.Errorf("%s: %s %d %s", u.Host, method, res.StatusCode, some)
	switch s := res.StatusCode; {
	case s == 404, s == 409: // the folder above it is missing
		return nil, fmt.Errorf("%w: %w", fs.ErrNotExist, why)
	case s == 401:
		return nil, Final{errors.Join(remote.ErrLogin, why)}
	case s == 403:
		return nil, Final{fmt.Errorf("%w: %w", fs.ErrPermission, why)}
	case s == 507, s == 413:
		return nil, Final{errors.Join(ErrFull, why)}
	case s == 405 && method == "MKCOL":
		return nil, fmt.Errorf("%w: %w", fs.ErrExist, why)
	case s == 423, s == 429, s == 503:
		return nil, errors.Join(errBusy, why)
	case s < 400: // http instead of https, or a page to sign in
		return nil, Final{errors.Join(ErrNoDAV, why)}
	case s < 500 && s != 408 && s != 425:
		return nil, Final{errors.Join(ErrNoDAV, why)}
	}
	return nil, why
}

// ErrNoDAV is for an address behind which there is something else.
var ErrNoDAV = errors.New("there is no WebDAV at that address")

// dirs makes the folders above something, from the first one of ours on.
func (w *webdav) dirs(ctx context.Context, name string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	u := *under(w.at, path.Dir(name))
	all := strings.Split(strings.Trim(u.Path, "/"), "/")
	for n := w.above + 1; n <= len(all); n++ {
		p := "/" + strings.Join(all[:n], "/") + "/"
		if w.made[p] {
			continue
		}
		if err := nothing(w.ask(ctx, "MKCOL", &url.URL{Scheme: u.Scheme, Host: u.Host, Path: p}, nil, nil)); err != nil && !errors.Is(err, fs.ErrExist) {
			return err
		}
		w.made[p] = true
	}
	return nil
}

// Put sends it under another name first: many servers keep half a file when the line breaks.
func (w *webdav) Put(ctx context.Context, name string, b []byte) error {
	to := under(w.at, name)
	half := under(w.at, name+".half")
	put := func() error {
		return nothing(w.ask(ctx, "PUT", half, map[string]string{"Content-Type": "application/octet-stream"}, b))
	}
	err := put()
	if errors.Is(err, fs.ErrNotExist) {
		w.mu.Lock()
		clear(w.made)
		w.mu.Unlock()
		if err = w.dirs(ctx, name); err == nil {
			err = put()
		}
	}
	if err != nil {
		return err
	}
	return nothing(w.ask(ctx, "MOVE", half, map[string]string{"Destination": to.String(), "Overwrite": "T"}, nil))
}

func (w *webdav) Get(ctx context.Context, name string) ([]byte, error) {
	return whole(w.ask(ctx, "GET", under(w.at, name), nil, nil))
}

const davAsk = `<?xml version="1.0" encoding="utf-8"?><propfind xmlns="DAV:"><prop><resourcetype/><getcontentlength/><getlastmodified/></prop></propfind>`

func (w *webdav) List(ctx context.Context, dir string, each func(string, int64, time.Time)) error {
	at := under(w.at, dir)
	at.Path += "/"
	res, err := w.ask(ctx, "PROPFIND", at, map[string]string{"Depth": "1", "Content-Type": "application/xml; charset=utf-8"}, []byte(davAsk))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusMultiStatus {
		return Final{fmt.Errorf("%w: PROPFIND %d", ErrNoDAV, res.StatusCode)}
	}
	var dirs []string
	d := xml.NewDecoder(io.LimitReader(res.Body, 1<<30))
	for { // one after the other: there may be a hundred thousand
		t, err := d.Token()
		if err == io.EOF {
			break
		} else if err != nil {
			return err
		}
		e, ok := t.(xml.StartElement)
		if !ok || e.Name.Space != "DAV:" || e.Name.Local != "response" {
			continue
		}
		var x struct {
			Href string `xml:"DAV: href"`
			Prop []struct {
				Folder *struct{} `xml:"DAV: prop>resourcetype>collection"`
				Size   int64     `xml:"DAV: prop>getcontentlength"`
				At     string    `xml:"DAV: prop>getlastmodified"`
			} `xml:"DAV: propstat"`
		}
		if err := d.DecodeElement(&x, &e); err != nil {
			return err
		}
		u, err := url.Parse(strings.TrimSpace(x.Href))
		if err != nil {
			return err
		}
		if strings.Trim(u.Path, "/") == strings.Trim(at.Path, "/") {
			continue
		}
		name, folder, size, when := path.Base(u.Path), false, int64(0), time.Now() // new, if it doesn't say: what is new isn't tidied away
		for _, p := range x.Prop {                                                 // what it doesn't know comes in one of its own
			folder, size = folder || p.Folder != nil, max(size, p.Size)
			if t, err := http.ParseTime(p.At); err == nil {
				when = t
			}
		}
		if folder {
			dirs = append(dirs, name)
		} else if path.Ext(name) != ".half" {
			each(dir+"/"+name, size, when)
		}
	}
	for _, n := range dirs {
		if err := w.List(ctx, dir+"/"+n, each); err != nil {
			return err
		}
	}
	return nil
}

func (w *webdav) Delete(ctx context.Context, name string) error {
	return nothing(w.ask(ctx, "DELETE", under(w.at, name), nil, nil))
}
