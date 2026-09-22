use cfx::Mode;
use std::fs;
use std::io;
use std::path::{Path, PathBuf};

pub fn root() -> PathBuf {
    Path::new(env!("CARGO_MANIFEST_DIR"))
        .parent()
        .expect("rust manifest has a repository parent")
        .join("tests")
        .join("fixtures")
        .join("fuzz")
}

pub fn seeds() -> io::Result<Vec<(Mode, PathBuf)>> {
    let mut output = Vec::new();
    for (language, mode) in [
        ("conf", Mode::ModeConf),
        ("ini", Mode::ModeIni),
        ("cfx", Mode::ModeCfx),
    ] {
        collect(&root().join(language), mode, &mut output)?;
    }
    output.sort_by(|left, right| left.1.cmp(&right.1));
    Ok(output)
}

fn collect(path: &Path, mode: Mode, output: &mut Vec<(Mode, PathBuf)>) -> io::Result<()> {
    let mut entries = fs::read_dir(path)?.collect::<io::Result<Vec<_>>>()?;
    entries.sort_by_key(|entry| entry.file_name());
    for entry in entries {
        let child = entry.path();
        if entry.file_type()?.is_dir() {
            collect(&child, mode, output)?;
        } else if entry.file_type()?.is_file() {
            output.push((mode, child));
        }
    }
    Ok(())
}
