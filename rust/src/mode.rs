use crate::error::{Error, ErrorKind, Result};
use std::fmt;
use std::path::Path;

#[derive(Clone, Copy, Debug, Default, Eq, Hash, PartialEq)]
pub enum Mode {
    #[default]
    ModeAuto,
    ModeConf,
    ModeIni,
    ModeCfx,
}

pub use Mode::{ModeAuto, ModeCfx, ModeConf, ModeIni};

impl Mode {
    pub const fn is_concrete(self) -> bool {
        !matches!(self, Self::ModeAuto)
    }

    pub const fn as_str(self) -> &'static str {
        match self {
            Self::ModeAuto => "auto",
            Self::ModeConf => "conf",
            Self::ModeIni => "ini",
            Self::ModeCfx => "cfx",
        }
    }
}

impl fmt::Display for Mode {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        formatter.write_str(self.as_str())
    }
}

pub fn resolve_memory_mode(requested: Mode) -> Result<Mode> {
    if requested.is_concrete() {
        Ok(requested)
    } else {
        Err(Box::new(Error::new(
            ErrorKind::InvalidMode,
            "memory and stream APIs require a concrete mode",
        )))
    }
}

pub fn resolve_file_mode(path: impl AsRef<Path>, requested: Mode) -> Result<Mode> {
    if requested.is_concrete() {
        return Ok(requested);
    }

    let path = path.as_ref();
    let extension = path.extension().and_then(|extension| extension.to_str());
    let extension = extension.map(str::to_ascii_lowercase);
    let selected = extension.as_deref().and_then(|extension| match extension {
        "conf" => Some(Mode::ModeConf),
        "ini" => Some(Mode::ModeIni),
        "cfx" => Some(Mode::ModeCfx),
        _ => None,
    });

    selected.ok_or_else(|| {
        Box::new(Error::new(
            ErrorKind::InvalidMode,
            format!(
                "cannot auto-detect mode for {}: expected .conf, .ini, or .cfx extension",
                path.display()
            ),
        ))
    })
}

#[cfg(test)]
mod tests {
    use super::{resolve_file_mode, resolve_memory_mode, Mode};
    use crate::error::ErrorKind;

    #[test]
    fn auto_mode_uses_only_the_final_case_insensitive_extension() {
        assert_eq!(
            resolve_file_mode("settings.CONF", Mode::ModeAuto).unwrap(),
            Mode::ModeConf
        );
        assert_eq!(
            resolve_file_mode("settings.ini", Mode::ModeAuto).unwrap(),
            Mode::ModeIni
        );
        assert_eq!(
            resolve_file_mode("settings.cfx", Mode::ModeAuto).unwrap(),
            Mode::ModeCfx
        );
        assert_eq!(
            resolve_file_mode("settings.conf.backup", Mode::ModeAuto)
                .unwrap_err()
                .kind(),
            ErrorKind::InvalidMode
        );
    }

    #[test]
    fn explicit_mode_wins_and_memory_rejects_auto() {
        assert_eq!(
            resolve_file_mode("settings.ini", Mode::ModeCfx).unwrap(),
            Mode::ModeCfx
        );
        assert_eq!(
            resolve_memory_mode(Mode::ModeAuto).unwrap_err().kind(),
            ErrorKind::InvalidMode
        );
    }
}
