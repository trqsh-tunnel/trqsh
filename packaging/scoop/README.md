![trqsh — Localhost, online.](../assets/readme-banner.svg)

# trqsh · Scoop

> **DISABLED 2026-12-11 (plan/13, desktop-only):** CLI distribution is off; this manifest is kept for re-enable only and is not published or linked. Get the desktop app at <https://trqsh.uz/download>.

**Windows CLI distribution through a Scoop manifest.**

[Manifest](trqsh.json) · [Distribution guide](../README.md) · [CLI releases](https://github.com/trqsh-tunnel/trqshcli/releases)

## Status

The manifest supports x64 and arm64, but still pins **0.1.2**. Its release
repository is `trqsh-tunnel/trqshcli`. Refresh the version and real checksums before publishing a bucket update. This
guide does not assert availability of an up-to-date public bucket.

The former npm/Python wrapper flow is likewise disabled (plan/13); use the desktop app.

## Prepare a release

| Field | Required update |
| --- | --- |
| `version` | Match the native CLI release. |
| Architecture `url` values | Use the exact published Windows archive URLs. |
| Architecture `hash` values | Copy the SHA-256 values for those exact archives. |
| `autoupdate` URLs | Align archive and checksum templates with the release repository. |
| `checkver` | Verify that discovery tracks CLI releases. |

The `bin` entry remains `trqsh.exe`. Test both architecture entries before
publishing a bucket update.

## Local validation

After updating the manifest, run from this directory in PowerShell:

```powershell
scoop install .\trqsh.json
trqsh --version
trqsh
```

Confirm the version, executable discovery and first-run setup with a release
that includes the welcome guide.

## Update and removal

After the manifest is published to your configured bucket:

```powershell
scoop update trqsh
scoop uninstall trqsh
```

To also clear local credentials and configuration, run `/uninstall` inside the
CLI and press `Y` before package removal. The cloud account is
unaffected.

---

[Manifest source](trqsh.json) · [License](../../LICENSE)
