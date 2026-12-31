import { site } from "./site";

// Desktop-only distribution (plan/13): downloads are the Tauri desktop
// installers published under desktop-v<version> tags on the main repo.
// Asset file names follow Tauri's bundler convention — the same names
// internal/agent/update.go builds for the in-app updater
// (trqsh_<v>_x64-setup.exe, trqsh_<v>_universal.dmg, trqsh_<v>_amd64.AppImage…)
// and desktop-build.yml publishes. Never link /releases/latest here: on this
// repo that resolves to a frozen CLI v* release, not the newest desktop-v*.
const v = site.desktopVersion;
const base = `${site.githubUrl}/releases/download/desktop-v${v}`;

/** Release page for the exact desktop version the direct links target. */
export const desktopReleaseUrl = `${site.githubUrl}/releases/tag/desktop-v${v}`;

export type OSId = "macos" | "windows" | "linux";
export type Arch = "arm64" | "amd64";
export interface Asset {
  label: string;
  href: string;
  arch: Arch;
  kind: string;
}
export interface OSDownload {
  id: OSId;
  name: string;
  tagline: string;
  /** Direct installer downloads, best first (assets[0] is the primary CTA). */
  assets: Asset[];
  /** Honest caveat for this OS/arch today (e.g. Intel Macs, ARM64 Windows). */
  note?: string;
}

const installer = (arch: Arch, label: string, file: string, kind: string): Asset => ({
  label,
  arch,
  kind,
  href: `${base}/${file}`,
});

export const OS_DOWNLOADS: Record<OSId, OSDownload> = {
  macos: {
    id: "macos",
    name: "macOS",
    tagline: "Apple Silicon and Intel",
    assets: [
      installer("arm64", "macOS (.dmg) — Apple Silicon & Intel", `trqsh_${v}_universal.dmg`, "DMG installer (universal)"),
    ],
  },
  windows: {
    id: "windows",
    name: "Windows",
    tagline: "x64 and ARM64",
    assets: [
      installer("amd64", "Windows x64 (.exe)", `trqsh_${v}_x64-setup.exe`, "EXE installer"),
      installer("amd64", "Windows x64 (.msi)", `trqsh_${v}_x64_en-US.msi`, "MSI installer"),
    ],
    note: "ARM64 Windows has no native installer yet — the x64 build runs under emulation; see the release page.",
  },
  linux: {
    id: "linux",
    name: "Linux",
    tagline: "x64 and ARM64",
    assets: [
      installer("amd64", "Linux x64 (AppImage)", `trqsh_${v}_amd64.AppImage`, "AppImage"),
      installer("amd64", "Linux x64 (.deb)", `trqsh_${v}_amd64.deb`, "Debian package"),
      installer("amd64", "Linux x64 (.rpm)", `trqsh-${v}-1.x86_64.rpm`, "RPM package"),
    ],
    note: "ARM64 Linux installer is not published yet — see the release page.",
  },
};
export const OS_ORDER: OSId[] = ["macos", "windows", "linux"];
export const OS_LABEL: Record<OSId, string> = { macos: "macOS", windows: "Windows", linux: "Linux" };
export const ARCH_LABEL: Record<Arch, string> = { arm64: "Apple Silicon / ARM64", amd64: "Intel / x64" };

/** The primary (recommended) installer for an OS — assets[0] by construction. */
export function primaryAsset(os: OSId): Asset {
  return OS_DOWNLOADS[os].assets[0];
}
