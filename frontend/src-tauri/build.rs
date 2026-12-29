fn main() {
    let os = std::env::var("CARGO_CFG_TARGET_OS").unwrap();
    if os == "android" || os == "ios" {
        let dir = std::env::var("DRIVE_MOBILE_LIB_DIR").unwrap_or_else(|_| {
            format!(
                "{}/binaries/{}",
                env!("CARGO_MANIFEST_DIR"),
                std::env::var("TARGET").unwrap()
            )
        });
        println!("cargo:rerun-if-env-changed=DRIVE_MOBILE_LIB_DIR");

        if os == "ios" {
            // LiveContainer compatibility (modeled on OpenListDrive-Glass):
            // Keep the Go static archive and runtime constructors out of the main
            // iOS executable. DriveEngine.framework is loaded on demand via dlopen()
            // after Rust sets GODEBUG=asyncpreemptoff=1.
            let engine = std::path::Path::new(&dir).join("DriveEngine.framework/DriveEngine");
            assert!(
                engine.is_file(),
                "Run native/prepare.py ios before compiling for ios (missing DriveEngine.framework)"
            );
            println!("cargo:rerun-if-changed={}", engine.display());
            println!("cargo:rustc-link-lib=framework=CoreFoundation");
        } else {
            let lib = std::path::Path::new(&dir).join("libdrive.so");
            assert!(
                lib.is_file(),
                "Run native/prepare.py android before compiling for android"
            );
            println!("cargo:rerun-if-changed={}", lib.display());
            println!("cargo:rustc-link-search=native={dir}");
            println!("cargo:rustc-link-lib=dylib=drive");
        }
    }
    tauri_build::build()
}
