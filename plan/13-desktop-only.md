# 13 — Desktop-only distribution: disable (don't delete) the public CLI

**Status:** Phases 1–3 implemented (Phase 3 with legacy grace; see its section).
**Depends on:** 00 (contracts unchanged), 03 (agent core — unchanged), 04 (desktop — direction confirmed).
**Owns:** distribution surface only — `web/site`, `web/dashboard` onboarding, `.goreleaser.yaml`,
GitHub workflows, `packaging/` publication, root/docs install instructions, and the TUI entry
gate in `internal/agent/cli`. **No `pkg/proto`, wire, transport, entitlements, or config-schema
changes** (frozen contracts in `00-ARCHITECTURE.md` are untouched).

## Decision (2026-12-11)

trqsh becomes **desktop-first**: the supported end-user client is the Tauri desktop app
(`desktop/`). The standalone CLI/TUI (`trqsh` in a terminal) is **disabled, not deleted**:

- Code stays in the repo (`cmd/trqsh`, `internal/agent/cli/…`, packaging wrappers) so the
  change is reversible by removing a guard/flag.
- Nothing new is **distributed** as a CLI: no binary archives, no `install.sh`/`install.ps1`
  effect, no npm/PyPI publication, no scoop/winget promotion, no website CLI download.
- The hidden `daemon` subcommand **stays fully working** — it is not user-facing CLI, it is
  the agent the desktop app bundles as a sidecar and spawns itself
  (`desktop/src-tauri/src/main.rs` → `trqsh daemon` → loopback control API `127.0.0.1:4041`).
  Deleting `cmd/trqsh` would break the desktop app; that is why "disable" ≠ "delete".
- Bare `trqsh` (TUI entry) in newly built binaries prints a migration message and exits,
  unless `TRQSH_ENABLE_TUI=1` is set (contributors/dev parity). `--version`/`--help` and
  `daemon` are unaffected.
- **Server/edge unchanged (soft disable).** `internal/server` + `cmd/trqshd` accept agents by
  `AgentVersion` only; there is no desktop-vs-CLI client kind on the wire today, and the
  desktop daemon *is* the same binary. Existing CLI installs therefore keep connecting and
  working until they retire naturally. A hard block would require a new `client_kind` field
  in the hello/auth handshake, server enforcement, and would instantly break old desktop
  builds too — explicitly **not** done (see Phase 3 backlog if ever wanted).

## Why the desktop build had to change first

