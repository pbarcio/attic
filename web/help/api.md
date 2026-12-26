# Scripts and the API

Whatever the website does with files, pages and links, a script can do too. This page is how it works, with examples to begin with. Every address with all its words is in the [API reference](reference.md), where you can also try it out.

## The first question

Make a key under Account, “Keys for apps”, and say there what it may do. It is shown once. Then:

```bash
curl -H "Authorization: Bearer attic_…" \
  "https://attic.example.com/api/files?space=mine&path=Reports"
```

```json
{
  "items": [
    {
      "space": "mine",
      "path": "Reports/2026.pdf",
      "name": "2026.pdf",
      "size": 482113,
      "time": 1766620800
    }
  ]
}
```

## How it works

- **Where things are.** `space` is `mine` (your files) or `shared` (the folder everybody shares), or something that one other person shares with you: that has a name such as `with-7`, which you find in the list of `shared`. `path` is the way from there, such as `Reports/2026.pdf`, and empty for the top. In an address it has to be encoded: `%20` for a space, `%26` for &.
- **Questions with a body** are JSON, with `Content-Type: application/json`. A word Attic doesn’t know there is an error, so that a typing mistake doesn’t pass unseen.
- **Times** are seconds since 1970, sizes are bytes.
- **What a key may.** *Look*, *change* or *share*; each can do what the one before can. A key for one folder finds nothing (404) outside of it, and can’t use what looks at everything.
- **Nothing is lost.** What a script replaces stays as an earlier version, and what it throws away is in the trash for 30 days. A key can’t delete anything for good.

## A script that keeps a page up to date

For a table, a status, a list that is made anew every hour. The script writes the whole page; what was there before is in its history.

```python
import os
import requests

ATTIC = "https://attic.example.com"
PAGE = {"space": "mine", "path": "Documents/Games/Scores.md"}

attic = requests.Session()
attic.headers["Authorization"] = "Bearer " + os.environ["ATTIC_KEY"]


def update_page(text: str) -> None:
    page = attic.get(f"{ATTIC}/api/page", params=PAGE, timeout=30)
    page.raise_for_status()
    # rev says which state of the page this is about. If somebody writes in
    # between, the answer is 409 and nothing of theirs is lost: run it again.
    saved = attic.put(f"{ATTIC}/api/page", json={**PAGE, "text": text, "base": page.json()["rev"]}, timeout=30)
    saved.raise_for_status()


update_page("| Player | Points |\n| --- | --- |\n| Sam | 12 |\n")
```

A key that may *change*, only for the folder `Documents/Games`, is enough for that.

### If the script wrote to Outline before

| Outline | Attic |
| --- | --- |
| `documents.info` | [`GET /api/page`](reference.md#readPage): `text` is the page. It is found by its `path`, not by an id |
| `documents.update` | [`PUT /api/page`](reference.md#savePage), with the `rev` of `GET /api/page` as `base` |
| `documents.create` | [`POST /api/pages`](reference.md#newPage) |
| `documents.list` | [`GET /api/pages`](reference.md#listPages) |
| `documents.search` | [`GET /api/inside`](reference.md#searchPages) |
| `documents.move` | [`POST /api/pages/move`](reference.md#movePage) |
| `documents.delete` | [`POST /api/pages/trash`](reference.md#trashPage) |

The title isn’t part of the text in either of them. If somebody moves the page or gives it another title, its path changes, and the script has to know the new one.

## Putting a file into Attic

```bash
curl -T scan.pdf -H "Authorization: Bearer attic_…" \
  "https://attic.example.com/api/raw?space=mine&path=Scans/scan.pdf&folders=1"
```

If there is one of that name, nothing happens and the answer is 409 `exists`. With `&how=replace` it takes its place, and the old one stays as an earlier version. With `&how=both` it gets a number, `scan (2).pdf`.

For a backup every night, as a line for cron:

```bash
0 3 * * *  tar czf - /srv/app | curl -fsS -T - -H "Authorization: Bearer attic_…" "https://attic.example.com/api/raw?space=mine&path=Backups/app-$(date +\%F).tar.gz&folders=1"
```

A proxy in front may refuse what is larger than 100 MB; Cloudflare does. Then send it in pieces:

```python
import hashlib
import os
import requests

ATTIC = "https://attic.example.com"
attic = requests.Session()
attic.headers["Authorization"] = "Bearer " + os.environ["ATTIC_KEY"]


def upload(file: str, folder: str) -> str:
    size = os.path.getsize(file)
    up = attic.post(f"{ATTIC}/api/uploads", timeout=30, json={
        "space": "mine", "folder": folder, "name": os.path.basename(file), "size": size, "how": "both"})
    up.raise_for_status()
    up = up.json()  # at is more than 0 if this file broke off before
    with open(file, "rb") as f:
        while up["at"] < size:
            f.seek(up["at"])
            piece = f.read(up["piece"])
            r = attic.put(f"{ATTIC}/api/uploads/{up['id']}", params={"at": up["at"]}, data=piece, timeout=300,
                          headers={"X-Piece-Sha256": hashlib.sha256(piece).hexdigest()})
            r.raise_for_status()
            up["at"] = r.json()["at"]
    done = attic.post(f"{ATTIC}/api/uploads/{up['id']}/done", timeout=60)
    done.raise_for_status()
    return done.json()["path"]


print(upload("film.mp4", "Films"))
```

## Fetching everything

```bash
curl -OJ -H "Authorization: Bearer attic_…" "https://attic.example.com/api/zip?space=mine&path=Documents"
```

## A link for somebody

```bash
curl -H "Authorization: Bearer attic_…" -H "Content-Type: application/json" \
  -d '{"kind": "files", "items": [{"space": "mine", "path": "Reports/2026.pdf"}], "password": "correct horse"}' \
  "https://attic.example.com/api/shares"
```

The answer has the `link`. The key has to be allowed to share for this.

## When something goes wrong

The status is 400 or more, and the answer has one word that says why: `{"error": "exists"}`. Some have more in `params`. The usual ones:

| Status | Error | What it means |
| --- | --- | --- |
| 400 | `question` | Something is missing, or a word in it Attic doesn’t know |
| 401 | `signin` | No key, or one that doesn’t work any more |
| 403 | `scope` | The key may not do that |
| 404 | `gone` | It isn’t there, or not for this key |
| 409 | `exists` | There is something with that name already |
| 409 | `changed` | Somebody else has changed the page |
| 507 | `quota`, `full` | Your room, or the disk, is full |

Each address in the [reference](reference.md) says which ones it knows.

## WebDAV

`https://attic.example.com/dav/` is for programs that open Attic like a disk: the Finder, Cyberduck, rclone, a scanner. Any name will do, and the key is the password. What is replaced there becomes an earlier version, and what is deleted goes into the trash, as everywhere in Attic.
