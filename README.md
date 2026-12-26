<p align="center"><img src="web/icons/icon-180.png" width="96" alt=""></p>
<h1 align="center">Attic</h1>
<p align="center"><b>Your files, pages and share links, on a server that is yours.</b></p>
<p align="center">
  <a href="#start">Start</a> ·
  <a href="#files">Files</a> ·
  <a href="#links-for-others">Links</a> ·
  <a href="#documents">Documents</a> ·
  <a href="#iphone-and-ipad">iPhone and iPad</a> ·
  <a href="#an-address-for-everywhere">An address</a> ·
  <a href="#help">Help</a>
</p>

![The start page: where you were, favorites, what is new](docs/pictures/home.webp)

Attic takes the place of a cloud drive, a page for sending files, and a wiki. It is one small container without any other database, and needs about 15 MB of memory when nothing happens. Files stay normal files in normal folders, and pages are Markdown files among them: if Attic is gone tomorrow, everything is still there.

## Start

**Docker Compose**, on any machine with an ordinary (amd64) or ARM (arm64) processor:

```bash
mkdir attic && cd attic && mkdir files data && sudo chown 1000:1000 files data
curl -O https://raw.githubusercontent.com/pbarcio/attic/main/docker-compose.yml
docker compose up -d
```

**Unraid.** Attic isn’t among the Apps yet. Until it is, fetch its template in the terminal:

```bash
wget -P /boot/config/plugins/dockerMan/templates-user https://raw.githubusercontent.com/pbarcio/attic/main/unraid/attic.xml
```

Then choose Docker, Add Container, “attic” under Template, and Apply. There is nothing to fill in.

