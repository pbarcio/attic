# Servers

An owner can look at the files on another server from here, download them, and copy them into Attic. That can be a NAS, a computer that shares folders, or any server with SSH. Attic only ever reads there.

## Connecting

It works as in Apple’s Files app, and there is nothing to set up on the server:

1. Choose “Servers”, “Add server”, and enter the address: `192.168.1.10`, or `smb://192.168.1.10`.
2. Enter the name and password of a user on that server, or choose “Guest”.
3. Press “Connect”. You see the folders the server shares.

What doesn’t work isn’t kept: the window says what is wrong, and you can try again.

- **The address:** the one you use in Finder, Windows Explorer or the Files app. `smb://192.168.1.10/Media` begins in one folder, and `\\nas\Media` works too. Names that end in `.local` often can’t be found from where Attic runs; use the address in digits then.
- **Which protocol:** SMB version 2 or 3, which Windows, macOS, Samba, Unraid, Synology, QNAP and TrueNAS have. Version 1 is unsafe, and Attic doesn’t speak it.
- **Wrong name:** many servers let somebody they don’t know in as a guest without saying so. Attic tells you instead that the name or the password is wrong.

Shared folders are for your own network. To reach a server over the internet, use SFTP or a VPN.

## Over SFTP

Every server with SSH has it. Choose “SFTP”, or begin the address with `sftp://`.

- **With a password:** the login you use for SSH. The first time, Attic shows the server’s fingerprint. Compare it, if you want to be sure that nobody is in between; the password is only sent after your yes.
- **With a key:** Attic makes one and shows a line, which you put into the file `~/.ssh/authorized_keys` of that login. This takes a step on the server, but no password is stored in Attic. And the beginning of the line, `restrict,command="internal-sftp -R"`, tells the server that this key may do nothing but read files. Even somebody who steals it can’t change anything or run a command.

## A login of its own

Attic can read whatever the login can read. If you only want to reach some folders, make a user that may only read those: for shared folders in the settings of your NAS, for SFTP like this on most Linux systems, as root:

```bash
useradd --create-home --shell /usr/sbin/nologin attic-reader
mkdir -p ~attic-reader/.ssh
echo 'restrict,command="internal-sftp -R" ssh-ed25519 AAAA… attic' >> ~attic-reader/.ssh/authorized_keys
chown -R attic-reader: ~attic-reader/.ssh && chmod 700 ~attic-reader/.ssh && chmod 600 ~attic-reader/.ssh/authorized_keys
usermod -aG media attic-reader   # the group the folders belong to
```

If the login shouldn’t even see the names of other folders, lock it into one, at the end of `/etc/ssh/sshd_config`. The folder has to belong to root:

```text
Match User attic-reader
    ChrootDirectory /srv/for-attic
    ForceCommand internal-sftp -R
```

## Who can open a server

Only owners, only after their passkey, and only from home or over a VPN. After half an hour without use it is closed again.

Attic takes private addresses for home, and those of Tailscale (100.64.0.0/10). For this the proxy in front has to say who is asking ([Running Attic](running.md#The-proxy-in-front)). With `HOME_NETWORKS` you can add others, `SERVERS=anywhere` lets owners in from everywhere, and `SERVERS=off` turns it all off.

## Where keys and passwords are

In Attic’s database, encrypted with the file `/data/servers.key`. They are never shown, and a password only works for the server and the name it was entered for: change one of them, and Attic asks for it again. If the file is lost, for instance because only the database was brought back from a backup, you enter the passwords again and Attic makes new keys.
