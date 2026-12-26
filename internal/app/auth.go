package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"golang.org/x/oauth2"
)

// ---- what the website has to know before anybody is signed in

func (c *call) status() error {
	c.a.setupMu.Lock()
	first := c.a.setup != ""
	c.a.setupMu.Unlock()
	at := c.a.entrance(c.r)
	out := map[string]any{"setup": first, "signedIn": c.p != nil, "passkeys": !c.a.cfg.NoPasskeys && at == front, "app": appSpeaks}
	if at == side {
		out["password"] = true
		if first && c.openHouse() {
			out["open"] = true
		}
	}
	if c.p != nil { // nobody else has to know whether this one is an old one
		out["version"] = Version
		if u := c.a.public(); u != nil && at == side {
			out["address"] = u.String()
		}
		out["linksAtHome"] = c.a.public() == nil && c.a.cfg.Share == nil
	}
	if c.a.cfg.Demo {
		out["demo"], out["passkeys"] = int(demoFor.Hours()), false
	}
	if c.a.oidc != nil {
		out["provider"] = c.a.cfg.OIDCName
	}
	return c.json(out)
}

// ---- becoming a person

// begin remembers what somebody has started, and gives this browser (and no other) the key to go on.
func (c *call) begin(v any) {
	c.setCookie("attic-step", c.a.steps.put(v, c.from(), c.a.now()), 10*time.Minute)
}
func (c *call) resume() any { return c.a.steps.take(c.cookie("attic-step"), c.a.now()) }

func (c *call) setupCode() error {
	var q struct{ Code, Name string }
	if err := c.read(&q); err != nil {
		return err
	}
	if err := c.a.limit.try("code "+c.from(), tries, c.a.now()); err != nil {
		return err
	}
	c.a.setupMu.Lock()
	right := same(c.a.setup, hash(plain(q.Code)))
	first := c.a.setup != ""
	c.a.setupMu.Unlock()
	if !right && !(first && c.openHouse()) {
		return no(403, "code")
	}
	c.a.limit.right("code " + c.from())
	name, err := personName(q.Name)
	if err != nil {
		return err
	}
	c.begin(joining{Name: name, Role: "owner"})
	return nil
}

func (c *call) inviteLook() error {
	var q struct{ Token, Name string }
	if err := c.read(&q); err != nil {
		return err
	}
	if err := c.a.limit.try("code "+c.from(), tries, c.a.now()); err != nil {
		return err
	}
	j := joining{Invite: hash(q.Token)}
	var by string
	err := c.a.db.QueryRow("SELECT i.name, i.role, i.quota, coalesce(p.name, '') FROM invites i LEFT JOIN people p ON p.id = i.by WHERE i.hash = ? AND i.expires > ?", j.Invite, c.a.now().Unix()).Scan(&j.Name, &j.Role, &j.Quota, &by)
	if err == sql.ErrNoRows {
		return no(404, "invite")
	} else if err != nil {
		return err
	}
	c.a.limit.right("code " + c.from())
	if q.Name != "" {
		if j.Name, err = personName(q.Name); err != nil {
			return err
		}
	}
	c.begin(j)
	return c.json(map[string]any{"name": j.Name, "by": by})
}

// ---- passkeys

type adding struct { // another passkey for somebody who is signed in
	person   int64
	ceremony *webauthn.SessionData
}
type entering struct { // somebody who wants in, or shows again that it is them (confirm: their id)
	ceremony *webauthn.SessionData
	confirm  int64
}

var keyWishes = []webauthn.RegistrationOption{
	webauthn.WithAuthenticatorSelection(protocol.AuthenticatorSelection{ResidentKey: protocol.ResidentKeyRequirementRequired, UserVerification: protocol.VerificationRequired}),
	webauthn.WithConveyancePreference(protocol.PreferNoAttestation),
}

func (c *call) needPasskeys() error {
	if c.a.cfg.NoPasskeys || c.a.entrance(c.r) != front || c.a.keys.Load() == nil {
		return no(403, "nopasskeys")
	}
	return nil
}

