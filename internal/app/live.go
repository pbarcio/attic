package app

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pbarcio/attic/internal/disk"
)

// Several people on one page at the same moment.
//
// Whoever has a page open belongs to its session. What they do to the page are steps, and the server puts the steps of all of them in
// one order: it takes some only from somebody who knows everything that came before, and tells everybody. What a step means it doesn't
// know, that is up to the editor (web/meet.js, web/live.js).
//
// The page stays a file. A session begins with what is in it, and every few seconds one of the people writes it down again. From that
// text, and the steps since then, whoever comes in later gets to the same page as the others. If something else changes the file (a
// program, the API, an earlier version that is brought back), they are told, and one of them puts it together with what they have.

// liveTold is how long nothing may be said: whatever is in between would hang up otherwise.
var liveTold = 25 * time.Second

const (
	liveQueue   = 128    // what somebody hasn't taken yet. Who has more waiting is hung up on, and asks for it later
	liveBatch   = 2000   // steps at once
	liveAhead   = 100000 // steps nobody has written down yet
	liveKept    = 2000   // steps that are kept although they are, for whoever was away for a moment
	liveOfOne   = 40     // open pages of one person
	liveOnPage  = 60
	liveOfAll   = 600
	liveFor     = time.Hour           // after the last one has left
	liveUnsaved = 30 * 24 * time.Hour // and if there is something nobody has written down
)

type lives struct {
	mu    sync.Mutex
	rooms map[string]*room // the sessions with somebody in them
	ended bool
	open  sync.Map // the same ones by their page. Whoever writes a file looks in here, and must not have to wait for mu: that may be held by somebody who waits for the database
}

func spotOf(key, p string) string { return key + "\x00" + p }

type room struct {
	id, key, path string
	all           []*listener // in the order they came
	looks         atomic.Bool // somebody is about to look at the file
}

type listener struct {
	me, name, device string
	person           int64
	color            int
	news             chan []byte
	over             chan struct{} // closed when nothing comes any more
	once             sync.Once
}

func (l *listener) end() { l.once.Do(func() { close(l.over) }) }

// tell says something to everybody in the room, but not to whoever has the name but. lives.mu is held.
func (r *room) tell(what any, but string) {
	b, err := json.Marshal(what)
	if err != nil {
		return
	}
	for _, l := range r.all {
		if l.me != but {
			l.hear(b)
		}
	}
}

func (l *listener) hear(b []byte) {
	select {
	case l.news <- b:
	default:
		l.end()
	}
}

// who tells everybody who is there.
func (r *room) who() {
	type one struct {
		ID     string `json:"id"`
		Name   string `json:"name"`
		Me     bool   `json:"me,omitempty"`
		Device string `json:"device,omitempty"` // only for whoever it belongs to
		Color  int    `json:"color"`
	}
	for _, l := range r.all {
		list := make([]one, len(r.all))
		for i, x := range r.all {
			if list[i] = (one{ID: x.me, Name: x.name, Color: x.color}); x.person == l.person {
				list[i].Me, list[i].Device = true, x.device
			}
		}
		if b, err := json.Marshal(map[string]any{"who": list}); err == nil {
			l.hear(b)
		}
	}
}

// about says something to everybody who has a page open.
func (l *lives) about(key, p string, what any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if x, ok := l.open.Load(spotOf(key, p)); ok {
		x.(*room).tell(what, "")
	}
}

// moved follows pages to their new place, and gone is for what was thrown away, or went to where not everybody of them can go.
func (l *lives) moved(key, from, to string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, r := range l.rooms {
		if r.key == key && disk.Within(r.path, from) {
			l.open.Delete(spotOf(key, r.path))
			r.path = to + r.path[len(from):]
			l.open.Store(spotOf(key, r.path), r)
			r.tell(map[string]any{"moved": r.path}, "")
		}
	}
}
func (l *lives) gone(key, p, by string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for id, r := range l.rooms {
		if r.key == key && disk.Within(r.path, p) {
			r.tell(map[string]any{"gone": by}, "")
			for _, x := range r.all {
				x.end()
			}
			delete(l.rooms, id)
			l.open.Delete(spotOf(key, r.path))
		}
	}
}

