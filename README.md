<p align="center"><img src="web/icons/icon-180.png" width="96" alt=""></p>
<h1 align="center">Attic</h1>
<p align="center">Your files, pages and share links, on a server that is yours.</p>

![The start page](docs/pictures/home.webp)

Attic takes the place of a cloud drive, a page for sending files, and a wiki. It is one small container without any other database, and needs about 15 MB of memory when nothing happens.

- **Files.** Uploads that go on after the connection broke, previews (also of iPhone photos and PDFs), a trash, earlier versions, favorites. The search looks into PDFs, office files, scans and photos, too. On the disk they stay normal files in normal folders.
- **Links.** With a password, an end date, a view limit, a QR code. Pages on which others can put files for you. Sealed links that not even the server can read.
- **Documents.** A real editor with tables, checklists, code, diagrams and formulas, pages below pages, links that follow, comments, history, a list of everything that is still to do on any page, and several people writing on the same page at the same moment, with a link also without an account. Each page is a Markdown file.
- **Connections.** WebDAV for the Finder and other programs, an API, and MCP, so that Claude can find and write things for you. Keys that open one folder only, or only from home.
- **Backup.** Every night an encrypted copy of everything goes to another place: Google Drive, Dropbox, OneDrive, a cloud that speaks S3, a server with SFTP or WebDAV (such as Nextcloud), or another disk. Only what is new goes out. One file comes back from the website, and all of Attic with one command.
- **Servers.** Look into the shared folders of a NAS or a computer (SMB), or at another server over SFTP, and grab a file from there. An address, a name and a password are enough. It only reads.
- **Moving in.** From Google Drive, Dropbox, iCloud Drive, Outline, Notion and Obsidian.
- **On the iPhone and iPad.** An app with all of this, in the share menu and in Apple's Files. It is in [`ios`](ios/README.md), to build with Xcode; it isn't in the App Store yet.
- **For more than one person.** Everybody has their own files, and there is one folder for all. A folder, a file or a page can be shared with certain people only, to look at or to change. Sign-in with passkeys, or with a service such as Pocket ID, Authentik or Keycloak.

| | |
| --- | --- |
| ![A page](docs/pictures/page.webp) | ![What others see of a link](docs/pictures/link.webp) |

## Start

```bash
mkdir attic && cd attic && mkdir files data && sudo chown 1000:1000 files data
curl -O https://raw.githubusercontent.com/pbarcio/attic/main/docker-compose.yml
# change PUBLIC_URL in it, then
docker compose up -d && docker logs attic
```

The log has a code. Open your address, enter it, and you are in.

Attic needs https in front of it, from Caddy, nginx, Traefik or a tunnel; passkeys don’t work without. To try it out on your own computer, `PUBLIC_URL: http://localhost:8080` is enough. For Unraid there is a [template](unraid/attic.xml).

To only look around, start it with `DEMO=on` and empty folders: everybody who comes gets an Attic of their own for three hours.

## Read on

- [Running Attic](web/help/running.md): all settings, the proxy, share links on an address of their own, backups, updates
- [Keys for apps](web/help/keys.md), [scripts and the API](web/help/api.md) with a reference inside the program (OpenAPI), and [MCP for assistants](web/help/mcp.md)
- [The backup](web/help/backup.md): where to, the recovery kit, bringing something back
- [Servers](web/help/servers.md)
- [Security](SECURITY.md)
- [The plan](docs/PLAN.md) and [where the work stands](docs/PROGRESS.md)

The same help is inside Attic.

## Working on it

Go 1.27, plain JavaScript without a build step, SQLite.

```bash
go test ./...
PUBLIC_URL=http://localhost:8080 FILES_DIR=/tmp/files DATA_DIR=/tmp/data go run .
```

`web/vendor` has the few things from others that the website uses; `tools/vendor/build.sh` makes it.

## License

[MIT](LICENSE)
