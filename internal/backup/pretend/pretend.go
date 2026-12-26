// Package pretend is Google Drive, Dropbox and OneDrive for tests: as much of them as a backup uses, written after what they say about
// themselves. It is as unpleasant as they are: it is too busy now and then, its tokens end, and its lists come in parts.
package pretend

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Drives is all three of them.
type Drives struct {
	Busy  int  // every so many questions it is too much
	Lasts int  // so many questions a token is good for; 0: as long as it says
	Page  int  // so many things in one answer at most
	Full  bool // no more room
	Off   bool // the interface isn't turned on
	Shy   bool // OneDrive doesn't make the folders above a file by itself
	Own   bool // OneDrive: the app is only for personal accounts

	mu     sync.Mutex
	yes    map[string]bool // by the kind: somebody has said yes
	no     bool
	n      int
	made   int
	good   map[string]int // tokens, and how often each can still be used
	fresh  map[string]string
	things map[string]*thing            // Google's, by the id
	files  map[string]map[string]*thing // of the other two, by the path
	Asked  map[string]int               // how often, by the kind of question
	proof  string
}

type thing struct {
	id, name, up string
	folder       bool
	trashed      bool
	b            []byte
	at           time.Time
}

func New() *Drives {
	return &Drives{Page: 1000, yes: map[string]bool{}, good: map[string]int{}, fresh: map[string]string{}, things: map[string]*thing{}, files: map[string]map[string]*thing{"dropbox": {}, "onedrive": {}}, Asked: map[string]int{}}
}

// The app that is registered there.
const (
	App    = "attic-app"
	Secret = "attic-secret"
	Code   = "KXMF-QPDR"
	Paste  = "dropbox-code-1"
	Owner  = "sam@example.com"
)

// Yes is what the owner says on their page. No is the other thing they can say.
func (d *Drives) Yes(kind string) { d.mu.Lock(); d.yes[kind] = true; d.mu.Unlock() }
func (d *Drives) No()             { d.mu.Lock(); d.no = true; d.mu.Unlock() }

// Forget takes back everything somebody has said yes to.
func (d *Drives) Forget() {
	d.mu.Lock()
	clear(d.good)
	clear(d.fresh)
	clear(d.yes)
	d.mu.Unlock()
}

// Set changes how it behaves while it is being used.
func (d *Drives) Set(f func(*Drives)) { d.mu.Lock(); f(d); d.mu.Unlock() }

// Count is how many files there are.
func (d *Drives) Count(kind string) (n int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if kind != "google" {
		for _, t := range d.files[kind] {
			if !t.folder {
				n++
			}
		}
		return n
	}
	for _, t := range d.things {
		if !t.folder && !d.gone(t) {
			n++
		}
	}
	return n
}

// Twice puts a second one of the same name beside every file, as a line does that breaks at the wrong moment. Only Google can do that.
func (d *Drives) Twice() {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, t := range slices.Collect(func(yield func(*thing) bool) {
		for _, t := range d.things {
			if !yield(t) {
				return
			}
		}
	}) {
		if !t.folder {
			c := *t
			c.id = d.id()
			d.things[c.id] = &c
		}
	}
}

// Rename gives Google's top folder another name, Bin throws it away.
func (d *Drives) Rename(name string) { d.each(func(t *thing) { t.name = name }) }
func (d *Drives) Bin()               { d.each(func(t *thing) { t.trashed = true }) }
func (d *Drives) each(f func(*thing)) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, t := range d.things {
		if t.folder && t.up == "root" {
			f(t)
		}
	}
}

// RoundTrip makes it possible to ask it as if it was all over the world.
func (d *Drives) RoundTrip(r *http.Request) (*http.Response, error) {
	if err := r.Context().Err(); err != nil {
		return nil, err
	}
	if r.URL.Scheme != "https" {
		return nil, fmt.Errorf("%s isn't encrypted", r.URL)
	}
	in := r.Clone(r.Context())
	if in.Host = r.URL.Host; in.Body == nil {
		in.Body = http.NoBody
	}
	w := httptest.NewRecorder()
	d.ServeHTTP(w, in)
	res := w.Result()
	res.Request = r
	return res, nil
}