// Hush hangs up on everybody. They come back when the server does.
func (a *App) Hush() {
	a.lives.mu.Lock()
	defer a.lives.mu.Unlock()
	a.lives.ended = true
	for _, r := range a.lives.rooms {
		for _, x := range r.all {
			x.end()
		}
	}
}

// changedOutside is called when there is something new about a file. If somebody has it open as a page, and what is in it isn't what was
// written down by them, they are told.
func (a *App) changedOutside(key, p string) {
	l := &a.lives
	x, _ := l.open.Load(spotOf(key, p))
	r, ok := x.(*room)
	if !ok || r.looks.Swap(true) {
		return
	}
	go func() {
		a.pageMu.Lock() // whoever writes just now is done after this
		defer a.pageMu.Unlock()
		r.looks.Store(false)
		l.mu.Lock()
		key, p := r.key, r.path
		l.mu.Unlock()
		s, err := a.disk.Space(key)
		if err != nil {
			return
		}
		text, _, err := a.readPage(s, p)
		if err != nil {
			return
		}
		var known string
		if a.db.QueryRow("SELECT rev FROM live WHERE id = ?", r.id).Scan(&known) != nil || known == rev(text) {
			return
		}
		l.mu.Lock()
		r.tell(map[string]any{"outside": rev(text)}, "")
		l.mu.Unlock()
	}()
}

// liveName is what somebody is called in a session: a word by chance, with something behind it that only the server can make. So nobody
// can take the steps of somebody else for theirs.
func (c *call) liveName() string {
	n := token()[:10]
	return n + c.liveSign(n)
}
func (c *call) liveSign(n string) string {
	m := hmac.New(sha256.New, c.a.secret)
	m.Write([]byte("live " + itoa(int(c.p.ID)) + " " + n))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))[:16]
}
func (c *call) liveIs(name string) bool {
	return len(name) == 26 && hmac.Equal([]byte(name[10:]), []byte(c.liveSign(name[:10])))
}

// session is a row of the table live.
type session struct {
	id, key, path         string
	v, saved, turn        int64 // turn: how often it was written down
	rev, text, fixes, sum string
}

const sessionRow = "SELECT id, space, path, v, saved, rev, text, fixes, sum, turn FROM live WHERE "

func (x *session) row() []any {
	return []any{&x.id, &x.key, &x.path, &x.v, &x.saved, &x.rev, &x.text, &x.fixes, &x.sum, &x.turn}
}

// liveOf finds the session somebody asks for, if they may see its page.
func (c *call) liveOf(id, me string) (x session, s *disk.Space, err error) {
	err = c.a.db.QueryRow(sessionRow+"id = ? AND space IN (?, ?)", id, c.p.Slug, c.a.shared(c.p)).Scan(x.row()...)
	if errors.Is(err, sql.ErrNoRows) || err == nil && (!c.reach(x.key, x.path) || !c.liveIs(me)) {
		return x, nil, no(410, "over")
	}
	if err == nil {
		s, err = c.a.disk.Space(x.key)
	}
	return
}

type batch struct {
	V     int64           `json:"v"` // the page has this version after them
	By    string          `json:"by"`
	Steps json.RawMessage `json:"steps"`
}

func (a *App) liveSteps(id string, after int64) ([]batch, error) {
	rows, err := a.db.Query("SELECT v, by, steps FROM live_steps WHERE live = ? AND v > ? ORDER BY v", id, after)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []batch{}
	for rows.Next() {
		var b batch
		var s []byte
		if err := rows.Scan(&b.V, &b.By, &s); err != nil {
			return nil, err
		}
		b.Steps = s
		out = append(out, b)
	}
	return out, rows.Err()
}

