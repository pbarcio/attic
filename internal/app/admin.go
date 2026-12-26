package app

import (
	"database/sql"
	"strconv"
	"strings"
	"time"
)

// ---- somebody's own account

func (c *call) me() error {
	used, err := c.a.used(c.p.Slug)
	if err != nil {
		return err
	}
	free, _ := c.a.disk.Free()
	var topic string
	if err := c.a.db.QueryRow("SELECT ntfy FROM people WHERE id = ?", c.p.ID).Scan(&topic); err != nil {
		return err
	}
	if c.s.Kind == "key" { // the topic is a secret, and none of its business
		topic = ""
	}
	late := false
	if c.p.Role == "owner" {
		late = c.a.backupLateNow(c.a.backupState())
	}
	out := map[string]any{"backupLate": late, "topic": topic, "ntfy": c.a.cfg.Ntfy, "name": c.p.Name, "role": c.p.Role, "servers": c.p.Role == "owner" && c.a.cfg.Servers != "off", "used": used, "quota": c.p.Quota, "free": max(free-spare, 0), "fresh": c.a.now().Unix()-c.s.Fresh < int64(freshFor.Seconds())}
	if c.p.Role == "owner" && c.s.Kind == "web" && !c.a.cfg.Demo {
		if out["steps"], err = c.steps(used); err != nil {
			return err
		}
	}
	return c.json(out)
}

// steps is what somebody with a new server has done already of what everybody does first. After two weeks nobody is asked any more.
func (c *call) steps(used int64) (map[string]bool, error) {
	var since, phones int64
	if err := c.a.db.QueryRow("SELECT created, (SELECT count(*) FROM sessions WHERE person = p.id AND kind = 'app') FROM people p WHERE id = ?", c.p.ID).Scan(&since, &phones); err != nil || c.a.now().Unix()-since > 14*86400 {
		return nil, err
	}
	_, err := c.a.backupTarget()
	return map[string]bool{"files": used > 0, "address": c.a.public() != nil, "phone": phones > 0, "backup": err == nil}, nil
}

func (c *call) rename() error {
	var q struct{ Name string }
	if err := c.read(&q); err != nil {
		return err
	}
	name, err := personName(q.Name)
	if err != nil {
		return err
	}
	_, err = c.a.db.Exec("UPDATE people SET name = ? WHERE id = ?", name, c.p.ID)
	return err
}

func (c *call) signOut() error {
	c.setCookie("attic", "", 0)
	_, err := c.a.db.Exec("DELETE FROM sessions WHERE id = ?", c.s.ID)
	return err
}

func (c *call) devices() error {
	rows, err := c.a.db.Query("SELECT id, kind, name, ip, created, seen FROM sessions WHERE person = ? AND kind <> 'key' AND app = 0 ORDER BY seen DESC", c.p.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, created, seen int64
		var kind, name, ip string
		if err := rows.Scan(&id, &kind, &name, &ip, &created, &seen); err != nil {
			return err
		}
		out = append(out, map[string]any{"id": id, "kind": kind, "name": name, "ip": ip, "created": created, "seen": seen, "this": id == c.s.device()})
	}
	return c.json(map[string]any{"items": out})
}

func (c *call) id() int64 { n, _ := strconv.ParseInt(c.r.PathValue("id"), 10, 64); return n }

func (c *call) deviceOut() error {
	_, err := c.a.db.Exec("DELETE FROM sessions WHERE id = ? AND person = ? AND kind <> 'key'", c.id(), c.p.ID)
	return err
}

func (c *call) devicesOut() error {
	_, err := c.a.db.Exec("DELETE FROM sessions WHERE person = ?1 AND id <> ?2 AND app <> ?2 AND kind <> 'key'", c.p.ID, c.s.device())
	c.note("signoutall", "", "", "")
	return err
}

