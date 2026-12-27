# Where the work stands

Read this first when going on. The plan is in PLAN.md; every step there ends up as a line here.

## Step 1: files
- [x] Files on the disk (`internal/disk`): nothing leaves its folder; upload in pieces, versions, trash
- [x] Database (`internal/db`)
- [x] Sign-in: setup code, passkeys, OpenID Connect, recovery code, invitations, devices, "is it still you?"
- [x] Addresses for files, search, favorites, versions, trash, ZIP, small pictures, people, activity
- [x] Tests that attack all of it (`internal/app/app_test.go`)
- [x] Test of the sign-in with a provider (a pretend one that also cheats, `provider_test.go`)
- [x] Website (`web/`: plain modules, no build step, no HTML out of strings)
- [x] Docker image (102 MB); 13 MB of memory idle, 23 MB at the most during a 10 GB upload with the server killed twice
- [x] Running at home, over the VPN only

## Step 2: sharing
- [x] Links: password, end date, view limit, name, message, pause, "tell me", QR code; they follow files that move
- [x] Requests for files, with limits and a folder for each sender
- [x] An address (`SHARE_URL`) and a port (`SHARE_PORT`) that know nothing but share links
- [x] Short links (`short.go`): a short address for a long one, with a name or without, that can lead somewhere else later
- [x] Notifications through ntfy
- [x] End-to-end encrypted links ("Send something sealed"): encrypted and opened in the browser, damage and cut-off files are noticed

## Step 3: documents
- [x] Pages are Markdown files in `Documents`; pages below a page and its pictures are in the folder beside it
- [x] The server's part: list, order, saving with "somebody else wrote", history, links that follow, search inside
- [x] Markdown in and out: what isn't touched stays byte for byte (`tools/test/markdown.mjs`)
- [x] Editor: "/" menu, "[[" links, tables, checklists, notes, code with colors, diagrams (in a sandboxed frame), formulas, pictures, buttons above the keyboard of a phone
- [x] Drafts when there is no connection, history with what changed, templates, collections, order by dragging, printing
- [x] Shared pages look like pages, with the ones below them if wanted
- [x] Import from Outline (its JSON export, also with old versions) and of Markdown files: Obsidian, Notion, a folder of notes (`web/import.js`). Checked by script with a real Outline of 165 pages, 147 pictures and 351 old versions

## Step 4: servers and connections
- [x] Servers over SFTP (`internal/remote`, `servers.go`): look, download, ZIP, copy to Attic. Only reading, and the line for the server says so there too. A key of its own for every server, a pinned fingerprint, only from home, opened with the passkey. Tried with a real OpenSSH
- [x] Shared folders (SMB 2 and 3, `internal/remote/smb.go`) and passwords for SFTP, connected to like in Apple's Files: address, name and password or guest, and only what works is kept. Tried with a real Samba (`tools/samba.sh`); not yet with Windows or a Mac
- [x] Work that goes on by itself (`jobs.go`), shown where uploads are shown
- [x] "From another drive": the exports of Google, Dropbox and Apple; ZIP files are unpacked on the server (`unpack.go`)
- [x] Keys for apps (`keys.go`): look, change or share; everything or one folder; only from home; with an end
- [x] A file in one go (`PUT /api/raw`) and WebDAV (`dav.go`). Tried with rclone, litmus and a Mac; not yet with Windows
- [x] MCP for Claude and other assistants (`mcp.go`), with a key. claude.ai takes a key too by now (not tried yet); signing in with OAuth is missing
- [x] The help (`web/help/*.md`, shown by `help.js`)
- [x] The API reference and the MCP tools in the help (`apidocs.go`, `web/apidocs.js`), to look up and to try out, and as OpenAPI 3.1 at `/api/openapi.json`. The tests ask every address for real and compare what goes in and comes out, so it can't fall behind `routes.go`
- [ ] Writing on servers, if it is wanted

