package app

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/pbarcio/attic/internal/disk"
	"github.com/pbarcio/attic/internal/page"
)

// Visitors who write on pages. Whoever has a share link may be allowed to, by a switch the link has. They belong to the session of the
// page like everybody else (live.go), and get at it only through their link: they name a thing of the share, never a page.
//
// Two things are different about them. What was there before a visitor changed it is always kept as a version. And what they write must
// not open anything to them: a page that is shared brings its pictures along, wherever these are, so a visitor could write down the name
// of any file and see it. A link that has come in while visitors write is noted, and doesn't open anything to anybody with a link.

const (
	guestsOnPage = 30 // open pages of visitors. More people fit into a session, so that those who live here always get in
	guestsOfOne  = 30 // through one link
	guestTabs    = 10 // of one visitor
	guestsOfAll  = 200

	guestFor   = 31 * 24 * time.Hour // so long after a visitor has written, new links in the page are suspicious: a session can be that old
	guestAhead = 8 << 20             // what may be there in steps that nobody has written down yet
	guestDeep  = 400                 // brackets within brackets
	guestFixes = 1 << 20
	guestNear  = time.Hour // a picture that was put on the page shortly before a visitor began

	guestFill, guestFull = 100, 1000 // what may be done through one link: so much every second, and so much at once
)

// guestMark is what the name of a visitor in a session begins with.
const guestMark = "~"

// sharedText is a page as the editor wants it. sharedRaw is for everybody who may only look.
func (c *call) sharedText() error {
	s, p, err := c.sharedPage(c.sh.writing)
	if err != nil {
		return err
	}
	text, e, err := c.a.readPage(s, p)
	if err != nil {
		return err
	}
	return c.json(map[string]any{"text": text, "rev": rev(text), "time": e.Time.Unix()})
}

// guestCalled is the name a visitor has given.
func guestCalled(s string) string {
	s = strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.In(r, unicode.Cc, unicode.Cf, unicode.Co) || r == unicode.ReplacementChar { // signs nobody sees, and those that turn the direction around
			return ' '
		}
		return r
	}, s)), " ")
	if r := []rune(s); len(r) > 60 {
		s = strings.TrimSpace(string(r[:60]))
	}
	return s
}

// guestLabel is how the others read it: nobody can call themselves like somebody who lives here.
func guestLabel(name string) string {
	if name == "" {
		return "A guest"
	}
	return name + " (guest)"
}

// payer is whose space it is that somebody writes into.
func (c *call) payer() *Person {
	if c.sh != nil {
		return c.sh.p
	}
	return c.p
}

// same says whether two open pages belong to the same one.
func (l *listener) same(x *listener) bool {
	return l.person == x.person && l.share == x.share && l.visitor == x.visitor
}

// tank is what may still be done through a link.
type tank struct {
	left float64
	at   time.Time
}

// pay takes some of it. lives.mu is held.
func (l *lives) pay(share int64, bytes int, now time.Time) error {
	t := l.tanks[share]
	if t == nil {
		if len(l.tanks) > 1000 { // full ones needn't be remembered
			for k, x := range l.tanks {
				if now.Sub(x.at) > guestFull/guestFill*time.Second {
					delete(l.tanks, k)
				}
			}
		}
		t = &tank{guestFull, now}
		l.tanks[share] = t
	}
	t.left, t.at = min(guestFull, t.left+max(0, now.Sub(t.at).Seconds())*guestFill), now
	cost := min(1+float64(bytes)/4096, guestFull)
	if t.left < cost {
		return no(429, "wait")
	}
	t.left -= cost
	return nil
}

// sent sends everybody away who has come with a link. If it still lets them, they are back in a moment.
func (l *lives) sent(share int64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, r := range l.rooms {
		for _, x := range r.all {
			if x.share == share {
				x.end()
			}
		}
	}
}

// fits says whether a visitor may still come in. lives.mu is held.
func (l *lives) fits(r *room, who *listener) bool {
	all, link, own, here := 0, 0, 0, 0
	for _, o := range l.rooms {
		for _, x := range o.all {
			if x.share == 0 {
				continue
			}
			if all++; x.share == who.share {
				if link++; x.visitor == who.visitor {
					own++
				}
			}
			if o == r {
				here++
			}
		}
	}
	return all < guestsOfAll && link < guestsOfOne && own < guestTabs && here < guestsOnPage
}

// guestIn finds the open page a visitor writes on, and pays for it. Without one nobody could see who it is. lives.mu is held.
func (c *call) guestIn(id, me string, cost int, steps []json.RawMessage) (*room, *listener, error) {
	for _, s := range steps {
		cost += len(s)
	}
	if err := c.a.lives.pay(c.sh.id, cost, c.a.now()); err != nil {
		return nil, nil, err
	}
	if r := c.a.lives.rooms[id]; r != nil {
		for _, x := range r.all {
			if x.me == me {
				return r, x, nil
			}
		}
	}
	return nil, nil, no(410, "over")
}

// deep says whether there are too many brackets within brackets: the browsers of the others would choke on it.
func deep(b []byte, most int) bool {
	n, in := 0, false
	for i := 0; i < len(b); i++ {
		switch c := b[i]; {
		case in && c == '\\':
			i++
		case c == '"':
			in = !in
		case in:
		case c == '[' || c == '{':
			if n++; n > most {
				return true
			}
		case c == ']' || c == '}':
			n--
		}
	}
	return false
}

