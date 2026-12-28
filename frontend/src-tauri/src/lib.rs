mod host;
mod media;
mod span;
use serde_json::Value;
use std::sync::Mutex;
use tauri::{Manager, RunEvent, State};
struct Runtime {
    info: Value,
    handle: Mutex<Option<host::Handle>>,
}
#[tauri::command]
fn bootstrap(state: State<'_, Runtime>) -> Value {
    state.info.clone()
}

#[cfg_attr(mobile, tauri::mobile_entry_point)]
pub fn run() {
    tauri::Builder::default()
        .setup(|app| {
            let dir = app.path().app_data_dir()?.join(if cfg!(debug_assertions) {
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
                    serde_json::to_vec(&serde_json::json!({"origins":origins,"privateWorkspace":true}))?,
                )?;
            }
            let (info, handle) = host::start(&dir)?;
            app.manage(Runtime {
                info,
                handle: Mutex::new(Some(handle)),
            });
            Ok(())
        })
        .invoke_handler(tauri::generate_handler![bootstrap])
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