// liveJoin begins the session of a page, or tells how far it is.
func (c *call) liveJoin() error {
	var q struct{ Space, Path, Rev string }
	if err := c.read(&q); err != nil {
		return err
	}
	s, p, err := c.where(q.Space, q.Path)
	if err != nil {
		return err
	}
	c.a.pageMu.Lock()
	defer c.a.pageMu.Unlock()
	text, _, err := c.a.readPage(s, p)
	if err != nil {
		return err
	}
	c.a.lives.mu.Lock()
	defer c.a.lives.mu.Unlock()
	is, now := rev(text), c.a.now().Unix()
	var x session
	err = c.a.db.QueryRow(sessionRow+"space = ? AND path = ?", s.Key, p).Scan(x.row()...)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if fresh := err != nil; fresh || x.rev != is && x.v == x.saved && c.a.lives.rooms[x.id] == nil { // nobody is there, and it is another page by now
		if !fresh {
			if _, err := c.a.db.Exec("DELETE FROM live WHERE id = ?", x.id); err != nil {
				return err
			}
		}
		x = session{id: token()[:22], key: s.Key, path: p, rev: is, text: text, fixes: "[]"}
		if _, err := c.a.db.Exec("INSERT INTO live (id, space, path, rev, text, seen) VALUES (?, ?, ?, ?, ?, ?)", x.id, x.key, x.path, x.rev, x.text, now); err != nil {
			return err
		}
	} else if _, err := c.a.db.Exec("UPDATE live SET seen = ? WHERE id = ?", now, x.id); err != nil {
		return err
	}
	list, err := c.a.liveSteps(x.id, x.saved)
	if err != nil {
		return err
	}
	out := map[string]any{"id": x.id, "me": c.liveName(), "v": x.v, "saved": x.saved, "turn": x.turn, "rev": x.rev, "fixes": json.RawMessage(x.fixes), "sum": x.sum, "steps": list}
	if x.rev != q.Rev {
		out["text"] = x.text
	}
	if x.rev != is {
		out["outside"] = is
	}
	return c.json(out)
}

// liveEvents says what happens, as long as somebody listens.
func (c *call) liveEvents() error {
	me := c.query("me")
	v, err := strconv.ParseInt(c.query("v"), 10, 64)
	if err != nil {
		return no(400, "question")
	}
	x, _, err := c.liveOf(c.r.PathValue("id"), me)
	if err != nil {
		return err
	}
	l, mine := &c.a.lives, &listener{me: me, name: c.p.Name, device: device(c.r.UserAgent()), person: c.p.ID, news: make(chan []byte, liveQueue), over: make(chan struct{})}
	err = func() error {
		l.mu.Lock()
		defer l.mu.Unlock()
		if l.ended {
			return no(503, "trouble")
		}
		r, all, own := l.rooms[x.id], 0, 0
		for _, o := range l.rooms {
			for _, y := range o.all {
				if all++; y.person == c.p.ID {
					own++
				}
			}
		}
		if all >= liveOfAll || own >= liveOfOne || r != nil && len(r.all) >= liveOnPage {
			return no(429, "wait")
		}
		// what happened since: again from the database, now that nothing can come in between
		var is, oldest, saved, turn int64
		var rev string
		if err := c.a.db.QueryRow("SELECT v, path, saved, turn, rev, coalesce((SELECT min(s.v - s.n) FROM live_steps s WHERE s.live = live.id), v) FROM live WHERE id = ?", x.id).Scan(&is, &x.path, &saved, &turn, &rev, &oldest); errors.Is(err, sql.ErrNoRows) || err == nil && (v > is || v < oldest) {
			return no(410, "over")
		} else if err != nil {
			return err
		}
		list, err := c.a.liveSteps(x.id, v)
		if err != nil {
			return err
		}
		if r == nil {
			r = &room{id: x.id, key: x.key, path: x.path}
			l.rooms[x.id] = r
			l.open.Store(spotOf(r.key, r.path), r)
		}
		used := map[int]bool{}
		for i, y := range r.all { // the same one again: the line broke, and that isn't known here yet
			if y.me == me {
				y.end()
				mine.color = y.color
				r.all = append(r.all[:i:i], r.all[i+1:]...)
				break
			}
			used[y.color] = true
		}
		for used[mine.color] {
			mine.color++
		}
		b, err := json.Marshal(map[string]any{"since": list, "saved": saved, "turn": turn, "rev": rev}) // it may have been written down while they were away
		if err != nil {
			return err
		}
		mine.hear(b)
		r.all = append(r.all, mine)
		r.who()
		return nil
	}()
	if err != nil {
		return err
	}
	defer c.a.liveLeft(x.id, mine)
	c.a.changedOutside(x.key, x.path) // it may have been changed while nobody listened

	c.done = true
	h := c.w.Header()
	h.Set("Content-Type", "text/event-stream; charset=utf-8")
	h.Set("X-Accel-Buffering", "no") // for nginx in between
	line := http.NewResponseController(c.w)
	defer line.SetWriteDeadline(time.Time{})
	send := func(b []byte) bool {
		line.SetWriteDeadline(time.Now().Add(20 * time.Second))
		_, err := c.w.Write(b)
		return err == nil && line.Flush() == nil
	}
	tick := time.NewTicker(liveTold)
	defer tick.Stop()
	for {
		select {
		case b := <-mine.news:
			if !send(append(append([]byte("data: "), b...), "\n\n"...)) {
				return nil
			}
		case <-tick.C:
			now := &call{a: c.a, w: c.w, r: c.r, ip: c.ip} // are they still who they were, and may they still see it?
			if now.whoAsks(false) != nil || now.p == nil || now.p.ID != c.p.ID {
				return nil
			}
			if _, _, err := now.liveOf(x.id, me); err != nil || !send([]byte(":\n\n")) {
				return nil
			}
		case <-mine.over:
			for { // what was said before
				select {
				case b := <-mine.news:
					if !send(append(append([]byte("data: "), b...), "\n\n"...)) {
						return nil
					}
					continue
				default:
				}
				return nil
			}
		case <-c.r.Context().Done():
			return nil
		}
	}
}

