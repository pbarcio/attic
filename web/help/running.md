# Running Attic

One container, two folders, no other database. It needs about 15 MB of memory when nothing happens, and more for a moment while it makes a preview or reads a scan.

## The first start

```yaml
services:
  attic:
    image: ghcr.io/pbarcio/attic:latest
    container_name: attic
    restart: unless-stopped
    user: "1000:1000"            # whoever the files should belong to
    read_only: true
    cap_drop: [ALL]
    security_opt: ["no-new-privileges:true"]
    ports: ["127.0.0.1:8080:8080"]
    environment:
      PUBLIC_URL: https://attic.example.com
      TRUSTED_PROXIES: 172.16.0.0/12
      TZ: Europe/Berlin
    volumes:
      - ./files:/files
      - ./data:/data
```

Make the folders `files` and `data` first, and let them belong to the `user` above. Then look into the log (`docker logs attic`): it has a code. Open your address, enter the code, and you are the owner. Others come in with an invitation, under People.

Passkeys only work over https, so Attic needs a name and a certificate. Trying it out on the same computer works with `PUBLIC_URL: http://localhost:8080`.

`/files` can be on large, slow disks. `/data` has the database and the previews, and is better off on an SSD. It has to be a disk of the same machine, not a network folder.

## Settings

| Setting | What it does |
| --- | --- |
| `PUBLIC_URL` | The address people use. The only one that has to be there. Passkeys belong to it: with another name they have to be made anew |
| `SHARE_URL` | An address of its own for share links, which knows nothing else |
| `SHARE_PORT` | A port that knows nothing but share links |
| `TRUSTED_PROXIES` | The addresses of the proxy in front, or their ranges, separated by commas |
| `OIDC_ISSUER`, `OIDC_CLIENT_ID`, `OIDC_CLIENT_SECRET` | A sign-in service, such as Pocket ID, Authentik or Keycloak. `OIDC_CLIENT_SECRET_FILE` reads the secret from a file |
| `OIDC_NAME` | What the button says: “Sign in with …” |
| `PASSKEYS` | `off`: only the sign-in service lets people in |
| `NTFY_URL` | Where notifications go. Without it `https://ntfy.sh` |
| `SERVERS`, `HOME_NETWORKS` | From where [servers](servers.md) can be opened |
| `DEMO` | `on`: everybody who comes gets an Attic of their own for three hours, with a few sample files. For a server of its own with empty folders: everything in it is deleted |
| `BACKUP_DIR` | `/backup`: another disk for the [backup](backup.md) |
| `PORT` | 8080 |
| `FILES_DIR`, `DATA_DIR` | `/files` and `/data`, for running without Docker |

“This server” in the menu shows whether something isn’t right.

## The proxy in front

Attic doesn’t do https itself. Something has to stand in front of it: Caddy, nginx, Traefik, a Cloudflare Tunnel. Three things matter:

- It passes on the name: `Host`.
- It says who is asking: `X-Forwarded-For`. And Attic has to know that it may believe it: `TRUSTED_PROXIES`. Otherwise everybody looks like the same visitor.
- It lets large requests through, at least 20 MB. For WebDAV and scripts that send whole files, as large as your files.

Caddy does all that by itself:

```text
attic.example.com {
    reverse_proxy attic:8080
}
```

For nginx:

```nginx
server {
    listen 443 ssl;
    server_name attic.example.com;
    client_max_body_size 0;
    proxy_request_buffering off;

    location / {
        proxy_pass http://attic:8080;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_read_timeout 600s;
    }
}
```

A Cloudflare Tunnel allows 100 MB in one request on its free plan. The website stays below that by itself; WebDAV can’t.

## Two addresses

The safest way is to keep Attic at home or on your VPN, and to put only the share links on the internet. For that give them an address of their own:

```yaml
      PUBLIC_URL: https://attic.example.com      # only from home, or over the VPN
      SHARE_URL: https://share.example.com       # for everybody
      SHARE_PORT: "8081"
```

Let the public address lead to port 8081. Nothing else is there: no sign-in, no files, not even a page that says what it is.

If you put all of Attic on the internet, that is what it is made for as well. Then keep it up to date, and let everybody use a passkey.

## A sign-in service

Any service that speaks OpenID Connect works. Make a client there with this address for coming back:

```text
https://attic.example.com/api/auth/provider/back
```

People connect their account when they move in, or later under Account. Attic never makes an account for somebody only because the service knows them: they need an invitation.

## Backups

Attic can send an encrypted copy of everything to another place, every night: [the backup](backup.md). If you use something else to copy your disks, these are the two folders:

- `/files`: everybody’s files, as they are. Trash and earlier versions are in the hidden folders `.attic`, in there.
- `/data`: the database (people, links, favorites, activity), the key for servers, and `thumbs` and `text.db`, which can be left out: Attic makes them anew.

A file of a running database can be broken in a copy. That is why Attic puts a whole copy into `/data/copies` every day. To bring one back, stop Attic, put the copy in the place of `attic.db`, delete `attic.db-wal` and `attic.db-shm`, and start it again.

Files and pages are there as they are on the disk, also those from after the copy. Links, favorites and keys are as they were when it was made. What was thrown away or written over since then has lost its name: after about an hour it is in the trash as “Found again”.

If only `/files` is left, nothing you wrote or put in is lost, only links, favorites and who may come in. Start with an empty `/data`. The first person gets the folder of their name back. Everybody you invite gets a new one, such as `alex-2`, because Attic never gives somebody a folder that was there before: move the files over from `alex` on the server.

## Searching in files

Attic reads what is in the files, so that they are found by it. What it finds is in `/data/text.db` and can be deleted at any time: it is read again.

Pages that are only pictures are read with Tesseract, one at a time and with the lowest priority. That takes a second or two for each on a fast computer, longer on a small one, and 50 MB of memory, a little more with every language. If less than about 100 MB are free (of the machine, or of what the container may take), it waits. Under “This server” you can have only scans read and no photos, or neither, and choose the languages: English, German, French, Spanish, Italian, Portuguese and Dutch.

## Updates

```bash
docker compose pull && docker compose up -d
```

The database is adjusted by itself. Going back to an older version doesn’t work with the newer database: take the copy from before.

## Somebody can’t get in

```bash
docker exec attic attic recovery sam
```

`sam` is the name of the folder. It prints a code that works once.