## Step 5: for others
- [x] Help inside the program (`web/help/*.md`); tests check its links, its addresses and its settings against the code
- [x] "This server" for owners (`system.go`, `system.js`): is it set up well? A proxy nobody trusts is the usual mistake
- [x] A whole copy of the database every day, seven are kept; news when somebody signs in on a new device
- [x] Demo (`DEMO=on`, `demo.go`): everybody gets an Attic of their own for three hours. Only in folders that were empty when it first started
- [x] README, license, SECURITY.md, `docker-compose.yml`, Unraid template, licenses of what is built in (`tools/licenses.sh`)
- [x] GitHub Actions: tests for pull requests, an image for each tag `v*` (never run so far)
- [x] Bringing a copy of the database back, tried for real. What the database doesn't know any more turns up in the trash (`strays` in `keep.go`)
- [x] A second look at everything the internet can reach (`limit.go`): passwords of links tried all at the same moment, one address keeping others from signing in, bodies that are announced and never come, ZIPs whose sizes add up to more than a number holds
- [x] A second lock for the program that makes previews (`cage_calls_linux.go`, seccomp): no network, and it can't change anything, also where Landlock is missing
- [x] Attacked by OWASP ZAP, as nobody and as the owner; govulncheck and gosec
- [x] Set up at home without filling in anything (2026-12-26, `athome.go`): without `PUBLIC_URL` Attic opens at `http://192.168.1.10:8080` with a name and a password, only from home or a VPN; the owner enters an address for everywhere later under "This server", and from there on the front door asks for passkeys. With `PUBLIC_URL` nothing is different from before, and there are no passwords
- [x] Unraid (`unraid/attic.xml`, `ca_profile.xml`): port and two folders, all filled in. Tried with the code Unraid itself makes a container from a template with. Files belong to `nobody:users` and can be changed over the network share (`UMASK`)
- [x] What is copied into the folder from outside is found at once (`arrive.go`): a folder nobody has heard of is read when it shows up in a list, and again while it is growing
- [x] The logo (2026-12-26): the cat looks out of a folder under the roof. `design/icons.mjs` makes every size from `design/logo.svg`
- [x] Pictures for the stores (`docs/pictures`), PRIVACY.md for the App Store
- [x] The first public release (2026-12-26): the repository is public, `v1.0.0` is an image for amd64 and arm64 at ghcr.io, installed once from the Unraid template on a server
- [x] The tests and the published image run on ARM, too (GitHub’s machines, 2026-12-26)
- [x] A public demo server, for the review by Apple. The app gets in there the way the notes for the review say (`testSignIn` with its address)
- [x] The README written anew, with pictures
- [x] A page looks like a sheet of paper on a desk (`.folio`), also for visitors and in the app; not in 1.0.0
- [x] Unraid's Community Apps: submitted (2026-12-26)
- [ ] Accepted there. After that the README says "Apps, Attic, Install" again instead of the way with `wget`

How a release goes:
1. `git tag v1.0.1 && git push origin v1.0.1`: `release.yml` tests, builds the image for both kinds of processor, signs where it came from, and moves `latest`. About ten minutes.
2. Run "Test" by hand on GitHub (Actions): it tests on amd64 and ARM, builds there, and starts the published image as well (`tools/test/image.sh`).
3. Write down at Releases what is new.
4. Unraid finds changes of the template by itself, once Attic is in Community Apps: https://ca.unraid.net/submit (Validate, Scan, submit), one time.

