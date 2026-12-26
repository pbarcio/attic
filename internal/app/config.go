// Package app is the server: who is asking, what they may do, and the answers.
package app

import (
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"syscall"
)

// Config comes from the environment and nowhere else.
type Config struct {
	Public     *url.URL // the address people use; nil: an owner can give one on the website, and at home it works without (athome.go)
	Share      *url.URL // the address of share links; nil: the same one
	Port       string
	SharePort  string // a port that knows nothing but share links; "": none
	Ntfy       string // where notifications go
	Files      string
	Data       string
	Backup     string         // a folder on another disk, for the backup
	Proxies    []netip.Prefix // who may say on whose behalf they ask
	OIDCIssuer string
	OIDCID     string
	OIDCSecret string
	OIDCName   string
	NoPasskeys bool
	Servers    string         // from where servers can be opened: home, anywhere, off
	Home       []netip.Prefix // what else counts as home
	Demo       bool           // everybody gets an Attic of their own for a few hours (demo.go)
}

func env(name, otherwise string) string {
	if v := strings.TrimSpace(os.Getenv(name)); v != "" {
		return v
	}
	return otherwise
}

// FromEnv reads the settings and says what is wrong with them.
func FromEnv() (Config, error) {
	c := Config{Port: env("PORT", "8080"), SharePort: env("SHARE_PORT", ""), Ntfy: strings.TrimRight(env("NTFY_URL", "https://ntfy.sh"), "/"), Files: env("FILES_DIR", "/files"), Data: env("DATA_DIR", "/data"), Backup: env("BACKUP_DIR", "/backup"),
		OIDCIssuer: env("OIDC_ISSUER", ""), OIDCID: env("OIDC_CLIENT_ID", ""), OIDCSecret: env("OIDC_CLIENT_SECRET", ""), OIDCName: env("OIDC_NAME", "Single sign-on"),
		NoPasskeys: env("PASSKEYS", "on") == "off", Servers: env("SERVERS", "home"), Demo: env("DEMO", "off") == "on"}
	if c.Demo { // nothing that leads out, and no way in but the front door
		c.Servers, c.OIDCIssuer, c.OIDCID = "off", "", ""
	}
	if c.Servers != "home" && c.Servers != "anywhere" && c.Servers != "off" {
		return c, errors.New("SERVERS is home, anywhere or off")
	}
	if f := env("OIDC_CLIENT_SECRET_FILE", ""); f != "" {
		b, err := os.ReadFile(f)
		if err != nil {
			return c, err
		}
		c.OIDCSecret = strings.TrimSpace(string(b))
	}
	var err error
	if c.Public, err = address("PUBLIC_URL", "attic.example.com"); err != nil {
		return c, err
	}
	if c.Share, err = address("SHARE_URL", "share.example.com"); err != nil {
		return c, err
	}
	if c.Share != nil && c.Public != nil && c.Share.Host == c.Public.Host {
		c.Share = nil
	}
	if (c.OIDCIssuer == "") != (c.OIDCID == "") {
		return c, errors.New("OIDC_ISSUER and OIDC_CLIENT_ID belong together")
	}
	if c.OIDCIssuer != "" && c.Public == nil {
		return c, errors.New("OIDC_ISSUER needs PUBLIC_URL: the sign-in service has to know where to send people back to")
	}
	if c.NoPasskeys && c.OIDCIssuer == "" {
		return c, errors.New("PASSKEYS=off needs OIDC_ISSUER, or nobody can sign in")
	}
	// without the setting: where Docker puts other containers, such as a proxy or a tunnel, and nobody else
	if c.Proxies, err = ranges("TRUSTED_PROXIES", "172.16.0.0/12"); err != nil {
		return c, err
	}
	c.Home, err = ranges("HOME_NETWORKS", "")
	return c, err
}

// Rights applies UMASK: what other accounts on this machine may do with the files Attic makes. 022: read them. 002: the group may change
// them too, as over the network shares of a NAS.
func Rights() error {
	v := env("UMASK", "022")
	n, err := strconv.ParseUint(v, 8, 32)
	if err != nil || n > 0o077 {
		return errors.New("UMASK is a number such as 022 or 002")
	}
	syscall.Umask(int(n))
	return nil
}