**Moving in.** Open the address of the machine, such as `http://192.168.1.10:8080`, enter your name and a password, and you are in. That works at home and nowhere else. For links that work for everybody, the app on the way and passkeys, give it [an address](#an-address-for-everywhere) later.

## Files

![A folder of pictures](docs/pictures/files.webp)

- **Uploads that don’t give up.** Drag in files and whole folders. If the connection breaks, it goes on where it stopped, also with 10 GB.
- **Look without downloading:** photos (also the iPhone’s HEIC), PDFs, videos, music, text and code.
- **Search what is inside.** PDFs, office files, books, even scans and photos of paper: the text is read on your server and nowhere else.
- **Getting it back.** A trash for 30 days, the last 30 versions of every file, and “Undo” right after a mistake.
- **For more than one person.** Everybody has their own files, and there is one folder for all. A folder, a file or a page can be shared with certain people only, to look at or to change.

![The search finds the word in pages and inside a PDF](docs/pictures/search.webp)

## Links for others

| Making a link | What others see |
| --- | --- |
| ![The window for a new link](docs/pictures/share.webp) | ![The page behind the link](docs/pictures/link.webp) |

- **Links end by themselves,** after 7 days if you don’t choose something else. They can have a password, a view limit, a QR code and a name of their own, and tell you when somebody opens them.
- **Ask for files.** A page on which others put files for you, without seeing what is there.
- **Sealed links** are encrypted in the browser. Not even the server can read what is in them.
- **Short links** for any address, that can lead somewhere else later.
- Links can have an address of their own that knows nothing else, so that the rest of Attic stays at home.

## Documents

![Two people write on the same page](docs/pictures/together.webp)

- **A real editor:** tables, checklists, code, diagrams, formulas, pictures with text beside them, footnotes, sections that fold. `/` shows everything, `[[` links to another page, and links follow when a page is renamed.
- **Writing together.** Several people on one page at the same moment, also somebody who only has a link, if you allow it. Without a connection you go on writing, and it is put together later.
- **Order as you like it:** pages below pages, collections, tags, properties, templates, comments, and a history of who changed what.
- **To do** collects every open box from all your pages, and what is due comes first.
- **Nothing is locked in.** Every page is a Markdown file that other programs can read and change. PDF and Word come out of the menu.
- **Moving in** from Outline, Notion, Obsidian or a folder of notes, and for files from Google Drive, Dropbox and iCloud Drive.

| To do | In the dark |
| --- | --- |
| ![To do, from all pages](docs/pictures/todo.webp) | ![A page with a diagram and a table, in the dark look](docs/pictures/dark.webp) |

## iPhone and iPad

<p align="center">
  <img src="docs/pictures/phone-home.webp" width="24%" alt="The start page">
  <img src="docs/pictures/phone-files.webp" width="24%" alt="Pictures in a folder">
  <img src="docs/pictures/phone-page.webp" width="24%" alt="A page">
  <img src="docs/pictures/phone-share.webp" width="24%" alt="Making a link">
</p>

- Upload photos and files, take pictures, and scan paper into a PDF.
- Keep files and folders on the device, for where there is no connection.
- “Attic” in the share menu of other apps, and a place of its own in Apple’s Files.
- Open the shared folders of a NAS (SMB) and servers over SFTP from the phone, without Attic in between.
- The app can ask for Face ID, Touch ID or the code of the device before it opens.

The app is on its way to the App Store. Until it is there, you can build it with Xcode from [`ios`](ios/README.md). The website works on every phone and can be put on the home screen.

## More that is in it

- **A backup, every night,** encrypted before it leaves: to Google Drive, Dropbox, OneDrive, cloud storage that speaks S3, a server with SFTP or WebDAV such as Nextcloud, or another disk. Only what is new goes out. One file comes back from the website, and all of Attic with one command. [How](web/help/backup.md)
- **Other servers.** Look into the shared folders of a NAS or a computer (SMB) or at a server over SFTP, and grab a file from there. An address, a name and a password are enough, and it only reads. [How](web/help/servers.md)
- **WebDAV** for the Finder, rclone, scanners and other programs. [How](web/help/keys.md)
- **An API and MCP,** so that scripts, Claude and other assistants can find and write things for you, with keys that open one folder only, only for looking, or only from home. [API](web/help/api.md), [MCP](web/help/mcp.md)
- **Light, dark, and at home on any screen.**

What it doesn’t do: edit Word and Excel files in the browser, keep a folder on your computer in step by itself (WebDAV connects it as a disk), or look after calendars and contacts. For a large collection of photos, Immich is the better place.

## An address for everywhere

At home a name and a password are enough. With an address such as `https://attic.example.com` a passkey replaces the password, links work for everybody, and the app works on the way:

1. Let the address lead to Attic: with Tailscale, a Cloudflare Tunnel, Nginx Proxy Manager, SWAG, Caddy or any other proxy.
2. Enter it at home under “This server”. Attic checks whether it finds itself there, and says what is in the way if it doesn’t.
3. Press “Go there”, and make a passkey.

[Step by step, for each of them](web/help/running.md#an-address-for-everywhere). Signing in with Pocket ID, Authentik, Keycloak or another service that speaks OpenID Connect works, too.

## Security

Attic is made to stand on the public internet: passkeys instead of passwords, a container without root and without any rights on a read-only system, one list of every address with who may use it, and tests that go through that list as a stranger. The programs that read files from others have no network. [What it promises, and what it doesn’t](SECURITY.md)

Nobody outside the project has reviewed it yet. If you find a hole, please use “Report a vulnerability” under Security. What Attic knows about you stays on your server: [Privacy](PRIVACY.md).

## Settings and updates

None of the settings has to be there; [all of them are in the help](web/help/running.md#settings). `/files` can be on large, slow disks. `/data`, with the database and the previews, is better off on an SSD.

```bash
docker compose pull && docker compose up -d
```

updates it, and the database is adjusted by itself. If you would rather decide when, take a version such as `ghcr.io/pbarcio/attic:v1.0.0` instead of `latest`.

To only look around, start it with `DEMO=on`, `PUBLIC_URL=http://localhost:8080` and empty folders. Everybody who comes gets an Attic of their own for three hours, with a few things in it.

## Help

The whole help is inside Attic, and here:

| For everybody | For running a server | For programs |
| --- | --- | --- |
| [Files](web/help/files.md) | [Running Attic](web/help/running.md) | [Keys for apps](web/help/keys.md) |
| [Sharing](web/help/sharing.md) | [The backup](web/help/backup.md) | [Scripts and the API](web/help/api.md) |
| [Documents](web/help/documents.md) | [Servers](web/help/servers.md) | [Claude and MCP](web/help/mcp.md) |
| [Moving in](web/help/moving.md) | [Signing in](web/help/signin.md) | |
| [Phone and tablet](web/help/phone.md) | | |

Something doesn’t work, or is missing? [Open an issue](https://github.com/pbarcio/attic/issues).

## Working on it

Go 1.27, plain JavaScript without a build step, SQLite.

```bash
go test ./...
FILES_DIR=/tmp/files DATA_DIR=/tmp/data go run .   # and open http://localhost:8080
```

`web/vendor` has the few things from others that the website uses; `tools/vendor/build.sh` makes it. The app is in [`ios`](ios/README.md). [The plan](docs/PLAN.md) says why things are as they are, and [the progress](docs/PROGRESS.md) where the work stands.

## License

[MIT](LICENSE)
