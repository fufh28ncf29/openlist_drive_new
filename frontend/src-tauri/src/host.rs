use serde_json::Value;
use std::path::Path;
type Result<T> = std::result::Result<T, Box<dyn std::error::Error>>;
#[cfg(desktop)]
mod platform {
    use super::*;
    use std::{
        io::{BufRead, BufReader, Read},
        process::{Child, Command, Stdio},
        time::Duration,
    };
    pub struct Handle(Child);
    impl Drop for Handle {
        fn drop(&mut self) {
            drop(self.0.stdin.take());
            for _ in 0..120 {
                if matches!(self.0.try_wait(), Ok(Some(_))) {
                    return;
                }
                std::thread::sleep(Duration::from_millis(50))
            }
            let _ = self.0.kill();
            let _ = self.0.wait();
        }
    }
    pub fn start(dir: &Path) -> Result<(Value, Handle)> {
        let mut command = Command::new(
            std::env::current_exe()?
                .with_file_name(format!("drive-sidecar{}", std::env::consts::EXE_SUFFIX)),
        );
        let parent = std::env::current_exe()?
            .parent()
            .ok_or("missing program directory")?
            .to_path_buf();
        #[cfg(target_os = "macos")]
        let media = parent
            .join("../Resources/DriveMedia")
            .join(std::env::consts::ARCH);
        #[cfg(not(target_os = "macos"))]
        let media = parent.join("DriveMedia");
        for (key, name) in [
            ("DRIVE_FFMPEG", "ffmpeg"),
            ("DRIVE_FFPROBE", "ffprobe"),
            ("DRIVE_MPV", "mpv"),
        ] {
            let file = if cfg!(target_os = "macos") && name == "mpv" {
                media.join("mpv.app/Contents/MacOS/mpv")
            } else {
                media.join(format!("{}{}", name, std::env::consts::EXE_SUFFIX))
            };
            if file.is_file() {
                command.env(key, file);
            }
        }
        #[cfg(windows)]
        {
            use std::os::windows::process::CommandExt;
            command.creation_flags(0x08000000);
        }
        let mut handle = Handle(
            command
                .arg("-data")
                .arg(dir)
                .stdin(Stdio::piped())
                .stdout(Stdio::piped())
                .spawn()?,
        );
        let stdout = handle.0.stdout.take().ok_or("no bootstrap pipe")?;
        let (tx, rx) = std::sync::mpsc::channel();
        std::thread::spawn(move || {
            let mut reader = BufReader::new(stdout);
            let mut line = String::new();
            let _ = Read::by_ref(&mut reader).take(16384).read_line(&mut line);
            let _ = tx.send(line);
            let _ = std::io::copy(&mut reader, &mut std::io::sink());
        });
        let line = rx.recv_timeout(Duration::from_secs(30))?;
        Ok((serde_json::from_str(&line)?, handle))
    }
}
#[cfg(mobile)]
mod platform {
    use super::*;
    use std::ffi::{c_char, CStr, CString};
    extern "C" {
        fn Start(dir: *const c_char) -> *mut c_char;
        fn DriveFree(p: *mut c_char);
        fn Suspend();
        fn Resume();
        fn Stop() -> i32;
    }
    pub struct Handle;
    impl Drop for Handle {
        fn drop(&mut self) {
            unsafe {
                Stop();
            }
        }
    }
    pub fn suspend() {
        unsafe { Suspend() }
    }
    pub fn resume() {
        unsafe { Resume() }
    }
    pub fn start(dir: &Path) -> Result<(Value, Handle)> {
        let raw = CString::new(dir.to_str().ok_or("invalid path")?)?;
        let ptr = unsafe { Start(raw.as_ptr()) };
        if ptr.is_null() {
            return Err("mobile startup failed".into());
        }
        let handle = Handle;
        let info = unsafe {
            let r = serde_json::from_slice(CStr::from_ptr(ptr).to_bytes());
            DriveFree(ptr);
            r?
        };
        Ok((info, handle))
    }
}
pub use platform::*;
