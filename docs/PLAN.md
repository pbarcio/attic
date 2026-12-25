# Attic: the plan

Your files, pages and share links on a server you run. Pictures of the main screens: `design/`.

## Decided

| | |
|---|---|
| Name | Attic |
| Who it is for | Anybody who runs their own server. One public iPhone app that connects to any Attic server |
| SFTP | Attic connects *out* to a server to grab a file. It is not an SFTP server itself |
| Look | The Stories look: colors, font, sidebar, cards, light and dark |
| Memory | Low is a requirement, not a wish (see "Memory") |

## What it replaces

- **Share links and requests for files**, as Pingvin Share does them.
- **Pages**, as in Outline.
- **Google Drive, Dropbox, iCloud Drive**: files. Photos are better off in Immich.

## How it is built

- **One container, one program**, written in Go. SQLite for the database. No Postgres, no Redis.
- **The website** is plain JavaScript and CSS like Stories, served by the same program.
- **Two folders:**
  - `/files`: your files, with their real names, in real folders. Pages are Markdown files in here too. The trash and old
    versions are in a hidden `.attic` folder beside them, so deleting never copies anything. Fine on slow, large disks.
  - `/data`: the database and thumbnails. Small; belongs on a fast disk, so looking around doesn't wake the large ones.
- If Attic is gone tomorrow, `/files` is still a normal folder of files.
- Files changed outside Attic (over the network share, for example) are noticed and show up by themselves.

### Memory

- Target: under 50 MB idle, under 150 MB while uploading, with a container limit of 256 MB. Not measured yet; a test
  measures it from the first version on, and a change that breaks it does not go in.
- Files are streamed, never loaded whole. ZIP downloads are made while they are sent.
- Thumbnails, text from PDFs and text recognition run as short separate programs, one at a time, and end when done.
- Not in the box, because each can need more memory than all of Attic: office editing in the browser, an always-on
  virus scanner. Both could be optional extras for people who want them.

## Signing in

Attic has to be safe on its own, because other people will not have Pocket ID, Tinyauth or Cloudflare in front of it.

- **Passkeys built in**, so a new server works without anything else.
- **Any OpenID Connect provider**: Pocket ID first, others the same way. A setting turns off everything but the provider.
- No passwords for accounts at all. A recovery code is shown once at setup.
- The first start prints a one-time setup code in the log, so nobody can claim a fresh server before its owner does.
- The iPhone app signs in through the browser and gets its own key, which can be revoked on the website. A QR code
  on the website connects a phone in one go .

## SFTP: grabbing a file from a server

"Servers" in the sidebar. Add one, look around, then download a file or copy it into Attic.

There are two ways in, because a browser cannot speak SFTP and a phone can:

| | iPhone app | Website |
|---|---|---|
| Who connects | The phone itself | The Attic server |
| Where the key is | On the phone only (Keychain, Face ID) | On the server, encrypted |
| Works | At home or over a VPN | At home or over a VPN; off by default on a public address |

Rules for both:
- Read only unless you turn on writing for that server.
- Keys rather than passwords. Attic makes the key; you paste the public half on the server.
- The server's fingerprint is remembered. If it changes, Attic stops and says so.
- On the website only the owner can add servers, and opening one asks for the passkey again.

**A login of its own.** Where SSH only lets `root` in, the key in Attic could read everything on that server. The help
explains how to set up a login that sees only certain folders, read only.

## Security

1. **One door.** Every request, from the website, the app, a share link or the API, goes through the same permission
   check. Similar apps were broken because a fix went into one handler and not its neighbour.
2. **No way out of the folder.** File access goes through Go's `os.Root`, which refuses paths and symlinks that lead
   outside. It does not guard against mounted folders, so the container only mounts what it needs.
3. **Two addresses.** One for people who sign in, one that can do nothing but open share links. One address also works
   for people who only have one.
4. **Uploads cannot attack you.** Files are sent with headers that stop them running as a web page; HTML and SVG are
   never opened on the signed-in address.
5. **Share links** are long and random, stop working after 7 days unless you say otherwise, and passwords are rate limited.
6. **Files from strangers** (requests) land in a separate folder with a size limit, a file limit and an end date.
7. **Container:** not root, read-only system, no extra rights, only its own two folders.
8. **Passkey again** before deleting a lot, exporting everything, adding a server or changing sign-in.
9. **Activity log**, list of devices, "sign out everywhere", a notification for a new device.
10. **Tests that attack it**: every new address needs one, or the build fails.
11. A security policy and signed releases, since others will run it.

**End-to-end encrypted shares** put the key in the part of the link that browsers never send. Neither Attic nor
Cloudflare can read them. They have no previews and are not searched.

## Uploads

Sent in pieces and picked up again after a break. Cloudflare allows 100 MB per request on its Free and Pro plans, so the
pieces stay well below that. A checksum at the end proves the file arrived whole.

## Build order

Each step is usable by itself and gets tested in a real household before the next one starts.

**1. Files.** Sign-in, folders, resumable upload, previews, trash, versions, search by name, storage limits, activity log,
the memory test, the attack tests.
*Done when:* a 10 GB upload survives a dropped connection, and idle memory is under 50 MB.

**2. Sharing.** Links with password, end date and view limit; requests for files; the shares page; notifications; QR codes;
galleries; end-to-end encryption.
*Done when:* nothing else has been needed for sharing for two weeks.

**3. Documents.** The editor (tables, code, checklists, callouts, math, diagrams, images), nested pages, links between
pages, history, templates, search inside, export, the Outline import.
*Done when:* a real Outline is over with nesting, images and history, compared page by page by a script.

**4. Servers and connections.** SFTP on the website, WebDAV (so Finder can open Attic), the API with a reference, MCP
for Claude, import from Google Drive, Dropbox and iCloud exports.

**5. Public release.** Setup page, help, a sample `docker-compose.yml`, a demo server, security policy, Unraid template.

**6. iPhone and iPad app.** Connect to any server, files, pages, shares, SFTP from the phone, document scanner, share
sheet, offline files, Face ID, and Attic inside Apple's Files app. Apple needs a demo server for review.

**Later:** the same Files integration on the Mac, text recognition, voice memo transcripts, web clipper, comments, offline
editing, folder rules, files by email.

## Left out on purpose

- Photo backup: Immich does it.
- Two people typing on the same page at once: households hardly do it. Attic warns when somebody else
  has changed the page and keeps both versions.
- Office editing in the browser and an always-on virus scanner: memory.

## Backups

Attic can lose nothing that is also somewhere else. The setup page says so, and shows whether `/files` and `/data` were
backed up lately if it can tell.

## Open

- **The name in the App Store.** "Attic" is also a cache server for Nix and a Mac photo backup tool. No file app of that
  name turned up, but neither the App Store nor trademarks have been checked properly.
- **License:** MIT when it is released.
