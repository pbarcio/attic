package backup

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	mrand "math/rand/v2"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Some places don't give out a key: Google Drive, Dropbox and OneDrive ask their owner whether Attic may come in (OAuth 2). Whoever runs an
// Attic registers it there as an app of their own, once. After the owner has said yes, Attic has a grant that it can go on with for ever, or
// until somebody takes it back.

// Grant is what a drive has given us.
type Grant struct {
	Kind    string // google, dropbox or onedrive
	Client  string // the id of the app somebody has registered there
	Secret  string // Google wants one, although it says itself that it can't be secret in an app
	Refresh string // what the owner has said yes to
	At      string // OneDrive: which of its two doors, common or consumers
}

var (
	ErrSignin = errors.New("the drive doesn't let Attic in any more")
	ErrRefuse = errors.New("somebody has said no")
	ErrClient = errors.New("the drive doesn't know the app, or its secret is wrong")
	ErrPublic = errors.New("the app isn't allowed to sign in this way")
	ErrOff    = errors.New("the interface of the drive isn't turned on for the app")
	ErrScope  = errors.New("the app may not write there")
	ErrFull   = errors.New("the drive is full")
	ErrLate   = errors.New("nobody has said yes in time")
	ErrCode   = errors.New("the drive doesn't know that code")
)

type door struct{ ask, token, scope string }

func doorOf(kind, at string) (door, bool) {
	switch kind {
	case "google": // only what Attic has made there itself: it can't see any other file
		return door{"https://oauth2.googleapis.com/device/code", "https://oauth2.googleapis.com/token", "https://www.googleapis.com/auth/drive.file"}, true
	case "dropbox": // what it may do is chosen when the app is registered: a folder of its own
		return door{"https://www.dropbox.com/oauth2/authorize", "https://api.dropboxapi.com/oauth2/token", ""}, true
	case "onedrive": // a folder of its own, too
		if at != "consumers" {
			at = "common"
		}
		return door{"https://login.microsoftonline.com/" + at + "/oauth2/v2.0/devicecode", "https://login.microsoftonline.com/" + at + "/oauth2/v2.0/token", "Files.ReadWrite.AppFolder offline_access"}, true
	}
	return door{}, false
}

// Through is how it goes out. Only tests put something else here.
var Through http.RoundTripper

func client() *http.Client {
	c := &http.Client{Timeout: 15 * time.Minute, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if r.URL.Scheme != "https" || len(via) > 5 || via[0].Method != "GET" {
			return http.ErrUseLastResponse
		}
		return nil
	}}
	if c.Transport = Through; Through == nil {
		tr := http.DefaultTransport.(*http.Transport).Clone()
		tr.ResponseHeaderTimeout, tr.MaxIdleConnsPerHost = 2*time.Minute, atOnce
		c.Transport = tr
	}
	return c
}

type said struct {
	Access  string `json:"access_token"`
	Refresh string `json:"refresh_token"`
	Lasts   int64  `json:"expires_in"`

	Device  string `json:"device_code"`
	Code    string `json:"user_code"`
	URL     string `json:"verification_url"` // Google
	URI     string `json:"verification_uri"` // Microsoft, and the standard
	Every   int64  `json:"interval"`
	Error   string `json:"error"`
	Because string `json:"error_description"`
}

// tell asks one of the doors. What it says in the end about a mistake is one of the errors above, if it is known.
func tell(ctx context.Context, c *http.Client, at string, q url.Values) (s said, err error) {
	ctx, stop := context.WithTimeout(ctx, time.Minute)
	defer stop()
	r, err := http.NewRequestWithContext(ctx, "POST", at, strings.NewReader(q.Encode()))
	if err != nil {
		return s, err
	}
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("Accept", "application/json")
	res, err := c.Do(r)
	if err != nil {
		return s, err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return s, err
	}
	if json.Unmarshal(b, &s) != nil && res.StatusCode < 300 {
		return s, fmt.Errorf("%s: that isn't an answer", r.URL.Host)
	}
	if res.StatusCode < 300 && s.Error == "" {
		return s, nil
	}
	why := fmt.Errorf("%s: %d %s: %.300s", r.URL.Host, res.StatusCode, s.Error, s.Because)
	switch {
	case s.Error == "invalid_grant":
		return s, Final{errors.Join(ErrSignin, why)}
	case strings.Contains(s.Because, "AADSTS7000218"): // it wants a secret: "Allow public client flows" is off
		return s, Final{errors.Join(ErrPublic, why)}
	case s.Error == "invalid_client", s.Error == "unauthorized_client", s.Error == "deleted_client", strings.Contains(s.Because, "client_id"), strings.Contains(s.Because, "AADSTS700016"):
		return s, Final{errors.Join(ErrClient, why)}
	case s.Error == "invalid_scope":
		return s, Final{errors.Join(ErrScope, why)}
	case res.StatusCode >= 400 && res.StatusCode < 500 && res.StatusCode != 408 && res.StatusCode != 429:
		return s, Final{why}
	}
	return s, why
}

