// The webview can reveal only a managed root, never an arbitrary shell path.
#[cfg(windows)]
fn valid_id(id: &str) -> bool {
    id.len() == 64 && id.bytes().all(|b| b.is_ascii_digit() || (b'a'..=b'f').contains(&b))
}

#[tauri::command]
pub(crate) fn show_cloud_root(app: tauri::AppHandle, id: String) -> Result<(), String> {
    #[cfg(windows)]
    {
        use tauri::Manager;
        if !valid_id(&id) {
            return Err("Invalid root".into());
        }
        let profile = if cfg!(debug_assertions) { "profile-dev" } else { "profile" };
        let dir = app.path().app_data_dir().map_err(|_| "Profile unavailable")?.join(profile);
        let dir = dir.canonicalize().map_err(|_| "Profile unavailable")?;
        let root = dir.join("CloudFiles").join(id);
        if !root.is_dir() || root.canonicalize().ok().as_ref() != Some(&root) {
            return Err("Root unavailable".into());
        }
        let windows = std::env::var_os("SystemRoot").ok_or("Windows unavailable")?;
        let explorer = std::path::Path::new(&windows).join("explorer.exe");
        // Explorer does not consistently accept verbatim paths (\\?\).
        let visible = root.to_str().ok_or("Invalid root")?;
        std::process::Command::new(explorer)
            .arg(visible.strip_prefix(r"\\?\").unwrap_or(visible))
            .spawn()
            .map_err(|_| "Cannot open Explorer")?;
        Ok(())
    }
    #[cfg(not(windows))]
    {
        let _ = (app, id);
        Err("Unavailable on this platform".into())
    }
}

#[cfg(all(test, windows))]
mod tests {
    #[test]
    fn reveal_requires_a_single_opaque_root_id() {
        assert!(super::valid_id(&"abc123ef".repeat(8)));
        for name in ["", "..", "C:/", &"z".repeat(64), &format!("../{}", "a".repeat(61))] {
            assert!(!super::valid_id(name));
        }
    }
}