// liveLeft is when somebody has gone.
func (a *App) liveLeft(id string, who *listener) {
	who.end()
	a.lives.mu.Lock()
	defer a.lives.mu.Unlock()
	r := a.lives.rooms[id]
	if r == nil {
		return
	}
	for i, x := range r.all {
		if x == who {
			r.all = append(r.all[:i:i], r.all[i+1:]...)
			if len(r.all) == 0 {
				delete(a.lives.rooms, id)
				a.lives.open.Delete(spotOf(r.key, r.path))
				a.db.Exec("UPDATE live SET seen = ? WHERE id = ?", a.now().Unix(), id)
			} else {
				r.who()
			}
			return
		}
	}
}

// spots is where somebody is on the page: the two ends of what is selected.
type spots []int64

func (s spots) check() error {
	if len(s) != 0 && len(s) != 2 {
		return no(400, "question")
	}
	for _, x := range s {
		if x < 0 || x > 1<<30 {
			return no(400, "question")
		}
	}
	return nil
}

// liveAdd puts steps behind the ones that are there, if whoever has made them knows all of these. lives.mu is held.
func (c *call) liveAdd(id, me string, v int64, steps []json.RawMessage, at spots) (int64, error) {
	if len(steps) > liveBatch {
		return 0, no(413, "big")
	}
	for _, s := range steps {
		if !bytes.HasPrefix(s, []byte("{")) {
			return 0, no(400, "question")
		}
	}
	tx, err := c.a.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var is, saved int64
	if err := tx.QueryRow("SELECT v, saved FROM live WHERE id = ?", id).Scan(&is, &saved); errors.Is(err, sql.ErrNoRows) {
		return 0, no(410, "over")
	} else if err != nil {
		return 0, err
	}
	if v != is {
		return 0, no(409, "behind")
	}
	if len(steps) == 0 {
		return is, nil
	}
	if is -= saved; is+int64(len(steps)) > liveAhead {
		return 0, no(413, "big")
	}
	list, err := json.Marshal(steps)
	if err != nil {
		return 0, err
	}
	v += int64(len(steps))
	if _, err := tx.Exec("INSERT INTO live_steps (live, v, n, by, steps) VALUES (?, ?, ?, ?, ?)", id, v, len(steps), me, list); err != nil {
		return 0, err
	}
	if _, err := tx.Exec("UPDATE live SET v = ? WHERE id = ?", v, id); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	if r := c.a.lives.rooms[id]; r != nil {
		what := map[string]any{"since": []batch{{v, me, list}}}
		if len(at) > 0 {
			what["at"], what["by"], what["v"] = at, me, v
		}
		r.tell(what, "")
	}
	return v, nil
}

// liveDo is what somebody does on the page, or only where their cursor is.
func (c *call) liveDo() error {
	var q struct {
		Me    string
		V     int64
		Steps []json.RawMessage
		At    spots
	}
	if err := c.read(&q); err != nil {
		return err
	}
	if err := q.At.check(); err != nil {
		return err
	}
	x, _, err := c.liveOf(c.r.PathValue("id"), q.Me)
	if err != nil {
		return err
	}
	c.a.lives.mu.Lock()
	defer c.a.lives.mu.Unlock()
	if len(q.Steps) == 0 {
		if r := c.a.lives.rooms[x.id]; r != nil && len(q.At) > 0 {
			r.tell(map[string]any{"at": q.At, "by": q.Me, "v": q.V}, q.Me)
		}
		return nil
	}
	v, err := c.liveAdd(x.id, q.Me, q.V, q.Steps, q.At)
	return c.sayIf(err, map[string]any{"v": v})
}

