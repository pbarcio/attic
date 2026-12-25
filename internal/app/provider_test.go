package app

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
)

// fake is a sign-in service that signs in whoever the test says, and can be made to cheat.
type fake struct {
	*httptest.Server
	key    *ecdsa.PrivateKey
	asked  url.Values     // what Attic sent the browser there with
	change map[string]any // what is different in the answer
	forger *ecdsa.PrivateKey
}

func newFake(t *testing.T) *fake {
	f := &fake{}
	f.key, _ = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	mux := http.NewServeMux()
	f.Server = httptest.NewServer(mux)
	t.Cleanup(f.Close)
	js := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(v)
	}
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		js(w, map[string]any{"issuer": f.URL, "authorization_endpoint": f.URL + "/authorize", "token_endpoint": f.URL + "/token", "jwks_uri": f.URL + "/keys", "id_token_signing_alg_values_supported": []string{"ES256"}})
	})
	mux.HandleFunc("/keys", func(w http.ResponseWriter, r *http.Request) {
		js(w, jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &f.key.PublicKey, KeyID: "k", Algorithm: "ES256", Use: "sig"}}})
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		id, secret, _ := r.BasicAuth()
		if id == "" {
			id, secret = r.Form.Get("client_id"), r.Form.Get("client_secret")
		}
		sum := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
		if id != "attic" || secret != "s3cret" || b64.EncodeToString(sum[:]) != f.asked.Get("code_challenge") {
			http.Error(w, `{"error":"invalid_grant"}`, 400)
			return
		}
		c := map[string]any{"iss": f.URL, "aud": "attic", "sub": r.Form.Get("code"), "nonce": f.asked.Get("nonce"), "iat": time.Now().Unix(), "exp": time.Now().Add(time.Hour).Unix()}
		for k, v := range f.change {
			c[k] = v
		}
		key := f.key
		if f.forger != nil {
			key = f.forger
		}
		s, _ := jose.NewSigner(jose.SigningKey{Algorithm: jose.ES256, Key: jose.JSONWebKey{Key: key, KeyID: "k"}}, nil)
		body, _ := json.Marshal(c)
		sig, _ := s.Sign(body)
		tok, _ := sig.CompactSerialize()
		js(w, map[string]any{"access_token": "x", "token_type": "Bearer", "id_token": tok})
	})
	return f
}

// via sends the browser there and back as somebody, and says where it ends up.
func (f *fake) via(b *browser, what, who string) string {
	b.h.t.Helper()
	u, _ := url.Parse(b.must("POST", "/api/auth/provider", map[string]any{"for": what}).m["go"].(string))
	f.asked = u.Query()
	return f.back(b, who)
}
func (f *fake) back(b *browser, who string) string {
	a := b.send("GET", "/api/auth/provider/back?code="+who+"&state="+url.QueryEscape(f.asked.Get("state")), nil)
	if a.status != 303 {
		b.h.t.Fatal(a.status, string(a.raw))
	}
	return a.head.Get("Location")
}

