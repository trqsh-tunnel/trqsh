//! In-app updates: check, download, verify the signature, install and relaunch.
//! Releases publish `latest.json` next to their installers (see
//! .github/workflows/desktop-build.yml).

use std::sync::Mutex;

use serde::Serialize;
use tauri::{AppHandle, Emitter, State};
use tauri_plugin_updater::{Update, UpdaterExt};

/// The update found by the last check, waiting for the user to accept it.
#[derive(Default)]
pub struct Pending(Mutex<Option<Update>>);

#[derive(Serialize)]
pub struct Available {
    version: String,
}

#[derive(Clone, Serialize)]
struct Progress {
    downloaded: u64,
    total: Option<u64>,
}

/// A build made without the signing key carries no public key and cannot verify
/// an update, so it says so and the UI offers a manual download instead.
fn signing_configured(app: &AppHandle) -> bool {
    app.config()
        .plugins
        .0
        .get("updater")
        .and_then(|u| u.get("pubkey"))
        .and_then(|k| k.as_str())
        .is_some_and(|k| !k.trim().is_empty())
}

#[tauri::command]
pub async fn update_check(
    app: AppHandle,
    pending: State<'_, Pending>,
) -> Result<Option<Available>, String> {
    if !signing_configured(&app) {
        return Err("in-app updates are not set up in this build".into());
    }
    let exiting = app.clone();
    let update = app
        .updater_builder()
        // Windows: the installer closes the app. Stop the agent first so its
        // binary can be replaced.
        .on_before_exit(move || crate::stop_agent(&exiting))
        .build()
        .map_err(|e| e.to_string())?
        .check()
        .await
        .map_err(|e| e.to_string())?;
    let found = update.as_ref().map(|u| Available {
        version: u.version.clone(),
    });
    *pending.0.lock().map_err(|e| e.to_string())? = update;
    Ok(found)
}

#[tauri::command]
pub async fn update_install(app: AppHandle, pending: State<'_, Pending>) -> Result<(), String> {
    let update = pending
        .0
        .lock()
        .map_err(|e| e.to_string())?
        .clone()
        .ok_or("no update is waiting")?;

    let progress = app.clone();
    let mut downloaded = 0u64;
    let bytes = update
        .download(
            move |chunk, total| {
                downloaded += chunk as u64;
                let _ = progress.emit("update:progress", Progress { downloaded, total });
            },
            || {},
        )
        .await
        .map_err(|e| e.to_string())?;

    // The installer replaces the bundled agent, which must not be running.
    crate::stop_agent(&app);
    if let Err(e) = update.install(bytes) {
        crate::start_agent(&app);
        return Err(e.to_string());
    }
    // Windows never gets here: its installer closes and reopens the app.
    app.restart();
}
