# trqsh logo

`trqsh-logo-source.png` is the canonical owner-supplied `trqsh.png`. Preserve its original bytes and transparency. Current SHA-256: `241beca68cc3fb16a1ea9b32a3f2289435e0b10c02f3f2de8922163ee737afc2`.

`trqsh-logo-rounded.svg` embeds the same PNG for repository Markdown compatibility. It preserves the supplied shape and transparent canvas without clipping or recoloring.

The website, dashboard, documentation portal and desktop chrome share this logo. Browser icons live in each Next.js app's `app/icon.png` and `app/favicon.ico`; the documentation portal uses `public/favicon.ico`. Header images use versioned Next.js static imports.

Desktop launcher, installer, taskbar and tray icons are generated from this PNG with `pnpm -C desktop tauri icon ../assets/brand/trqsh-logo-source.png`. Commit only the desktop PNG, ICO and ICNS outputs under `desktop/src-tauri/icons`; the other generated mobile icons are not used.

The separate outlined mascot remains an illustration in tunnel diagrams. It is not the product logo.
