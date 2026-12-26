package app

import (
	"database/sql"
	"errors"
	"io/fs"
	"net/url"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/pbarcio/attic/internal/disk"
	"github.com/pbarcio/attic/internal/page"
)

// What is to do: the items of all checklists in one place. They stay in their pages; here is only a list of them, made anew
// whenever a page is read.

const (
	todoPage  = Documents + "/To do.md"
	templates = Documents + "/Templates"
	tasksMost = 2000
)

func tasksIn(tx *sql.Tx, id int64, text string) error {
	if _, err := tx.Exec("DELETE FROM page_tasks WHERE page = ?", id); err != nil {
		return err
	}
	for n, t := range page.Tasks(text) {
		if n >= 5000 {
			break
		}
		if t.Text == "" {
			continue // an empty box
		}
		if _, err := tx.Exec("INSERT INTO page_tasks (page, n, text, under, due, done) VALUES (?, ?, ?, ?, ?, ?)", id, n, t.Text, t.Under, t.Due, t.Done); err != nil {
			return err
		}
	}
	return nil
}

// tasks are the ones that aren't done: first those with a date, and then page by page, the latest first.
func (c *call) tasks() error {
	before := c.query("before")
	if before != "" {
		if _, err := time.Parse("2006-01-02", before); err != nil {
			return no(400, "question")
		}
	}
	mine, whose := c.sees("p", true) // what somebody can't tick isn't for them to do
	from := " FROM page_tasks t JOIN pages p ON p.id = t.page WHERE " + mine + " AND p.path LIKE '" + Documents + "/%' AND p.path NOT LIKE '" + templates + "/%'"
	q, args := "SELECT p.space, p.path, p.icon, t.n, t.text, t.under, t.due"+from+" AND t.done = 0", slices.Clone(whose)
	if before != "" {
		q, args = q+" AND t.due <> '' AND t.due < ?", append(args, before)
	}
	rows, err := c.a.db.Query(q+" ORDER BY t.due = '', t.due, p.mtime DESC, p.space, p.path, t.n LIMIT ?", append(args, tasksMost+1)...)
	if err != nil {
		return err
	}
	defer rows.Close()
	type one struct {
		Space string `json:"space"`
		Path  string `json:"path"`
		Icon  string `json:"icon,omitempty"`
		N     int    `json:"n"`
		Text  string `json:"text"`
		Under string `json:"under,omitempty"`
		Due   string `json:"due,omitempty"`
	}
	out := []one{}
	for rows.Next() {
		var o one
		if err := rows.Scan(&o.Space, &o.Path, &o.Icon, &o.N, &o.Text, &o.Under, &o.Due); err != nil {
			return err
		}
		o.Space, o.Path = c.named(o.Space, o.Path)
		out = append(out, o)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows.Close()
	said := map[string]any{"items": out[:min(len(out), tasksMost)]}
	if len(out) > tasksMost {
		said["more"] = true
	}
	if before != "" {
		return c.json(said)
	}
	// how far each of these pages is
	type sum struct {
		Space string `json:"space"`
		Path  string `json:"path"`
		Icon  string `json:"icon,omitempty"`
		Time  int64  `json:"time"`
		Open  int    `json:"open"`
		All   int    `json:"all"`
	}
	sums := []sum{}
	rows, err = c.a.db.Query("SELECT p.space, p.path, p.icon, p.mtime, sum(t.done = 0), count(*)"+from+" GROUP BY p.id HAVING sum(t.done = 0) > 0 ORDER BY p.mtime DESC, p.space, p.path LIMIT ?", append(slices.Clone(whose), tasksMost)...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var o sum
		if err := rows.Scan(&o.Space, &o.Path, &o.Icon, &o.Time, &o.Open, &o.All); err != nil {
			return err
		}
		o.Space, o.Path = c.named(o.Space, o.Path)
		sums = append(sums, o)
	}
	said["pages"] = sums
	return c.sayIf(rows.Err(), said)
}

// taskTick changes one box in its page, as if somebody had pressed it there.
func (c *call) taskTick() error {
	var q struct {
		Space, Path, Text string
		N                 *int // which one of the page; it helps if two say the same
		Done              bool
	}
	if err := c.read(&q); err != nil {
		return err
	}
	s, p, err := c.where(q.Space, q.Path)
	if err != nil {
		return err
	}
	if q.Text == "" {
		return no(400, "question")
	}
	n := -1
	if q.N != nil {
		n = *q.N
	}
	c.a.pageMu.Lock()
	defer c.a.pageMu.Unlock()
	was, e, err := c.a.readPage(s, p)
	if err != nil {
		return err
	}
	now, n, ok := page.Tick(was, n, q.Text, q.Done)
	if !ok {
		return no(409, "taskgone")
	}
	if now != was {
		if _, err := c.pagePut(s, p, e, now, false, 0); err != nil {
			return err
		}
	}
	return c.json(map[string]any{"n": n, "rev": rev(now)})
}

// taskNew writes something down on a page, or on "To do" if nothing is said, which is made if it isn't there.
func (c *call) taskNew() error {
	var q struct{ Space, Path, Text, Due string }
	if err := c.read(&q); err != nil {
		return err
	}
	if q.Path == "" {
		q.Path = todoPage
	}
	s, p, err := c.where(q.Space, q.Path)
	if err != nil {
		return err
	}
	says := strings.Join(strings.Fields(q.Text), " ")
	if q.Due != "" {
		if _, err := time.Parse("2006-01-02", q.Due); err != nil {
			return no(400, "question")
		}
		says += " " + q.Due
	}
	if says == q.Due || says == " "+q.Due {
		return no(400, "question")
	} else if len(says) > 2000 {
		return no(400, "long")
	} else if !page.Is(p) {
		return no(400, "nopage")
	}
	c.a.pageMu.Lock()
	defer c.a.pageMu.Unlock()
	was, e, err := c.a.readPage(s, p)
	fresh := errors.Is(err, fs.ErrNotExist) && p == todoPage
	if err != nil && !fresh {
		return err
	}
	now := page.AddTask(was, says)
	if fresh {
		if err := c.a.room(c.p, s, int64(len(now))); err != nil {
			return err
		}
		if _, _, err := s.Write(disk.Dir(p), path.Base(p), []byte(now), disk.Ask, time.Time{}); err != nil {
			return err
		}
		if err := c.a.placed(s, p); err != nil {
			return err
		}
		if err := c.pageSaved(s, p, now, true); err != nil {
			return err
		}
		c.note("page", s.Key, p, "")
	} else if _, err := c.pagePut(s, p, e, now, false, 0); err != nil {
		return err
	}
	return c.json(map[string]any{"path": c.as(q.Space, p), "n": len(page.Tasks(now)) - 1, "rev": rev(now)})
}

// ---- for assistants

func toolTasks(c *call, in toolIn) (any, error) {
	q := url.Values{}
	if in.Until != "" {
		day, err := time.Parse("2006-01-02", in.Until)
		if err != nil {
			return "The day has to look like 2027-03-01.", errTold
		}
		q.Set("before", day.AddDate(0, 0, 1).Format("2006-01-02"))
	}
	var l struct {
		Items []struct{ Space, Path, Text, Under, Due string }
		More  bool
	}
	if err := c.askJSON("GET", "/api/tasks", q, nil, &l); err != nil {
		return nil, err
	}
	if len(l.Items) == 0 {
		return "Nothing is to do.", nil
	}
	var b strings.Builder
	last := ""
	for _, t := range l.Items {
		if at := t.Space + ": " + t.Path; at != last {
			b.WriteString(at + "\n")
			last = at
		}
		b.WriteString("- " + t.Text)
		if t.Under != "" {
			b.WriteString("  (under " + t.Under + ")")
		}
		b.WriteString("\n")
	}
	if l.More {
		b.WriteString("… and more\n")
	}
	return b.String(), nil
}

func toolTick(c *call, in toolIn) (any, error) {
	if err := c.askJSON("PUT", "/api/tasks", nil, map[string]any{"space": in.Space, "path": in.Path, "text": in.Text, "done": in.Done}, nil); err != nil {
		return nil, err
	}
	if in.Done {
		return "It is done.", nil
	}
	return "It isn't done any more.", nil
}

func toolNewTask(c *call, in toolIn) (any, error) {
	if in.Space == "" {
		in.Space = "mine"
	}
	var made struct{ Path string }
	if err := c.askJSON("POST", "/api/tasks", nil, map[string]any{"space": in.Space, "path": in.Path, "text": in.Text, "due": in.Due}, &made); err != nil {
		return nil, err
	}
	return "Written down on " + in.Space + ": " + made.Path, nil
}
