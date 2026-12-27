fn main() {
    let os = std::env::var("CARGO_CFG_TARGET_OS").unwrap();
    if os == "android" || os == "ios" {
        let dir = std::env::var("DRIVE_MOBILE_LIB_DIR")
            .expect("set DRIVE_MOBILE_LIB_DIR to the Go bridge output directory");
        println!("cargo:rustc-link-search=native={dir}");
        println!("cargo:rerun-if-env-changed=DRIVE_MOBILE_LIB_DIR");
        println!("cargo:rerun-if-changed={dir}");
        if os == "ios" {
            println!("cargo:rustc-link-lib=static=drive");
            println!("cargo:rustc-link-lib=sqlite3");
        } else {
            println!("cargo:rustc-link-lib=dylib=drive");
        }
    }
    tauri_build::build()
}
