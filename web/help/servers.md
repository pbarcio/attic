# Servers

An owner can look at the files on another server from here, download them, and copy them into Attic. It goes over SFTP, which every server with SSH has. Attic only ever reads there.

## Adding one

1. Choose “Servers”, “Add server”, and enter its address and the name of a login.
2. Attic makes a key and shows a line. Put it into the file `~/.ssh/authorized_keys` of that login.
3. Compare the fingerprint, if you want to be sure that nobody is in between.

The beginning of the line, `restrict,command="internal-sftp -R"`, tells the server that this key may do nothing but read files. Even somebody who steals it can’t change anything or run a command.

## A login of its own

With a key Attic can read whatever the login can read. If you only want to reach some folders, make a login that sees just those. On most Linux systems, as root:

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

## Where the key is

In Attic’s database, encrypted with the file `/data/servers.key`. It is never shown. If the file is lost, for instance because only the database was brought back from a backup, Attic makes new keys.
