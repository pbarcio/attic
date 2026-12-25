package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"time"
)

// Notifications go to ntfy, for people who have entered a topic there. The address of ntfy is a setting of the server and the
// topic is only a word: nobody can make Attic send something to an address they like.

var topicShape = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

type news struct {
	Topic   string `json:"topic"`
	Title   string `json:"title"`
	Message string `json:"message"`
	Click   string `json:"click,omitempty"`
}

var ntfyClient = &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func (a *App) send(n news) error {
	b, _ := json.Marshal(n)
	r, err := ntfyClient.Post(a.cfg.Ntfy, "application/json", bytes.NewReader(b))
	if err != nil {
		return err
	}
	r.Body.Close()
	if r.StatusCode != 200 {
		return fmt.Errorf("ntfy said %d", r.StatusCode)
	}
	return nil
}

// tell says something to somebody, if they want to hear it. Nobody waits for it.
func (a *App) tell(person int64, title, message, click string) {
	var topic string
	if a.db.QueryRow("SELECT ntfy FROM people WHERE id = ?", person).Scan(&topic); topic == "" {
		return
	}
	go func() {
		if err := a.send(news{topic, title, message, click}); err != nil {
			a.log.Printf("a notification didn't get out: %v", err)
		}
	}()
}

// tellFiles waits until nothing has come for a minute: fifty photos are one piece of news.
func (a *App) tellFiles(h *share) {
	a.newsMu.Lock()
	defer a.newsMu.Unlock()
	if w := a.newsOf[h.id]; w != nil {
		w.n++
		w.t.Reset(a.quiet)
		return
	}
	w := &waiting{n: 1}
	w.t = time.AfterFunc(a.quiet, func() {
		a.newsMu.Lock()
		n := w.n
		delete(a.newsOf, h.id)
		a.newsMu.Unlock()
		files := "1 file has"
		if n > 1 {
			files = fmt.Sprintf("%d files have", n)
		}
		a.tell(h.p.ID, "Files for “"+h.title+"”", files+" arrived.", a.cfg.Public.String()+"/#/shares")
	})
	a.newsOf[h.id] = w
}

type waiting struct {
	n int
	t *time.Timer
}

func (c *call) notifyChange() error {
	var q struct{ Topic string }
	if err := c.read(&q); err != nil {
		return err
	}
	if q.Topic != "" && !topicShape.MatchString(q.Topic) {
		return no(400, "topic")
	}
	if q.Topic != "" {
		if err := c.a.send(news{q.Topic, "Attic", "This is where your notifications will come.", c.a.cfg.Public.String()}); err != nil {
			c.a.log.Printf("a test notification didn't get out: %v", err)
			return no(502, "ntfy")
		}
	}
	_, err := c.a.db.Exec("UPDATE people SET ntfy = ? WHERE id = ?", q.Topic, c.p.ID)
	return err
}
