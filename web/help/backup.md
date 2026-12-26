# The backup

Every night Attic sends an encrypted copy of everything to a second place. When a file is lost you get it back from there, and when the whole server is lost, all of Attic. The owner sets it up under “This server”, Backup.

**Everything** is: all files of everybody, with trash and earlier versions, and the database with pages, links, favorites, comments and accounts. People stay signed in after it was brought back, and their passkeys work, as long as the address is the same.

## Where to

| Place | What it is good for |
| --- | --- |
| Google Drive, Dropbox, OneDrive | A drive you may have already. The backup counts towards what you have room for there. Signing in takes a few more steps, once: see below |
| Cloud storage | Storage you rent, at a company that speaks S3: Backblaze B2, Cloudflare R2, Wasabi, Amazon, Hetzner and many others. It is in another house, nobody has to say yes again some day, and it is the quickest with many files |
| Server | A computer with SSH: at your parents’, at a friend’s, or a rented storage box |
| WebDAV | Nextcloud, a NAS, Koofr, a storage box, or an Attic somewhere else |
| Disk | Another disk of this server, connected as `/backup`. It helps when a disk breaks. It doesn’t help against fire, theft or lightning |

A place in your own network can only be set up from home or over your VPN.

### Getting a bucket

What Attic wants to know has a different name everywhere. For **Backblaze B2**:

1. Make a bucket. *Private*. Under *Lifecycle Settings* choose *Keep only the last version*: Attic keeps old days by itself, and otherwise everything it deletes would still cost money.
2. The page of the bucket shows the *Endpoint*, such as `s3.us-west-004.backblazeb2.com`. That is the address.
3. Under *Application Keys* add a key for just this bucket, with *Read and Write*. It shows the *keyID* and the *applicationKey*: those are the key ID and the secret key. The second one is only shown once.

For **Cloudflare R2**: make a bucket, then *Manage API tokens*, a token with *Object Read & Write* for just this bucket. It shows the access key ID, the secret access key and the address (`https://….r2.cloudflarestorage.com`).

The key has to be allowed to list, read, write and delete in the bucket. Attic tries all of that out before it saves anything.

### Google Drive

Your Attic isn’t a company with an app at Google. So you register it there yourself, as an app of your own that only you use. That costs nothing, and takes about ten minutes.

1. In the [Google Cloud console](https://console.cloud.google.com/projectcreate) make a project, such as “Attic”, and choose it at the top.
2. In the [API library](https://console.cloud.google.com/apis/library/drive.googleapis.com) turn on the *Google Drive API*: *Enable*.
3. Under [Google Auth platform](https://console.cloud.google.com/auth/overview) choose *Get started*. Give it a name and your email address, and as audience take *External*.
4. Under *Audience* choose *Publish app*, so that it says *In production*. **Don’t leave this out:** as long as it says *Testing*, Google throws Attic out again after seven days. Google doesn’t have to look at the app for that, because it only asks for its own files.
5. Under *Clients* choose *Create client*, and as type *TVs and Limited Input devices*. With any other type it won’t work.
6. It shows a *Client ID* and a *Client secret*. Those go into Attic. Then Attic shows a code, which you type in at google.com/device.

Attic makes a folder “Attic backup” in your drive. You can move it and give it another name, but leave alone what is in it. It can only see files that it made itself, nothing else of your drive. **Keep the project** as long as you keep the backup: with another one, Google wouldn’t show Attic the files any more.

### Dropbox

1. In the [App console](https://www.dropbox.com/developers/apps) choose *Create app*. If it asks for an API, take *Scoped access*. As type of access take *App folder*, and give it a name nobody has yet.
2. Under *Permissions* turn on `files.metadata.read`, `files.content.read` and `files.content.write`, and save that. **Do this before you connect:** what is turned on later only counts after connecting again.
3. Under *Settings* is the *App key*. It goes into Attic. The secret isn’t needed.
4. Attic opens a page of Dropbox. When you have said yes there, it shows a code: copy it into Attic.

The app can stay in *Development*. The backup is in Dropbox under Apps, in the folder with the name of the app.

### OneDrive

To register an app, Microsoft wants you to have an [Azure account](https://azure.microsoft.com/free), also for a private OneDrive. If you have none, one of the other places is less work.

1. In the [Entra admin center](https://entra.microsoft.com) under *App registrations* choose *New registration*. As account type take *Any Entra ID Tenant + Personal Microsoft accounts*, or *Personal accounts only*. It needs no redirect URI.
2. Under *Authentication* set *Allow public client flows* to *Yes*, and save that.
3. On the page of the app is the *Application (client) ID*. It goes into Attic. Then Attic shows a code, which you type in at Microsoft.

The backup is in OneDrive under Apps, in the folder with the name of the app.

### When a drive wants to hear it again

A drive can throw Attic out: when you take the permission back there, sometimes after a new password, or when the server was off for some months. Then the backup stops, and Attic says so on the first page and with a notification. Choose *Edit*, *Change where it goes* and *Connect again*. What is there stays, and it goes on where it was.

### WebDAV

Attic wants the address of the folder, a name and a password. If two steps are needed to sign in there, make a password for just this app.

- **Nextcloud** shows the address under *Files*, *Files settings*: `https://cloud.example.com/remote.php/dav/files/sam`. A password for just Attic is made under *Personal settings*, *Security*, at the very bottom.
- **Koofr**: `https://app.koofr.net/dav/Koofr`, with your email address as the name. It only takes a password for just Attic, from *Preferences*, *Password*, *App passwords*.
- **Another Attic**: `https://attic.example.com/dav/My%20files`. Any name will do, and the password is a [key](keys.md) that may write. What the backup clears away there lies in the trash for a while.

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

It asks for the last line of the recovery kit, shows which days there are, and brings everything back. If a drive has thrown Attic out in the meantime, it shows the address and the code for signing in again, right there. If it breaks off, run it again: it goes on where it was. If you only have the recovery key, press Enter, and it asks for the rest.

Without docker compose, for example on Unraid: take the line that starts your container, put `--rm -it` in front and `restore` at the end.

```bash
docker run --rm -it --user 1000:1000 -v /path/to/files:/files -v /path/to/data:/data ghcr.io/pbarcio/attic:latest restore
```

Afterwards the backup rests until you turn it on again. Do that when the old server is really gone: two that write to the same place get in each other’s way.

Try it out once, before you need it: into two empty folders on any computer with Docker.

## The small print

For those who want to know, or have to read it without Attic: files are cut into pieces of 4 MB. A piece is called by the HMAC-SHA256 of what is in it, cut to 20 bytes, and lies in `data/`. It is packed (deflate) if that helps, and encrypted with XChaCha20-Poly1305, tied to its name, so that pieces can’t be exchanged. The keys come from the recovery key with HKDF-SHA256 and the id in `attic-backup.json`. Each day in `days/` is a list of pieces, which together are one line of JSON for every file.
