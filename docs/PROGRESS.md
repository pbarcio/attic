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

## Then
Steps 4 to 6 of PLAN.md.
