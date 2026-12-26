package app

import (
	"compress/gzip"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/pbarcio/attic/internal/disk"
)

// The door. Every address of the server is in one list (routes.go) with who may use it, and everything goes through
// ServeHTTP below. There is no other way in: a test goes through the list and tries each one as somebody who may not.

type who int

const (
	anyone who = iota // also people who are not signed in
	person
	owner
)

type route struct {
	method, path string
	who          who
	share        bool   // also for the address that knows nothing but share links
	fresh        bool   // asks for the passkey again if that was a while ago
	real         bool   // nothing for the demo
	wall         bool   // also where neither the front door nor the side door is (athome.go)
	key          string // what a key for an app has to be allowed to do (keys.go); "": keys can't use it at all
	wide         bool   // looks beyond one folder: nothing for a key that is only for one
	dav          bool   // for programs that speak WebDAV: only with a key, never with a cookie
	body         int64  // largest body; 0 = the usual 64 KB
	do           func(*call) error
}

// call is one question to the server.
type call struct {
	a    *App
	w    http.ResponseWriter
	r    *http.Request
	p    *Person  // who is asking (nil: not signed in)
	s    *Session // with what
	sh   *share   // or by which link (then p is nil)
	ip   string
	done bool // answered already

	together bool     // it is written for everybody who has the page open (live.go)
	guest    string   // what a visitor is called who writes (guest.go)
	around   []circle // what others share with them (with.go), once it was asked for
}

func (c *call) json(v any) error {
	c.done = true
	say(c.w, 200, v)
	return nil
}

// read reads the question's body. What it doesn't know is refused: a typo shouldn't pass silently.
func (c *call) read(v any) error {
	if asked != nil {
		asked(c.r, v)
	}
	if ct, _, _ := strings.Cut(c.r.Header.Get("Content-Type"), ";"); ct != "application/json" {
		return no(415, "type")
	}
	d := json.NewDecoder(c.r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		if _, ok := err.(*http.MaxBytesError); ok {
			return err
		}
		return no(400, "question")
	}
	if _, err := d.Token(); err != io.EOF {
		return no(400, "question")
	}
	return nil
}

func (c *call) query(name string) string {
	if asked != nil {
		asked(c.r, name)
	}
	return c.r.URL.Query().Get(name)
}

// asked hears in the tests what an address reads out of a question, and which errors it answers with: the reference has to know them all.
var asked func(r *http.Request, what any)

// space is one of the two folders somebody always has: their own and the one everybody shares. Nobody can name anybody else's,
// there is no word for it; only what somebody shares with them has a name of its own (with.go).
func (c *call) space(name string) (*disk.Space, error) {
	switch name {
	case "mine":
		return c.a.disk.Space(c.p.Slug)
	case "shared":
		return c.a.disk.Space(c.a.shared(c.p))
	}
	return nil, no(400, "space")
}

// where is a space and a checked path in it. Unless the question is one that only looks, they have to be allowed to change it, so that
// nobody forgets to ask; look is for the few that change nothing there all the same.
func (c *call) where(space, p string) (*disk.Space, string, error) {
	looks := c.r != nil && slices.Contains([]string{"GET", "HEAD", "OPTIONS", "PROPFIND"}, c.r.Method)
	return c.find(space, p, !looks)
}
func (c *call) look(space, p string) (*disk.Space, string, error) { return c.find(space, p, false) }

func (c *call) find(space, p string, change bool) (*disk.Space, string, error) {
	p, err := disk.Clean(p)
	if err != nil {
		return nil, "", err
	}
	if strings.HasPrefix(space, circlePrefix) {
		g, ok := c.circle(space), false
		if g == nil {
			return nil, "", no(404, "gone")
		}
		if p, ok = g.in(p); !ok || !c.reach(g.key, p) {
			return nil, "", no(404, "gone")
		}
		if change && !c.mayChange(g.key, p) {
			return nil, "", no(403, "looks")
		}
		s, err := c.a.disk.Space(g.key)
		return s, p, err
	}
	s, err := c.space(space)
	if err == nil && !c.reach(s.Key, p) {
		return nil, "", no(404, "gone")
	}
	return s, p, err
}

