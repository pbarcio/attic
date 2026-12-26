# The backup

Every night Attic sends an encrypted copy of everything to a second place. When a file is lost you get it back from there, and when the whole server is lost, all of Attic. The owner sets it up under “This server”, Backup.

**Everything** is: all files of everybody, with trash and earlier versions, and the database with pages, links, favorites, comments and accounts. People stay signed in after it was brought back, and their passkeys work, as long as the address is the same.

## Where to

| Place | What it is good for |
| --- | --- |
| Cloud | Storage you rent, at a company that speaks S3: Backblaze B2, Cloudflare R2, Wasabi, Amazon, Hetzner and many others. The best choice for most: it is in another house, and you don’t have to look after it |
| Server | A computer with SSH: at your parents’, at a friend’s, or a rented storage box |
| Disk | Another disk of this server, connected as `/backup`. It helps when a disk breaks. It doesn’t help against fire, theft or lightning |

A place in your own network can only be set up from home or over your VPN.

### Getting a bucket

What Attic wants to know has a different name everywhere. For **Backblaze B2**:

1. Make a bucket. *Private*. Under *Lifecycle Settings* choose *Keep only the last version*: Attic keeps old days by itself, and otherwise everything it deletes would still cost money.
2. The page of the bucket shows the *Endpoint*, such as `s3.us-west-004.backblazeb2.com`. That is the address.
3. Under *Application Keys* add a key for just this bucket, with *Read and Write*. It shows the *keyID* and the *applicationKey*: those are the key ID and the secret key. The second one is only shown once.

For **Cloudflare R2**: make a bucket, then *Manage API tokens*, a token with *Object Read & Write* for just this bucket. It shows the access key ID, the secret access key and the address (`https://….r2.cloudflarestorage.com`).

The key has to be allowed to list, read, write and delete in the bucket. Attic tries all of that out before it saves anything.

### A disk

Give the container one more folder, on the other disk, and start it again. In `docker-compose.yml`:

```yaml
    volumes:
      - ./files:/files
      - ./data:/data
      - /mnt/usb/attic:/backup
```

If the disk isn’t connected one night, Attic notices, writes nothing, and says so.

## The recovery kit

When the backup is set up, Attic shows a recovery key and a kit: a small text with the key and the way to the backup in it. **Save it somewhere that isn’t this server**, in your password manager or printed in a drawer. Everything out there is encrypted with that key. Without it nobody can read the backup: not the company that keeps it, not a thief, and not you.

You can look at it again later, under Edit, as long as the server is there. If you change where the backup goes, save the new kit.

## What goes on

- It runs at about three in the morning, where you were when you set it up. If the server was off, as soon as it is on again.
- Only what is new or changed goes out. Large files are sent in pieces of 4 MB: whatever is there already, also in another file, isn’t sent twice.
- Kept are the last three days in any case, one for each of the last 7 days, 5 weeks and 12 months.
- Once a week Attic reads some of it back and looks whether it is whole. What is damaged over there is sent again.
- When it hasn’t worked for more than a day, it says so on the first page, and with a [notification](running.md#Settings) if you have them turned on under Account.

Whoever keeps the backup sees how many pieces there are, how large they are and when they came. They don’t see names, folders or whose they are.

## Bringing something back

Under Backup choose a day. You see your files and Shared as they were then, and can look for a name. What you bring back comes into a new folder, “Back from …”: nothing that is there now is changed.

The files of the others aren’t shown, also not to the owner. If somebody else has lost something, they can only get it back with all of Attic, on another server.

## When the server is gone

On the new server set Attic up [as the first time](running.md), with the same settings and two empty folders. But before you start it:

```bash
docker compose run --rm attic restore
```

It asks for the last line of the recovery kit, shows which days there are, and brings everything back. If it breaks off, run it again: it goes on where it was. If you only have the recovery key, press Enter, and it asks for the rest.

Without docker compose, for example on Unraid: take the line that starts your container, put `--rm -it` in front and `restore` at the end.

```bash
docker run --rm -it --user 1000:1000 -v /path/to/files:/files -v /path/to/data:/data ghcr.io/pbarcio/attic:latest restore
```

Afterwards the backup rests until you turn it on again. Do that when the old server is really gone: two that write to the same place get in each other’s way.

Try it out once, before you need it: into two empty folders on any computer with Docker.

## The small print

For those who want to know, or have to read it without Attic: files are cut into pieces of 4 MB. A piece is called by the HMAC-SHA256 of what is in it, cut to 20 bytes, and lies in `data/`. It is packed (deflate) if that helps, and encrypted with XChaCha20-Poly1305, tied to its name, so that pieces can’t be exchanged. The keys come from the recovery key with HKDF-SHA256 and the id in `attic-backup.json`. Each day in `days/` is a list of pieces, which together are one line of JSON for every file.
