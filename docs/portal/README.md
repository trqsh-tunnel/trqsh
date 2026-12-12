# trqsh Documentation Portal

A modern, standalone, enterprise-grade documentation portal for the **trqsh** developer tunneling ecosystem, built with **Astro Starlight** and **Pagefind**.

## Quick Commands

From this directory (`docs/portal`):

```bash
# Start local development server (with live reload)
pnpm dev

# Build the static documentation portal (with Pagefind search indexing)
pnpm build

# Preview the production static build locally
pnpm preview
```

## Features

- **Blazing Speed**: Static HTML/CSS generation via Astro Starlight with zero runtime JavaScript bloat.
- **Client-Side Search**: Instant in-browser search across all guides and code blocks via **Pagefind** (works 100% offline).
- **Interactive API Console**: Embeds OpenAPI 3.0 explorer backed by `public/openapi.yaml`.
- **Full Coverage**: Comprehensive guides for CLI Agent, Edge Ingress (`trqshd`), Control API (`trqshapi`), Desktop GUI, and Docker Compose self-hosting.
- **Strict Isolation**: Completely isolated in `docs/portal/`—zero dependencies or modifications to TRQSH Go/web/desktop core code.

## Shared website design

The portal uses the same cream paper, navy outlines, yellow highlights, trqsh
text wordmark and locally bundled fonts as the website and dashboard. Both color themes
and reduced-motion preferences are supported. Font licenses are included under
`public/fonts`. CI builds this standalone app alongside the existing frontends.

The public website also serves its existing `/docs` routes. This standalone
portal does not change domain routing or the current automatic site/dashboard
deployment; enabling a separate docs service belongs to deployment configuration.
