package app

import (
	"database/sql"
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/pbarcio/attic/internal/disk"
	"github.com/pbarcio/attic/internal/page"
)

// Comments on pages. They are in the database and not in the file: a page stays what its writers have written. What a comment is
// about is remembered as the words themselves, with some of what is around them, so it is found again after the page was changed,
// also by another program.
//
// Whoever has a share link may be allowed to comment too. They see what was said through this link and what was answered to it.
// What people say among themselves stays among them.

const (
	saidMax  = 5000 // letters of one comment
	quoteMax = 1000
	talkMax  = 5000 // comments on one page
	guestMax = 1000 // through one link
)

// talked tells whoever has the page open that there is something new.
var talked = map[string]any{"talk": true}

type remark struct {
	ID      int64  `json:"id"`
	Parent  int64  `json:"parent,omitempty"` // the comment it answers; 0: it begins something
	By      string `json:"by"`
	Me      bool   `json:"me,omitempty"`
	Guest   bool   `json:"guest,omitempty"` // came with a share link
	Via     string `json:"via,omitempty"`   // the key it was written with
	Text    string `json:"text"`
	Quote   string `json:"quote,omitempty"`
	Before  string `json:"before,omitempty"`
	After   string `json:"after,omitempty"`
	Spot    int64  `json:"spot,omitempty"`
	Done    int64  `json:"done,omitempty"`
	DoneBy  string `json:"doneBy,omitempty"`
	Created int64  `json:"created"`
	Edited  int64  `json:"edited,omitempty"`
}

// passage is what a comment is about.
type passage struct {
	Quote, Before, After string
	Spot                 int64
}

func (q *passage) check() error {
	for _, x := range []struct {
		s   string
		max int
	}{{q.Quote, quoteMax}, {q.Before, 100}, {q.After, 100}} {
		if !utf8.ValidString(x.s) || utf8.RuneCountInString(x.s) > x.max {
			return no(400, "long")
		}
	}
	if q.Spot < 0 {
		return no(400, "question")
	}
	return nil
}

func said(s string) (string, error) {
	s, err := line(s, saidMax)
	if err == nil && s == "" {
		err = no(400, "question")
	}
	return s, err
}

const remarkRow = "SELECT c.id, coalesce(c.parent, 0), coalesce(p.name, c.name), c.person, c.share, c.visitor, c.via, c.text, c.quote, c.before, c.after, c.spot, c.done, c.done_by, c.created, c.edited FROM comments c LEFT JOIN people p ON p.id = c.person "

