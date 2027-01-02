import { agent, hasTauri } from "./agent";

const DOWNLOAD_PAGE = "https://trqsh.uz/download";

export interface AvailableUpdate {
  version: string;
  /** True when the app can install it itself; otherwise `url` is a download. */
  inApp: boolean;
  url: string;
}

/** The newer release, if there is one. Builds that cannot update themselves (no
 *  signing key, or the update feed is unreachable) fall back to the release list
 *  and a manual download. */
export async function findUpdate(): Promise<AvailableUpdate | null> {
  if (hasTauri()) {
    try {
      const { invoke } = await import("@tauri-apps/api/core");
      const found = await invoke<{ version: string } | null>("update_check");
      return found
        ? { version: found.version, inApp: true, url: DOWNLOAD_PAGE }
        : null;
    } catch {
      /* fall back to the manual download below */
    }
  }
  const latest = await agent.checkUpdate();
  return latest.available
    ? { version: latest.version, inApp: false, url: latest.url || DOWNLOAD_PAGE }
    : null;
}

/** Downloads and installs the update found by findUpdate, then the app reopens.
 *  `onProgress` gets 0–100, or null while the size is unknown. */
export async function installUpdate(
  onProgress: (percent: number | null) => void,
): Promise<void> {
  const { invoke } = await import("@tauri-apps/api/core");
  const { listen } = await import("@tauri-apps/api/event");
  const stop = await listen<{ downloaded: number; total: number | null }>(
    "update:progress",
    ({ payload }) =>
      onProgress(
        payload.total
          ? Math.min(100, Math.round((payload.downloaded / payload.total) * 100))
          : null,
      ),
  );
  try {
    await invoke("update_install");
  } finally {
    stop();
  }
}