## Step 6: the app for iPhone and iPad (`ios/`)
SwiftUI, iOS 17 and later. `xcodegen generate` makes the Xcode project. Who builds it for themselves needs a bundle id of their own in `project.yml`.
- [x] Sign-in (`phone.go`, `web/phone.js`): the website asks "Connect this iPhone?", the app gets a key with PKCE; or a QR code from the website. Each phone is a device that can be signed out
- [x] Files, favorites, search, uploads in pieces with their progress, versions, trash, share links and requests
- [x] Documents with the website's editor in a web view that has a session of its own, tied to the app's
- [x] What is kept on the device, the scanner, the lock
- [x] Uploads go on after iOS closed the app, and from iOS 26 on also while another app is open (that part needs a real iPhone to be sure)
- [x] Each upload belongs to one account: signing out takes its unfinished ones along, being signed out from elsewhere parks them until the next sign-in
- [x] SFTP straight from the phone (`Core/SFTP.swift`, on Apple's swift-nio-ssh): only reading, with a password or a key for each server
- [x] Shared folders straight from the phone (`Core/SMB.swift`, our own: SMB 2.0.2 to 3.1.1, signatures checked, encrypted with 3.x). Tried with a real Samba in all five dialects (`AtticTests/FarTests.swift`); an answer that was changed on the way is refused; not yet with Windows or a Mac
- [x] In the share menu of other apps (`AtticShare`) and in Apple's Files (`AtticFiles`; what Files knows is in `Shared/Store.swift`)
- [x] Unit tests (`AtticTests`) and walks through the whole app in a simulator (`AtticUITests`), against a demo server
- [ ] A real iPhone: camera, scanner, Face ID, the key in the Secure Enclave, uploads on a mobile network
- [x] Short links: listed, made, changed; "Make a short link" in Safari's share menu
- [x] Bundle ids registered, a signed build made (`scripts/release.sh`, with the account Xcode is signed in with: App Groups can't be had with an API key)
- [x] TestFlight: builds 1 to 5 (1.0) on 2026-12-25 and builds 6, 7 and 8 on 2026-12-26, for the owner's own devices
- [x] The App Store, prepared (2026-12-26): texts, category and pictures are in App Store Connect as a draft. So are the addresses for privacy and support and the notes for the review. Missing: the questions about age, privacy and content rights, a contact, price and countries
- [x] The App Store: submitted with build 8 (2026-12-26). The demo server has to stay as it is until the review is over
- [ ] Accepted, and released by hand

## The list for the next build of the app
Nothing yet.

In build 8:
- [x] The address of a server at home is enough (`192.168.1.10`): the app finds the port and waits until iOS was asked about the local network (`Door` in `SignIn.swift`). Walk: `testAtHome`
- [x] The new icon, also the dark and the tinted one
- [x] On the iPad: larger tiles, and the windows for sharing are as high as what is in them

In build 3 and 4:
- [x] Trash: "Empty the trash", and "Delete for good" for one thing. Who does it shows it with Face ID or the code: a key in the Secure Enclave signs a question of the server (`appProve` in `phone.go`, `Presence.swift`). A phone that was signed in before goes through the website once. Not tried on a real device yet; the simulator can't tie a key to Face ID
- [x] A page as a PDF, with numbers on its sheets, and as a Word file, both into the share sheet (`Paper` in `Docs.swift`). iOS leaves the links out of such a PDF

## The editor as a professional tool (asked for on 2026-12-25: "I want them all")
Rule for all of it: a page stays plain Markdown that other programs can read. No text colors, no columns, no databases.
- [x] 1 Find and replace in a page
- [x] 2 A handle beside each block: drag it, turn it into something else, duplicate, delete, copy a link to it
- [x] 3 A real Markdown mode: colors, line numbers, the page beside it
- [x] 4 Tables: drag rows and columns, sort, paste from Excel and Google Sheets
- [x] 5 Links to a heading, a look at a page when the mouse is over its link, a list of links that lead nowhere
- [x] 6 Sections that fold, footnotes, a table of contents in the page
- [x] 7 Pictures: caption, left/center/right, dragged to a size
- [x] 8 Export: PDF with page numbers and clean breaks, Word
- [x] 9 Templates that fill in the date, the title and what they ask for
- [x] 10 Word count, and only the text on the screen
- [x] 11 Comments on a passage, or on the page: answers, done, for visitors of a link too (`talk.go`, `talk.js`; not in the file, the words are found again by what is around them)
- [x] 12 Tags and properties, to filter and search by (in the head of the file; `internal/page/head.go` and `web/props.js` read it the same way, `facts.js` below the title, `sift.js` in the overview, `tags.go` in the search)

## Writing together (asked for on 2026-12-25: "Live editing with someone else")
Everybody with an account who may see a page can write on it at the same moment. The file stays what it was: plain Markdown.
- [x] The merge (`web/meet.js`): each has the page as all know it plus their own steps, the server puts the steps in one order, and whoever hears of others' steps does their own again on top. Within a line it isn't left to ProseMirror: two who write another word in the same place would mix their letters. `node tools/test/meet.mjs 20000` lets two or three people write at random, also letter by letter, with another program changing the file, and somebody coming back after a while
- [x] The server (`internal/app/live.go`, tables `live` and `live_steps`): the order of the steps, who is there, what was saved last. It never reads the steps. Only who listens is in memory, so it survives a restart, also in the middle of a word
- [x] The page (`web/live.js`): who is here, their cursors, saving (one save is for all), catching up after being away, putting a change by another program into the page while it is being written on
- [x] One can write it as Markdown while the others don't: half-written signs (`**wor`) are left alone when others change the same line
- [x] Alone on a page only the saves go over the line, as before, and a sign of life every 25 seconds
- [x] For visitors of a share link: “Writing”, a switch on each link, off by default (`internal/app/guest.go`, `web/along.js`)

Visitors who write (`guest.go` says it all at the top of each part):
- They only ever write inside a session, never by themselves. Their name in it is signed and says which version they came at: they can't ask for steps from before that.
- The steps come from somebody unknown, so whoever hears them does them through `sane()` (`web/meet.js`): one that can't be done, or would make something the schema doesn't know, does nothing, for everybody in the same way. `node tools/test/sane.mjs 20000` throws wrong ones at it. The attributes of the schema are checked by `validate` (`web/markdown.js`).
- If a session can't be read any more all the same, the first of those who live here begins it anew from the file (`broken`). Visitors can't.
- A picture or link that came in while visitors were writing may only open what lies directly in the page's own folder, was put there about then, and is no page of its own (`guest_links`, `guestSees`): else a visitor could write `![](../secret.pdf)` and look at it.
- What was there before the first visitor wrote stays in the history as a version of its own, whoever writes the page down (`pages.guest`, `keep` in `liveSave`).
- Limits per link and for all: a tank that fills again (`pay`), 30 visitors on a page, how deep a page may be nested, how much may lie there unsaved.
- What a visitor has written and nobody has heard of stays in the tab (`kept()` in `web/live.js`): only that. What has reached the server comes from there after a reload, and who comes back asks how much of theirs had arrived (`me` and `v` in `POST /api/live`), or it would be there twice.

What to know when touching it:
- What comes over the line has to be answered in order; `turn` counts the saves, `v` the steps. The first message of a line says both, or somebody who was away while another one saved is refused as "behind" for ever.
- One step of mine has to stay one step when it is done again (undo counts on it).
- Before others' steps are applied, `view.domObserver.flush()`: or a cursor that was moved just now jumps back.
- `write()` keeps the letters by the identity of a block (`page.from`). After others' steps blocks are new objects: `keep()` carries the letters over.
- A line that begins before the page has loaded keeps Firefox loading for ever.
- An iPhone drops a tap when something new appears on the page between touching and letting go. So nothing is applied while a finger is down (at most 4 seconds) and 0.4 seconds after (`busy()`).
- The editor writes only the letters of a paragraph that differ, not the whole paragraph (`tools/vendor/build.mjs`): the cursor doesn't move then, and iOS has no reason to look around it again. The words they belong to are written with them, or half a word stays marked as misspelled.
- `testTogether` types much faster than a person, and iOS drops a few keys then, also when nobody else is there. Before looking for a lost letter here, type alone, and slowly (`SLOW`).

## The next four (asked for on 2026-12-26: "start with those", "1-4.")

- [x] 1. An encrypted backup to a second place (`internal/backup`, `internal/app/backup.go`, `restore.go`, `web/backup.js`)
- [x] 2. Search inside files, including scans (`internal/text`, `internal/app/reader.go`, `internal/db/text.go`)
- [x] 3. All open checklist items in one place (`internal/page/tasks.go`, `internal/app/tasks.go`, `web/todo.js`)
- [x] 4. Sharing a folder, a file or a page with certain people (`internal/app/with.go`, `web/with.js`)
- [x] More places for the backup: Google Drive, Dropbox, OneDrive and WebDAV (`internal/backup/google.go`, `dropbox.go`, `onedrive.go`, `webdav.go`, and `grant.go` for signing in)
- [ ] Tried with a real account at Google, Dropbox and Microsoft. So far only with ones that behave as their documentation says (`internal/backup/pretend`)
- [x] The app for the iPhone (build 6): what others share, in Files, Documents and Apple's Files; words found in files; To do; writing with a link. Walks: `testFromOthers`, `testInside`, `testShareWriting`
- [x] Build 7: sharing with people from the app itself, with who sees what under Shares; changing a link that is there (title, words, end, password, limit); This server with the backup, People and Account as pages in the app. What is important asks for Face ID there: a page in the app counts as the same device as the app, and is as sure of who is there. Walks: `testPeople`, `testChange`, `testOwner` (with `scratch/house.sh`)

The backup:
- What lies over there is described at the top of `internal/backup/box.go`, and for people in `web/help/backup.md`. Whoever changes the format raises `format`: an older Attic then says that it is too old instead of guessing.
- A day is only written when all its pieces are there. `Sweep` deletes nothing if only one list can't be read, or if there is no day at all; and never what is younger than 72 hours.
- A folder that is missing on this side (`backupWhole`) or over there (`attic-backup.json` is gone) is a disk that isn't mounted, not a wish: nothing is sent, nothing is begun anew.
- The state changes only through `backupChange`: the website and a running backup both write it.
- `servers.key` goes along, or nothing that is encrypted in the database could be read on the new server.
- After `attic restore` the backup rests, so that two servers don't write to the same place. `/data/restoring` keeps Attic from starting with half of it.
- A place in one's own network (SFTP, or S3 without https) can only be set up from home.
- The three drives need an app that whoever runs Attic registers there: an ID that is built in would have to be ours, looked at by Google and Microsoft, and its secret would be public. Signing in needs no address to come back to (a code on a second device, or one to paste in at Dropbox), so it works at any address, and in the terminal for `attic restore`, too.
- What keeps an app of a drive signed in changes at Microsoft each time it is used: `backupKeep` writes it down at once, or the next night nobody gets in.
- Google knows no paths, only ids, and lets two files have the same name. `google.go` remembers what was in `data/` when it was listed, so that not every piece has to be looked up first.
- `text.db` doesn't go along (`backupNot`): it is read again by itself.
- `go run ./tools/pretend` is all three drives as one server, for walking through the website.
- WebDAV was tried with a real Nextcloud and with another Attic.
- Tried out with Garage as a real S3 server, and with 20,000 small files and one of 1.2 GB: 24 seconds, about 60 MB of memory, the second time 3 seconds.

Searching in files:
- What was read is in `text.db`, not in `attic.db`: it can become large, and all of it can be read again. Whoever changes the tables or how files are read raises `textVersion`, and everything is read anew. It sees the other database as `attic`, only for looking, and every answer is checked against `attic.files`: what was moved or thrown away a moment ago isn't found.
- The reader goes in rounds (`readFiles`): first what is quickly read, then scans and pictures one page at a time, with the lowest priority and only if there is memory (`roomy`). It leaves the slow part as soon as something new has come.
- Something that was moved is recognized by its size, date and print, and isn't read again. That is why gone files are only forgotten after the new ones were looked at.
- `pdftotext`, `pdftoppm`, `vipsthumbnail` and `tesseract` run in the cage. Office files, HTML and RTF are read in Go without holding them in memory (`TestBad` counts it).
- Words in pictures below a certainty of 75 % (60 % in PDFs) are left out: leaves and bricks look like letters.
- 20,000 text files and five large logs: two minutes, at most 59 MB of memory. A page of a scan: about a second, 50 MB in a process of its own.
- The tests with the real programs (`TestScans`) only run where they are installed.

To do:
- The items stay in their pages. `page_tasks` is only a list of them, made anew whenever a page is read (`indexPage`), so it can be thrown away: step 15 sets the times of all pages to 0, and they are read again at the next start.
- `page.Tasks` reads lines, it isn't a whole Markdown reader. What is in code, or in a paragraph that looks like one, it has to know, or `Tick` changes a letter in an example.
- A box is found again by its number *and* its words. If the page has changed, the only one with the same words is taken; if there are several or none, nothing is ticked (`taskgone`).
- A tick goes through `pagePut`, as if a program had changed the file: whoever has the page open gets it as a change of somebody else.

Sharing with certain people:
- Nothing is copied or moved. A row in `circles` says which thing of whose files it is, and `circle_people` who is in it. The others see a space of its own, `with-7`, with only that in it.
- Two rules, at the top of `with.go`: what comes in goes through `where` (to change something) or `look`, what goes out through `as` or `named`. Lists out of the database ask with `sees`. Whoever writes a new handler and takes `space` and `path` from a table instead tells somebody the names of folders that are none of their business.
- `TestWith` looks for exactly that: the folder above is called Zebra, what lies beside it Quokka, and none of the answers to the others may have either word in it, whatever they ask, also over WebDAV and MCP.
- In the trash a circle is put aside (`circlesAway`): something new at the same place is another thing, and nobody sees it by mistake.
- Moved into Shared, or to somebody else, a thing isn't in its circle any more, and links of others to it end.
- Whoever may only look doesn't come into a page that is being written on together: the website asks every 15 seconds instead.
- `pw/with.mjs`, the walk with three people, isn't in the repository; what it does is in `with_test.go` too, without a browser.

## Ideas for later (not decided, nothing is built)
**Attic for the Mac** (asked for on 2026-12-26, to be planned within the week). A small app in the menu bar, in the manner of OneDrive, that keeps a Mac backed up.
- **Decided (2026-12-27):** files only; the folders are chosen in the app; the backup and Attic in the Finder are both in the first version. Time Machine for the whole Mac is something for later.
- *The backup:* choose any folders in the app, and what is new or changed goes to Attic by itself. One way only: nothing that happens in Attic changes the Mac. The sign in the menu bar says whether all is safe, what is on its way, and when it last worked, and it warns if that is too long ago.
- *Attic in the Finder:* a place beside iCloud Drive whose files are fetched when they are opened. The iPhone's part for Apple's Files uses `NSFileProviderReplicatedExtension`, which the Mac has too, so much of it can be used again.
- To use again: the upload in pieces, the sign-in with a key for each device, the look (`ios/Shared`). New: watching folders (FSEvents), a list of what has been sent, bringing back a folder as it was on a day.
- To decide first: what happens in Attic when a file is deleted on the Mac (keep it, and only mark it, so that a mistake or a virus doesn't reach the copy); how many versions of a file that is saved all day (30 are used up quickly); files iCloud has moved off the Mac (reading them would fetch them all); what is left out (`node_modules`, caches, virtual machines, photo libraries as a whole); the Mac App Store, where an app only sees folders somebody chose, or a download of its own.
- To say honestly: that is a backup of files, not of the whole Mac. Programs, settings and starting over on a new Mac are what Time Machine does, and it can write to a server at home. Both together are the best answer. For later: Attic could help to set that up, or say when Time Machine last ran.
- A first backup is large. At home it should go straight to the server and not out to the internet and back.
- A short plan comes before any code.

**A Vault** (2026-12-26). Files lie on the disk as they are, so whoever runs the server can read them. A Vault would be one folder per person whose files not even they can read, for passports, tax papers and contracts. It would be a reason for people to trust an Attic somebody else runs.
- Files are encrypted on the phone or in the browser before they are sent, and opened there, with Face ID or a password of the vault. The server only ever has the encrypted form. `web/seal.js` (sealed links) already encrypts files that way.
- Everything outside it stays as it is. In it the server can't search, make previews, read scans, or let people write together.
- To decide first: what happens when somebody loses the key (a recovery code of its own? without it the files are gone for good), how a second device gets the key, whether names, sizes and dates are hidden too, whether something in it can be shared.
- To say honestly: in a browser one still has to trust the server to send honest code. The app is stronger there, its code doesn't come from the server.
- New work: the keys and the recovery code, the folder on the website, the same in the app. A short plan comes before any code.
- Not instead of it: encrypting everything with a key the server has. That only helps against a stolen disk, which the system's own disk encryption does as well.