func (c *call) joinStart() error {
	if err := c.needPasskeys(); err != nil {
		return err
	}
	j, ok := c.resume().(joining)
	if !ok {
		return no(409, "again")
	}
	j.Handle = newHandle()
	options, ceremony, err := c.a.keys.Load().BeginRegistration(&Person{Name: j.Name, Handle: j.Handle}, keyWishes...)
	if err != nil {
		return err
	}
	j.ceremony = ceremony
	c.begin(j)
	return c.json(options)
}

func (c *call) joinFinish() error {
	j, ok := c.resume().(joining)
	if !ok || j.ceremony == nil {
		return no(409, "again")
	}
	key, err := c.a.keys.Load().FinishRegistration(&Person{Name: j.Name, Handle: j.Handle}, *j.ceremony, c.r)
	if err != nil {
		return c.badKey(err)
	}
	p, code, err := c.join(j, func(tx *sql.Tx, id int64) error { return c.keepKey(tx, id, key) })
	if err != nil {
		return err
	}
	if err := c.signIn(p); err != nil {
		return err
	}
	c.note("join", "", "", "")
	return c.json(map[string]any{"recovery": code})
}

func (c *call) keepKey(tx *sql.Tx, person int64, key *webauthn.Credential) error {
	data, err := json.Marshal(key)
	if err != nil {
		return err
	}
	_, err = tx.Exec("INSERT INTO passkeys (person, credential, data, name, created) VALUES (?, ?, ?, ?, ?)", person, key.ID, string(data), device(c.r.UserAgent()), c.a.now().Unix())
	return err
}

func (c *call) badKey(err error) error {
	if e, ok := err.(*protocol.Error); ok {
		c.a.log.Printf("passkey refused: %s (%s)", e.Details, e.DevInfo)
	}
	c.a.limit.wrong("key "+c.from(), c.a.now())
	return no(403, "passkey")
}

func (c *call) keyStart() error {
	if err := c.needPasskeys(); err != nil {
		return err
	}
	if err := c.a.limit.ok("key "+c.from(), c.a.now()); err != nil {
		return err
	}
	options, ceremony, err := c.a.keys.Load().BeginDiscoverableLogin(webauthn.WithUserVerification(protocol.VerificationRequired))
	if err != nil {
		return err
	}
	e := entering{ceremony: ceremony}
	if c.p != nil {
		e.confirm = c.p.ID
	}
	c.begin(e)
	return c.json(options)
}

func (c *call) keyFinish() error {
	e, ok := c.resume().(entering)
	if !ok {
		return no(409, "again")
	}
	var p *Person
	key, err := c.a.keys.Load().FinishDiscoverableLogin(func(_, handle []byte) (webauthn.User, error) {
		var err error
		p, err = c.a.personBy("p.handle = ?", handle)
		return p, err
	}, *e.ceremony, c.r)
	if err != nil {
		return c.badKey(err)
	}
	if key.Authenticator.CloneWarning {
		c.a.log.Printf("passkey of %s: its counter went backwards, it may have been copied", p.Name)
		return no(403, "passkey")
	}
	data, err := json.Marshal(key)
	if err != nil {
		return err
	}
	if _, err := c.a.db.Exec("UPDATE passkeys SET data = ?, used = ? WHERE credential = ?", string(data), c.a.now().Unix(), key.ID); err != nil {
		return err
	}
	return c.enter(p, e.confirm)
}

// enter is where every way in ends: a new session, or, for somebody who is in already, the proof that it is still them.
func (c *call) enter(p *Person, confirm int64) error {
	if confirm != 0 {
		if c.p == nil || c.p.ID != confirm || p.ID != confirm {
			return no(403, "other")
		}
		_, err := c.a.db.Exec("UPDATE sessions SET fresh = ? WHERE id = ?", c.a.now().Unix(), c.s.ID)
		return err
	}
	return c.signIn(p)
}

func (c *call) keyAddStart() error {
	if err := c.needPasskeys(); err != nil {
		return err
	}
	p, err := c.a.personBy("p.id = ?", c.p.ID)
	if err != nil {
		return err
	}
	var not []protocol.CredentialDescriptor
	for _, k := range p.keys {
		not = append(not, k.Descriptor())
	}
	options, ceremony, err := c.a.keys.Load().BeginRegistration(p, append(keyWishes, webauthn.WithExclusions(not))...)
	if err != nil {
		return err
	}
	c.begin(adding{p.ID, ceremony})
	return c.json(options)
}

