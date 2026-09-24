//! Independent Rust implementation of the repository-owned CONF, INI, and CFX
//! configuration languages.
//!
//! # Project identity
//!
//! The CFX project is a configuration-language library family. CONF (`.conf`) and
//! INI (`.ini`) syntax and semantics are closed at language version v0.1.0.
//! CFX (`.cfx`, Config Extended) is the typed configuration data language.
//! Language specifications under `docs/` are authoritative, and their release
//! labels follow the CFX repository Git tag.
//!
//! There is no universal external `.conf` or `.ini` compatibility claim.
//!
//! # Native API notes
//!
//! This crate is one of four independent native implementations (Go, C, C++,
//! Rust). It does **not** call or link the C ABI (`abi/cfx.h`);
//! the C implementation alone owns that ABI. Public entry points cover mode
//! selection, limits, semantic documents, lossless syntax documents, encode,
//! and structured errors. No `unsafe` appears in the public API surface.
//!
//! Parsers are data-only: they do not import files, read the environment,
//! interpolate values, execute code, or resolve secrets.

#[cfg(cfx_version_generated)]
#[path = "version_generated.rs"]
mod version;
#[cfg(not(cfx_version_generated))]
#[path = "version.rs"]
mod version;

pub use version::VERSION;

pub mod cfx;
pub mod conf;
pub mod document;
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
pub use document::Document;
pub use encode::{
    encode_bytes, encode_document, encode_document_with_options, has_bom, position_at,
    validate_line_endings, validate_utf8, write_bytes,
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
pub use parser::{parse, parse_file, parse_with_filename, parse_with_options};
pub use syntax::{
    parse_syntax, parse_syntax_with_filename, NodeId, NodeKind, SyntaxDocument, SyntaxNode,
};
pub use value::{
    owned_value_equal, ArrayIter, ArrayView, ConversionError, ConversionErrorKind,
    ConversionResult, FromValue, OwnedValue, Table, TableIter, TableView, TryFromValue, Value,
    ValueAccess, ValueConversionError, ValueConversionErrorKind, ValueError, ValueErrorKind,
    ValueKind,
};
