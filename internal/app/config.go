// Package app is the server: who is asking, what they may do, and the answers.
package app

import (
	"errors"
	"net"
	"net/netip"
	"net/url"
	"os"
	"strings"
)

// Config comes from the environment and nowhere else.
type Config struct {
	Public     *url.URL // the address people use
	Port       string
	Files      string
	Data       string
	Proxies    []netip.Prefix // who may say on whose behalf they ask
	OIDCIssuer string
	OIDCID     string
	OIDCSecret string
	OIDCName   string
	NoPasskeys bool
}

func env(name, otherwise string) string {
	if v := strings.TrimSpace(os.Getenv(name)); v != "" {
		return v
	}
	return otherwise
}

// FromEnv reads the settings and says what is wrong with them.
func FromEnv() (Config, error) {
	c := Config{Port: env("PORT", "8080"), Files: env("FILES_DIR", "/files"), Data: env("DATA_DIR", "/data"),
		OIDCIssuer: env("OIDC_ISSUER", ""), OIDCID: env("OIDC_CLIENT_ID", ""), OIDCSecret: env("OIDC_CLIENT_SECRET", ""), OIDCName: env("OIDC_NAME", "Single sign-on"),
		NoPasskeys: env("PASSKEYS", "on") == "off"}
	if f := env("OIDC_CLIENT_SECRET_FILE", ""); f != "" {
		b, err := os.ReadFile(f)
		if err != nil {
			return c, err
		}
		c.OIDCSecret = strings.TrimSpace(string(b))
	}
	u, err := url.Parse(env("PUBLIC_URL", ""))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || strings.Trim(u.Path, "/") != "" {
		return c, errors.New("PUBLIC_URL has to be the address people use, such as https://attic.example.com")
	}
	if u.Scheme == "http" && u.Hostname() != "localhost" {
		return c, errors.New("PUBLIC_URL has to start with https:// (only localhost works without)")
	}
	u.Path = ""
	c.Public = u
	if (c.OIDCIssuer == "") != (c.OIDCID == "") {
		return c, errors.New("OIDC_ISSUER and OIDC_CLIENT_ID belong together")
	}
	if c.NoPasskeys && c.OIDCIssuer == "" {
		return c, errors.New("PASSKEYS=off needs OIDC_ISSUER, or nobody can sign in")
	}
	for _, p := range strings.FieldsFunc(env("TRUSTED_PROXIES", ""), func(r rune) bool { return r == ',' || r == ' ' }) {
		if !strings.Contains(p, "/") {
			if a, err := netip.ParseAddr(p); err == nil {
				c.Proxies = append(c.Proxies, netip.PrefixFrom(a, a.BitLen()))
				continue
			}
		}
		n, err := netip.ParsePrefix(p)
		if err != nil {
			return c, errors.New("TRUSTED_PROXIES: " + p + " is not an address or a range")
		}
		c.Proxies = append(c.Proxies, n)
	}
	return c, nil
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
