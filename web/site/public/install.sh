#!/bin/sh
# trqsh CLI installer — DISABLED 2026-12-11 (plan/13, desktop-only distribution).
#
# This URL used to install the standalone trqsh CLI. It now serves only this
# notice so existing bookmarks/scripts fail loudly instead of installing a
# retired client. The real installer is preserved at packaging/install.sh in
# the repo (unpublished) if CLI distribution is ever re-enabled.
#
#   curl -fsSL https://trqsh.uz/install.sh | sh
cat >&2 <<'EOF'

  trqsh / install

  The standalone CLI is no longer distributed. Get the desktop app instead:
    https://trqsh.uz/download

  Already have the CLI? It keeps working for now, and your ~/.trqsh sign-in,
  config and tunnels carry over to the desktop app unchanged.

EOF
exit 1