// liveSave writes the page down as all of them have it, with the last steps of whoever does it.
func (c *call) liveSave() error {
	var q struct {
		Me    string
		V     int64
		Steps []json.RawMessage
		Text  string
		Base  string          // what is in the file, as far as they know
		Fixes json.RawMessage // steps from what one reads in the text to the page as they have it: a blank at the end of a line isn't in it
		Sum   string          // a number for that page, to see whether somebody else comes to the same one
		Has   string          // and one for the text
	}
	if err := c.read(&q); err != nil {
		return err
	}
	if len(q.Text) > pageMax {
		return no(413, "big")
	}
	if len(q.Fixes) == 0 {
		q.Fixes = json.RawMessage("[]")
	}
	if !bytes.HasPrefix(q.Fixes, []byte("[")) || len(q.Sum) > 40 || len(q.Has) > 40 {
		return no(400, "question")
	}
	c.a.pageMu.Lock()
	defer c.a.pageMu.Unlock()
	x, s, err := c.liveOf(c.r.PathValue("id"), q.Me)
	if err != nil {
		return err
	}
	was, e, err := c.a.readPage(s, x.path)
	if errors.Is(err, fs.ErrNotExist) {
		if _, no := s.Stat(disk.Dir(x.path)); no == nil { // something else has deleted it, and not the whole disk is away
			c.a.lives.gone(s.Key, x.path, "")
		}
	}
	if err != nil {
		return err
	}
	if is := rev(was); is != q.Base {
		if is == x.rev {
			return no(409, "behind")
		}
		return no(409, "changed")
	}
	// first the steps, so that nobody can come in between them and the text
	c.a.lives.mu.Lock()
	v, err := c.liveAdd(x.id, q.Me, q.V, q.Steps, nil)
	c.a.lives.mu.Unlock()
	if err != nil {
		return err
	}
	at := e.Time.Unix()
	if was != q.Text {
		c.together = x.saved > 0 // who writes first begins a version, as always; the others go on with it
		if at, err = c.pagePut(s, x.path, e, q.Text, false, 0); err != nil {
			return err
		}
	}
	is := rev(q.Text)
	c.a.lives.mu.Lock()
	defer c.a.lives.mu.Unlock()
	if _, err := c.a.db.Exec("UPDATE live SET saved = ?, turn = ?, rev = ?, text = ?, fixes = ?, sum = ?, seen = ? WHERE id = ?", v, x.turn+1, is, q.Text, string(q.Fixes), q.Sum, c.a.now().Unix(), x.id); err != nil {
		return err
	}
	if _, err := c.a.db.Exec("DELETE FROM live_steps WHERE live = ? AND v <= ?", x.id, v-liveKept); err != nil {
		return err
	}
	said := map[string]any{"saved": v, "turn": x.turn + 1, "rev": is, "time": at, "by": q.Me, "has": q.Has}
	if r := c.a.lives.rooms[x.id]; r != nil {
		r.tell(said, q.Me)
	}
	return c.json(said)
}

// liveEnds forgets the sessions of pages nobody has open any more.
func (a *App) liveEnds() error {
	now := a.now()
	rows, err := a.db.Query("SELECT id, space, path FROM live WHERE seen < iif(v = saved, ?, ?)", now.Add(-liveFor).Unix(), now.Add(-liveUnsaved).Unix())
	if err != nil {
		return err
	}
	var list []string
	for rows.Next() {
		var id, key, p string
		if err := rows.Scan(&id, &key, &p); err == nil {
			list = append(list, id)
		}
	}
	rows.Close()
	a.lives.mu.Lock()
	defer a.lives.mu.Unlock()
	for _, id := range list {
		if a.lives.rooms[id] == nil {
			if _, err := a.db.Exec("DELETE FROM live WHERE id = ?", id); err != nil {
				return err
			}
		}
	}
	return nil
}
