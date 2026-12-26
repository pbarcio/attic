# Running Attic

One container, two folders, no other database. It needs about 15 MB of memory when nothing happens, and more for a moment while it makes a preview or reads a scan.

## The first start

**On Unraid.** Find Attic under Apps, press Install, and then Apply: nothing has to be filled in. When it is there, click on its icon and choose “WebUI”.

**With Docker Compose.** Make a folder with this file in it, `docker-compose.yml`:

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
    ports: ["8080:8080"]
    volumes:
      - ./files:/files
      - ./data:/data
```

Make the two folders, let them belong to the `user` above, and start it:

```bash
mkdir files data && sudo chown 1000:1000 files data
docker compose up -d
```

Then open the address of the machine in a browser, such as `http://192.168.1.10:8080`.

**Moving in.** Enter your name and a password, and you are in: you are the owner. Others come in with an invitation, under People. For one hour after a start nothing else is asked for; if nobody has moved in by then, Attic wants to see the code from its log (`docker logs attic`), so that it doesn’t fall to somebody who only happens to be in your network. Starting it again gives you another hour.

`/files` can be on large, slow disks. `/data` has the database and the previews, and is better off on an SSD. It has to be a disk of the same machine, not a network folder.

## At home

As long as it has no address of its own, Attic can only be opened at home: by the address of the machine, or by its name in your network, and only by devices in your network or on your VPN. Everybody else gets no answer.

There a name and a password open it, because browsers have no passkeys without https. The connection isn’t encrypted either. In your own network that is how most devices talk to each other; in one you share with people you don’t trust, give Attic an address right away.

Links for others work only at home, too.

## An address for everywhere

With an address such as `https://attic.example.com` links work for everybody, the app works on the way, and a passkey replaces the password. It takes three steps:

1. Let the address lead to Attic, with one of the ways below.
2. At home, open “This server”, enter the address under “Open it from anywhere”, and press “Check and save”. Attic asks there whether it finds itself, and tells you if something is in the way.
3. Press “Go there”. You come out at the new address, still signed in, and make a passkey.

The password goes on working at home, and nowhere else. If something is wrong with the address, that is how you still get in.

Don’t put a second sign-in in front of it, such as Cloudflare Access or Authelia. Attic has its own, and links for others and the app can’t get past another one.

### Tailscale

Nothing gets onto the internet: the address works only on your own devices with Tailscale, and the certificate comes by itself. On the machine Attic runs on (for Unraid: the Tailscale plugin, and then a terminal):

```bash
tailscale serve --bg 8080
```

It prints the address, such as `https://tower.tail1234.ts.net`. If Attic can’t find itself there when you save it, take it all the same: a container often doesn’t know the names of Tailscale.

### Cloudflare Tunnel

It needs a domain at Cloudflare, and no open port in your router. In the tunnel add a public hostname, `attic.example.com`, of the type HTTP, that leads to `192.168.1.10:8080`. On the free plan 100 MB go through in one request. The website and the app send large files in pieces and don’t mind; WebDAV can’t do that.

### Nginx Proxy Manager

Add a proxy host: the domain name, scheme `http`, the address of the machine, port 8080. Under SSL ask for a new certificate and turn on “Force SSL”. If it runs on another machine than Attic, also set `TRUSTED_PROXIES` to its address.

### SWAG

Put both containers into the same Docker network, and this into `nginx/proxy-confs/attic.subdomain.conf`:

```nginx
server {
    listen 443 ssl;
    server_name attic.*;
    include /config/nginx/ssl.conf;
    client_max_body_size 0;

    location / {
        include /config/nginx/proxy.conf;
        include /config/nginx/resolver.conf;
        proxy_request_buffering off;
        set $upstream_app attic;
        proxy_pass http://$upstream_app:8080;
    }
}
```

### Caddy

```text
attic.example.com {
    reverse_proxy 192.168.1.10:8080
}
```

### Everything else

Three things matter to Attic:

- The proxy passes on the name: `Host`.
- It says who is asking: `X-Forwarded-For`. Attic believes that from other containers on the same machine. If the proxy runs somewhere else, name it in `TRUSTED_PROXIES`; otherwise everybody looks like the same visitor. “This server” shows what Attic sees.
- It lets large requests through, at least 20 MB. For WebDAV and scripts that send whole files, as large as your files.

For nginx:

```nginx
server {
    listen 443 ssl;
    server_name attic.example.com;
    client_max_body_size 0;
    proxy_request_buffering off;

    location / {
        proxy_pass http://192.168.1.10:8080;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_read_timeout 600s;
    }
}
```

## Settings

None of them has to be there. They are environment variables of the container.

| Setting | What it does |
| --- | --- |
| `PUBLIC_URL` | The address people use, if you would rather set it here than on the website. Then it is the only way in, at home too, and there are no passwords; the first person needs the code from the log. Passkeys belong to it: with another name they have to be made anew |
| `SHARE_URL` | An address of its own for share links, which knows nothing else |
| `SHARE_PORT` | A port that knows nothing but share links |
| `TRUSTED_PROXIES` | The addresses of the proxy in front, or their ranges, separated by commas. Without it `172.16.0.0/12`, where Docker puts other containers. `none`: nobody |
| `OIDC_ISSUER`, `OIDC_CLIENT_ID`, `OIDC_CLIENT_SECRET` | A sign-in service, such as Pocket ID, Authentik or Keycloak. It needs `PUBLIC_URL`. `OIDC_CLIENT_SECRET_FILE` reads the secret from a file |
| `OIDC_NAME` | What the button says: “Sign in with …” |
| `PASSKEYS` | `off`: only the sign-in service lets people in |
| `NTFY_URL` | Where notifications go. Without it `https://ntfy.sh` |
| `SERVERS`, `HOME_NETWORKS` | From where [servers](servers.md) can be opened |
| `DEMO` | `on`: everybody who comes gets an Attic of their own for three hours, with a few sample files. For a server of its own with empty folders: everything in it is deleted |
| `BACKUP_DIR` | `/backup`: another disk for the [backup](backup.md) |
| `UMASK` | What other accounts on the machine may do with the files. `022`: read them, that is how it is without it. `002`: their group may change them, too, as over the network shares of a NAS. The template for Unraid has that |
| `PORT` | 8080 |
| `FILES_DIR`, `DATA_DIR` | `/files` and `/data`, for running without Docker |

“This server” in the menu shows whether something isn’t right.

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
