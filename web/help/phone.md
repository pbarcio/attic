# Phone and tablet

The app Attic for iPhone and iPad connects to any Attic server. It holds no account of its own: it knows the address of the server, and has a key for it that you can take back.

## Signing in

- **With the picture.** On the website, under Account, “Phone and tablet”, press “Connect a phone”. In the app choose “Scan the picture”. That works once, for two minutes.
- **With the address.** Type the address of the server into the app. The website opens, you sign in there as always, and say yes. For a server that is only open at home `192.168.1.10` is enough; iOS then asks whether Attic may find devices in your network.

The app never sees your passkey or a password. Which phones are signed in stands under Account, “Devices”; “Sign out” there ends it at once. A phone that hasn’t been used for half a year is signed out by itself.

If the server can only be reached at home or over a VPN, the phone needs that too. If it gets an [address for everywhere](running.md#An-address-for-everywhere) later, connect the phone once more, with that one.

## What it does

- **Photos, files, paper.** The plus puts photos and files from the phone into Attic, takes pictures, and scans paper into a PDF. What is on its way stands at the bottom, also when the connection breaks and comes back.
- **On the way.** “Keep on this device” in the menu of a file or folder: then it opens without a connection. Lists and pages you have looked at are there, too, as they were the last time; pages can only be read then.
- **From other apps.** “Attic” in the share menu takes photos, files, links and text. A link or a text becomes a page in your documents.
- **In Apple’s Files.** Attic stands beside iCloud Drive there, so every app can open files from it and save into it. Files asks once whether you want to turn it on. What you delete there goes into Attic’s trash, although Files says it can’t be undone.
- **Your other servers.** Under “Servers” the phone connects to a NAS, a computer or a server by itself, without Attic in between, as in Apple’s Files: an address, then a name and a password, or as a guest. It opens shared folders (SMB) and SFTP, for that also with a key of its own. Passwords and keys never leave the phone, and it asks for Face ID or the code before it uses them. It only reads. A file you open there is fetched whole, and deleted from the phone when you close it. Shared folders are for the network at home or a VPN, not for the open internet.
- **Sharing.** “Share” in the menu of a file, folder or page makes a link, or gives the thing to people who live on the same Attic. Under “More”, “Shares”, you see all of it: change a link, pause it or delete it, say who may still see something, or leave what somebody else shares with you.
- **Your account, and the server.** Under “More” is your account: devices, the recovery code, notifications, keys for apps. Owners also have “People”, to invite somebody, and “This server” with the backup: how the last one went, “Back up now”, and bringing something back. What is important asks for Face ID, Touch ID or the code of the phone. Only a passkey is still added on the website, in the browser of the device it is for.
- **The trash.** Under “More”: bring something back, delete one thing for good, or empty it. Nobody can undo that, so the phone asks for Face ID, Touch ID or its code first, and the server checks the answer. A phone that was signed in with an older version of the app asks for your passkey once, on the website.
- **Locked.** Under Settings the app can ask for Face ID, Touch ID or the code of the phone. The lock doesn’t count in Apple’s Files.

## Without the app

The website works on every phone. In Safari, “Add to Home Screen” puts it beside your apps.
