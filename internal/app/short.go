package app

import (
	"crypto/rand"
	"database/sql"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"rsc.io/qr"
)

// Short links: a short address that leads to a long one. They are beside the share links, share.example.com/x7kp2.
//
// A code of five letters can be guessed, and that is fine for the address of a website. What leads to a share of ours is a
// secret, so it gets eight, and a name of its own only if the share has a password. Wrong codes are counted (shortGo).

const (
	shortCode  = 5
	shortShare = 8
	shortMost  = 5000 // for each person
	shortTries = 40   // wrong ones, in a quarter of an hour
	shortRow   = "id, code, named, url, coalesce(share, 0), title, expires, off, opens, seen, created"
	// neither what looks alike nor vowels, so that no words come out
	shortSigns = "23456789bcdfghjkmnpqrstvwxz"
)

var (
	shortName = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,58}[a-z0-9])?$`)
	// what is or could one day be something else at this address
	shortTaken = map[string]bool{"s": true, "api": true, "mcp": true, "dav": true, "help": true, "admin": true, "login": true, "files": true, "fonts": true, "icons": true, "vendor": true, "index": true, "share": true, "well-known": true}
)

type short struct {
	ID      int64  `json:"id"`
	Code    string `json:"code"`
	Named   bool   `json:"named"`
	URL     string `json:"url"`
	Share   int64  `json:"share,omitempty"`
	Title   string `json:"title"`
	Expires int64  `json:"expires"`
	Off     bool   `json:"off"`
	Opens   int64  `json:"opens"`
	Seen    int64  `json:"seen"`
	Created int64  `json:"created"`
	Link    string `json:"link"`
	Over    bool   `json:"over"`
}

func (s *short) row() []any {
	return []any{&s.ID, &s.Code, &s.Named, &s.URL, &s.Share, &s.Title, &s.Expires, &s.Off, &s.Opens, &s.Seen, &s.Created}
}

// linksAt is where links live: an address of their own, or the only one there is.
func (a *App) linksAt() *url.URL {
	if a.cfg.Share != nil {
		return a.cfg.Share
	}
	return a.cfg.Public
}

func randomCode(n int) string {
	out, b := make([]byte, 0, n), make([]byte, 1)
	for len(out) < n {
		rand.Read(b)
		if int(b[0]) < 256/len(shortSigns)*len(shortSigns) { // else the first ones would come more often
			out = append(out, shortSigns[int(b[0])%len(shortSigns)])
		}
	}
	return string(out)
}

// shortTo reads where a short link shall lead to. If that is a share of ours, it says which one, and whether the address is all
// that protects it.
func (c *call) shortTo(s string) (to string, share int64, secret bool, err error) {
	if s = strings.TrimSpace(s); s != "" && !strings.Contains(s, "://") {
		s = "https://" + s
	}
	if len(s) > 8000 || strings.ContainsFunc(s, func(r rune) bool { return r <= 32 || r == 127 }) {
		return "", 0, false, no(400, "url")
	}
	u, e := url.Parse(s)
	if e != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil { // a name before the @ is only good for looking like somebody else
		return "", 0, false, no(400, "url")
	}
	at := c.a.linksAt()
	if !strings.EqualFold(u.Host, at.Host) && !strings.EqualFold(u.Host, c.a.cfg.Public.Host) {
		return u.String(), 0, false, nil
	}
	if tok, ok := strings.CutPrefix(u.Path, "/s/"); ok {
		var kind, password string
		if e := c.a.db.QueryRow("SELECT id, kind, password FROM shares WHERE token = ?", tok).Scan(&share, &kind, &password); e == sql.ErrNoRows {
			return "", 0, false, no(400, "url")
		} else if e != nil {
			return "", 0, false, e
		}
		if kind == shareSealed || u.Fragment != "" { // the part after # is the key, and the server must not know it
			return "", 0, false, no(400, "shortsealed")
		}
		return c.a.link(tok), share, kind != shareRequest && password == "", nil
	}
	if strings.EqualFold(u.Host, at.Host) && shortName.MatchString(strings.ToLower(strings.Trim(u.Path, "/"))) {
		return "", 0, false, no(400, "shortloop")
	}
	return u.String(), 0, false, nil
}

func (c *call) shortList() error {
	rows, err := c.a.db.Query("SELECT "+shortRow+" FROM shorts WHERE person = ? ORDER BY created DESC, id DESC", c.p.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	out, now := []short{}, c.a.now().Unix()
	for rows.Next() {
		s := short{}
		if err := rows.Scan(s.row()...); err != nil {
			return err
		}
		s.Link, s.Over = c.a.linksAt().String()+"/"+s.Code, s.Off || (s.Expires > 0 && s.Expires <= now)
		out = append(out, s)
	}
	return c.json(map[string]any{"items": out})
}

type shortSaid struct {
	URL, Name, Title string
	Expires          int64
	Off              bool
}

func (c *call) shortSaid() (q shortSaid, err error) {
	if err := c.read(&q); err != nil {
		return q, err
	}
	if q.Title, err = line(q.Title, 120); err != nil {
		return q, err
	}
	if q.Expires < 0 {
		return q, no(400, "question")
	}
	return q, nil
}

func (c *call) shortNew() error {
	q, err := c.shortSaid()
	if err != nil {
		return err
	}
	if q.Expires != 0 && q.Expires <= c.a.now().Unix() {
		return no(400, "question")
	}
	to, share, secret, err := c.shortTo(q.URL)
	if err != nil {
		return err
	}
	if q.Title == "" && share > 0 {
		if err := c.a.db.QueryRow("SELECT title FROM shares WHERE id = ?", share).Scan(&q.Title); err != nil {
			return err
		}
	}
	name := strings.ToLower(strings.TrimSpace(q.Name))
	if name != "" {
		if !shortName.MatchString(name) {
			return no(400, "shortname")
		}
		if shortTaken[name] {
			return no(409, "linktaken")
		}
		if secret {
			return no(400, "namepassword")
		}
	}
	var have int
	if err := c.a.db.QueryRow("SELECT count(*) FROM shorts WHERE person = ?", c.p.ID).Scan(&have); err != nil {
		return err
	} else if have >= shortMost {
		return no(409, "shortmany")
	}
	n := shortCode
	if share > 0 {
		n = shortShare
	}
	for range 20 {
		code := name
		if code == "" {
			code = randomCode(n)
		}
		res, err := c.a.db.Exec("INSERT INTO shorts (person, code, named, url, share, title, expires, created) VALUES (?, ?, ?, ?, nullif(?, 0), ?, ?, ?) ON CONFLICT (code) DO NOTHING", c.p.ID, code, name != "", to, share, q.Title, q.Expires, c.a.now().Unix())
		if err != nil {
			return err
		}
		if one, _ := res.RowsAffected(); one == 1 {
			id, _ := res.LastInsertId()
			c.note("short", "", "", code)
			return c.json(map[string]any{"id": id, "link": c.a.linksAt().String() + "/" + code})
		}
		if name != "" {
			break
		}
	}
	return no(409, "linktaken")
}

// shortChange can also let it lead somewhere else: what is printed somewhere goes on working.
func (c *call) shortChange() error {
	q, err := c.shortSaid()
	if err != nil {
		return err
	}
	s := short{}
	if err := c.a.db.QueryRow("SELECT "+shortRow+" FROM shorts WHERE id = ? AND person = ?", c.id(), c.p.ID).Scan(s.row()...); err != nil {
		return err
	}
	to, share := s.URL, s.Share
	if q.URL != "" && q.URL != s.URL {
		secret := false
		if to, share, secret, err = c.shortTo(q.URL); err != nil {
			return err
		}
		if secret && (s.Named || len(s.Code) < shortShare) {
			return no(400, "namepassword")
		}
	}
	_, err = c.a.db.Exec("UPDATE shorts SET url = ?, share = nullif(?, 0), title = ?, expires = ?, off = ? WHERE id = ?", to, share, q.Title, q.Expires, q.Off, s.ID)
	return err
}

func (c *call) shortDrop() error {
	res, err := c.a.db.Exec("DELETE FROM shorts WHERE id = ? AND person = ?", c.id(), c.p.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

func (c *call) shortQR() error {
	var code string
	if err := c.a.db.QueryRow("SELECT code FROM shorts WHERE id = ? AND person = ?", c.id(), c.p.ID).Scan(&code); err != nil {
		return err
	}
	return c.picture(c.a.linksAt().String() + "/" + code)
}

// picture answers with a QR code.
func (c *call) picture(link string) error {
	q, err := qr.Encode(link, qr.M)
	if err != nil {
		return err
	}
	q.Scale = 10
	c.w.Header().Set("Content-Type", "image/png")
	c.done = true
	_, err = c.w.Write(q.PNG())
	return err
}

// shortGo sends whoever comes to where the link leads. false: there is none, and why is nobody's business.
func (c *call) shortGo(code string) (bool, error) {
	from, now := "short "+c.from(), c.a.now()
	if err := c.a.limit.try(from, shortTries, now); err != nil {
		return false, err
	}
	s, tok := short{}, ""
	err := c.a.db.QueryRow("SELECT s.id, s.url, coalesce(h.token, '') FROM shorts s JOIN people p ON p.id = s.person AND p.disabled = 0 LEFT JOIN shares h ON h.id = s.share WHERE s.code = ? AND s.off = 0 AND (s.expires = 0 OR s.expires > ?)", strings.ToLower(code), now.Unix()).Scan(&s.ID, &s.URL, &tok)
	if err == sql.ErrNoRows {
		return false, nil
	}
	c.a.limit.right(from)
	if err != nil {
		return false, err
	}
	if tok != "" { // where shares are can have changed since
		s.URL = c.a.link(tok)
	}
	if c.r.Method == "GET" && !strings.Contains(c.r.Header.Get("Sec-Purpose")+c.r.Header.Get("Purpose"), "prefetch") {
		if _, err := c.a.db.Exec("UPDATE shorts SET opens = opens + 1, seen = ? WHERE id = ?", now.Unix(), s.ID); err != nil {
			c.a.log.Printf("short link: %v", err)
		}
	}
	c.w.Header().Set("Cache-Control", "no-store") // it can lead somewhere else tomorrow
	http.Redirect(c.w, c.r, s.URL, http.StatusFound)
	return true, nil
}
