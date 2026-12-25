package app

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// at asks the address for links, as somebody who has been sent one.
func (h *house) at443(path, ip string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("GET", "https://share.example.com"+path, nil)
	r.RemoteAddr = ip + ":1234"
	w := httptest.NewRecorder()
	h.a.ShareHandler().ServeHTTP(w, r)
	return w
}

func TestShorts(t *testing.T) {
	h := newHouse(t)
	h.a.cfg.Share, _ = h.a.cfg.Public.Parse("https://share.example.com")
	sam := h.owner("Sam")
	alex := h.guest(sam, "Alex", 0)
	short := func(q obj) (id, code string) {
		t.Helper()
		m := sam.must("POST", "/api/shorts", q).m
		code, ok := strings.CutPrefix(m["link"].(string), "https://share.example.com/")
		if !ok {
			t.Fatal(m)
		}
		return itoa(int(m["id"].(float64))), code
	}
	leads := func(code, to string) {
		t.Helper()
		if w := h.at443("/"+code, "9.9.9.9"); w.Code != 302 || w.Header().Get("Location") != to || w.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s: %d %q", code, w.Code, w.Header().Get("Location"))
		}
	}
	nowhere := func(code string) {
		t.Helper()
		if w := h.at443("/"+code, "9.9.9.8"); w.Code != 404 || w.Header().Get("Location") != "" {
			t.Errorf("%s: %d %q", code, w.Code, w.Header().Get("Location"))
		}
	}

	id, code := short(obj{"url": "https://example.org/a/very/long?way=1&x=ü#there", "title": "Far"})
	if len(code) != shortCode {
		t.Error(code)
	}
	leads(code, "https://example.org/a/very/long?way=1&x=%c3%bc#there")
	leads(strings.ToUpper(code), "https://example.org/a/very/long?way=1&x=%c3%bc#there")
	_, named := short(obj{"url": "example.org", "name": " WiFi "})
	if named != "wifi" {
		t.Error(named)
	}
	leads("wifi", "https://example.org")
	if x := sam.must("GET", "/api/shorts", nil).m["items"].([]any)[1].(obj); x["opens"] != 2.0 || x["title"] != "Far" || x["code"] != code {
		t.Error(x)
	}

	// what isn't one
	for _, bad := range []string{"", "javascript:alert(1)", "javascript://example.org/%0aalert(1)", "data:text/html,x", "file:///etc/passwd", "ftp://example.org", "https://", "https://sam:pw@example.org", "https://bank.example@evil.example", "https://example.org/a b", "https://example.org/\r\nSet-Cookie: a=b", "//", "https://" + strings.Repeat("a", 9000)} {
		sam.refused(400, "url", "POST", "/api/shorts", obj{"url": bad})
	}
	for _, name := range []string{"a b", "-a", "a-", "ä", "a/b", "a.js", "..", strings.Repeat("a", 61)} {
		sam.refused(400, "shortname", "POST", "/api/shorts", obj{"url": "example.org", "name": name})
	}
	for _, name := range []string{"wifi", "WIFI", "s", "api", "dav", "mcp"} {
		sam.refused(409, "linktaken", "POST", "/api/shorts", obj{"url": "example.org", "name": name})
	}
	sam.refused(400, "shortloop", "POST", "/api/shorts", obj{"url": "https://SHARE.example.com/wifi"})

	// somebody else's
	alex.refused(404, "gone", "PUT", "/api/shorts/"+id, obj{"url": "https://evil.example"})
	alex.refused(404, "gone", "DELETE", "/api/shorts/"+id, nil)
	alex.refused(404, "gone", "GET", "/api/shorts/"+id+"/qr", nil)
	if n := len(alex.must("GET", "/api/shorts", nil).m["items"].([]any)); n != 0 {
		t.Error(n)
	}

	// changed, paused, over, gone
	sam.must("PUT", "/api/shorts/"+id, obj{"url": "https://example.net/new", "title": "x"})
	leads(code, "https://example.net/new")
	sam.must("PUT", "/api/shorts/"+id, obj{"off": true})
	nowhere(code)
	sam.must("PUT", "/api/shorts/"+id, obj{"expires": h.at.Add(time.Hour).Unix()})
	leads(code, "https://example.net/new")
	h.at = h.at.Add(2 * time.Hour)
	nowhere(code)
	sam.must("DELETE", "/api/shorts/"+id, nil)
	sam.refused(404, "gone", "DELETE", "/api/shorts/"+id, nil)
	nowhere(code)

	// the main address leaves short links to the other one
	r := httptest.NewRequest("GET", h.a.cfg.Public.String()+"/wifi", nil)
	w := httptest.NewRecorder()
	h.a.Handler().ServeHTTP(w, r)
	if w.Code != 404 || w.Header().Get("Location") != "" {
		t.Error("main address:", w.Code, w.Header())
	}

	// of somebody whose account is turned off
	link := alex.must("POST", "/api/shorts", obj{"url": "example.org"}).m["link"].(string)
	code = link[strings.LastIndex(link, "/")+1:]
	leads(code, "https://example.org")
	h.a.db.Exec("UPDATE people SET disabled = 1 WHERE name = 'Alex'")
	nowhere(code)

	// guessing
	for range shortTries {
		h.at443("/nosuch", "6.6.6.6")
	}
	if w := h.at443("/wifi", "6.6.6.6"); w.Code != 429 {
		t.Error("guessing goes on:", w.Code)
	}
	leads("wifi", "https://example.org")
}

