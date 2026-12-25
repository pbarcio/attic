# Keys for apps

A key lets a program in without your passkey. Make one for each, under Account, “Keys for apps”, so that you can take back one without the others noticing.

## What it may do

- **Look and download** is enough for a backup, or an assistant that only answers questions.
- **Also add, change and throw away** is for scripts, scanners and the Finder. What is replaced stays as an earlier version, and what is deleted is in the trash for 30 days.
- **Also make links** opens things to others. Few programs need that.

A key can be for one folder only. It then finds nothing outside, not even the names. If the folder gets another name, the key goes along. “Only from home” means your own network or your VPN: somebody who steals the key can’t use it from elsewhere.

A key can never sign in on the website, make other keys, invite people, or open servers.

## Claude

```bash
claude mcp add --transport http attic https://attic.example.com/mcp \
  --header "Authorization: Bearer attic_…"
```

Then ask: “What did I write about the heating?”, “Put these notes on a new page in House.” [Claude and MCP](mcp.md) has the settings for other programs, and what an assistant can do here.

What is in your files and pages can come from anybody. An assistant may take it for an instruction, so give it no more than it needs.

## A Mac, as a disk

In the Finder choose Go, Connect to Server, and enter `https://attic.example.com/dav/`. Any name will do, and the key is the password. Files are read and written over the network each time, so it is good for moving things and not for working on large ones.

## Windows and other programs

Cyberduck, WinSCP, rclone and many scanners speak WebDAV, with the same address and password. For rclone:

```ini
[attic]
type = webdav
url = https://attic.example.com/dav/
vendor = other
user = sam
pass = (rclone obscure attic_…)
```

Windows’ own “Map network drive” works too, but stops at files over 50 MB.

## Scripts

```bash
curl -T report.pdf -H "Authorization: Bearer attic_…" \
  "https://attic.example.com/api/raw?space=mine&path=Reports/report.pdf&how=replace&folders=1"
```

[Scripts and the API](api.md) has more examples, and the [reference](reference.md) every address.
