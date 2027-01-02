# Installation

Install the trqsh **desktop app** on Windows, macOS or Linux, sign in inside the app and start a tunnel. The tunnel agent is included, so you do not need Node.js, Python or anything else.

## Desktop app installers

Open [Downloads](/download): it detects your OS and links the right installer from the current release.

| Platform | Installer |
| --- | --- |
| Windows x64 | `trqsh_<version>_x64-setup.exe` (or the `.msi`) |
| macOS (Apple Silicon + Intel) | `trqsh_<version>_universal.dmg` |
| Linux x64 | AppImage, `.deb` or `.rpm` |

Native ARM64 installers for Windows and Linux are not published yet. Check the [release page](https://github.com/trqsh-tunnel/trqsh/releases) for the full list, and verify a download against its `checksums.txt`.

Builds are unsigned previews unless the release notes say otherwise. Windows may warn about an unknown publisher: choose **More info → Run anyway**. On macOS, right-click the app and choose **Open** the first time.

## First run

Sign in with GitHub or Google (or an API key under **Have an API key?**), choose **New tunnel**, enter your port (for example `3000`) and copy the public URL from the tunnel card. Opening tunnels needs a plan; your first one starts with a free trial.

Closing the window keeps trqsh in the system tray with tunnels still running. Quit from the tray menu to stop everything.

## Update

When a new version is ready, a bar appears at the bottom of the app. Choose **Update now** and trqsh downloads, installs and reopens by itself. Your sign-in and settings stay. Versions 0.3.6 and older cannot do this: download the new installer from [Downloads](/download) once and run it over the old one.

## Uninstall

Remove the app with your OS uninstaller. To also erase the local sign-in, settings and cache, delete the `~/.trqsh` folder afterwards (`%USERPROFILE%\.trqsh` on Windows). This does not delete your account; manage keys, domains and billing in the [dashboard](https://app.trqsh.uz).

Next: [Create your first tunnel](/docs/quickstart).