// remarks reads comments the way whoever asks may see them.
func (c *call) remarks(where string, args ...any) ([]remark, error) {
	rows, err := c.a.db.Query(remarkRow+where+" ORDER BY c.created, c.id", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []remark{}
	for rows.Next() {
		var r remark
		var who, share int64
		var visitor string
		if err := rows.Scan(&r.ID, &r.Parent, &r.By, &who, &share, &visitor, &r.Via, &r.Text, &r.Quote, &r.Before, &r.After, &r.Spot, &r.Done, &r.DoneBy, &r.Created, &r.Edited); err != nil {
			return nil, err
		}
		r.Guest = who == 0
		if c.sh != nil {
			r.Me, r.Via = r.Guest && share == c.sh.id && visitor == c.sh.visitor, ""
		} else {
			r.Me = who == c.p.ID
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (c *call) talk() error {
	s, p, err := c.where(c.query("space"), c.query("path"))
	if err != nil {
		return err
	}
	if !c.mayChange(s.Key, p) { // what is said is for those who work on it
		return c.json(map[string]any{"items": []any{}})
	}
	list, err := c.remarks("WHERE c.space = ? AND c.path = ?", s.Key, p)
	return c.sayIf(err, map[string]any{"items": list})
}

// talkOpen is everything that isn't done yet, page by page.
func (c *call) talkOpen() error {
	mine, args := c.sees("c", true)
	rows, err := c.a.db.Query(`SELECT c.id, c.space, c.path, coalesce(g.icon, ''), coalesce(p.name, c.name), c.person, c.text, c.quote, c.created,
		(SELECT count(*) FROM comments r WHERE r.parent = c.id), max(c.created, coalesce((SELECT max(r.created) FROM comments r WHERE r.parent = c.id), 0)) AS latest
		FROM comments c JOIN files f ON f.space = c.space AND f.path = c.path LEFT JOIN pages g ON g.space = c.space AND g.path = c.path LEFT JOIN people p ON p.id = c.person
		WHERE `+mine+` AND c.parent IS NULL AND c.done = 0 ORDER BY latest DESC, c.id DESC LIMIT 500`, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	type one struct {
		ID      int64  `json:"id"`
		Space   string `json:"space"`
		Path    string `json:"path"`
		Icon    string `json:"icon,omitempty"`
		By      string `json:"by"`
		Me      bool   `json:"me,omitempty"`
		Guest   bool   `json:"guest,omitempty"`
		Text    string `json:"text"`
		Quote   string `json:"quote,omitempty"`
		Created int64  `json:"created"`
		Replies int64  `json:"replies"`
		Latest  int64  `json:"latest"`
	}
	out := []one{}
	for rows.Next() {
		var o one
		var key string
		var who int64
		if err := rows.Scan(&o.ID, &key, &o.Path, &o.Icon, &o.By, &who, &o.Text, &o.Quote, &o.Created, &o.Replies, &o.Latest); err != nil {
			return err
		}
		o.Space, o.Path = c.named(key, o.Path)
		o.Me, o.Guest = who == c.p.ID, who == 0
		out = append(out, o)
	}
	return c.sayIf(rows.Err(), map[string]any{"items": out})
}

// speech is a comment that is about to be written down.
type speech struct {
	key, path, name, visitor string
	person, share, parent    int64
	via, text                string
	passage
}

// speak writes it down. An answer opens again what was done.
func (c *call) speak(x speech) (int64, error) {
	tx, err := c.a.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var have int
	if err := tx.QueryRow("SELECT count(*) FROM comments WHERE space = ? AND path = ?", x.key, x.path).Scan(&have); err != nil {
		return 0, err
	} else if have >= talkMax {
		return 0, no(413, "big")
	}
	var parent any
	if x.parent != 0 {
		q, args := "UPDATE comments SET done = 0, done_by = '' WHERE id = ? AND space = ? AND path = ? AND parent IS NULL", []any{x.parent, x.key, x.path}
		if x.share != 0 {
			q, args = q+" AND share = ?", append(args, x.share)
		}
		if res, err := tx.Exec(q, args...); err != nil {
			return 0, err
		} else if n, _ := res.RowsAffected(); n == 0 {
			return 0, no(404, "gone")
		}
		parent, x.passage = x.parent, passage{}
	}
	res, err := tx.Exec("INSERT INTO comments (space, path, parent, person, name, via, share, visitor, text, quote, before, after, spot, created) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
		x.key, x.path, parent, x.person, x.name, x.via, x.share, x.visitor, x.text, x.Quote, x.Before, x.After, x.Spot, c.a.now().Unix())
	if err != nil {
		return 0, err
	}
	id, _ := res.LastInsertId()
	return id, tx.Commit()
}

// theOne answers with one comment.
func (c *call) theOne(id int64) error {
	list, err := c.remarks("WHERE c.id = ?", id)
	if err == nil && len(list) == 0 {
		err = no(404, "gone")
	}
	if err != nil {
		return err
	}
	return c.json(list[0])
}

func (c *call) talkNew() error {
	var q struct {
		Space, Path, Text string
		Parent            int64
		passage
	}
	if err := c.read(&q); err != nil {
		return err
	}
	s, p, err := c.where(q.Space, q.Path)
	if err != nil {
		return err
	}
	if q.Text, err = said(q.Text); err != nil {
		return err
	}
	if err := q.check(); err != nil {
		return err
	}
	if !page.Is(p) {
		return no(400, "nopage")
	}
	if _, err := s.Stat(p); err != nil {
		return err
	}
	id, err := c.speak(speech{key: s.Key, path: p, person: c.p.ID, name: c.p.Name, via: c.via(), parent: q.Parent, text: q.Text, passage: q.passage})
	if err != nil {
		return err
	}
	c.note("comment", s.Key, p, "")
	c.a.lives.about(s.Key, p, talked)
	if owner := c.a.circleOwner(s.Key, p); owner != 0 || isShared(s.Key) {
		c.a.tellTalk(s.Key, p, max(q.Parent, id), c.p.ID, owner, c.p.Name, q.Text)
	}
	return c.theOne(id)
}

// remark1 finds a comment somebody wants to do something with, if they may see the page it is on.
func (c *call) remark1(id int64) (key, p string, who int64, begins bool, err error) {
	mine, args := c.sees("comments", true)
	err = c.a.db.QueryRow("SELECT space, path, person, parent IS NULL FROM comments WHERE id = ? AND "+mine, append([]any{id}, args...)...).Scan(&key, &p, &who, &begins)
	if err == nil && !c.reach(key, p) {
		err = no(404, "gone")
	}
	return
}

func (c *call) talkChange() error {
	var q struct {
		Text *string
		Done *bool
	}
	key, p, who, begins, err := c.remark1(c.id())
	if err != nil {
		return err
	}
	if err := c.read(&q); err != nil {
		return err
	}
	if q.Text != nil {
		if who != c.p.ID { // nobody puts words into somebody else's mouth
			return no(403, "owner")
		}
		text, err := said(*q.Text)
		if err != nil {
			return err
		}
		if _, err := c.a.db.Exec("UPDATE comments SET edited = iif(text <> ?1, ?2, edited), text = ?1 WHERE id = ?3", text, c.a.now().Unix(), c.id()); err != nil {
			return err
		}
	}
	if q.Done != nil {
		if !begins {
			return no(400, "question")
		}
		var at int64
		by := ""
		if *q.Done {
			at, by = c.a.now().Unix(), c.p.Name
		}
		if _, err := c.a.db.Exec("UPDATE comments SET done = ?, done_by = ? WHERE id = ?", at, by, c.id()); err != nil {
			return err
		}
	}
	c.a.lives.about(key, p, talked)
	return c.theOne(c.id())
}

// talkPlaces is what the editor says after a page was written on: what the comments are about now.
func (c *call) talkPlaces() error {
	var q struct {
		Space, Path string
		Items       []struct {
			ID int64
			passage
		}
	}
	if err := c.read(&q); err != nil {
		return err
	}
	s, p, err := c.where(q.Space, q.Path)
	if err != nil {
		return err
	}
	if len(q.Items) > talkMax {
		return no(400, "question")
	}
	tx, err := c.a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, i := range q.Items {
		if err := i.check(); err != nil {
			return err
		}
		if i.Quote == "" { // what was said about something stays said about it
			continue
		}
		if _, err := tx.Exec("UPDATE comments SET quote = ?, before = ?, after = ?, spot = ? WHERE id = ? AND space = ? AND path = ? AND parent IS NULL AND quote <> ''", i.Quote, i.Before, i.After, i.Spot, i.ID, s.Key, p); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// talkDrop deletes a comment, with the answers to it. One's own; in one's own files all of them; and in the shared ones also what a guest has said.
func (c *call) talkDrop() error {
	key, p, who, _, err := c.remark1(c.id())
	if err != nil {
		return err
	}
	if who != c.p.ID && who != 0 && key != c.p.Slug && c.p.Role != "owner" {
		return no(403, "owner")
	}
	if _, err := c.a.db.Exec("DELETE FROM comments WHERE id = ?", c.id()); err != nil {
		return err
	}
	c.a.lives.about(key, p, talked)
	return nil
}

// ---- for whoever has a link

// sharedPage is the page a guest may talk about, or write on.
func (c *call) sharedPage(may bool) (*disk.Space, string, error) {
	if !may {
		return nil, "", no(404, "gone")
	}
	s, p, _, err := c.inShare("")
	if err != nil {
		return nil, "", err
	}
	if !page.Is(p) {
		return nil, "", no(400, "nopage")
	}
	_, err = s.Stat(p)
	return s, p, err
}

func (c *call) sharedTalk() error {
	s, p, err := c.sharedPage(c.sh.comments)
	if err != nil {
		return err
	}
	list, err := c.remarks("WHERE c.space = ?1 AND c.path = ?2 AND ((c.parent IS NULL AND c.share = ?3) OR c.parent IN (SELECT id FROM comments WHERE space = ?1 AND path = ?2 AND share = ?3 AND parent IS NULL))", s.Key, p, c.sh.id)
	return c.sayIf(err, map[string]any{"items": list})
}

func (c *call) sharedSay() error {
	var q struct {
		Name, Text string
		Parent     int64
		passage
	}
	if err := c.read(&q); err != nil {
		return err
	}
	s, p, err := c.sharedPage(c.sh.comments)
	if err != nil {
		return err
	}
	if q.Name, err = line(strings.Join(strings.Fields(q.Name), " "), 60); err != nil {
		return err
	}
	if q.Text, err = said(q.Text); err != nil {
		return err
	}
	if err := q.check(); err != nil {
		return err
	}
	h, now := c.sh, c.a.now()
	if err := c.a.limit.try(fmt.Sprintf("say %d %s", h.id, c.from()), 30, now); err != nil {
		return err
	}
	if err := c.a.limit.try(fmt.Sprintf("say %d", h.id), 200, now); err != nil { // from very many addresses
		return err
	}
	var have int
	if err := c.a.db.QueryRow("SELECT count(*) FROM comments WHERE share = ?", h.id).Scan(&have); err != nil {
		return err
	} else if have >= guestMax {
		return no(507, "enough")
	}
	id, err := c.speak(speech{key: s.Key, path: p, name: q.Name, share: h.id, visitor: h.visitor, parent: q.Parent, text: q.Text, passage: q.passage})
	if err != nil {
		return err
	}
	if _, err := c.a.db.Exec("INSERT INTO activity (at, person, who, what, space, path, detail, ip) VALUES (?, ?, '', 'comment', ?, ?, '', ?)", now.Unix(), h.p.ID, s.Key, p, c.ip); err != nil {
		return err
	}
	c.a.lives.about(s.Key, p, talked)
	name := q.Name
	if name == "" {
		name = "Somebody"
	}
	c.a.tellTalk(s.Key, p, max(q.Parent, id), 0, h.p.ID, name, q.Text)
	return c.theOne(id)
}

// sharedUnsay takes back what a guest has just said, as long as nobody has answered.
func (c *call) sharedUnsay() error {
	if !c.sh.comments {
		return no(404, "gone")
	}
	var key, p string
	if err := c.a.db.QueryRow("DELETE FROM comments WHERE id = ? AND share = ? AND visitor = ? AND person = 0 AND NOT EXISTS (SELECT 1 FROM comments r WHERE r.parent = comments.id) RETURNING space, path", c.id(), c.sh.id, c.sh.visitor).Scan(&key, &p); err != nil {
		return err // no such row: it isn't there
	}
	c.a.lives.about(key, p, talked)
	return nil
}

// ---- telling

// tellTalk tells everybody whom a comment concerns: who was part of the conversation, whoever has shared the page, and for something new on
// a shared page whoever wrote there last. by has said it and knows.
func (a *App) tellTalk(key, p string, root, by, sharer int64, name, text string) {
	who := map[int64]bool{sharer: true}
	rows, err := a.db.Query("SELECT person FROM comments WHERE id = ?1 OR parent = ?1 UNION SELECT by FROM pages WHERE space = ?2 AND path = ?3 AND by > 0", root, key, p)
	if err != nil {
		a.log.Printf("telling about a comment: %v", err)
		return
	}
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil {
			who[id] = true
		}
	}
	rows.Close()
	title, short := page.Stem(p[strings.LastIndexByte(p, '/')+1:]), []rune(strings.Join(strings.Fields(text), " "))
	if len(short) > 200 {
		short = append(short[:200], '…')
	}
	for id := range who {
		if id == 0 || id == by {
			continue
		}
		at := a.pageAt(id, key, p)
		if at == "" {
			continue
		}
		at += "?talk=" + itoa(int(root))
		a.soon(fmt.Sprintf("talk %d %s/%s", id, key, p), func(n int) {
			if n == 1 {
				a.tell(id, name+" commented on “"+title+"”", string(short), at)
			} else {
				a.tell(id, "Comments on “"+title+"”", fmt.Sprintf("%d new ones. The last one is from %s: %s", n, name, string(short)), at)
			}
		})
	}
}

// pageAt is the address of a page for somebody who lives here; "" if they don't see it.
func (a *App) pageAt(person int64, key, p string) string {
	space, at := a.called(person, key, p)
	if space == "" {
		return ""
	}
	return a.cfg.Public.String() + "/#/page/" + space + escaped(at)
}

func escaped(p string) (out string) {
	for _, part := range strings.Split(p, "/") {
		out += "/" + url.PathEscape(part)
	}
	return out
}

// soon waits until nothing has come for a moment, and says then how much it was: fifty photos are one piece of news.
func (a *App) soon(key string, f func(n int)) {
	a.newsMu.Lock()
	defer a.newsMu.Unlock()
	if w := a.newsOf[key]; w != nil {
		w.n++
		w.f = f
		w.t.Reset(a.quiet)
		return
	}
	w := &waiting{n: 1, f: f}
	w.t = time.AfterFunc(a.quiet, func() {
		a.newsMu.Lock()
		n, f := w.n, w.f
		delete(a.newsOf, key)
		a.newsMu.Unlock()
		f(n)
	})
	a.newsOf[key] = w
}

type waiting struct {
	n int
	f func(n int)
	t *time.Timer
}

// ---- where the page is

// talkAway puts the comments on what is thrown away aside, and talkBack brings them back with it.
func talkAway(x execer, trash, key, p string) error {
	_, err := x.Exec("UPDATE comments SET space = '#' || ? WHERE space = ? AND "+below, trash, key, p, p, p)
	return err
}
func talkBack(x execer, trash, key, from, to string) error {
	_, err := x.Exec("UPDATE comments SET space = ?, path = ? || substr(path, length(?) + 1) WHERE space = '#' || ?", key, to, from, trash)
	return err
}

// talkEnds forgets comments whose page is gone for good.
func talkEnds(db *sql.DB, old int64) error {
	_, err := db.Exec("DELETE FROM comments WHERE (substr(space, 1, 1) = '#' AND substr(space, 2) NOT IN (SELECT id FROM trash)) OR (substr(space, 1, 1) <> '#' AND created < ? AND NOT EXISTS (SELECT 1 FROM files f WHERE f.space = comments.space AND f.path = comments.path))", old)
	return err
}
