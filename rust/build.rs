use std::env;
use std::fs;
use std::path::{Path, PathBuf};
use std::process::Command;

const FALLBACK_VERSION: &str = "v0.0.0-dev";

fn main() {
    let manifest_dir =
        PathBuf::from(env::var_os("CARGO_MANIFEST_DIR").expect("manifest directory"));
    let repository_root = manifest_dir.parent().unwrap_or(&manifest_dir);
    let packaged_version = manifest_dir.join("cfx-release-version.txt");
    let resolver = repository_root.join("tools/cfx-version.sh");

    println!("cargo:rustc-check-cfg=cfg(cfx_version_generated)");
    for variable in [
        "CFX_VERSION_TAG",
        "CFX_VERSION_COMMIT",
        "CFX_VERSION_DIRTY",
        "CFX_VERSION_DISTANCE",
        "CFX_VERSION_COMMIT_COUNT",
    ] {
        println!("cargo:rerun-if-env-changed={variable}");
    }
    for path in [
        manifest_dir.join("Cargo.toml"),
        manifest_dir.join("build.rs"),
        manifest_dir.join("src"),
        packaged_version.clone(),
        resolver.clone(),
    ] {
        println!("cargo:rerun-if-changed={}", path.display());
    }

    let (version, generated) = if resolver.is_file() {
        for path in watch_paths(&resolver, repository_root) {
            println!("cargo:rerun-if-changed={}", path.display());
        }
        let output = Command::new("sh")
            .arg(&resolver)
            .arg("--full")
            .output()
            .expect("run CFX version resolver");
        if !output.status.success() {
            panic!(
                "CFX version resolver failed: {}",
                String::from_utf8_lossy(&output.stderr).trim()
            );
        }
        let value = String::from_utf8_lossy(&output.stdout).trim().to_owned();
        (
            validate_version(&value).expect("invalid CFX version resolver output"),
            true,
        )
    } else if packaged_version.is_file() {
        let value = fs::read_to_string(&packaged_version)
            .expect("read packaged CFX version")
            .trim()
            .to_owned();
        let manifest_version = env::var("CARGO_PKG_VERSION").expect("Cargo package version");
        if value != manifest_version {
            panic!("packaged CFX version does not match Cargo package metadata");
        }
        (
            validate_version(&value).expect("invalid packaged CFX version"),
            true,
        )
    } else {
        (FALLBACK_VERSION.to_owned(), false)
    };

    if generated {
        write_if_different(
            &manifest_dir.join("src/version_generated.rs"),
            &format!("pub const VERSION: &str = \"{version}\";\n"),
        );
        println!("cargo:rustc-cfg=cfx_version_generated");
    }
    println!("cargo:rustc-env=CFX_VERSION={version}");
}

fn watch_paths(resolver: &Path, repository_root: &Path) -> Vec<PathBuf> {
    let output = match Command::new("sh")
        .arg(resolver)
        .arg("--watch-paths")
        .output()
    {
        Ok(output) if output.status.success() => output,
        _ => return Vec::new(),
    };
    String::from_utf8_lossy(&output.stdout)
        .lines()
        .filter(|line| !line.is_empty())
        .map(|line| {
            let path = PathBuf::from(line);
            if path.is_absolute() {
                path
            } else {
                repository_root.join(path)
            }
        })
        .collect()
}

fn validate_version(value: &str) -> Option<String> {
    if value.is_empty()
        || !value
            .bytes()
            .all(|byte| byte.is_ascii_alphanumeric() || matches!(byte, b'.' | b'+' | b'-'))
    {
        return None;
    }
    Some(value.to_owned())
}

fn write_if_different(path: &Path, contents: &str) {
    match fs::read_to_string(path) {
        Ok(existing) if existing == contents => return,
        _ => {}
    }
    fs::write(path, contents).expect("write generated CFX Rust version");
}