`desktop-build.yml` used to **download the latest released CLI** from `trqshcli` and bundle it
as the sidecar. The moment CLI releases stop, that freezes the agent inside desktop forever
(and it depended on a stale `uzcreator/trqshcli` name). Phase 1 switches CI to **build the
agent from source** (`go build ./cmd/trqsh` with the runner's Rust triple), matching what
`desktop/README.md` already documents for local development. Desktop releases publish to
**`trqsh-tunnel/trqsh`** under `desktop-v<version>` tags — the repo that actually hosts them
today (`desktop-v0.3.1` assets: `trqsh_0.3.1_x64-setup.exe`, `…_x64_en-US.msi`,
`…_aarch64.dmg`, `…_amd64.AppImage`, `…_amd64.deb`, `…_x86_64.rpm`). The website links those
exact Tauri-bundler filenames (same convention as `internal/agent/update.go: assetName`),
never `/releases/latest` (on this repo that resolves to an old CLI `v*` release).

Versioning note: CLI (`0.2.x` on `trqsh-tunnel/trqshcli`) and desktop (`0.3.x` on
`trqsh-tunnel/trqsh`, tags `desktop-v*`) are independent streams. The site carries
`TRQSH_DESKTOP_VERSION` (default `0.3.1`); bump it per desktop release alongside
`desktop/package.json` / `src-tauri/tauri.conf.json` / `Cargo.toml`.

## Inventory → disposition

| Surface | Examples | Phase 1 disposition |
|---|---|---|
| GoReleaser CLI build/archives/`deb,rpm` | `.goreleaser.yaml` `trqsh` build, `cli` archive | Disabled (commented, kept). Edge `trqshd` build/archive stays. |
| Release workflows | `release.yml` `cli_packages`/`npm`/`pypi` jobs; `npm-publish.yml`, `pypi-publish.yml` | Guarded off (`if: false` + comment). `cli` (goreleaser/edge) job stays. |
| Shell/PowerShell installers | `web/site/public/install.{sh,ps1}`, `/install` rewrite | Replaced with deprecation **stubs** (message + link to `/download`). Source scripts in `packaging/` kept intact for re-enable; `packaging/test_shell_install.py` still tests them. |
| npm / PyPI wrappers | `packaging/npm` (`@trqsh-uz/trqsh`), `packaging/pypi` (`trqsh`) | Code kept, **publishing guarded off**, unlinked everywhere. Existing published versions untouched (no yanking). |
| Scoop / winget / Homebrew | `packaging/scoop`, `packaging/winget`, commented brew in goreleaser | Manifests kept, marked disabled, unlinked. |
| Website download | `web/site/lib/downloads.ts`, `components/smart-download.tsx`, `app/(marketing)/download/page.tsx` | Rewritten desktop-first: OS detection → direct desktop installer per OS + all-assets list + release page. |
| Website home/docs/changelog | `app/(marketing)/page.tsx`, `lib/site.ts`, `lib/seo.ts` (npm/pypi `sameAs`), changelog hero | Desktop copy/links; `TRQSH_CLI_GITHUB_REPO`/`TRQSH_LATEST_VERSION` envs retired in favour of `TRQSH_DESKTOP_VERSION`. Historical changelog entries (incl. old CLI notes) kept verbatim — they're history. |
| Dashboard onboarding | `web/dashboard/components/install-steps.tsx` | Desktop-app steps (download → sign in in app → start tunnel in app). |
| Agent binary entry | `internal/agent/cli/cli.go` root `RunE` | TUI gated behind `TRQSH_ENABLE_TUI=1`; default prints migration message. `daemon`, `--version`, `--help` unaffected. CLI self-update (`cli/update.go` → `trqshcli`) becomes unreachable in new builds by construction; kept for re-enable. |
| Desktop updater in agent | `internal/agent/update.go` (→ `trqsh-tunnel/trqsh`, `desktop-v*`) | **Kept as the one supported update path.** No change needed. |
| Edge/server | `cmd/trqshd`, `internal/server`, `internal/api` | **Unchanged.** No client-kind enforcement (soft disable). |
| Docs | portal `getting-started/installation`, `docs/content/installation.md`, `desktop/overview`, both `quickstart` copies, portal `index` hero/install cards, `tunnels/webhooks-ci` | Desktop installation + quickstart instructions w/ real asset names; CI recipe marked retired. Deep reference pages (`agent/cli-reference`, `agent/console-tui`, `tunnels/*` command examples) → Phase 2. |
| Root README/CONTRIBUTING | quickstart, dev snippets, layout table | Desktop quickstart; dev loop shows sidecar build / `TRQSH_ENABLE_TUI=1` clearly labelled dev-only. |

## Phases

### Phase 1 — Disable distribution + desktop-first web (this change)
As the table above. Verification: `go build ./...`, `go test ./internal/agent/cli/...`
(new TUI-gate test), `web/site` typecheck/build, `web/dashboard` build, `rg` audit that no
public page links `trqshcli`, `install.sh` install effect, npm/pip CLI, or `TRQSH_CLI_*`.

### Phase 2 — Desktop parity & polish (implemented alongside Phase 1 follow-up)
The desktop app is already functional (tunnels, inspector+replay, port scan, tray,
embedded terminal, domains/keys/billing/account/settings screens). Implemented:
1. **Release automation:** `desktop-v*` tag push builds + publishes automatically
   (dispatch remains for previews); **universal macOS binary**
   (`--target universal-apple-darwin`, sidecar cross-built for both Apple targets,
   asset `*_universal.dmg`); `checksums.txt` published with every release; a
   `sync-site-version` job bumps `TRQSH_DESKTOP_VERSION` defaults on `main` per tag.
   The workflow also guards version consistency across `tauri.conf.json` /
   `package.json` / `Cargo.toml` (drift found & fixed: Cargo was stuck at 0.2.3,
   which fed the in-app version/update check).
   **Signing is wired but secret-gated**: set `APPLE_CERTIFICATE` (+password /
   identity / team + notary `APPLE_ID`/`APPLE_PASSWORD`) and/or
   `WINDOWS_PFX_BASE64`/`WINDOWS_PFX_PASSWORD` repo secrets and builds sign
   automatically (release notes adapt); unset = unsigned previews as before.
   Owner action remaining: provision those certificates/secrets.
2. **In-app updating:** kept the agent-mediated check (it already compares the
   *app* version via `host.env().version`, checks on launch, and shows a banner;
   the bundled agent is version-stamped with the desktop version in CI so updates
   are atomic). `assetName` now returns the universal `.dmg`. The Tauri updater
   plugin remains a future option once a signing keypair + update endpoint are
   provisioned (same secrets as signing above).
3. **First-run parity:** boot-time migration welcome toast for pre-existing
   `~/.trqsh` sessions (once, localStorage-flagged; fresh sign-ins set the flag
   silently), carry-over copy on the login screen. Dialog parity gaps closed:
   **Custom domain**, **Host header rewrite**, and the **HTTPS (local TLS)**
   protocol option added to New tunnel (agent/types already supported them).
4. **Docs sweep:** portal `cli-reference`/`console-tui` rewritten as
   archived/desktop-mapped references; `remote-control` marked legacy-console
   (desktop pairing UI is a follow-up — pairing publishes console state the
   desktop doesn't yet stream); tunnel/config/auth/error/self-hosting pages in
   both portal and `docs/content` converted from shell/console commands to
   desktop flows. `gen-changelog.mjs` no longer fetches `trqshcli` — frozen CLI
   entries are preserved from the previous snapshot (verified: IDs unchanged).
5. **Old-install wind-down:** no hard date set; existing CLI installs keep
   working (soft disable). Revisit only if/when Phase 3 is explicitly wanted.

Remaining follow-ups (not blockers): provision signing certificates; Tauri
updater plugin; decide the legacy (empty client_kind) cutoff date for Phase 3
grace; prove `desktop-build.yml` with a real dispatch/tag run in CI.

### Phase 3 — Enforcement (implemented with legacy grace)
`client_kind` was added to Hello (`pkg/proto`, field 8; `00-ARCHITECTURE.md` amended first
per the frozen-contract rule — additive proto3, `protocol_version` stays `"1"`) plus the
`ERR_CLIENT_RETIRED` code. The agent sends `TRQSH_CLIENT_KIND` (the desktop app sets
`desktop` when spawning its bundled agent; hand-run builds default to `cli`). The edge
**refuses any explicit non-`desktop` kind** with `ERR_CLIENT_RETIRED`, and accepts **empty
kind for grace** (legacy pre-kind agents — old CLI and old desktop alike) until an
owner-set cutoff date. This is policy for shipped builds, not a security boundary (the
kind comes from the agent's own environment). Tests: kind resolution unit test, edge
policy table test (cli/bogus refused; desktop/empty accepted), agent e2e harness dials
as `desktop`.

QR pairing follow-up also implemented in desktop (Settings → Remote pairing):
starts a session via `POST /remote/start`, renders the QR, publishes state
snapshots, and executes the allowlisted phone commands (`status`, `ls`, `http`,
`stop`, `requests`, `whoami`, `version`, `help`) from `remote` events.

## Re-enable checklist (proof of reversibility)
Remove the `if: false` workflow guards → uncomment goreleaser `trqsh` build/`cli` archive →
restore `web/site/public/install.*` from `packaging/` → set `TRQSH_ENABLE_TUI=1` (or remove
the gate) → point site envs back. No schema/server migration to undo.

## Done criteria (Phase 1)
- [ ] `trqsh.uz/download` offers desktop installers only; no page/CLI link to npm, pip,
      scoop, winget, `install.sh|ps1` *install effect*, or `trqshcli` releases.
- [ ] `go build ./cmd/trqsh && ./trqsh` prints the migration message (exit 0);
      `./trqsh daemon` and `./trqsh --version` unchanged; `TRQSH_ENABLE_TUI=1 ./trqsh`
      opens the TUI as before.
- [ ] `desktop-build.yml` builds the sidecar from source and publishes to
      `trqsh-tunnel/trqsh` `desktop-v*` (verified by manual dispatch — this workflow is
      dispatch-only; local box cannot link Rust).
- [ ] Edge (`trqshd`) still builds/releases; existing CLI agents still connect (no server
      change in diff).
