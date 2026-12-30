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
        let exe = std::env::current_exe()?;
        let mut command = Command::new(
            exe.with_file_name(format!("drive-sidecar{}", std::env::consts::EXE_SUFFIX)),
        );
        let openlist = exe.with_file_name(format!("openlist{}", std::env::consts::EXE_SUFFIX));
        if openlist.is_file() {
            command.env("DRIVE_OPENLIST", openlist);
        }
        let parent = exe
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
            ("DRIVE_RCLONE", "rclone"),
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
        #[cfg(target_os = "macos")]
        let mpv_cfg = parent.join("../Resources/DriveMedia/mpv-config");
        #[cfg(not(target_os = "macos"))]
        let mpv_cfg = media.join("mpv-config");
        if mpv_cfg.is_dir() {
            command.env("DRIVE_MPV_CONFIG", mpv_cfg);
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

#[cfg(target_os = "android")]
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

#[cfg(target_os = "ios")]
mod platform {
    use super::*;
    use std::ffi::{c_char, c_int, c_void, CStr, CString};
    use std::path::PathBuf;
    use std::sync::OnceLock;

    const RTLD_NOW: c_int = 0x2;
    const RTLD_LOCAL: c_int = 0x4;
    const K_CF_URL_POSIX_PATH_STYLE: isize = 0;
    const K_CF_STRING_ENCODING_UTF8: u32 = 0x0800_0100;

    #[repr(C)]
    struct DlInfo {
        dli_fname: *const c_char,
        dli_fbase: *mut c_void,
        dli_sname: *const c_char,
        dli_saddr: *mut c_void,
    }

    extern "C" {
        fn dlopen(path: *const c_char, mode: c_int) -> *mut c_void;
        fn dlsym(handle: *mut c_void, symbol: *const c_char) -> *mut c_void;
        fn dlerror() -> *const c_char;
        fn dladdr(addr: *const c_void, info: *mut DlInfo) -> c_int;
        fn getenv(name: *const c_char) -> *const c_char;
        fn setenv(name: *const c_char, value: *const c_char, overwrite: c_int) -> c_int;
        fn unsetenv(name: *const c_char) -> c_int;
        fn CFBundleGetMainBundle() -> *mut c_void;
        fn CFBundleCopyBundleURL(bundle: *mut c_void) -> *mut c_void;
        fn CFURLCopyFileSystemPath(url: *mut c_void, path_style: isize) -> *mut c_void;
        fn CFStringGetCString(
            the_string: *mut c_void,
            buffer: *mut c_char,
            buffer_size: isize,
            encoding: u32,
        ) -> u8;
        fn CFRelease(cf: *mut c_void);
    }

    type StartFn = unsafe extern "C" fn(*const c_char) -> *mut c_char;
    type FreeFn = unsafe extern "C" fn(*mut c_char);
    type VoidFn = unsafe extern "C" fn();
    type StopFn = unsafe extern "C" fn() -> c_int;

    struct EngineFns {
        start: StartFn,
        free: FreeFn,
        suspend: VoidFn,
        resume: VoidFn,
        stop: StopFn,
    }
    unsafe impl Send for EngineFns {}
    unsafe impl Sync for EngineFns {}

    static ENGINE: OnceLock<EngineFns> = OnceLock::new();

    fn main_bundle_dir() -> Option<PathBuf> {
        unsafe {
            let bundle = CFBundleGetMainBundle();
            if bundle.is_null() {
                return None;
            }
            let url = CFBundleCopyBundleURL(bundle);
            if url.is_null() {
                return None;
            }
            let path_cf = CFURLCopyFileSystemPath(url, K_CF_URL_POSIX_PATH_STYLE);
            CFRelease(url);
            if path_cf.is_null() {
                return None;
            }
            let mut buf = vec![0u8; 4096];
            let ok = CFStringGetCString(
                path_cf,
                buf.as_mut_ptr() as *mut c_char,
                buf.len() as isize,
                K_CF_STRING_ENCODING_UTF8,
            );
            CFRelease(path_cf);
            if ok == 0 {
                return None;
            }
            let text = CStr::from_ptr(buf.as_ptr() as *const c_char)
                .to_str()
                .ok()?;
            Some(PathBuf::from(text))
        }
    }

    fn image_bundle_dir() -> Option<PathBuf> {
        unsafe {
            let mut info = DlInfo {
                dli_fname: std::ptr::null(),
                dli_fbase: std::ptr::null_mut(),
                dli_sname: std::ptr::null(),
                dli_saddr: std::ptr::null_mut(),
            };
            if dladdr(start as *const c_void, &mut info) == 0 || info.dli_fname.is_null() {
                return None;
            }
            let fname = CStr::from_ptr(info.dli_fname).to_str().ok()?;
            Path::new(fname).parent().map(Path::to_path_buf)
        }
    }

    fn resolve_engine_path() -> Option<PathBuf> {
        let rel = "Frameworks/DriveEngine.framework/DriveEngine";
        for base in [main_bundle_dir(), image_bundle_dir()]
            .into_iter()
            .flatten()
        {
            let candidate = base.join(rel);
            if candidate.is_file() {
                return Some(candidate);
            }
        }
        None
    }

    unsafe fn resolve_sym<T>(handle: *mut c_void, name: &[u8]) -> Result<T> {
        let sym = dlsym(handle, name.as_ptr() as *const c_char);
        if sym.is_null() {
            return Err(format!(
                "DriveEngine missing symbol {}",
                CStr::from_bytes_with_nul(name)
                    .map(|s| s.to_string_lossy())
                    .unwrap_or_default()
            )
            .into());
        }
        Ok(std::mem::transmute_copy(&sym))
    }

    fn load_engine() -> Result<&'static EngineFns> {
        if let Some(fns) = ENGINE.get() {
            return Ok(fns);
        }
        let path = resolve_engine_path()
            .ok_or("DriveEngine.framework 缺失，请完整安装 LiveContainer 优化版 IPA。")?;
        let c_path = CString::new(path.to_str().ok_or("invalid framework path")?)?;
        let key = CString::new("GODEBUG")?;

        // Set GODEBUG=asyncpreemptoff=1 BEFORE dlopen loads the Go runtime
        // constructors so SIGURG async preemption never collides with LiveContainer.
        let handle = unsafe {
            let prev = getenv(key.as_ptr());
            let prev_str = if prev.is_null() {
                None
            } else {
                Some(CStr::from_ptr(prev).to_string_lossy().into_owned())
            };
            let next_val = match &prev_str {
                Some(v) if v.contains("asyncpreemptoff=1") => v.clone(),
                Some(v) if !v.is_empty() => format!("{v},asyncpreemptoff=1"),
                _ => "asyncpreemptoff=1".to_owned(),
            };
            if let Ok(c_next) = CString::new(next_val) {
                setenv(key.as_ptr(), c_next.as_ptr(), 1);
            }
            let lib = dlopen(c_path.as_ptr(), RTLD_NOW | RTLD_LOCAL);
            match prev_str {
                Some(v) => {
                    if let Ok(c_prev) = CString::new(v) {
                        setenv(key.as_ptr(), c_prev.as_ptr(), 1);
                    }
                }
                None => {
                    unsetenv(key.as_ptr());
                }
            }
            lib
        };
        if handle.is_null() {
            let detail = unsafe {
                let err = dlerror();
                if err.is_null() {
                    "dyld".to_owned()
                } else {
                    CStr::from_ptr(err).to_string_lossy().into_owned()
                }
            };
            return Err(format!(
                "DriveEngine.framework 载入失败，请确认容器已为内嵌框架签名 ({detail})"
            )
            .into());
        }
        let fns = unsafe {
            EngineFns {
                start: resolve_sym(handle, b"Start\0")?,
                free: resolve_sym(handle, b"DriveFree\0")?,
                suspend: resolve_sym(handle, b"Suspend\0")?,
                resume: resolve_sym(handle, b"Resume\0")?,
                stop: resolve_sym(handle, b"Stop\0")?,
            }
        };
        let _ = ENGINE.set(fns);
        Ok(ENGINE.get().unwrap())
    }

    pub struct Handle;
    impl Drop for Handle {
        fn drop(&mut self) {
            if let Some(fns) = ENGINE.get() {
                unsafe {
                    (fns.stop)();
                }
            }
        }
    }
    pub fn suspend() {
        if let Some(fns) = ENGINE.get() {
            unsafe {
                (fns.suspend)();
            }
        }
    }
    pub fn resume() {
        if let Some(fns) = ENGINE.get() {
            unsafe {
                (fns.resume)();
            }
        }
    }
    pub fn start(dir: &Path) -> Result<(Value, Handle)> {
        let fns = load_engine()?;
        let raw = CString::new(dir.to_str().ok_or("invalid path")?)?;
        let ptr = unsafe { (fns.start)(raw.as_ptr()) };
        if ptr.is_null() {
            return Err("mobile startup failed".into());
        }
        let handle = Handle;
        let info = unsafe {
            let r = serde_json::from_slice(CStr::from_ptr(ptr).to_bytes());
            (fns.free)(ptr);
            r?
        };
        Ok((info, handle))
    }
}

pub use platform::*;