// Shared is the name of the folder everybody shares. People's folders are in small letters, so nobody gets it by their name.
const Shared = "Shared"

// Handler is the whole server. What comes to the address of the share links gets the small one.
func (a *App) Handler() http.Handler {
	all, share := a.handler(false), a.ShareHandler()
	if a.cfg.Share == nil {
		return all
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.EqualFold(r.Host, a.cfg.Share.Host) {
			share.ServeHTTP(w, r)
			return
		}
		all.ServeHTTP(w, r)
	})
}

// ShareHandler knows share links and nothing else. It can have a port of its own: then the rest isn't there at all for whoever comes in that way.
func (a *App) ShareHandler() http.Handler { return a.handler(true) }

func (a *App) handler(share bool) http.Handler {
	mux := http.NewServeMux()
	for _, rt := range routes {
		if !share || rt.share {
			mux.Handle(rt.method+" "+rt.path, a.guard(rt, share))
		}
	}
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) { say(w, 404, fail{Code: "gone"}) })
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { a.page(w, r, share) })
	cross := http.NewCrossOriginProtection()
	cross.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { say(w, 403, fail{Code: "elsewhere"}) }))
	return a.headers(cross.Handler(mux))
}

const pagePolicy = "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' blob: data:; font-src 'self'; media-src 'self'; connect-src 'self'; manifest-src 'self'; frame-src 'self'; " +
	"form-action 'self'; base-uri 'none'; frame-ancestors 'none'; require-trusted-types-for 'script'; trusted-types ProseMirrorClipboard" // the editor's, for what is pasted: it is taken apart in a document of its own, where nothing runs

// diagramPolicy is for the frame that draws diagrams. It is cut off from everything, also from this website (sandbox), and may load nothing but what draws.
const diagramPolicy = "default-src 'none'; script-src 'self'; style-src 'unsafe-inline'; img-src data:; base-uri 'none'; form-action 'none'; frame-ancestors 'self'; sandbox allow-scripts"

func (a *App) headers(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=(), usb=()")
		h.Set("Content-Security-Policy", pagePolicy)
		h.Set("X-Robots-Tag", "noindex, nofollow")
		if a.https(r) {
			h.Set("Strict-Transport-Security", "max-age=31536000")
		}
		if a.cfg.Public != nil || a.https(r) { // browsers don't know it without https, and complain
			h.Set("Cross-Origin-Opener-Policy", "same-origin")
		}
		if strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/mcp" {
			h.Set("Cache-Control", "no-store")
		}
		patiently(w, r)
		next.ServeHTTP(w, r)
	})
}

func (a *App) guard(rt route, share bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c := &call{a: a, w: w, r: r, ip: a.cfg.clientIP(r.RemoteAddr, r.Header.Values("X-Forwarded-For"))}
		max := rt.body
		if max == 0 {
			max = 64 << 10
		}
		r.Body = http.MaxBytesReader(w, r.Body, max)
		err := func() error {
			if !share && !rt.wall && a.entrance(r) == wall {
				return a.noDoor(r)
			}
			if err := c.whoAsks(rt.dav); err != nil {
				return err
			}
			if c.p != nil {
				w.Header().Set("X-Attic", Version) // so that an open website notices that it is an old one
			}
			if rt.who != anyone && c.p == nil {
				if rt.dav {
					w.Header().Set("WWW-Authenticate", `Basic realm="Attic", charset="UTF-8"`)
				}
				if rt.path == "/mcp" {
					w.Header().Set("WWW-Authenticate", "Bearer")
				}
				return no(401, "signin")
			}
			if c.s != nil && !c.s.may(rt) {
				if rt.who == anyone {
					c.p, c.s = nil, nil // then as nobody
				} else {
					return no(403, "scope")
				}
			}
			if rt.who == owner && c.p.Role != "owner" {
				return no(403, "owner")
			}
			if rt.real && a.cfg.Demo {
				return no(403, "demo")
			}
			if rt.fresh && !a.cfg.Demo && a.now().Sub(time.Unix(c.s.Fresh, 0)) > freshFor {
				return no(403, "confirm")
			}
			return rt.do(c)
		}()
		if err != nil {
			f := a.asFail(r, err)
			if asked != nil {
				asked(r, f)
			}
			if c.done { // half an answer is out: break it off, so nobody takes it for a whole one
				panic(http.ErrAbortHandler)
			}
			say(w, f.Status, f)
		} else if !c.done {
			say(w, 200, struct{}{})
		}
	})
}