func (d *Drives) id() string { d.made++; return fmt.Sprintf("1x%06dZ", d.made*7919%1000003) }

func answer(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

type m = map[string]any

func (d *Drives) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, err := io.ReadAll(r.Body)
	if err != nil {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	switch host, p := r.Host, r.URL.Path; {
	case host == "oauth2.googleapis.com" && p == "/device/code":
		d.device(w, b, "google", "verification_url", "https://www.google.com/device")
	case host == "oauth2.googleapis.com" && p == "/token":
		d.token(w, b, "google", 428)
	case host == "login.microsoftonline.com":
		way := strings.SplitN(strings.Trim(p, "/"), "/", 2)
		if d.Own && way[0] != "consumers" {
			answer(w, 400, m{"error": "invalid_request", "error_description": "AADSTS9002331: Application is configured for use by Microsoft Account users only. Please use the /consumers endpoint to serve this request."})
		} else if way[1] == "oauth2/v2.0/devicecode" {
			d.device(w, b, "onedrive", "verification_uri", "https://www.microsoft.com/link")
		} else {
			d.token(w, b, "onedrive", 400)
		}
	case host == "www.dropbox.com" && p == "/oauth2/authorize":
		q := r.URL.Query()
		if q.Get("client_id") != App || q.Get("response_type") != "code" || q.Get("token_access_type") != "offline" || q.Get("code_challenge_method") != "S256" {
			http.Error(w, "wrong", 400)
			return
		}
		d.proof, d.yes["dropbox"] = q.Get("code_challenge"), true
		fmt.Fprintf(w, "<h1>Dropbox</h1><p>Access code generated. Enter this code into Attic: <code>%s</code></p>", Paste)
	case host == "api.dropboxapi.com" && p == "/oauth2/token":
		d.token(w, b, "dropbox", 400)
	case host == "www.googleapis.com" && d.may(w, r, "google"):
		d.google(w, r, b)
	case (host == "api.dropboxapi.com" || host == "content.dropboxapi.com") && d.may(w, r, "dropbox"):
		d.dropbox(w, r, b)
	case host == "graph.microsoft.com" && d.may(w, r, "onedrive"):
		d.onedrive(w, r, b)
	case w.Header().Get("Content-Type") == "":
		http.Error(w, "nobody here: "+host+p, 404)
	}
}

func (d *Drives) device(w http.ResponseWriter, b []byte, kind, called, at string) {
	q, _ := url.ParseQuery(string(b))
	if q.Get("client_id") != App {
		answer(w, 401, m{"error": "invalid_client", "error_description": "The OAuth client was not found."})
		return
	}
	if want := map[string]string{"google": "https://www.googleapis.com/auth/drive.file", "onedrive": "Files.ReadWrite.AppFolder offline_access"}[kind]; q.Get("scope") != want {
		answer(w, 400, m{"error": "invalid_scope", "error_description": q.Get("scope")})
		return
	}
	answer(w, 200, m{"device_code": "device-" + kind, "user_code": Code, called: at, "expires_in": 1800, "interval": 1})
}

func (d *Drives) token(w http.ResponseWriter, b []byte, kind string, later int) {
	q, _ := url.ParseQuery(string(b))
	bad := func(status int, code, why string) { answer(w, status, m{"error": code, "error_description": why}) }
	if q.Get("client_id") != App {
		bad(401, "invalid_client", "The OAuth client was not found.")
		return
	}
	if kind == "google" && q.Get("client_secret") != Secret {
		bad(401, "invalid_client", "The provided client secret is invalid.")
		return
	}
	give := func(refresh string) {
		d.made++
		t := fmt.Sprintf("token-%s-%d", kind, d.made)
		if d.good[t] = d.Lasts; d.Lasts == 0 {
			d.good[t] = 1 << 30
		}
		out := m{"access_token": t, "expires_in": 3600, "token_type": "Bearer"}
		if refresh != "" {
			d.fresh[refresh] = kind
			out["refresh_token"] = refresh
		}
		answer(w, 200, out)
	}
	switch q.Get("grant_type") {
	case "refresh_token":
		if d.fresh[q.Get("refresh_token")] != kind {
			bad(400, "invalid_grant", "Token has been expired or revoked.")
		} else if kind == "onedrive" { // a new one each time; the old one is good for a while
			give(fmt.Sprintf("refresh-%s-%d", kind, d.made+1))
		} else {
			give("")
		}
	case "authorization_code":
		sum := sha256.Sum256([]byte(q.Get("code_verifier")))
		if kind != "dropbox" || q.Get("code") != Paste || base64.RawURLEncoding.EncodeToString(sum[:]) != d.proof || !d.yes[kind] {
			bad(400, "invalid_grant", "code doesn't exist or has expired")
			return
		}
		delete(d.yes, kind)
		give("refresh-dropbox")
	case "urn:ietf:params:oauth:grant-type:device_code":
		switch {
		case q.Get("device_code") != "device-"+kind:
			bad(400, "invalid_grant", "Malformed device code.")
		case d.no:
			d.no = false
			bad(map[string]int{"google": 403}[kind]+map[string]int{"onedrive": 400}[kind], map[string]string{"google": "access_denied", "onedrive": "authorization_declined"}[kind], "Forbidden")
		case !d.yes[kind]:
			bad(later, "authorization_pending", "Precondition Required")
		default:
			delete(d.yes, kind)
			give(fmt.Sprintf("refresh-%s-0%d", kind, d.made))
		}
	default:
		bad(400, "unsupported_grant_type", "")
	}
}

// may looks at the token, and is sometimes too busy.
func (d *Drives) may(w http.ResponseWriter, r *http.Request, kind string) bool {
	t := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	left := d.good[t]
	if !strings.HasPrefix(t, "token-"+kind) || left == 0 {
		answer(w, 401, map[string]m{"google": {"error": m{"code": 401, "message": "Invalid Credentials", "errors": []m{{"reason": "authError"}}}}, "dropbox": {"error_summary": "expired_access_token/..", "error": m{".tag": "expired_access_token"}},
			"onedrive": {"error": m{"code": "InvalidAuthenticationToken", "message": "Lifetime validation failed, the token is expired."}}}[kind])
		return false
	}
	d.good[t] = left - 1
	if d.n++; d.Busy > 0 && d.n%d.Busy == 0 {
		switch kind {
		case "google":
			answer(w, 403, m{"error": m{"code": 403, "message": "User Rate Limit Exceeded", "errors": []m{{"domain": "usageLimits", "reason": "userRateLimitExceeded"}}}})
		case "dropbox":
			answer(w, 429, m{"error_summary": "too_many_write_operations/..", "error": m{"reason": m{".tag": "too_many_write_operations"}}})
		default:
			answer(w, 429, m{"error": m{"code": "activityLimitReached", "message": "The request has been throttled"}})
		}
		return false
	}
	return true
}

// ---- Google

func (d *Drives) gone(t *thing) bool {
	for t != nil {
		if t.trashed {
			return true
		}
		t = d.things[t.up]
	}
	return false
}

var term = regexp.MustCompile(`^(?:(name|mimeType) (=|!=) '((?:[^'\\]|\\.)*)'|'([^']+)' in parents|trashed = false)(?: and |$)`)

const folder = "application/vnd.google-apps.folder"

func (d *Drives) google(w http.ResponseWriter, r *http.Request, b []byte) {
	bad := func(status int, reason, why string) {
		answer(w, status, m{"error": m{"code": status, "message": why, "errors": []m{{"domain": "global", "reason": reason, "message": why}}}})
	}
	q, id := r.URL.Query(), path.Base(r.URL.Path)
	is := func(t *thing) string {
		if t.folder {
			return folder
		}
		return "application/octet-stream"
	}
	if d.Off {
		bad(403, "accessNotConfigured", "Google Drive API has not been used in project 12345 before or it is disabled.")
		return
	}
	switch up := strings.HasPrefix(r.URL.Path, "/upload/drive/v3/files"); {
	case r.URL.Path == "/drive/v3/about":
		answer(w, 200, m{"user": m{"emailAddress": Owner}})
	case r.Method == "GET" && id == "files":
		d.Asked["list"]++
		var tests []func(*thing) bool
		for s := q.Get("q"); s != ""; {
			x := term.FindStringSubmatch(s)
			if x == nil {
				bad(400, "invalid", "Invalid Value: "+s)
				return
			}
			s = s[len(x[0]):]
			said := regexp.MustCompile(`\\(.)`).ReplaceAllString(x[3], "$1")
			switch {
			case x[1] == "name":
				tests = append(tests, func(t *thing) bool { return (t.name == said) == (x[2] == "=") })
			case x[1] == "mimeType":
				tests = append(tests, func(t *thing) bool { return (is(t) == said) == (x[2] == "=") })
			case x[4] != "":
				if d.things[x[4]] == nil && x[4] != "root" {
					bad(404, "notFound", "File not found: .")
					return
				}
				tests = append(tests, func(t *thing) bool { return t.up == x[4] })
			default:
				tests = append(tests, func(t *thing) bool { return !d.gone(t) })
			}
		}
		var all []*thing
		for _, t := range d.things {
			if !slices.ContainsFunc(tests, func(f func(*thing) bool) bool { return !f(t) }) {
				all = append(all, t)
			}
		}
		slices.SortFunc(all, func(a, b *thing) int { return strings.Compare(a.id, b.id) })
		from, _ := strconv.Atoi(q.Get("pageToken"))
		n, _ := strconv.Atoi(q.Get("pageSize"))
		out, list := m{}, []m{}
		for i := from; i < len(all) && i < from+min(n, d.Page); i++ {
			t := all[i]
			one := m{"id": t.id, "name": t.name, "mimeType": is(t), "parents": []string{t.up}, "modifiedTime": t.at.UTC().Format("2006-01-02T15:04:05.000Z")}
			if !t.folder {
				one["size"] = strconv.Itoa(len(t.b))
			}
			list = append(list, one)
		}
		if out["files"] = list; from+len(list) < len(all) {
			out["nextPageToken"] = strconv.Itoa(from + len(list))
		}
		answer(w, 200, out)
	case r.Method == "POST":
		about, body := b, []byte(nil)
		if up {
			if d.Full {
				bad(403, "storageQuotaExceeded", "The user's Drive storage quota has been exceeded.")
				return
			}
			_, p, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
			parts := multipart.NewReader(strings.NewReader(string(b)), p["boundary"])
			one, err1 := parts.NextPart()
			if err != nil || err1 != nil || q.Get("uploadType") != "multipart" || len(b) > 5<<20 {
				bad(400, "badRequest", "Bad Request")
				return
			}
			about, _ = io.ReadAll(one)
			two, err := parts.NextPart()
			if err != nil {
				bad(400, "badRequest", "Bad Request")
				return
			}
			body, _ = io.ReadAll(two)
		}
		var x struct {
			Name, MimeType string
			Parents        []string
		}
		if json.Unmarshal(about, &x) != nil || x.Name == "" || (x.MimeType == folder) == up {
			bad(400, "badRequest", "Bad Request")
			return
		}
		if len(x.Parents) == 0 {
			x.Parents = []string{"root"}
		} else if d.things[x.Parents[0]] == nil {
			bad(404, "notFound", "File not found: "+x.Parents[0]+".")
			return
		}
		t := &thing{id: d.id(), name: x.Name, up: x.Parents[0], folder: !up, b: body, at: time.Now()}
		d.things[t.id] = t
		d.Asked["make"]++
		answer(w, 200, m{"id": t.id})
	default:
		t := d.things[id]
		if t == nil {
			bad(404, "notFound", "File not found: "+id+".")
			return
		}
		switch {
		case r.Method == "GET" && q.Get("alt") == "media":
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Write(t.b)
		case r.Method == "PATCH" && up && q.Get("uploadType") == "media":
			t.b, t.at = b, time.Now()
			answer(w, 200, m{"id": t.id})
		case r.Method == "DELETE":
			delete(d.things, id)
			w.WriteHeader(204)
		default:
			bad(400, "badRequest", "Bad Request")
		}
	}
}

// ---- Dropbox. How things are written counts, but it finds them however they are written

func (d *Drives) dropbox(w http.ResponseWriter, r *http.Request, b []byte) {
	all := d.files["dropbox"]
	bad := func(s string) {
		answer(w, 409, m{"error_summary": s + "/..", "error": m{".tag": strings.SplitN(s, "/", 2)[0]}})
	}
	if d.Off {
		answer(w, 401, m{"error_summary": "missing_scope/..", "error": m{".tag": "missing_scope", "required_scope": "files.content.write"}})
		return
	}
	var q struct {
		Path, Mode, Cursor string
		Recursive          bool
	}
	arg := b
	if r.Host == "content.dropboxapi.com" {
		arg = []byte(r.Header.Get("Dropbox-API-Arg"))
		for _, c := range arg {
			if c > 126 {
				http.Error(w, "Error in call: HTTP header has letters that aren't ASCII", 400)
				return
			}
		}
	} else if len(b) > 0 && r.Header.Get("Content-Type") != "application/json" {
		http.Error(w, "Error in call: Bad HTTP Content-Type header", 400)
		return
	}
	if len(arg) > 0 && json.Unmarshal(arg, &q) != nil || q.Path != "" && q.Path[0] != '/' {
		http.Error(w, "Error in call: could not decode input", 400)
		return
	}
	low := strings.ToLower(q.Path)
	switch r.URL.Path {
	case "/2/users/get_current_account":
		answer(w, 200, m{"email": Owner})
	case "/2/files/upload":
		if d.Full {
			bad("path/insufficient_space")
			return
		}
		if all[low] != nil && q.Mode != "overwrite" {
			bad("path/conflict/file")
			return
		}
		for up := path.Dir(q.Path); up != "/"; up = path.Dir(up) {
			if k := strings.ToLower(up); all[k] == nil {
				all[k] = &thing{name: up, folder: true}
			}
		}
		all[low] = &thing{name: q.Path, b: b, at: time.Now()}
		answer(w, 200, m{"name": path.Base(q.Path)})
	case "/2/files/download":
		t := all[low]
		if t == nil {
			bad("path/not_found")
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Write(t.b)
	case "/2/files/delete_v2":
		if all[low] == nil {
			bad("path_lookup/not_found")
			return
		}
		for k := range all {
			if k == low || strings.HasPrefix(k, low+"/") {
				delete(all, k)
			}
		}
		answer(w, 200, m{"metadata": m{}})
	case "/2/files/list_folder", "/2/files/list_folder/continue":
		from := 0
		if q.Cursor != "" {
			low, _, _ = strings.Cut(q.Cursor, "|")
			_, n, _ := strings.Cut(q.Cursor, "|")
			from, _ = strconv.Atoi(n)
		} else if low != "" && (all[low] == nil || !all[low].folder) {
			bad("path/not_found")
			return
		}
		var keys []string
		for k := range all {
			if k == low && k != "" || strings.HasPrefix(k, low+"/") {
				keys = append(keys, k)
			}
		}
		slices.Sort(keys)
		list := []m{}
		for i := from; i < len(keys) && i < from+min(2000, d.Page); i++ {
			t := all[keys[i]]
			one := m{".tag": "folder", "name": path.Base(t.name), "path_display": path.Join(strings.ToUpper(path.Dir(t.name)), path.Base(t.name)), "path_lower": keys[i]}
			if !t.folder {
				one[".tag"], one["size"], one["server_modified"] = "file", len(t.b), t.at.UTC().Format(time.RFC3339)
			}
			list = append(list, one)
		}
		answer(w, 200, m{"entries": list, "cursor": fmt.Sprintf("%s|%d", low, from+len(list)), "has_more": from+len(list) < len(keys)})
	default:
		http.Error(w, "Unknown API function", 400)
	}
}

// ---- OneDrive

func (d *Drives) onedrive(w http.ResponseWriter, r *http.Request, b []byte) {
	all := d.files["onedrive"]
	bad := func(status int, code string) { answer(w, status, m{"error": m{"code": code, "message": "No"}}) }
	rest, ok := strings.CutPrefix(r.URL.Path, "/v1.0/me/drive/special/approot")
	if !ok {
		bad(403, "accessDenied")
		return
	}
	at, what := "", strings.TrimPrefix(rest, "/")
	if strings.HasPrefix(rest, ":/") {
		at, what, _ = strings.Cut(rest[2:], ":/")
	}
	low := strings.ToLower(at)
	there := low == "" || all[low] != nil
	switch {
	case r.Method == "PUT" && what == "content":
		if d.Full {
			bad(507, "quotaLimitReached")
			return
		}
		for up := path.Dir(at); up != "."; up = path.Dir(up) {
			if k := strings.ToLower(up); all[k] == nil {
				if d.Shy {
					bad(404, "itemNotFound")
					return
				}
				all[k] = &thing{name: up, folder: true}
			}
		}
		status := 200
		if !there {
			status = 201
		}
		all[low] = &thing{name: at, b: b, at: time.Now()}
		answer(w, status, m{"name": path.Base(at)})
	case !there:
		bad(404, "itemNotFound")
	case r.Method == "GET" && what == "content":
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Write(all[low].b)
	case r.Method == "DELETE" && what == "" && low != "":
		delete(all, low)
		w.WriteHeader(204)
	case r.Method == "POST" && what == "children":
		var x struct {
			Name   string
			Folder *struct{}
			How    string `json:"@microsoft.graph.conflictBehavior"`
		}
		if json.Unmarshal(b, &x) != nil || x.Name == "" || x.Folder == nil {
			bad(400, "invalidRequest")
			return
		}
		p := path.Join(at, x.Name)
		if all[strings.ToLower(p)] != nil {
			if x.How != "fail" {
				panic("a folder with something in it would have been replaced")
			}
			bad(409, "nameAlreadyExists")
			return
		}
		all[strings.ToLower(p)] = &thing{name: p, folder: true}
		answer(w, 201, m{"name": x.Name})
	case r.Method == "GET" && what == "children":
		from, _ := strconv.Atoi(r.URL.Query().Get("$skiptoken"))
		var keys []string
		for k := range all {
			if up := path.Dir(k); up == low || up == "." && low == "" {
				keys = append(keys, k)
			}
		}
		slices.Sort(keys)
		list := []m{}
		for i := from; i < len(keys) && i < from+min(200, d.Page); i++ {
			t := all[keys[i]]
			one := m{"name": path.Base(t.name), "size": len(t.b), "lastModifiedDateTime": t.at.UTC().Format(time.RFC3339)}
			if t.folder {
				one["folder"] = m{"childCount": 1}
			}
			list = append(list, one)
		}
		out := m{"value": list}
		if from+len(list) < len(keys) {
			u := *r.URL
			u.Scheme, u.Host = "https", r.Host
			q := u.Query()
			q.Set("$skiptoken", strconv.Itoa(from+len(list)))
			u.RawQuery = q.Encode()
			out["@odata.nextLink"] = u.String()
		}
		answer(w, 200, out)
	default:
		bad(400, "invalidRequest")
	}
}
