# Signing in

## Passkeys

A passkey is your face, your finger or the PIN of your device. There is nothing to remember and nothing somebody could get out of you with a fake page. Passkeys of Apple, Google and password managers are on all your devices by themselves; for others add one on each device, under Account, “Signing in”.

Keep at least two ways in, so that a lost phone doesn’t lock you out.

## At home, with a password

On a server that isn’t reachable from outside, or not yet, a name and a password open Attic. They work only in the network at home, by the address of the machine, such as `http://192.168.1.10:8080`. As soon as Attic has an [address for everywhere](running.md#An-address-for-everywhere), press “Go there” under Account: you come out there still signed in, and make a passkey. The password never works from outside, so nobody on the internet can guess it.

You change it under Account, “Signing in”. If you have forgotten it, the recovery code gets you in, and you choose a new one.

## The recovery code

You got it when you moved in. It gets you in when nothing else does, works once, and is replaced by a new one right away. If it is lost, make a new one under Account while you still can get in.

## When nothing works any more

Whoever runs the server can make a code for you there, with the name of your folder:

```bash
docker exec attic attic recovery sam
```

## If something looks odd

Under Account, “Devices”, is where you are signed in. “Sign out all others” ends everything but this browser. Keys for apps are listed below that and have to be removed one by one. “Activity” shows what has happened in your name, and from where. With a topic under “Notifications” your phone tells you when somebody signs in on a new device.

Attic asks for your passkey, or at home for your password, again before it does something that can’t be taken back, or that opens a new way in.
