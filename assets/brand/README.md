# trqsh wordmark

The product uses the handwritten `trqsh` name without a mascot or pictorial logo. Headers render real text with the bundled Shantell Sans font.

`wordmark.svg` contains outlined letterforms from that licensed font. `app-icon.svg` places only those letterforms on a neutral square for operating systems and browsers that require an icon file.

Regenerate platform icons with `pnpm -C desktop tauri icon ../assets/brand/app-icon.svg`, and copy the desktop PNG, ICO and ICNS outputs into `desktop/src-tauri/icons`. The browser icons use the same text-only artwork.

Do not reintroduce the retired animal assets or previous PNG logo.
