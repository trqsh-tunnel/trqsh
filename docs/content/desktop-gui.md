# Desktop app

The desktop app is how you use trqsh: sign in, open tunnels, watch requests and manage your account. It runs on Windows, macOS and Linux and bundles its own tunnel agent, so there is nothing else to install. Get it from [Downloads](/download).

## Start an HTTP tunnel

1. Start your local app.
2. On **Tunnels**, choose **New tunnel**.
3. Keep **HTTP** and enter the local address, such as `3000` or `localhost:3000`.
4. Open **Advanced options** if you need a name, reserved subdomain, custom domain or Basic Auth.
5. Choose **Start tunnel** and copy the public URL from the tunnel card.

Reserve a subdomain on **Domains** before you request it. See [Custom domains](/docs/custom-domains) for your own hostname and [TCP & UDP tunnels](/docs/tcp-udp-tunnels) for other protocols.

## What each screen does

| Screen | Purpose |
| --- | --- |
| Tunnels | Start and stop tunnels, copy URLs and watch traffic. |
| Inspector | Browse local HTTP captures, filter them, inspect headers and bodies, and replay a request. |
| Domains | Manage reserved names and add or verify custom domains. |
| API keys | Create keys, view prefixes and revoke credentials. |
| Plan & usage | Your plan, trial end date and usage. |
| Account | Your profile, account ID and sign out. |
| Settings | Edge region, appearance, tray behavior, phone pairing and updates. Changes are saved as you make them. |

Account screens need a connection to the Control API. Tunnel and inspector data comes from the agent on your computer (`127.0.0.1:4041`).

## Keyboard shortcuts

Use **Cmd** on macOS and **Ctrl** on Windows and Linux for `Mod`.

| Shortcut | Action |
| --- | --- |
| `Mod+K` | Open the command palette. |
| `Mod+N` | New tunnel. |
| `Mod+1` | Tunnels. |
| `Mod+2` | Inspector. |
| `Mod+3` | Domains. |
| `Mod+4` | API keys. |
| `Mod+5` | Plan & usage. |
| `Mod+6` | Account. |
| `Mod+7` | Settings. |

## Window, tray and exit

Closing the window hides the app to the system tray so tunnels keep running. Reopen it from the tray. Choose **Quit trqsh** from the tray or the command palette to exit; that also stops the bundled agent and your tunnels.

The app expects its agent on the default port. If it says the local tunnel engine is not answering, close any other copy of trqsh and open the app again.

## Updates

The app checks for a new version when it starts and every few hours. When one is ready, a bar appears at the bottom of the window. Choose **Update now**: trqsh downloads it, installs it and opens again. Running tunnels stop during the restart.

Updates are signed, and the app refuses a download whose signature does not match. If an in-app update cannot be installed on your system, the bar offers a manual download instead.

## Privacy

Captured traffic stays with the local agent, within the [inspector's limits](/docs/inspector). External links are restricted to HTTP and HTTPS, and the app has a Content Security Policy.

For connection or sign-in problems, see [Troubleshooting](/docs/troubleshooting).
