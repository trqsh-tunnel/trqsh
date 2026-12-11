# Installation

Install the trqsh **desktop app** on Windows, macOS or Linux, then sign in inside the app and start a tunnel — no terminal, Node.js or Python required. The standalone CLI is retired (desktop-only distribution, see `plan/13-desktop-only.md` in the repo): its shell/PowerShell installers, npm and PyPI packages are no longer published, and `https://trqsh.uz/install.sh` / `install.ps1` now only explain the move. Existing CLI installs keep working for now, and the app reuses the same `~/.trqsh` sign-in and config.

## Desktop app installers

Open [Downloads](/download) — it detects your OS and links the right installer from the current `desktop-v*` release:

| Platform | Installer |
| --- | --- |
| Windows x64 | `trqsh_<version>_x64-setup.exe` (or the `.msi`) |
| macOS (Apple Silicon + Intel) | `trqsh_<version>_universal.dmg` |
| Linux x64 | AppImage, `.deb` or `.rpm` (`trqsh_<version>_amd64.*`) |

Current gaps, honestly: ARM64-Windows and ARM64-Linux native installers are not published yet — check the [release page](https://github.com/trqsh-tunnel/trqsh/releases) for the full asset list (verify any download against its `checksums.txt`). Builds are unsigned previews unless the release notes say otherwise: Windows may warn about an unknown publisher — choose **More info → Run anyway**; on macOS, right-click the app → **Open** the first time.

Run the installer normally for your OS. On first launch the app walks you through GitHub/Google sign-in (or an API key under **Use an API key instead**); pick a detected local port or enter one (for example `3000`), and copy the public URL from the tunnel card.

## Verify installation

Launch **trqsh** from your applications menu / system tray: you should see the sign-in screen (first run) or your tunnels list. Closing the window parks trqsh in the tray with tunnels still running; quit from the tray menu or the in-app Quit to stop everything.

## Update

Download the new installer from [Downloads](/download) (or use the app's update check, which points at the newest `desktop-v*` release) and run it over the old install. Your data in `~/.trqsh` is untouched. The release page lists exactly what changed.

## Uninstall

Remove the desktop app with your OS installer/uninstaller. To also erase local sign-in, config and cache, delete the `~/.trqsh` folder afterwards. That does not delete your cloud account — manage keys, domains and billing in the [dashboard](https://app.trqsh.uz).

## Coming from the CLI?

- Your existing sign-in, saved tunnels and config in `~/.trqsh` carry over unchanged.
- Fluid habits map over: `/http 3000` → **New tunnel** in the app; `/pin traffic` → the **Inspector** screen; `/down` → tray **Quit**.
- Contributors can still build and run the legacy console locally with `TRQSH_ENABLE_TUI=1 go run ./cmd/trqsh …` — it is no longer shipped or published as a CLI.

Next: [Create your first tunnel](/docs/quickstart).
