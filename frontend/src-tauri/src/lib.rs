mod cloud_files;
mod host;
mod media;
mod span;
use serde_json::Value;
use std::sync::Mutex;
use tauri::{Manager, RunEvent, State};
struct Runtime {
    probe: Option<std::path::PathBuf>,
    info: Value,
    handle: Mutex<Option<host::Handle>>,
}
#[tauri::command]
fn bootstrap(state: State<'_, Runtime>) -> Value {
    let mut info = state.info.clone();
    if state.probe.is_some() {
        info["verifyStartup"] = true.into();
    }
    info
}

#[tauri::command]
fn startup_verified(app: tauri::AppHandle, state: State<'_, Runtime>) {
    if let Some(dir) = &state.probe {
        if std::fs::write(dir.join("ready"), b"ready").is_ok() {
            app.exit(0);
        }
    }
}

#[cfg_attr(mobile, tauri::mobile_entry_point)]
pub fn run() {
    tauri::Builder::default()
        .setup(|app| {
            #[cfg(desktop)]
            let probe = std::env::var_os("DRIVE_UI_PROBE")
                .filter(|_| std::env::args_os().nth(1).as_deref() == Some(std::ffi::OsStr::new("--verify-startup")))
                .map(std::path::PathBuf::from);
            #[cfg(mobile)]
            let probe: Option<std::path::PathBuf> = None;
            let dir = probe.clone().unwrap_or(app.path().app_data_dir()?).join(if cfg!(debug_assertions) {
                "profile-dev"
            } else {
                "profile"
            });
            std::fs::create_dir_all(&dir)?;
            let path = dir.join("runtime.json");
            if !path.exists() {
                let origins = if cfg!(debug_assertions) {
                    vec!["http://127.0.0.1:1420"]
                } else {
                    vec![
                        "tauri://localhost",
                        "http://tauri.localhost",
                        "https://tauri.localhost",
                    ]
                };
                std::fs::write(
                    path,
                    serde_json::to_vec(
                        &serde_json::json!({"origins":origins,"privateWorkspace":true}),
                    )?,
                )?;
            }
            let (info, handle) = host::start(&dir)?;
            app.manage(Runtime {
                info,
                probe,
                handle: Mutex::new(Some(handle)),
            });
            Ok(())
        })
        .invoke_handler(tauri::generate_handler![bootstrap, startup_verified, cloud_files::show_cloud_root])
        .register_asynchronous_uri_scheme_protocol("drive-media", |ctx, request, responder| {
            let info = ctx.app_handle().state::<Runtime>().info.clone();
            tauri::async_runtime::spawn(async move {
                let response = media::serve(info, request).await.unwrap_or_else(|| {
                    tauri::http::Response::builder()
                        .status(502)
                        .body(Vec::new())
                        .unwrap()
                });
                responder.respond(response);
            });
        })
        .build(tauri::generate_context!())
        .expect("Drive initialization failed")
        .run(|app, event| match event {
            RunEvent::Exit => {
                if let Some(s) = app.try_state::<Runtime>() {
                    if let Ok(mut h) = s.handle.lock() {
                        h.take();
                    }
                }
            }
            #[cfg(mobile)]
            RunEvent::Resumed => host::resume(),
            #[cfg(mobile)]
            RunEvent::WindowEvent {
                event: tauri::WindowEvent::Suspended,
                ..
            } => host::suspend(),
            _ => {}
        });
}
