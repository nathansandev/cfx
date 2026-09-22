use std::fmt;
use std::io;

#[derive(Clone, Copy, Debug, Eq, Hash, PartialEq)]
pub enum ErrorKind {
    InvalidMode,
    InvalidUtf8,
    UnexpectedToken,
    InvalidKey,
    InvalidString,
    InvalidEscape,
    InvalidNumber,
    IntegerOverflow,
    FloatUnderflow,
    NonFiniteFloat,
    DuplicateKey,
    DuplicateOrConflictingSection,
    ScalarTableConflict,
    TypeAssertionMismatch,
    UnknownTypeAssertion,
    ResourceLimit,
    UnsupportedRepresentation,
    IoFailure,
    InvalidEditOperation,
    AbiMisuse,
}

impl ErrorKind {
    pub const fn as_str(self) -> &'static str {
        match self {
            Self::InvalidMode => "invalid-mode",
            Self::InvalidUtf8 => "invalid-utf8",
            Self::UnexpectedToken => "unexpected-token",
            Self::InvalidKey => "invalid-key",
            Self::InvalidString => "invalid-string",
            Self::InvalidEscape => "invalid-escape",
            Self::InvalidNumber => "invalid-number",
            Self::IntegerOverflow => "integer-overflow",
            Self::FloatUnderflow => "float-underflow",
            Self::NonFiniteFloat => "non-finite-float",
            Self::DuplicateKey => "duplicate-key",
            Self::DuplicateOrConflictingSection => "duplicate-or-conflicting-section",
            Self::ScalarTableConflict => "scalar-table-conflict",
            Self::TypeAssertionMismatch => "type-assertion-mismatch",
            Self::UnknownTypeAssertion => "unknown-type-assertion",
            Self::ResourceLimit => "resource-limit",
            Self::UnsupportedRepresentation => "unsupported-representation",
            Self::IoFailure => "io-failure",
            Self::InvalidEditOperation => "invalid-edit-operation",
            Self::AbiMisuse => "abi-misuse",
        }
    }

    pub const fn requires_position(self) -> bool {
        !matches!(
            self,
            Self::InvalidMode
                | Self::UnsupportedRepresentation
                | Self::IoFailure
                | Self::InvalidEditOperation
                | Self::AbiMisuse
        )
    }
}

impl fmt::Display for ErrorKind {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        formatter.write_str(self.as_str())
    }
}

#[derive(Clone, Copy, Debug, Eq, Hash, PartialEq)]
pub struct Position {
    pub offset: usize,
    pub line: usize,
    pub column: usize,
}

impl Position {
    pub const fn new(offset: usize, line: usize, column: usize) -> Self {
        Self {
            offset,
            line,
            column,
        }
    }
}

pub struct Error {
    pub kind: ErrorKind,
    pub position: Option<Position>,
    pub first_position: Option<Position>,
    pub filename: Option<String>,
    pub message: String,
    cause: Option<Box<dyn std::error::Error + Send + Sync + 'static>>,
}

impl Error {
    pub fn new(kind: ErrorKind, message: impl Into<String>) -> Self {
        Self {
            kind,
            position: None,
            first_position: None,
            filename: None,
            message: message.into(),
            cause: None,
        }
    }

    pub fn at(kind: ErrorKind, position: Position, message: impl Into<String>) -> Self {
        Self {
            kind,
            position: Some(position),
            first_position: None,
            filename: None,
            message: message.into(),
            cause: None,
        }
    }

    pub fn with_filename(mut self, filename: impl Into<String>) -> Self {
        self.filename = Some(filename.into());
        self
    }

    pub fn with_first_position(mut self, position: Position) -> Self {
        self.first_position = Some(position);
        self
    }

    pub fn with_cause<E>(mut self, cause: E) -> Self
    where
        E: std::error::Error + Send + Sync + 'static,
    {
        self.cause = Some(Box::new(cause));
        self
    }

    pub fn kind(&self) -> ErrorKind {
        self.kind
    }

    pub fn position(&self) -> Option<Position> {
        self.position
    }

    pub fn first_position(&self) -> Option<Position> {
        self.first_position
    }

    pub fn filename(&self) -> Option<&str> {
        self.filename.as_deref()
    }

    pub fn cause(&self) -> Option<&(dyn std::error::Error + Send + Sync + 'static)> {
        self.cause.as_deref()
    }
}

impl fmt::Debug for Error {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        formatter
            .debug_struct("Error")
            .field("kind", &self.kind)
            .field("position", &self.position)
            .field("first_position", &self.first_position)
            .field("filename", &self.filename)
            .field("message", &self.message)
            .field("cause", &self.cause)
            .finish()
    }
}

impl fmt::Display for Error {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        if let Some(filename) = &self.filename {
            formatter.write_str(filename)?;
            formatter.write_str(":")?;
        }
        if let Some(position) = self.position {
            write!(formatter, "{}:{}: ", position.line, position.column)?;
        } else if self.filename.is_some() {
            formatter.write_str(" ")?;
        }
        formatter.write_str(&self.message)?;
        if let Some(cause) = &self.cause {
            write!(formatter, ": {cause}")?;
        }
        Ok(())
    }
}

impl std::error::Error for Error {
    fn source(&self) -> Option<&(dyn std::error::Error + 'static)> {
        self.cause
            .as_deref()
            .map(|cause| cause as &(dyn std::error::Error + 'static))
    }
}

impl From<io::Error> for Error {
    fn from(cause: io::Error) -> Self {
        Self::new(ErrorKind::IoFailure, "I/O operation failed").with_cause(cause)
    }
}

pub type Result<T> = std::result::Result<T, Box<Error>>;

pub type ErrorCategory = ErrorKind;

#[cfg(test)]
mod tests {
    use super::{Error, ErrorKind, Position};

    #[test]
    fn stable_kind_and_position_are_retained() {
        let error = Error::at(ErrorKind::InvalidKey, Position::new(7, 2, 4), "invalid key")
            .with_filename("settings.conf");

        assert_eq!(error.kind(), ErrorKind::InvalidKey);
        assert_eq!(error.position(), Some(Position::new(7, 2, 4)));
        assert_eq!(error.filename(), Some("settings.conf"));
        assert_eq!(error.to_string(), "settings.conf:2:4: invalid key");
    }
}
