# trqsh CLI installer for Windows — DISABLED 2026-12-11 (plan/13, desktop-only).
#
# This URL used to install the standalone trqsh CLI (trqsh.exe). It now serves
# only this notice so existing bookmarks/scripts fail loudly instead of
# installing a retired client. The real installer is preserved at
# packaging/install.ps1 in the repo (unpublished) if CLI distribution is ever
# re-enabled.
#
#   irm https://trqsh.uz/install.ps1 | iex

Write-Host @'

  trqsh / install

  The standalone CLI is no longer distributed. Get the desktop app instead:
    https://trqsh.uz/download

  Already have the CLI? It keeps working for now, and your %USERPROFILE%\.trqsh
  sign-in, config and tunnels carry over to the desktop app unchanged.
'@

# throw, never exit: under `iex` exit would close the user's shell.
throw "trqsh install: CLI distribution disabled (plan/13) — download the desktop app at https://trqsh.uz/download"
