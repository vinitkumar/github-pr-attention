use std::{env, path::PathBuf, process::Command};

fn main() {
    let out = PathBuf::from(env::var_os("OUT_DIR").unwrap());
    println!("cargo:rerun-if-changed=bridge");
    println!("cargo:rerun-if-changed=../internal/github");
    println!("cargo:rerun-if-changed=../internal/update");
    println!("cargo:rerun-if-changed=../go.mod");
    println!("cargo:rerun-if-changed=../go.sum");
    println!("cargo:rerun-if-env-changed=PR_ATTENTION_VERSION");
    let version = env::var("PR_ATTENTION_VERSION").unwrap_or_else(|_| "dev".into());

    // Link the existing GitHub client into the app so Finder launches a single executable.
    let archive = out.join("libattention.a");
    let status = Command::new("go")
        .args(["build", "-buildmode=c-archive", "-trimpath"])
        .arg(format!("-ldflags=-X github.com/vinitkumar/github-pr-attention/internal/update.version={version}"))
        .arg("-o")
        .arg(&archive)
        .arg("./bridge")
        .status()
        .expect("Install Go 1.26.2 or newer to build the GitHub client");
    assert!(status.success(), "GitHub client build failed");
    println!("cargo:rustc-link-search=native={}", out.display());
    println!("cargo:rustc-link-lib=static=attention");
    if env::var("CARGO_CFG_TARGET_OS").as_deref() == Ok("macos") {
        println!("cargo:rustc-link-lib=framework=Security");
        println!("cargo:rustc-link-lib=framework=CoreFoundation");
        println!("cargo:rustc-link-lib=resolv");
    }
}