func ranges(name, otherwise string) (out []netip.Prefix, err error) {
	if otherwise = env(name, otherwise); otherwise == "none" {
		return nil, nil
	}
	for _, p := range strings.FieldsFunc(otherwise, func(r rune) bool { return r == ',' || r == ' ' }) {
		if !strings.Contains(p, "/") {
			if a, err := netip.ParseAddr(p); err == nil {
				out = append(out, netip.PrefixFrom(a, a.BitLen()))
				continue
			}
		}
		n, err := netip.ParsePrefix(p)
		if err != nil {
			return nil, errors.New(name + ": " + p + " is not an address or a range")
		}
		out = append(out, n)
	}
	return out, nil
}

var vpn = netip.MustParsePrefix("100.64.0.0/10") // Tailscale and others

// near says whether an address is one in the house or on a VPN.
func (c Config) near(a netip.Addr) bool {
	a = a.Unmap()
	return a.IsLoopback() || a.IsPrivate() || a.IsLinkLocalUnicast() || vpn.Contains(a) || slices.ContainsFunc(c.Home, func(p netip.Prefix) bool { return p.Contains(a) })
}

// home says whether somebody asks from the house or over a VPN. Every address on the way has to be a private one, also those
// a proxy only passes on: this is the one place where nobody is believed who says less than they could.
func (c Config) home(r *http.Request) bool {
	near := func(s string) bool {
		s = strings.Trim(strings.TrimSpace(s), `"`)
		if host, _, err := net.SplitHostPort(s); err == nil {
			s = host
		}
		a, err := netip.ParseAddr(strings.Trim(s, "[]"))
		return err == nil && c.near(a)
	}
	if !near(r.RemoteAddr) {
		return false
	}
	for _, name := range []string{"X-Forwarded-For", "X-Real-Ip", "Cf-Connecting-Ip", "True-Client-Ip", "X-Client-Ip", "Fly-Client-Ip"} {
		for _, v := range r.Header.Values(name) {
			for one := range strings.SplitSeq(v, ",") {
				if !near(one) {
					return false
				}
			}
		}
	}
	for _, v := range r.Header.Values("Forwarded") {
		for one := range strings.FieldsFuncSeq(v, func(r rune) bool { return r == ',' || r == ';' }) {
			if k, who, _ := strings.Cut(strings.TrimSpace(one), "="); strings.EqualFold(k, "for") && !near(who) {
				return false
			}
		}
	}
	return true
}

func address(name, example string) (*url.URL, error) {
	v := env(name, "")
	if v == "" {
		return nil, nil
	}
	return readAddress(v, name, example)
}

func readAddress(v, name, example string) (*url.URL, error) {
	u, err := url.Parse(v)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || strings.Trim(u.Path, "/") != "" || u.User != nil || u.RawQuery+u.Fragment != "" {
		return nil, errors.New(name + " has to be an address such as https://" + example)
	}
	if u.Scheme == "http" && u.Hostname() != "localhost" {
		return nil, errors.New(name + " has to start with https:// (only localhost works without)")
	}
	return &url.URL{Scheme: u.Scheme, Host: strings.ToLower(u.Host)}, nil
}

// clientIP is who is asking. Only a proxy we trust may name somebody else, and only the last one it didn't add itself counts.
func (c Config) clientIP(remote string, forwarded []string) string {
	host, _, err := net.SplitHostPort(remote)
	if err != nil {
		host = remote
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return host
	}
	trusted := func(a netip.Addr) bool {
		for _, p := range c.Proxies {
			if p.Contains(a.Unmap()) {
				return true
			}
		}
		return false
	}
	list := strings.Split(strings.Join(forwarded, ","), ",")
	for i := len(list) - 1; i >= 0 && trusted(ip); i-- {
		next, err := netip.ParseAddr(strings.TrimSpace(list[i]))
		if err != nil {
			break
		}
		ip = next
	}
	return ip.Unmap().String()
}
