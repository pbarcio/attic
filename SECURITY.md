# Security

## Telling us about a hole

Please don’t open an issue for it. Use “Report a vulnerability” under Security on GitHub: only the people who look after Attic see that. You get an answer within a week. Say what you did, what happened, and which version it was (it is at the bottom of the page “Account”).

Only the newest version gets fixes.

## What Attic promises

- Nobody without an account sees more than what a share link was made for.
- Nobody sees the files of somebody else, owners included, except what that person shares with them. Of that they don’t even learn in which folder it is. (Whoever runs the server can: the files are on their disk.)
- A key for an app can do what it was made for, and nothing else.
- A file or a page from somebody else can’t do anything in your browser.
- The programs that make previews of files from others, and read the words in PDFs and pictures, have no network and can’t change anything. Where the system has Landlock, it doesn’t see other files either.
- Sealed links can’t be read by the server.

## How it is built

- Every address is in one list, `internal/app/routes.go`, with who may use it, and everything goes through one door (`door.go`). Tests go through that list as somebody who isn’t signed in, as somebody else, and with every kind of key. A new address that is open to everybody fails the tests until somebody has added it on purpose.
- Files are reached through Go’s `os.Root`, which doesn’t follow anything out of a person’s folder.
- The website has no HTML out of strings, a strict Content Security Policy with Trusted Types, and loads nothing from elsewhere.
- From the internet, sign-in is by passkey or OpenID Connect, and nothing else. A server without an address of its own opens with a name and a password instead, because browsers have no passkeys without https. That works only for devices in the same network or on the VPN, by the address of the machine or a name that can only mean one at home (so that no website can pretend to be Attic by DNS rebinding), and a session from there counts nowhere else. Of a password only a salted PBKDF2 hash (SHA-256, 600,000 rounds) is kept, and those that would be guessed first are refused. With `PUBLIC_URL` that way in doesn’t exist.
- Tries at codes and passwords are counted for each address (with IPv6: for each /64) before they are looked at: ten in a quarter of an hour. For the password of a link there is also a limit for all addresses together.
- The app for the iPhone gets a key of its own through the website. It never sees a passkey or a password, and can be signed out under “Account”. That key alone deletes nothing for good: for that, there is a second key in the Secure Enclave of the phone, which signs only after Face ID, Touch ID or the code.
- The container runs without root, with a read-only system and no rights of its own.

## What it doesn’t do

- It doesn’t encrypt files on the disk. Use an encrypted disk for that.
- It doesn’t look for viruses.
- It doesn’t protect against whoever runs the server, except for sealed links.
