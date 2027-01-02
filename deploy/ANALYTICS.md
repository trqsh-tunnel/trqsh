# Website analytics

The marketing site (`web/site`) can load [Cloudflare Web Analytics](https://www.cloudflare.com/web-analytics/), which counts page views without cookies. It is off until a token is set, and the Privacy and Cookies pages describe it only while it is on. The dashboard and desktop app are not measured.

## Turn it on

1. In the Cloudflare dashboard, open **Web Analytics**, add `trqsh.uz` and copy the token from the JS snippet. Choose the manual snippet, not automatic injection, so the script is not added twice.
2. Published images: set the GitHub repository variable `TRQSH_CF_ANALYTICS_TOKEN`, then run the Images workflow again. The token is public and is built into the site.
3. Single container: set `TRQSH_CF_ANALYTICS_TOKEN` in the environment before `docker compose -f deploy/docker-compose.single.yml up -d --build`.

## Tag the links you share

Cloudflare drops query strings, so `?utm_source=` links cannot be told apart. Share a path instead; each one shows the home page and is counted on its own:

| Where | Link |
| --- | --- |
| Show HN | `https://trqsh.uz/from/hn` |
| Reddit | `https://trqsh.uz/from/reddit` |
| Product Hunt | `https://trqsh.uz/from/producthunt` |
| X | `https://trqsh.uz/from/x` |
| Reddit ads | `https://trqsh.uz/from/reddit-ad` |
| Google ads | `https://trqsh.uz/from/google-ad` |

Any name made of `a-z`, `0-9` and `-` (up to 32 characters) works.

This counts visitors by source. It does not follow a visitor into the dashboard, so it cannot say which source a paying customer came from.