func (c *call) keyAddFinish() error {
	s, ok := c.resume().(adding)
	if !ok || s.person != c.p.ID {
		return no(409, "again")
	}
	p, err := c.a.personBy("p.id = ?", c.p.ID)
	if err != nil {
		return err
	}
	key, err := c.a.keys.Load().FinishRegistration(p, *s.ceremony, c.r)
	if err != nil {
		return c.badKey(err)
	}
	tx, err := c.a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := c.keepKey(tx, p.ID, key); err != nil {
		return err
	}
	c.note2(tx, "passkey")
	return tx.Commit()
}

// note2 is note inside of something that is all or nothing.
func (c *call) note2(tx *sql.Tx, what string) {
	tx.Exec("INSERT INTO activity (at, person, who, what, space, path, detail, ip) VALUES (?, ?, ?, ?, '', '', '', ?)", c.a.now().Unix(), c.p.ID, c.p.Name, what, c.ip)
}

// ---- the code for the day all passkeys are lost

func (c *call) recover() error {
	var q struct{ Code string }
	if err := c.read(&q); err != nil {
		return err
	}
	if err := c.a.limit.try("code "+c.from(), tries, c.a.now()); err != nil {
		return err
	}
	p, err := (*Person)(nil), error(sql.ErrNoRows)
	if len(plain(q.Code)) == 24 {
		p, err = c.a.personBy("p.recovery = ?", hash(plain(q.Code)))
	}
	if err == sql.ErrNoRows {
		return no(403, "code")
	} else if err != nil {
		return err
	}
	c.a.limit.right("code " + c.from())
	// it works once; there is a new one right away
	code := words(24)
	if _, err := c.a.db.Exec("UPDATE people SET recovery = ? WHERE id = ?", hash(plain(code)), p.ID); err != nil {
		return err
	}
	if err := c.signIn(p); err != nil {
		return err
	}
	c.note("recovery", "", "", "")
	return c.json(map[string]any{"recovery": code})
}

func (c *call) recoveryNew() error {
	code := words(24)
	if _, err := c.a.db.Exec("UPDATE people SET recovery = ? WHERE id = ?", hash(plain(code)), c.p.ID); err != nil {
		return err
	}
	c.note("recoverynew", "", "", "")
	return c.json(map[string]any{"recovery": code})
}

// ---- somebody else's sign-in page (OpenID Connect)

type provider struct {
	cfg  Config
	mu   sync.Mutex
	made *oidc.Provider
}
type trip struct {
	state, nonce, verifier string
	join                   *joining
	link, confirm          int64
	asked                  int64
}

// get asks the provider what it can do, the first time somebody needs it: Attic starts when the provider is down, too.
func (p *provider) get() (*oidc.Provider, *oauth2.Config, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.made == nil {
		// it stays in use after this question is answered, so it doesn't end with it
		made, err := oidc.NewProvider(oidc.ClientContext(context.Background(), &http.Client{Timeout: 15 * time.Second}), p.cfg.OIDCIssuer)
		if err != nil {
			return nil, nil, err
		}
		p.made = made
	}
	return p.made, &oauth2.Config{ClientID: p.cfg.OIDCID, ClientSecret: p.cfg.OIDCSecret, Endpoint: p.made.Endpoint(),
		RedirectURL: p.cfg.Public.String() + "/api/auth/provider/back", Scopes: []string{oidc.ScopeOpenID, "profile"}}, nil
}