func TestProvider(t *testing.T) {
	f := newFake(t)
	h := newHouse(t, func(c *Config) {
		c.OIDCIssuer, c.OIDCID, c.OIDCSecret, c.OIDCName = f.URL, "attic", "s3cret", "House keys"
	})
	want := func(got, want string) {
		t.Helper()
		if got != want {
			t.Fatalf("ended at %s, wanted %s\n%s", got, want, h.out)
		}
	}
	const bad = "/#/signin?error="
	// the first person comes by it
	sam := h.browser()
	sam.must("POST", "/api/setup", map[string]any{"code": h.code(), "name": "Sam"})
	want(f.via(sam, "join", "sam-1"), "/#/")
	if m := sam.must("GET", "/api/me", nil).m; m["name"] != "Sam" || m["role"] != "owner" {
		t.Fatal(m)
	}
	if f.asked.Get("code_challenge_method") != "S256" || f.asked.Get("redirect_uri") != h.a.cfg.Public.String()+"/api/auth/provider/back" {
		t.Error(f.asked)
	}
	// and again
	sam.must("POST", "/api/signout", nil)
	want(f.via(sam, "", "sam-1"), "/#/")
	sam.must("GET", "/api/me", nil)
	// an answer works once
	want(f.back(sam, "sam-1"), bad+"again")
	// having an account there isn't being invited here
	eve := h.browser()
	want(f.via(eve, "", "eve-1"), bad+"unknown")
	eve.refused(401, "signin", "GET", "/api/me", nil)

	// answers that aren't right
	cheat := func(name string, change map[string]any) {
		t.Helper()
		f.change = change
		if got := f.via(eve, "", "sam-1"); got != bad+"refused" {
			t.Errorf("%s: %s", name, got)
		}
		eve.refused(401, "signin", "GET", "/api/me", nil)
		f.change = nil
	}
	cheat("for another app", map[string]any{"aud": "somebody"})
	cheat("from another service", map[string]any{"iss": "https://example.com"})
	cheat("an old one", map[string]any{"exp": time.Now().Add(-time.Hour).Unix()})
	cheat("somebody else's question", map[string]any{"nonce": "x"})
	f.forger, _ = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	cheat("signed by somebody else", nil)
	f.forger = nil

	// somebody gives Eve's answer to Sam's browser, or the other way round: it belongs to the browser that asked
	u, _ := url.Parse(eve.must("POST", "/api/auth/provider", map[string]any{"for": ""}).m["go"].(string))
	f.asked = u.Query()
	want(f.back(h.browser(), "sam-1"), bad+"again")
	mean := f.asked
	f.asked = url.Values{"state": {"made up"}}
	want(f.back(eve, "sam-1"), bad+"again")
	f.asked = mean

	// "is it still you?"
	h.at = h.at.Add(11 * time.Minute)
	sam.refused(403, "confirm", "POST", "/api/recovery", nil)
	want(f.via(sam, "confirm", "eve-1"), bad+"unknown")
	f.change = map[string]any{"auth_time": time.Now().Add(-time.Hour).Unix()}
	want(f.via(sam, "confirm", "sam-1"), bad+"refused")
	sam.refused(403, "confirm", "POST", "/api/recovery", nil)
	f.change = map[string]any{"auth_time": h.at.Unix()}
	want(f.via(sam, "confirm", "sam-1"), "/#/confirmed")
	sam.must("POST", "/api/recovery", nil)
	f.change = nil

	// a guest with a passkey connects it later; nobody can take an account that is somebody's
	alex := h.guest(sam, "Alex", 0)
	want(f.via(alex, "link", "sam-1"), bad+"linked")
	want(f.via(alex, "link", "alex-1"), "/#/account")
	want(f.via(alex, "confirm", "sam-1"), bad+"other")
	other := h.browser()
	want(f.via(other, "", "alex-1"), "/#/")
	if m := other.must("GET", "/api/me", nil).m; m["name"] != "Alex" {
		t.Fatal(m)
	}
	// Sam has only this one way in, Alex has two
	sam.refused(409, "lastway", "DELETE", "/api/provider", nil)
	alex.must("DELETE", "/api/provider", nil)
	want(f.via(h.browser(), "", "alex-1"), bad+"unknown")

	// turned off here, whatever the service says
	list := sam.must("GET", "/api/people", nil).m["people"].([]any)
	sam.must("PUT", "/api/people/"+itoa(int(list[1].(map[string]any)["id"].(float64))), map[string]any{"role": "person", "disabled": true})
	alex.refused(401, "signin", "GET", "/api/me", nil)

	// the service is down: Attic isn't
	f.Close()
	h2 := newHouse(t, func(c *Config) { c.OIDCIssuer, c.OIDCID = f.URL, "attic" })
	b := h2.browser()
	b.refused(502, "provider", "POST", "/api/auth/provider", map[string]any{"for": ""})
	if strings.Contains(h.out.String(), "s3cret") {
		t.Error("the secret is in the log")
	}
}

func TestOwnerByScript(t *testing.T) {
	f := newFake(t)
	h := newHouse(t, func(c *Config) { c.OIDCIssuer, c.OIDCID, c.OIDCSecret = f.URL, "attic", "s3cret" })
	if err := h.a.NewOwner("Sam", "sam-1"); err != nil {
		t.Fatal(err)
	}
	if err := h.a.NewOwner("Eve", "eve-1"); err == nil {
		t.Fatal("a second one")
	}
	b := h.browser()
	if to := f.via(b, "", "sam-1"); to != "/#/" || b.must("GET", "/api/me", nil).m["role"] != "owner" {
		t.Fatal(to)
	}
	b.refused(403, "code", "POST", "/api/setup", map[string]any{"code": h.code(), "name": "Eve"})
}
