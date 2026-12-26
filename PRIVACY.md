# Privacy

Attic is a program you run yourself, and an app for iPhone and iPad that connects to it. The people who make Attic get nothing from either: there is no account with us, no statistics, no advertising and no tracking.

## The app

- **It talks to your server.** What you do in the app goes to the Attic server you have connected it to, and nowhere else. Whoever runs that server can see what is stored on it, as with every server.
- **It keeps on the device** the address of the server and a key for it (in the keychain), what you choose to keep there, and what you looked at last, so that it opens without a connection. Signing out deletes all of that.
- **Other servers you open from the phone** (shared folders, SFTP) are connected to directly. Their passwords and keys stay in the keychain of the device.
- **It asks before it uses** the camera (scanning paper, the picture that connects the app, photos you take for your Attic), the microphone (the sound of videos you take), your photos (only those you choose), devices in your network (your server at home), and Face ID. Pictures and scans go to your server only when you save them. Face ID is done by the device; the app only learns yes or no.

## The server

It contacts nobody on its own. It does so only for what you set up:

- the place for the encrypted backup, if you choose one;
- a sign-in service, if you connect one;
- notifications, if you enter a topic: they go through ntfy.sh, or another server for ntfy you choose, and say what happened, such as that somebody opened a link;
- servers you connect to under “Servers”;
- the address you give Attic, once, when you save it, to see whether it leads there.

## A demo

A server that is started as a demo gives everybody a place of their own and deletes it after three hours. Please don’t put anything private into one.

## Questions

Open an issue at [github.com/pbarcio/attic](https://github.com/pbarcio/attic/issues), or, if it is about a security hole, use “Report a vulnerability” there.

Last changed: December 26, 2026
