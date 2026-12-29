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
        let name = if os == "ios" {
            "libdrive.a"
        } else {
            "libdrive.so"
        };
        let lib = std::path::Path::new(&dir).join(name);
        assert!(
            lib.is_file(),
            "Run native/prepare.py {os} before compiling for {os}"
        );
        println!("cargo:rerun-if-changed={}", lib.display());
        println!("cargo:rustc-link-search=native={dir}");
        println!("cargo:rerun-if-env-changed=DRIVE_MOBILE_LIB_DIR");

        if os == "ios" {
            println!("cargo:rustc-link-lib=static=drive");
            println!("cargo:rustc-link-lib=sqlite3");
            // A c-archive does not propagate the Go host's CGO linker flags.
            println!("cargo:rustc-link-lib=framework=Security");
            println!("cargo:rustc-link-lib=framework=CoreFoundation");
            println!("cargo:rustc-link-lib=framework=SystemConfiguration");
            for name in ["AVKit", "AVFoundation", "CoreMedia", "UIKit"] {
                println!("cargo:rustc-link-lib=framework={name}");
            }
            println!("cargo:rustc-link-lib=resolv");
        } else {
            println!("cargo:rustc-link-lib=dylib=drive");
        }
    }
    tauri_build::build()
}
