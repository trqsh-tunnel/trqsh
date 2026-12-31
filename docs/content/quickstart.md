# Quickstart

Create a public HTTPS URL for a service running on your computer, from the trqsh desktop app. Your app keeps running locally; trqsh forwards traffic from the edge to its local port.

## Before you begin

You need the desktop app installed, a trqsh account and a local HTTP server. Follow [Installation](/docs/installation) if the app is not on your machine yet. There is no terminal step: sign-in, tunnels and inspection all happen in the app. (Coming from the retired CLI? Your `~/.trqsh` sign-in carries over.)

## 1. Start your local app

Run your usual development command. For example, start your app on port 3000 and confirm that it opens at `http://localhost:3000`.

If you need a simple test server and have Python installed:

~~~sh
python -m http.server 3000 --bind 127.0.0.1
~~~

Run this in a directory containing only files you intend to share. Keep the server terminal open.

## 2. Open trqsh and sign in

Launch **trqsh** from your applications menu or system tray. On first run, sign in with GitHub or Google inside the app; approve the browser sign-in and return to the app. Already have an API key? The sign-in screen offers **Use an API key instead** — see [Authentication](/docs/authentication).

On hosted trqsh a new account needs a plan before it can open tunnels. Open [Billing](https://app.trqsh.uz/billing) and start the 7-day free trial. It needs a card, which is charged only if you keep the plan after the trial. A [self-hosted](/docs/self-hosting) deployment without a payment provider skips this step.

## 3. Start the tunnel

Choose **New tunnel**, pick your service from the detected listening ports (or enter `3000`), and start it. The tunnel card shows the assigned public URL and local destination — copy the **actual URL from the app**; example hostnames in these docs are placeholders.

The local target is HTTP even though visitors use HTTPS. No certificate is required on your local development server.

## 4. Check the full path

Open the HTTPS URL in a browser, or test it from another terminal:

~~~sh
curl -i https://YOUR-ASSIGNED-HOST/
~~~

Replace `YOUR-ASSIGNED-HOST` with the hostname the app printed. A successful request should return the same application content as your local URL.

Watch requests on the app's **Inspector** screen for headers, captured bodies and replay. See [Request inspector](/docs/inspector).

## 5. Manage the tunnel

Stop a tunnel from its card on the **Tunnels** screen, and copy its URL from the same card. **Closing the window does not stop the agent** — trqsh parks in the system tray with tunnels still running. Use the tray menu (or in-app Quit) when you want to stop everything.

## If the URL does not work

First check the local app, then the tunnel's status in the app, then the [troubleshooting guide](/docs/troubleshooting). Signing in to the website and connecting to the edge are separate operations: the agent must also be able to reach the edge transport port.

For a local Docker deployment, use the addresses and configuration in [Self-hosting](/docs/self-hosting), rather than the hosted defaults.

## Continue

- [HTTP tunnels](/docs/http-tunnels): access protection, Host headers and WebSockets.
- [Desktop app](/docs/desktop-gui): the workspace, tray and inspector.
- [Reserved subdomains](/docs/reserved-subdomains): a stable URL across restarts.
- [Configuration](/docs/configuration): saved definitions and advanced options.
- [Dashboard](/docs/dashboard): API keys, usage and account resources.
