# Signing in

## Passkeys

A passkey is your face, your finger or the PIN of your device. There is nothing to remember and nothing somebody could get out of you with a fake page. Passkeys of Apple, Google and password managers are on all your devices by themselves; for others add one on each device, under Account, “Signing in”.

Keep at least two ways in, so that a lost phone doesn’t lock you out.

## The recovery code

You got it when you moved in. It gets you in when all passkeys are lost, works once, and is replaced by a new one right away. If it is lost, make a new one under Account while you still can get in.

## When nothing works any more

Whoever runs the server can make a code for you there, with the name of your folder:

```bash
docker exec attic attic recovery sam
```

## If something looks odd

Under Account, “Devices”, is where you are signed in. “Sign out all others” ends everything but this browser. Keys for apps are listed below that and have to be removed one by one. “Activity” shows what has happened in your name, and from where. With a topic under “Notifications” your phone tells you when somebody signs in on a new device.

Attic asks for your passkey again before it does something that can’t be taken back, or that opens a new way in.