func (c *call) providerStart() error {
	if c.a.oidc == nil {
		return no(404, "gone")
	}
	var q struct{ For string }
	if err := c.read(&q); err != nil {
		return err
	}
	_, conf, err := c.a.oidc.get()
	if err != nil {
		c.a.log.Printf("the sign-in provider doesn't answer: %v", err)
		return no(502, "provider")
	}
	t := trip{state: token(), nonce: token(), verifier: oauth2.GenerateVerifier(), asked: c.a.now().Unix()}
	extra := []oauth2.AuthCodeOption{oidc.Nonce(t.nonce), oauth2.S256ChallengeOption(t.verifier)}
	switch q.For {
	case "join":
		j, ok := c.resume().(joining)
		if !ok {
			return no(409, "again")
		}
		t.join = &j
	case "link", "confirm":
		if c.p == nil {
			return no(401, "signin")
		}
		if q.For == "link" {
			if c.a.now().Unix()-c.s.Fresh > int64(freshFor.Seconds()) {
				return no(403, "confirm")
			}
			t.link = c.p.ID
		} else {
			t.confirm = c.p.ID
			extra = append(extra, oauth2.SetAuthURLParam("prompt", "login"), oauth2.SetAuthURLParam("max_age", "0"))
		}
	case "":
	default:
		return no(400, "question")
	}
	c.begin(t)
	return c.json(map[string]any{"go": conf.AuthCodeURL(t.state, extra...)})
}

// providerBack is where the provider sends people back to. This is a page somebody looks at, so what goes wrong is told by the website.
func (c *call) providerBack() error {
	to, err := c.back()
	if err != nil {
		to = "/#/signin?error=" + c.a.asFail(c.r, err).Code
	}
	c.done = true
	http.Redirect(c.w, c.r, to, http.StatusSeeOther)
	return nil
}

func (c *call) back() (string, error) {
	t, ok := c.resume().(trip)
	if !ok || c.a.oidc == nil || !same(t.state, c.query("state")) {
		return "", no(409, "again")
	}
	if c.query("error") != "" || c.query("code") == "" {
		return "", no(403, "refused")
	}
	prov, conf, err := c.a.oidc.get()
	if err != nil {
		return "", no(502, "provider")
	}
	ctx, end := context.WithTimeout(c.r.Context(), 20*time.Second)
	defer end()
	tok, err := conf.Exchange(ctx, c.query("code"), oauth2.VerifierOption(t.verifier))
	if err != nil {
		c.a.log.Printf("the sign-in provider refused the code: %v", err)
		return "", no(502, "provider")
	}
	raw, _ := tok.Extra("id_token").(string)
	id, err := prov.Verifier(&oidc.Config{ClientID: c.a.cfg.OIDCID}).Verify(ctx, raw)
	if err != nil || !same(id.Nonce, t.nonce) {
		c.a.log.Printf("the sign-in provider sent something that isn't right: %v", err)
		return "", no(403, "refused")
	}
	link := func(tx *sql.Tx, person int64) error {
		_, err := tx.Exec("INSERT INTO identities (issuer, subject, person) VALUES (?, ?, ?)", id.Issuer, id.Subject, person)
		return err
	}
	var known int64
	err = c.a.db.QueryRow("SELECT person FROM identities WHERE issuer = ? AND subject = ?", id.Issuer, id.Subject).Scan(&known)
	if err != nil && err != sql.ErrNoRows {
		return "", err
	}
	switch {
	case t.link != 0:
		if c.p == nil || c.p.ID != t.link {
			return "", no(403, "other")
		}
		if known != 0 {
			return "", no(409, "linked")
		}
		tx, err := c.a.db.Begin()
		if err != nil {
			return "", err
		}
		defer tx.Rollback()
		if err := link(tx, c.p.ID); err != nil {
			return "", err
		}
		c.note2(tx, "link")
		return "/#/account", tx.Commit()
	case known == 0 && t.join != nil:
		p, _, err := c.join(*t.join, link)
		if err != nil {
			return "", err
		}
		if err := c.signIn(p); err != nil {
			return "", err
		}
		c.note("join", "", "", "")
		return "/#/", nil
	case known == 0:
		return "", no(403, "unknown")
	}
	p, err := c.a.personBy("p.id = ?", known)
	if err != nil {
		return "", err
	}
	if t.confirm != 0 {
		var claims struct {
			At int64 `json:"auth_time"`
		}
		// a provider that says when somebody signed in must say: just now
		if id.Claims(&claims) == nil && claims.At != 0 && claims.At < t.asked-60 {
			return "", no(403, "refused")
		}
		return "/#/confirmed", c.enter(p, t.confirm)
	}
	return "/#/", c.enter(p, 0)
}
