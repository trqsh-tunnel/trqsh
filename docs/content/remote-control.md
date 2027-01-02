# QR remote control

Pair the desktop app with a phone or another browser. The viewer sees your live tunnels and can run a few allowed commands.

This is different from sharing a QR code that simply opens a tunnel URL.

## Pair your phone

1. In the desktop app, open **Settings → Remote pairing → Pair phone**.
2. Scan the QR code, or open the viewer URL shown under it.
3. Keep the desktop app running while you use the viewer. It can stay in the system tray.

The URL reflects the deployment's configured QR origin, so prefer it over guessing a host. If you cannot scan, enter the pairing code on the remote page. Codes are not case-sensitive and the dashes are optional.

## What the viewer can do

The viewer shows connection and tunnel state, and sends commands that the desktop app runs:

~~~text
/status
/ls
/http 3000
/stop TUNNEL_ID
~~~

These are trqsh commands, **not a shell on your computer**. Starting an HTTP tunnel does not start the app behind it.

Only `status`, `ls`, `requests`, `whoami`, `version`, `help`, `http` and `stop` are allowed. Everything else is refused, so a phone cannot sign you in or out, change domains or quit the app. Commands must be plain text of at most 240 bytes.

## Access and lifetime

The pairing code or URL is the viewer's only credential: anyone who holds it can see the shared information and send allowed commands while the pairing is active. Share it with nobody you do not trust.

A pairing lasts **30 minutes**. Starting a new one replaces the previous one, and signing out ends it. Up to 16 viewers can watch one pairing, and one account can hold up to 10 live pairings. The relay keeps up to 200 recent lines and the last state snapshot in memory, so pairings do not survive a server restart.

## End the pairing

Open **Settings → Remote pairing → Show pairing code** and choose to stop. This does not stop your tunnels.

## Troubleshooting

| Symptom | Check |
| --- | --- |
| Pairing fails immediately | Sign in and check your connection. |
| Viewer says expired or not found | Start a new pairing. |
| Viewer shows state but commands fail | Keep the desktop app running. |
| Phone cannot open the URL | On a self-hosted stack, check that the URL is not `localhost`. |

See [Security](/docs/security) before sharing a pairing link.
