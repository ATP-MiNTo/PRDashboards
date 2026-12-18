use std::path::PathBuf;

fn main() {
    println!("cargo:rerun-if-changed=../splash");
    println!("cargo:rerun-if-changed=binaries");
    ensure_sidecar_placeholder();
    tauri_build::build();
}

/// `tauri-build` refuses to run without the sidecar file for the target. In a debug build
/// (cargo check, clippy, test) an empty placeholder is created so those work without building
/// the Go binary first. A release build never gets one: `pnpm desktop:sidecar` must have run.
fn ensure_sidecar_placeholder() {
    if std::env::var("PROFILE").as_deref() == Ok("release") {
        return;
    }
    let Ok(triple) = std::env::var("TARGET") else {
        return;
    };
    let ext = if triple.contains("windows") {
        ".exe"
    } else {
        ""
    };
    let dir = PathBuf::from("binaries");
    let file = dir.join(format!("prdash-{triple}{ext}"));
    if !file.exists() {
        let _ = std::fs::create_dir_all(&dir);
        let _ = std::fs::write(&file, b"");
    }
}
