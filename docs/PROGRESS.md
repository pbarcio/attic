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

## Then
Steps 3 to 6 of PLAN.md.