// missing says 404 with a page that looks like one.
type missing struct{ http.ResponseWriter }

func (m *missing) WriteHeader(code int) {
	if code == 200 {
		code = 404
	}
	m.ResponseWriter.WriteHeader(code)
}

// page is the website itself: a handful of files that are inside the program.
func (a *App) page(w http.ResponseWriter, r *http.Request, share bool) {
	if r.Method != "GET" && r.Method != "HEAD" {
		http.Error(w, "There is nothing here.", 405)
		return
	}
	p := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	switch {
	case strings.HasPrefix(p, "s/") && strings.Count(p, "/") == 1: // a share link; which one is up to the page
		p = "share.html"
	case p == "" && !share:
		p = "index.html"
	case share && (p == "" || p == "index.html"):
		p = "nothing.html"
	case (share || a.cfg.Share == nil && a.entrance(r) != wall) && len(p) <= 60 && shortName.MatchString(strings.ToLower(p)): // a short link, perhaps
		c := &call{a: a, w: w, r: r, ip: a.cfg.clientIP(r.RemoteAddr, r.Header.Values("X-Forwarded-For"))}
		if gone, err := c.shortGo(p); err != nil {
			f := a.asFail(r, err)
			http.Error(w, "Not now. Please try again later.", f.Status)
			return
		} else if gone {
			return
		}
		w = &missing{ResponseWriter: w}
		p = "nothing.html"
	}
	h := w.Header()
	switch p {
	case "diagram.html":
		h.Set("Content-Security-Policy", diagramPolicy)
		h.Set("X-Frame-Options", "SAMEORIGIN")
	case "diagram-in.js", "vendor/mermaid.js": // the frame counts as somebody else
		h.Set("Cross-Origin-Resource-Policy", "cross-origin")
	}
	for _, name := range []string{p, p + ".gz"} { // the large files are kept packed
		f, err := a.web.Open(name)
		if err != nil {
			continue
		}
		defer f.Close()
		st, err := f.Stat()
		if err != nil || st.IsDir() {
			break
		}
		// private: Cloudflare would keep scripts for hours, whatever no-cache says, and mix old with new after an update.
		// no-transform: it would also put a script of its own into the page. Only there, because it turns off packing as well.
		if h.Set("Cache-Control", "private, no-cache"); strings.HasSuffix(p, ".html") {
			h.Set("Cache-Control", "private, no-cache, no-transform")
		}
		if Version != "dev" {
			h.Set("ETag", `"`+hash(Version + p)[:16]+`"`)
		}
		if name == p {
			http.ServeFileFS(w, r, a.web, p)
			return
		}
		h.Set("Vary", "Accept-Encoding")
		h.Set("Content-Type", mime.TypeByExtension(path.Ext(p)))
		if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
			h.Set("Content-Encoding", "gzip")
			http.ServeContent(w, r, "", time.Time{}, f.(io.ReadSeeker))
			return
		}
		z, err := gzip.NewReader(f)
		if err != nil {
			break
		}
		io.Copy(w, z)
		return
	}
	http.Error(w, "There is nothing here.", 404)
}