// Asking is the question to the owner of a drive, as long as it is open.
type Asking struct {
	URL   string // where to say yes
	Code  string // what to type in there; without it, one is shown there that has to be brought here
	Until time.Time

	g      Grant
	device string // the question, or the proof that it was us who asked
	c      *http.Client
	mu     sync.Mutex
	every  time.Duration
	last   time.Time
	done   bool
}

// Ask begins to ask.
func Ask(ctx context.Context, kind, app, secret string) (*Asking, error) {
	a := &Asking{g: Grant{Kind: kind, Client: app, Secret: secret}, c: client(), Until: time.Now().Add(15 * time.Minute)}
	d, ok := doorOf(kind, "")
	if !ok {
		return nil, Final{errors.New("there is no such drive")}
	}
	if kind == "dropbox" { // it shows a code of its own. The proof goes along later, so that nobody else can do anything with that code
		b := make([]byte, 48)
		rand.Read(b)
		a.device = base64.RawURLEncoding.EncodeToString(b)
		sum := sha256.Sum256([]byte(a.device))
		a.URL = d.ask + "?" + url.Values{"client_id": {app}, "response_type": {"code"}, "token_access_type": {"offline"}, "code_challenge_method": {"S256"}, "code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])}}.Encode()
		return a, nil
	}
	s, err := tell(ctx, a.c, d.ask, url.Values{"client_id": {app}, "scope": {d.scope}})
	if err != nil && kind == "onedrive" && errors.As(err, new(Final)) { // an app only for personal accounts has a door of its own
		a.g.At = "consumers"
		d, _ = doorOf(kind, a.g.At)
		if s2, err2 := tell(ctx, a.c, d.ask, url.Values{"client_id": {app}, "scope": {d.scope}}); err2 == nil {
			s, err = s2, nil
		}
	}
	if err != nil {
		return nil, err
	}
	if a.URL = s.URL; a.URL == "" {
		a.URL = s.URI
	}
	if u, err := url.Parse(a.URL); err != nil || u.Scheme != "https" || s.Device == "" || s.Code == "" {
		return nil, Final{errors.New("the drive didn't say where to go")}
	}
	a.device, a.Code, a.every = s.Device, s.Code, time.Duration(max(s.Every, 1))*time.Second
	if s.Lasts > 0 {
		a.Until = time.Now().Add(time.Duration(min(s.Lasts, 3600)) * time.Second)
	}
	return a, nil
}

// Done looks whether somebody has said yes. false: not yet. code: what the drive has shown them, if it does that.
func (a *Asking) Done(ctx context.Context, code string) (Grant, bool, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.done {
		return a.g, true, nil
	}
	if time.Now().After(a.Until) {
		return a.g, false, Final{ErrLate}
	}
	d, _ := doorOf(a.g.Kind, a.g.At)
	q := url.Values{"client_id": {a.g.Client}}
	if a.g.Secret != "" {
		q.Set("client_secret", a.g.Secret)
	}
	if a.Code == "" {
		if code = strings.TrimSpace(code); code == "" {
			return a.g, false, nil
		}
		q.Set("grant_type", "authorization_code")
		q.Set("code", code)
		q.Set("code_verifier", a.device)
	} else {
		if time.Since(a.last) < a.every { // they say how often they want to be asked
			return a.g, false, nil
		}
		a.last = time.Now()
		q.Set("grant_type", "urn:ietf:params:oauth:grant-type:device_code")
		q.Set("device_code", a.device)
	}
	s, err := tell(ctx, a.c, d.token, q)
	switch s.Error {
	case "authorization_pending":
		return a.g, false, nil
	case "slow_down":
		a.every += 5 * time.Second
		return a.g, false, nil
	case "access_denied", "authorization_declined":
		return a.g, false, Final{ErrRefuse}
	case "expired_token", "code_expired", "bad_verification_code":
		return a.g, false, Final{ErrLate}
	}
	if errors.Is(err, ErrSignin) { // the question itself isn't good any more
		if err = errors.Join(ErrLate, err); a.Code == "" {
			err = errors.Join(ErrCode, err)
		}
		return a.g, false, Final{err}
	} else if err != nil {
		return a.g, false, err
	}
	if s.Refresh == "" {
		return a.g, false, Final{errors.New("the drive didn't give anything that lasts")}
	}
	a.g.Refresh, a.done = s.Refresh, true
	return a.g, true, nil
}

// line asks a drive for things, with a grant.
type line struct {
	c    *http.Client
	g    Grant
	keep func(refresh string) // some give a new one now and then, and the old one ends some day

	mu     sync.Mutex
	access string
	until  time.Time

	// judge says what an answer means that isn't good: what is wrong, and whether it is worth waiting a little
	judge func(status int, body []byte) (err error, wait bool)
}

func newLine(g Grant, keep func(string)) (*line, error) {
	if g.Client == "" || g.Refresh == "" {
		return nil, Final{ErrSignin}
	}
	return &line{c: client(), g: g, keep: keep}, nil
}

// token is what a question is asked with. It lasts an hour or so; bad is one that wasn't taken.
func (l *line) token(ctx context.Context, bad string) (string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.access != "" && l.access != bad && time.Now().Before(l.until) {
		return l.access, nil
	}
	d, _ := doorOf(l.g.Kind, l.g.At)
	q := url.Values{"grant_type": {"refresh_token"}, "refresh_token": {l.g.Refresh}, "client_id": {l.g.Client}}
	if l.g.Secret != "" {
		q.Set("client_secret", l.g.Secret)
	}
	if l.g.Kind == "onedrive" {
		q.Set("scope", d.scope)
	}
	s, err := tell(ctx, l.c, d.token, q)
	if err != nil {
		return "", err
	}
	if s.Access == "" {
		return "", errors.New("the drive gave no token")
	}
	l.access, l.until = s.Access, time.Now().Add(time.Duration(max(s.Lasts, 120))*time.Second-time.Minute)
	if s.Refresh != "" && s.Refresh != l.g.Refresh {
		l.g.Refresh = s.Refresh
		if l.keep != nil {
			l.keep(s.Refresh)
		}
	}
	return l.access, nil
}

// pause is the shortest wait when a drive says that it is too much; it doubles each time. Tests make it short.
var pause = time.Second

const patience = 7 // so often

func (l *line) ask(ctx context.Context, method, at string, heads map[string]string, body []byte) (*http.Response, error) {
	bad, ended := "", 0
	for n := 0; ; n++ {
		token, err := l.token(ctx, bad)
		if err != nil {
			return nil, err
		}
		var in io.Reader
		if body != nil {
			in = bytes.NewReader(body)
		}
		r, err := http.NewRequestWithContext(ctx, method, at, in)
		if err != nil {
			return nil, err
		}
		for k, v := range heads {
			r.Header.Set(k, v)
		}
		r.Header.Set("Authorization", "Bearer "+token)
		res, err := l.c.Do(r)
		if err != nil {
			return nil, err
		}
		if res.StatusCode < 300 {
			return res, nil
		}
		some, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
		res.Body.Close()
		wrong, wait := l.judge(res.StatusCode, some)
		if wrong == nil {
			wrong = fmt.Errorf("%s: %d %.300s", r.URL.Host, res.StatusCode, some)
			switch {
			case res.StatusCode == 404:
				wrong = fmt.Errorf("%w: %w", fs.ErrNotExist, wrong)
			case res.StatusCode >= 300 && res.StatusCode < 500 && res.StatusCode != 401 && res.StatusCode != 408 && res.StatusCode != 429:
				wrong = Final{wrong}
			}
		}
		if res.StatusCode == 401 && !errors.As(wrong, new(Final)) { // it ended early
			if ended++; ended < 4 {
				bad = token
				continue
			}
			return nil, Final{errors.Join(ErrSignin, wrong)}
		}
		if !(wait || res.StatusCode == 429 || res.StatusCode == 503) || n >= patience {
			return nil, wrong
		}
		d := pause<<min(n, 6) + time.Duration(mrand.Int64N(int64(pause)))
		if s, err := strconv.Atoi(res.Header.Get("Retry-After")); err == nil && s > 0 {
			d = max(d, time.Duration(min(s, 300))*time.Second)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(d):
		}
	}
}

// json asks, and reads what comes into out, if there is one.
func (l *line) json(ctx context.Context, method, at string, in, out any) error {
	var body []byte
	heads := map[string]string{}
	if in != nil {
		var err error
		if body, err = json.Marshal(in); err != nil {
			return err
		}
		heads["Content-Type"] = "application/json"
	}
	res, err := l.ask(ctx, method, at, heads, body)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if out == nil {
		return nil
	}
	return json.NewDecoder(io.LimitReader(res.Body, largest)).Decode(out)
}

func whole(res *http.Response, err error) ([]byte, error) {
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	return io.ReadAll(io.LimitReader(res.Body, largest))
}

func nothing(res *http.Response, err error) error {
	if err == nil {
		res.Body.Close()
	}
	return err
}

// Drive is one of the three. dir: a folder in it; at: what Where said of it, if it is known already.
func Drive(g Grant, dir, at string, keep func(refresh string)) (Place, error) {
	l, err := newLine(g, keep)
	if err != nil {
		return nil, err
	}
	switch g.Kind {
	case "google":
		return newGoogle(l, dir, at), nil
	case "dropbox":
		return newDropbox(l, dir), nil
	case "onedrive":
		return newOneDrive(l, dir), nil
	}
	return nil, Final{errors.New("there is no such drive")}
}

// Where is how a place calls its folder itself, if that isn't its name: so it is still found when somebody gives it another one.
func Where(p Place) string {
	if g, ok := p.(*google); ok {
		return g.top()
	}
	return ""
}

// Whose says who the drive belongs to, as far as it wants to tell.
func Whose(ctx context.Context, p Place) string {
	w, ok := p.(interface{ whose(context.Context) string })
	if !ok {
		return ""
	}
	ctx, stop := context.WithTimeout(ctx, 15*time.Second)
	defer stop()
	return w.whose(ctx)
}