func (c *call) ways() error {
	rows, err := c.a.db.Query("SELECT id, name, created, used FROM passkeys WHERE person = ? ORDER BY created", c.p.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	keys := []map[string]any{}
	for rows.Next() {
		var id, created, used int64
		var name string
		if err := rows.Scan(&id, &name, &created, &used); err != nil {
			return err
		}
		keys = append(keys, map[string]any{"id": id, "name": name, "created": created, "used": used})
	}
	var linked int
	if err := c.a.db.QueryRow("SELECT count(*) FROM identities WHERE person = ?", c.p.ID).Scan(&linked); err != nil {
		return err
	}
	var password string
	if err := c.a.db.QueryRow("SELECT password FROM people WHERE id = ?", c.p.ID).Scan(&password); err != nil {
		return err
	}
	return c.json(map[string]any{"passkeys": keys, "linked": linked > 0, "password": password != "" && c.a.cfg.Public == nil, "sideDoor": c.a.cfg.Public == nil})
}

// keepOneWay runs a change and takes it back if there would be no way left to sign in.
func (c *call) keepOneWay(q string, args ...any) error {
	tx, err := c.a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(q, args...); err != nil {
		return err
	}
	var left int
	// a password is one only where there is a side door, and a passkey only where there is a front door
	if err := tx.QueryRow("SELECT ?2 * (SELECT count(*) FROM passkeys WHERE person = ?1) + (SELECT count(*) FROM identities WHERE person = ?1) + ?3 * (SELECT count(*) FROM people WHERE id = ?1 AND password <> '')", c.p.ID, c.a.public() != nil, c.a.cfg.Public == nil).Scan(&left); err != nil {
		return err
	}
	if left == 0 {
		return no(409, "lastway")
	}
	return tx.Commit()
}
func (c *call) keyDrop() error {
	return c.keepOneWay("DELETE FROM passkeys WHERE id = ? AND person = ?", c.id(), c.p.ID)
}
func (c *call) unlink() error {
	return c.keepOneWay("DELETE FROM identities WHERE person = ?", c.p.ID)
}

// ---- for the owner

func (c *call) people() error {
	rows, err := c.a.db.Query("SELECT p.id, p.name, p.slug, p.role, p.quota, p.disabled, p.created, coalesce((SELECT max(seen) FROM sessions s WHERE s.person = p.id), 0) FROM people p ORDER BY p.created")
	if err != nil {
		return err
	}
	type one struct {
		id, quota, created, seen int64
		name, slug, role         string
		disabled                 bool
	}
	var list []one
	for rows.Next() {
		var o one
		if err := rows.Scan(&o.id, &o.name, &o.slug, &o.role, &o.quota, &o.disabled, &o.created, &o.seen); err != nil {
			rows.Close()
			return err
		}
		list = append(list, o)
	}
	rows.Close()
	out := []map[string]any{}
	for _, o := range list {
		used, err := c.a.used(o.slug)
		if err != nil {
			return err
		}
		out = append(out, map[string]any{"id": o.id, "name": o.name, "folder": o.slug, "role": o.role, "quota": o.quota, "disabled": o.disabled, "created": o.created, "seen": o.seen, "used": used, "you": o.id == c.p.ID})
	}
	inv, err := c.a.db.Query("SELECT rowid, name, role, expires FROM invites WHERE expires > ? ORDER BY created DESC", c.a.now().Unix())
	if err != nil {
		return err
	}
	defer inv.Close()
	invites := []map[string]any{}
	for inv.Next() {
		var id, expires int64
		var name, role string
		if err := inv.Scan(&id, &name, &role, &expires); err != nil {
			return err
		}
		invites = append(invites, map[string]any{"id": id, "name": name, "role": role, "expires": expires})
	}
	shared, err := c.a.used(Shared)
	if err != nil {
		return err
	}
	free, total := c.a.disk.Free()
	return c.json(map[string]any{"people": out, "invites": invites, "shared": shared, "free": free, "total": total})
}

func role(r string) error {
	if r != "owner" && r != "person" {
		return no(400, "question")
	}
	return nil
}

func (c *call) invite() error {
	var q struct {
		Name, Role string
		Quota      int64
	}
	if err := c.read(&q); err != nil {
		return err
	}
	name, err := personName(q.Name)
	if err != nil {
		return err
	}
	if err := role(q.Role); err != nil || q.Quota < 0 {
		return no(400, "question")
	}
	key, now := token(), c.a.now()
	expires := now.Add(7 * 24 * time.Hour).Unix()
	if _, err := c.a.db.Exec("INSERT INTO invites (hash, name, role, quota, by, created, expires) VALUES (?, ?, ?, ?, ?, ?, ?)", hash(key), name, q.Role, q.Quota, c.p.ID, now.Unix(), expires); err != nil {
		return err
	}
	c.note("invite", "", "", name)
	return c.json(map[string]any{"link": c.base() + "/#/join/" + key, "expires": expires})
}

func (c *call) inviteDrop() error {
	_, err := c.a.db.Exec("DELETE FROM invites WHERE rowid = ?", c.id())
	return err
}

func (c *call) personChange() error {
	var q struct {
		Role     string
		Quota    int64
		Disabled bool
	}
	if err := c.read(&q); err != nil {
		return err
	}
	if err := role(q.Role); err != nil || q.Quota < 0 {
		return no(400, "question")
	}
	return c.keepOneOwner(func(tx *sql.Tx) error {
		if _, err := tx.Exec("UPDATE people SET role = ?, quota = ?, disabled = ? WHERE id = ?", q.Role, q.Quota, q.Disabled, c.id()); err != nil {
			return err
		}
		if q.Disabled {
			if _, err := tx.Exec("DELETE FROM sessions WHERE person = ?", c.id()); err != nil {
				return err
			}
		}
		c.note2(tx, "person")
		return nil
	})
}

// personDrop removes the person. Their folder stays on the disk: deleting somebody's files is nothing for a button.
func (c *call) personDrop() error {
	if c.id() == c.p.ID {
		return no(409, "yourself")
	}
	return c.keepOneOwner(func(tx *sql.Tx) error {
		if _, err := tx.Exec("DELETE FROM people WHERE id = ?", c.id()); err != nil {
			return err
		}
		c.note2(tx, "persongone")
		return nil
	})
}

func (c *call) keepOneOwner(do func(*sql.Tx) error) error {
	tx, err := c.a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := do(tx); err != nil {
		return err
	}
	var owners int
	if err := tx.QueryRow("SELECT count(*) FROM people WHERE role = 'owner' AND disabled = 0").Scan(&owners); err != nil {
		return err
	}
	if owners == 0 {
		return no(409, "lastowner")
	}
	return tx.Commit()
}

// activity is what somebody has done, and what others did in the files of theirs. The owner sees who did what, but of other people's own folders only that something happened, not with which file.
func (c *call) activity() error {
	before, _ := strconv.ParseInt(c.query("before"), 10, 64)
	if before <= 0 {
		before = 1 << 62
	}
	mine := c.query("who") != "all" || c.p.Role != "owner"
	rows, err := c.a.db.Query("SELECT id, at, person, who, what, space, path, detail, ip, via FROM activity WHERE id < ? AND (? = 0 OR person = ? OR space = ?) ORDER BY id DESC LIMIT 100", before, mine, c.p.ID, c.p.Slug)
	if err != nil {
		return err
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, at, whose int64
		var name, what, space, path, detail, ip, via string
		if err := rows.Scan(&id, &at, &whose, &name, &what, &space, &path, &detail, &ip, &via); err != nil {
			return err
		}
		line := map[string]any{"id": id, "at": at, "who": name, "you": whose == c.p.ID, "what": what, "detail": detail, "ip": ip, "via": via}
		if space != "" {
			name, at := c.named(space, path)
			if line["space"], line["path"] = name, at; name == "" {
				delete(line, "space")
				delete(line, "path")
				line["detail"], line["private"] = "", true
			} else if strings.HasPrefix(name, circlePrefix) || whose != c.p.ID && space == c.p.Slug { // where it was before is only for whoever it belongs to
				line["detail"] = detail[strings.LastIndexByte(detail, '/')+1:]
			}
		}
		if whose != c.p.ID && c.p.Role != "owner" {
			line["ip"], line["via"] = "", ""
		}
		out = append(out, line)
	}
	return c.json(map[string]any{"items": out})
}
