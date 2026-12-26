package app

import (
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

// What an owner should know about the server itself: whether it is set up well, and how it is.

const copiesKept = 7

// copyDB keeps the database a second time, once a day: a backup that copies files while Attic is running gets a whole one this way.
func (a *App) copyDB() error {
	dir := filepath.Join(a.cfg.Data, "copies")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	to := filepath.Join(dir, "attic-"+a.now().Format("2006-01-02")+".db")
	if _, err := os.Stat(to); err == nil {
		return nil
	}
	half := filepath.Join(dir, "half.tmp")
	os.Remove(half)
	if _, err := a.db.Exec("VACUUM INTO ?", half); err != nil {
		return err
	}
	if err := os.Chmod(half, 0o600); err != nil {
		return err
	}
	if err := os.Rename(half, to); err != nil {
		return err
	}
	all := a.copies()
	for _, old := range all[:max(0, len(all)-copiesKept)] {
		os.Remove(filepath.Join(dir, old))
	}
	return nil
}

// copies is their names, the oldest first.
func (a *App) copies() (out []string) {
	list, _ := os.ReadDir(filepath.Join(a.cfg.Data, "copies"))
	for _, f := range list {
		if strings.HasPrefix(f.Name(), "attic-") && strings.HasSuffix(f.Name(), ".db") {
			out = append(out, f.Name())
		}
	}
	slices.Sort(out)
	return out
}

func (c *call) system() error {
	a := c.a
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	free, total := a.disk.Free()
	var files, bytes, pages int64
	if err := a.db.QueryRow("SELECT count(*), coalesce(sum(size), 0), count(*) FILTER (WHERE substr(folded, -3) = '.md') FROM files WHERE folder = 0").Scan(&files, &bytes, &pages); err != nil {
		return err
	}
	var copied int64
	if all := a.copies(); len(all) > 0 {
		if st, err := os.Stat(filepath.Join(a.cfg.Data, "copies", all[len(all)-1])); err == nil {
			copied = st.ModTime().Unix()
		}
	}
	out := map[string]any{"version": Version, "started": a.began.Unix(), "memory": mem.Sys - mem.HeapReleased, "address": c.front(), "fixed": a.cfg.Public != nil, "side": a.entrance(c.r) == side, "homeAddress": a.homeAt(), "sharePort": a.cfg.SharePort, "passkeys": !a.cfg.NoPasskeys, "ntfy": a.cfg.Ntfy, "servers": a.cfg.Servers,
		"files": files, "bytes": bytes, "pages": pages, "free": free, "total": total, "copied": copied, "you": c.ip, "home": a.cfg.home(c.r), "caged": caged(), "root": os.Geteuid() == 0}
	reads, err := a.readingNow()
	if err != nil {
		return err
	}
	out["reading"] = reads
	if a.cfg.Share != nil {
		out["shareAddress"] = a.cfg.Share.String()
	}
	if a.cfg.OIDCIssuer != "" {
		out["provider"] = a.cfg.OIDCName
	}
	// somebody stands in front and says for whom, and nobody has told Attic to believe it: then everybody looks like the proxy
	if host, _, err := net.SplitHostPort(c.r.RemoteAddr); err == nil && len(c.r.Header.Values("X-Forwarded-For")) > 0 {
		if ip, err := netip.ParseAddr(host); err == nil && !slices.ContainsFunc(a.cfg.Proxies, func(p netip.Prefix) bool { return p.Contains(ip.Unmap()) }) {
			out["proxy"] = ip.Unmap().String()
		}
	} else if c.r.Header.Get("X-Forwarded-Proto")+c.r.Header.Get("X-Forwarded-Host")+c.r.Header.Get("X-Real-Ip") != "" {
		out["mute"] = true // a proxy that doesn't say who is asking
	}
	return c.json(out)
}

// known says whether this browser has been in before, and remembers it for a year.
func (c *call) known(p *Person) bool {
	id := strconv.FormatInt(p.ID, 10)
	name, value := "attic-knows-"+id, hash(string(c.a.secret)+" knows "+id)
	old := c.cookie(name)
	c.setCookie(name, value, 365*24*time.Hour)
	return equal([]byte(old), []byte(value))
}