// A short link to a share of ours must not make it any easier to find.
func TestShortShares(t *testing.T) {
	h := newHouse(t)
	h.a.cfg.Share, _ = h.a.cfg.Public.Parse("https://share.example.com")
	sam := h.owner("Sam")
	sam.upload("mine", "", "a.txt", "A", "")
	id, tok := sam.share(obj{"kind": "files", "items": one("mine", "a.txt")})
	long := "https://share.example.com/s/" + tok
	link := sam.must("POST", "/api/shorts", obj{"url": long}).m["link"].(string)
	if x := sam.must("GET", "/api/shorts", nil).m["items"].([]any)[0].(obj); x["title"] != "a.txt" {
		t.Error(x)
	}
	code := link[strings.LastIndex(link, "/")+1:]
	if len(code) != shortShare {
		t.Error(code)
	}
	if w := h.at443("/"+code, "9.9.9.9"); w.Header().Get("Location") != long {
		t.Error(w.Code, w.Header())
	}
	sam.refused(400, "namepassword", "POST", "/api/shorts", obj{"url": long, "name": "photos"})
	sam.refused(400, "url", "POST", "/api/shorts", obj{"url": "https://share.example.com/s/nosuch"})
	five := itoa(int(sam.must("POST", "/api/shorts", obj{"url": "example.org"}).m["id"].(float64)))
	sam.refused(400, "namepassword", "PUT", "/api/shorts/"+five, obj{"url": long})

	// with a password it may have a name, and then the password has to stay
	sam.must("PUT", "/api/shares/"+id, obj{"title": "a", "password": "secret"})
	sam.must("POST", "/api/shorts", obj{"url": long, "name": "photos"})
	sam.refused(400, "shortpassword", "PUT", "/api/shares/"+id, obj{"title": "a", "password": ""})
	sam.must("PUT", "/api/shares/"+id, obj{"title": "b"})

	// a sealed one: the key would come along
	_, sealed := sam.share(obj{"kind": "sealed"})
	sam.refused(400, "shortsealed", "POST", "/api/shorts", obj{"url": "https://share.example.com/s/" + sealed})
	sam.refused(400, "shortsealed", "POST", "/api/shorts", obj{"url": long + "#key"})

	// they end together
	sam.must("DELETE", "/api/shares/"+id, nil)
	if w := h.at443("/photos", "9.9.9.9"); w.Code != 404 {
		t.Error(w.Code)
	}
	if n := len(sam.must("GET", "/api/shorts", nil).m["items"].([]any)); n != 1 {
		t.Error(n)
	}
}