// guestWrote remembers that a visitor has written on a page. It has to be known before anybody can write their links down.
func guestWrote(x execer, key, p string, now time.Time) error {
	_, err := x.Exec("INSERT INTO guest_pages (space, path, began, last) VALUES (?1, ?2, ?3, ?3) ON CONFLICT DO UPDATE SET began = iif(last < ?4, ?3, began), last = ?3", key, p, now.Unix(), now.Add(-guestFor).Unix())
	return err
}

// guestNews tells whoever has shared the page, once for every visitor who begins to write. lives.mu is held.
func (c *call) guestNews(r *room, who *listener) {
	if r.told[who.visitor] {
		return
	}
	if r.told == nil {
		r.told = map[string]bool{}
	}
	r.told[who.visitor] = true
	h, name, now := c.sh, who.called(), c.a.now()
	if _, err := c.a.db.Exec("INSERT INTO activity (at, person, who, what, space, path, detail, ip) VALUES (?, ?, ?, 'write', ?, ?, '', ?)", now.Unix(), h.p.ID, name, r.key, r.path, c.ip); err != nil {
		c.a.log.Printf("activity: %v", err)
	}
	at, title := c.a.pageAt(h.p.ID, r.key, r.path), page.Stem(r.path[strings.LastIndexByte(r.path, '/')+1:])
	c.a.soon(fmt.Sprintf("write %d %s/%s", h.p.ID, r.key, r.path), func(n int) {
		if n > 1 {
			name = itoa(n) + " guests"
		}
		c.a.tell(h.p.ID, name+" wrote on “"+title+"”", "Through your link “"+h.title+"”. What was there before is in the history of the page.", at)
	})
}

// ---- what a link they have written may open

// guestLinks looks at the links of a page that was written down. had: what was in it before, and whether it was shown in the page; nil: it
// is read for the first time.
func guestLinks(tx *sql.Tx, id int64, key, p string, had map[string]bool, now time.Time) error {
	var here, some bool
	if err := tx.QueryRow("SELECT EXISTS (SELECT 1 FROM guest_pages WHERE space = ?1 AND path = ?2 AND last >= ?3), EXISTS (SELECT 1 FROM guest_links WHERE space = ?1)", key, p, now.Add(-guestFor).Unix()).Scan(&here, &some); err != nil || !here && !some {
		return err
	}
	rows, err := tx.Query("SELECT path, embed FROM page_links WHERE page = ?", id)
	if err != nil {
		return err
	}
	var fresh []string
	for rows.Next() {
		var to string
		var embed bool
		if err := rows.Scan(&to, &embed); err != nil {
			rows.Close()
			return err
		}
		if was, ok := had[to]; !ok || embed && !was {
			fresh = append(fresh, to)
		}
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, to := range fresh { // one that has surely come in with visitors is suspicious on every other page as well: somebody may have copied it. In a page that is a copy itself nobody knows, and there it is only so for that page
		if _, err := tx.Exec("INSERT OR IGNORE INTO guest_links (space, path, dest, sure) SELECT ?1, ?2, ?3, x.sure FROM (SELECT ?5 OR EXISTS (SELECT 1 FROM guest_links WHERE space = ?1 AND dest = ?3 AND sure = 1) AS sure) x WHERE ?4 OR x.sure", key, p, to, here, here && had != nil); err != nil {
			return err
		}
	}
	_, err = tx.Exec("DELETE FROM guest_links WHERE space = ? AND path = ? AND dest NOT IN (SELECT path FROM page_links WHERE page = ?)", key, p, id)
	return err
}

// guestSees says whether a link in a page opens something to whoever has a share link. If it came in while visitors wrote, it does so only
// for what was put into the page's own folder since then: that is where the pictures go that others add while they write together.
func (a *App) guestSees(key, p, to string) error {
	var began sql.NullInt64
	err := a.db.QueryRow("SELECT (SELECT began FROM guest_pages WHERE space = l.space AND path = l.path) FROM guest_links l WHERE l.space = ? AND l.path = ? AND l.dest = ?", key, p, to).Scan(&began)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	} else if err != nil {
		return err
	}
	if began.Valid && disk.Dir(to) == page.Stem(p) {
		var added int64
		if err := a.db.QueryRow("SELECT added FROM files WHERE space = ? AND path = ? AND folder = 0", key, to).Scan(&added); err == nil && added >= began.Int64-int64(guestNear/time.Second) {
			return nil
		}
	}
	return no(404, "gone")
}

// guestsAlong is for pages that are copied, or go to another space: every link in them is a new one there. It has to be known before they are read.
func (a *App) guestsAlong(key, from, toKey, to string) error {
	_, err := a.db.Exec("INSERT OR REPLACE INTO guest_pages (space, path, began, last) SELECT ?, ? || substr(path, length(?) + 1), began, ? FROM guest_pages WHERE space = ? AND "+below, toKey, to, from, a.now().Unix(), key, from, from, from)
	return err
}

// guestsEnd forgets what is about pages that have been gone for long.
func (a *App) guestsEnd() error {
	for _, q := range []string{
		"DELETE FROM guest_pages WHERE last < ? AND NOT EXISTS (SELECT 1 FROM files f WHERE f.space = guest_pages.space AND f.path = guest_pages.path)",
		"DELETE FROM guest_links WHERE NOT EXISTS (SELECT 1 FROM files f WHERE f.space = guest_links.space AND f.path = guest_links.path) AND NOT EXISTS (SELECT 1 FROM guest_pages g WHERE g.space = guest_links.space AND g.path = guest_links.path AND g.last >= ?)",
	} {
		if _, err := a.db.Exec(q, a.now().Add(-2*guestFor).Unix()); err != nil {
			return err
		}
	}
	return nil
}
