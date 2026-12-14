//! Rust implementation of the CONF, INI, and CFX configuration languages.
//!
//! CONF (`.conf`) and INI (`.ini`) store string values. CFX (`.cfx`, short
//! for Config Format eXtended) supports typed values, arrays, and tables. Format
//! specifications are in the repository's `docs/` directory.
//!
//! Use [`parse_bytes`] to read configuration values, [`parse_syntax_bytes`] to
//! edit the source while preserving formatting and comments, and [`encode()`]
//! to serialize values.

#[cfg(cfx_version_generated)]
#[path = "version_generated.rs"]
mod version;
#[cfg(not(cfx_version_generated))]
#[path = "version.rs"]
mod version;

pub use version::VERSION;

pub mod cfx;
pub mod conf;
pub mod config;
pub mod encode;
pub mod error;
pub mod ini;
pub mod lexer;
pub mod limits;
pub mod mode;
pub mod parser;
pub mod syntax;
pub mod value;

pub use cfx::parse_cfx;
pub use conf::parse_conf;
pub use config::Config;
pub use encode::{
    encode, encode_bytes, encode_with_options, has_bom, position_at, validate_line_endings,
    validate_utf8, write_bytes,
};
pub use error::{Error, ErrorCategory, ErrorKind, Position, Result};
pub use ini::parse_ini;
pub use lexer::{lex, lex_with_filename, Lexer, Token, TokenKind};
pub use limits::{
    LimitDimension, LimitTracker, Limits, NormalizedLimits, Options, DEFAULT_MAX_ARRAY_ELEMENTS,
    DEFAULT_MAX_INPUT_BYTES, DEFAULT_MAX_KEY_BYTES, DEFAULT_MAX_NESTING_DEPTH,
    DEFAULT_MAX_OUTPUT_BYTES, DEFAULT_MAX_RETAINED_COMMENT_BYTES, DEFAULT_MAX_STRING_BYTES,
    DEFAULT_MAX_TABLE_ENTRIES, DEFAULT_MAX_TOTAL_VALUES, MAX_SAFE_RECURSION_DEPTH,
};
pub use mode::{
    resolve_file_mode, resolve_memory_mode, Mode, ModeAuto, ModeCfx, ModeConf, ModeIni,
};
pub use parser::{parse_bytes, parse_file, parse_with_filename, parse_with_options};
pub use syntax::{
    parse_syntax_bytes, parse_syntax_file, parse_syntax_with_filename, NodeId, NodeKind,
    SyntaxDocument, SyntaxNode,
};
pub use value::{
    owned_value_equal, ArrayIter, ArrayView, ConversionError, ConversionErrorKind,
    ConversionResult, FromValue, OwnedValue, Table, TableIter, TableView, TryFromValue, Value,
    ValueAccess, ValueConversionError, ValueConversionErrorKind, ValueError, ValueErrorKind,
    ValueKind,
};
