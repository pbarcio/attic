# The addresses for scripts

Everything the website does goes through these addresses, and a script can use them too. It needs a key: make one under Account, “Keys for apps”, and say there what it may do.

```bash
curl -H "Authorization: Bearer attic_…" "https://attic.example.com/api/files?space=mine&path=Reports"
```

## How it works

- **Where things are.** `space` is `mine` (your files) or `shared` (the folder everybody shares). `path` is the way from there, such as `Reports/2026.pdf`, and empty for the top. In an address it has to be encoded: `%20` for a space, `%26` for &.
- **Questions with a body** are JSON, with `Content-Type: application/json`. A word Attic doesn’t know there is an error, so that a typing mistake doesn’t pass unseen.
- **A thing** is `{"space": "mine", "path": "Reports/2026.pdf"}`.
- **Times** are seconds since 1970, sizes are bytes.
- **When something goes wrong** the status is 400 or more, and the answer says why: `{"error": "exists"}`. The words are [further down](#When-something-goes-wrong).
- **What a key may.** *Look* is enough for everything marked look; *change* for change too; *share* for everything. A key that is only for one folder can’t use what is marked with a star, because that looks at everything, and finds nothing (404) outside of its folder.

## Files

| Address | May | What it does |
| --- | --- | --- |
| `GET /api/files?space=&path=` | look | What is in a folder: `{"items": [{"path", "name", "folder", "size", "time", …}]}` |
| `GET /api/raw?space=&path=` | look | The file itself. Parts of it too, with `Range`. `&download=1` makes a browser save it |
| `PUT /api/raw?space=&path=` | change | Writes a file in one go; the body is the file. More [below](#Putting-a-file-into-Attic) |
| `GET /api/thumb?space=&path=` | look | A small picture (WebP) of a picture or a PDF. `&large=1` for one that fills a screen |
| `GET /api/zip?space=&path=` | look | Folders and files as one ZIP. `path` can be there several times |
| `POST /api/folders` | change | `{"space", "path", "name"}` makes a folder in the folder `path`; answers with its `path` |
| `POST /api/move` | change | `{"items": [things], "to": thing}`, for a single one also `"name"`. Links and favorites go along |
| `POST /api/copy` | change | `{"items": [things], "to": thing}` |
| `POST /api/trash` | change | `{"items": [things]}`; answers with `ids`. They stay for 30 days |
| `GET /api/trash` | look \* | What is in the trash |
| `POST /api/trash/restore` | change \* | `{"ids": [ … ]}` brings them back; answers with the `paths` |
| `GET /api/versions?space=&path=` | look | Earlier versions of a file |
| `GET /api/versions/{id}` | look \* | An earlier version itself |
| `POST /api/versions/{id}/restore` | change \* | Makes it the file again; what is there now becomes a version |
| `GET /api/search?q=` | look \* | Files and folders by their name |
| `GET /api/recent` | look \* | What came last |
| `GET /api/favorites` | look \* | The favorites |
| `GET /api/me` | look \* | Your name, and how much room there is: `used`, `quota`, `free` |

### Putting a file into Attic

```bash
curl -T scan.pdf -H "Authorization: Bearer attic_…" \
  "https://attic.example.com/api/raw?space=mine&path=Scans/scan.pdf&folders=1"
```

- `how=ask`, or nothing: if there is one of that name, the answer is 409 `exists`, and nothing happens.
- `how=replace`: it takes the place of the one that is there, which stays as an earlier version.
- `how=both`: it gets a number, `scan 2.pdf`. The answer says the `path`.
- `folders=1`: makes the folders on the way if they aren’t there.
- `time=1766620800`: when the file was last changed.

Nobody sees the file before all of it has arrived.

### Large files, in pieces

For files of many gigabytes, or a connection that breaks. An upload that was interrupted goes on where it stopped, for a week.

| Address | May | What it does |
| --- | --- | --- |
| `POST /api/uploads` | change | `{"space", "path", "name", "size", "time", "how"}`; `path` is the folder. Answers with `id`, and with `piece`, how large a piece may be |
| `GET /api/uploads/{id}` | change | How far it is: `at` |
| `PUT /api/uploads/{id}?at=` | change | A piece, from the byte `at` on. The header `X-Piece-Sha256` has its SHA-256 (hexadecimal), so that Attic notices damage on the way |
| `POST /api/uploads/{id}/done` | change | All of it is there: now it becomes a file. Answers with its `path` |
| `DELETE /api/uploads/{id}` | change | Never mind |

## Documents

A page is a Markdown file in the folder `Documents`, so everything above works for pages too. These addresses do what the editor does: they keep the history, and notice when somebody else has written.

| Address | May | What it does |
| --- | --- | --- |
| `GET /api/pages` | look \* | All pages and collections |
| `GET /api/page?space=&path=` | look | A page: its `text`, its `rev`, and `from`, the pages that link to it |
| `POST /api/pages` | change | `{"space", "dir", "title", "text"}` makes a page in the folder `dir`; answers with `path` and `rev` |
| `PUT /api/page` | change | `{"space", "path", "text", "base"}`; `base` is the `rev` from which you began. If somebody has written since, the answer is 409 `changed`, and nothing is lost |
| `POST /api/pages/move` | change \* | `{"space", "path", "title", "to"}`: another title or another place. Links to it follow |
| `POST /api/pages/trash` | change \* | `{"space", "path"}`, with the pages below it |
| `PUT /api/pages/order` | change \* | `{"space", "dir", "names": [ … ]}`: the order in the list |
| `GET /api/inside?q=` | look \* | Searches in what is written |

## Links

| Address | May | What it does |
| --- | --- | --- |
| `GET /api/shares` | share \* | Your links |
| `POST /api/shares` | share | Makes one; answers with `id` and `link` |
| `PUT /api/shares/{id}` | share \* | Changes it: the same words as when making one, `password` only if it is to change |
| `DELETE /api/shares/{id}` | share \* | Ends it |
| `GET /api/shares/{id}/qr` | share \* | The link as a QR code (PNG) |

For files: `{"kind": "files", "items": [things]}`. For a page on which others send you files: `{"kind": "request", "title": "Photos", "to": thing}`, and if you like `maxFiles` and `maxBytes`. Both know `title`, `message`, `password`, `expires` (a time), `views` (how often it can be opened), `notify` (tell me when it is), `off` (paused) and `name` (a link one can remember; it needs a password).

### Short links

| Address | May | What it does |
| --- | --- | --- |
| `GET /api/shorts` | share \* | Your short links, with how often each was opened |
| `POST /api/shorts` | share \* | Makes one; answers with `id` and `link` |
| `PUT /api/shorts/{id}` | share \* | Changes it; without `url` it goes on leading where it did |
| `DELETE /api/shorts/{id}` | share \* | Deletes it |
| `GET /api/shorts/{id}/qr` | share \* | The link as a QR code (PNG) |

`{"url": "https://example.org/a/very/long/address"}` is enough. If you like: `name` (instead of random letters), `title` (only you see it), `expires` (a time) and `off` (paused).

## When something goes wrong

| Status | Error | What it means |
| --- | --- | --- |
| 401 | `signin` | No key, or one that doesn’t work any more |
| 403 | `scope` | The key may not do that |
| 404 | `gone` | It isn’t there, or not for this key |
| 409 | `exists` | There is something with that name already |
| 409 | `changed` | Somebody else has changed the page |
| 409 | `offset` | The upload is somewhere else: go on from `at` |
| 400 | `name`, `question`, `space`, `size`, `broken` | Something in the question isn’t right |
| 413 | `big` | Too much at once |
| 507 | `quota`, `full` | Your room, or the disk, is full |
| 429 | `wait` | Too many tries. Wait a quarter of an hour |

## WebDAV

`https://attic.example.com/dav/` is for programs that open Attic like a disk: the Finder, Cyberduck, rclone, a scanner. Any name will do, and the key is the password. What is replaced there becomes an earlier version, and what is deleted goes into the trash, as everywhere in Attic.

## Claude and other assistants

`POST https://attic.example.com/mcp` speaks MCP (streamable HTTP, without sessions). An assistant finds, reads and writes there with the same key and the same limits. For Claude Code:

```bash
claude mcp add --transport http attic https://attic.example.com/mcp \
  --header "Authorization: Bearer attic_…"
```

A key that may only look is a good beginning. What is in files and pages can come from anybody, and an assistant may take it for an instruction: give it no more than it needs, or one folder.
