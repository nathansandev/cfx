use crate::config::{Config, ParsedConfig, Statement, StatementKind};
use crate::encode::{position_at, validate_line_endings, validate_utf8};
use crate::error::{Error, ErrorKind, Position, Result};
use crate::limits::{LimitDimension, LimitTracker, NormalizedLimits, Options};
use crate::mode::{resolve_memory_mode, Mode};
use crate::value::{OwnedValue, Table};
use std::collections::{BTreeMap, BTreeSet};
use std::fs::File;
use std::io::Read;
use std::path::Path;

pub fn parse_bytes(source: &[u8], mode: Mode) -> Result<Config> {
    let options = Options {
        mode,
        ..Options::default()
    };
    parse_with_options(source, &options)
}

pub fn parse_with_options(source: &[u8], options: &Options) -> Result<Config> {
    parse_with_filename(source, options.mode, None, options)
}

pub fn parse_with_filename(
    source: &[u8],
    mode: Mode,
    filename: Option<&str>,
    options: &Options,
) -> Result<Config> {
    parse_with_retention(source, mode, filename, options, false)
}

pub(crate) fn parse_with_retention(
    source: &[u8],
    mode: Mode,
    filename: Option<&str>,
    options: &Options,
    retain_source: bool,
) -> Result<Config> {
    match std::panic::catch_unwind(std::panic::AssertUnwindSafe(|| {
        parse_with_filename_inner(source, mode, filename, options, retain_source)
    })) {
        Ok(result) => result,
        Err(_) => Err(Box::new(Error::new(
            ErrorKind::UnexpectedToken,
            "parser failed without producing a document",
        ))),
    }
}

fn parse_with_filename_inner(
    source: &[u8],
    mode: Mode,
    filename: Option<&str>,
    options: &Options,
    retain_source: bool,
) -> Result<Config> {
    let concrete = resolve_memory_mode(mode)?;
    let mut effective = options.clone();
    effective.mode = concrete;
    match concrete {
        Mode::ModeConf | Mode::ModeIni => {
            parse_line(source, concrete, &effective, filename, retain_source)
        }
        Mode::ModeCfx => crate::cfx::parse(source, &effective, filename, retain_source),
        Mode::ModeAuto => Err(Box::new(Error::new(
            ErrorKind::InvalidMode,
            "memory and stream APIs require a concrete mode",
        ))),
    }
}

pub fn parse_file(path: impl AsRef<Path>, options: &Options) -> Result<Config> {
    let path = path.as_ref();
    let (source, options) = read_source_file(path, options)?;
    parse_with_filename(&source, options.mode, path.to_str(), &options)
}

pub(crate) fn read_source_file(path: &Path, options: &Options) -> Result<(Vec<u8>, Options)> {
    let mode = crate::mode::resolve_file_mode(path, options.mode)?;
    let limit = options.normalize_limits()?.input_bytes;
    let mut source = Vec::new();
    // Read one byte beyond the limit so the parser can locate the overflow.
    File::open(path)
        .and_then(|file| file.take(limit + 1).read_to_end(&mut source))
        .map_err(|error| Box::new(Error::from(error).with_filename(path.to_string_lossy())))?;
    let mut effective = options.clone();
    effective.mode = mode;
    Ok((source, effective))
}

pub(crate) struct ParseBudget<'source> {
    source: &'source [u8],
    limits: NormalizedLimits,
    tracker: LimitTracker,
    filename: Option<String>,
    retain_source: bool,
}

impl<'source> ParseBudget<'source> {
    pub(crate) fn new(
        source: &'source [u8],
        options: &Options,
        filename: Option<&str>,
        retain_source: bool,
    ) -> Result<Self> {
        let limits = options.normalize_limits()?;
        let mut budget = Self {
            source,
            limits,
            tracker: LimitTracker::new(limits),
            filename: filename.map(str::to_owned),
            retain_source,
        };
        let position = source
            .len()
            .min(usize::try_from(limits.input_bytes).unwrap_or(usize::MAX));
        budget.reserve(LimitDimension::InputBytes, source.len() as u64, position)?;
        validate_utf8(source, filename)?;
        validate_line_endings(source, filename)?;
        Ok(budget)
    }

    pub(crate) fn reserve(
        &mut self,
        dimension: LimitDimension,
        amount: u64,
        offset: usize,
    ) -> Result<()> {
        self.tracker
            .reserve(dimension, amount, None)
            .map_err(|error| self.decorate_at(error, offset))
    }

    pub(crate) fn check(
        &self,
        dimension: LimitDimension,
        current: u64,
        additional: u64,
        offset: usize,
    ) -> Result<()> {
        self.limits
            .check(dimension, current, additional, None)
            .map_err(|error| self.decorate_at(error, offset))
    }

    pub(crate) fn comment(&mut self, start: usize, end: usize) -> Result<()> {
        self.validate_comment_scalars(start, end)?;
        if !self.retain_source {
            return Ok(());
        }
        self.reserve(
            LimitDimension::RetainedCommentBytes,
            end.saturating_sub(start) as u64,
            start,
        )
    }

    fn validate_comment_scalars(&self, start: usize, end: usize) -> Result<()> {
        let mut offset = start;
        while offset < end {
            if let Some(width) = is_line_end_at(self.source, offset) {
                offset += width;
                continue;
            }
            let (character, width) = next_char(self.source, offset)
                .ok_or_else(|| self.error(ErrorKind::InvalidUtf8, offset, "invalid UTF-8"))?;
            if is_control(character) && character != '\t' {
                return Err(self.error(
                    ErrorKind::UnexpectedToken,
                    offset,
                    "control scalar is not permitted in comment",
                ));
            }
            offset += width;
        }
        Ok(())
    }

    pub(crate) fn error(
        &self,
        kind: ErrorKind,
        offset: usize,
        message: impl Into<String>,
    ) -> Box<Error> {
        self.decorate_at(Box::new(Error::new(kind, message)), offset)
    }

    pub(crate) fn position(&self, offset: usize) -> Position {
        position_at(self.source, offset.min(self.source.len()))
    }

    fn decorate_at(&self, mut error: Box<Error>, offset: usize) -> Box<Error> {
        error.position = Some(self.position(offset));
        if let Some(filename) = &self.filename {
            error.filename = Some(filename.clone());
        }
        error
    }
}

pub(crate) fn next_char(source: &[u8], offset: usize) -> Option<(char, usize)> {
    let tail = source.get(offset..)?;
    let first = *tail.first()?;
    let width = match first {
        0..=0x7f => return Some((char::from(first), 1)),
        0xc2..=0xdf => 2,
        0xe0..=0xef => 3,
        0xf0..=0xf4 => 4,
        _ => return None,
    };
    let character = std::str::from_utf8(tail.get(..width)?).ok()?.chars().next()?;
    Some((character, width))
}

pub(crate) fn is_control(character: char) -> bool {
    character <= '\u{001f}' || ('\u{007f}'..='\u{009f}').contains(&character)
}

pub(crate) fn is_hspace(byte: u8) -> bool {
    matches!(byte, b' ' | b'\t')
}

pub(crate) fn is_line_end_at(source: &[u8], offset: usize) -> Option<usize> {
    match source.get(offset) {
        Some(b'\n') => Some(1),
        Some(b'\r') if source.get(offset + 1) == Some(&b'\n') => Some(2),
        _ => None,
    }
}

pub(crate) fn trim_hspace(source: &[u8], mut start: usize, mut end: usize) -> (usize, usize) {
    while start < end && is_hspace(source[start]) {
        start += 1;
    }
    while end > start && is_hspace(source[end - 1]) {
        end -= 1;
    }
    (start, end)
}

pub(crate) fn parse_line(
    source: &[u8],
    mode: Mode,
    options: &crate::limits::Options,
    filename: Option<&str>,
    retain_source: bool,
) -> Result<Config> {
    let mut budget = ParseBudget::new(source, options, filename, retain_source)?;
    let mut root = Table::new();
    let mut statements = Vec::new();
    let mut open_tables = BTreeSet::new();
    let mut explicit_tables = BTreeSet::new();
    let mut first_offsets = BTreeMap::<Vec<String>, usize>::new();
    let mut current_section: Option<String> = None;
    let mut offset = if source.starts_with(&crate::encode::UTF8_BOM) {
        crate::encode::UTF8_BOM.len()
    } else {
        0
    };

    while offset < source.len() {
        let line_start = offset;
        let mut content_end = source.len();
        let mut full_end = source.len();
        while offset < source.len() {
            if let Some(width) = is_line_end_at(source, offset) {
                content_end = offset;
                full_end = offset + width;
                break;
            }
            offset += next_char(source, offset).map_or(1, |(_, width)| width);
        }
        if content_end == source.len() && full_end == source.len() {
            offset = source.len();
        } else {
            offset = full_end;
        }

        let mut cursor = line_start;
        while cursor < content_end && is_hspace(source[cursor]) {
            cursor += 1;
        }
        if cursor == content_end {
            continue;
        }
        if source[cursor] == b'#' || (mode == Mode::ModeIni && source[cursor] == b';') {
            budget.comment(cursor, full_end)?;
            continue;
        }

        if source[cursor] == b'[' {
            let statement = parse_section(SectionContext {
                source,
                mode,
                budget: &mut budget,
                line_start,
                content_end,
                full_end,
                open: cursor,
                root: &mut root,
                first_offsets: &mut first_offsets,
                open_tables: &mut open_tables,
                explicit_tables: &mut explicit_tables,
            })?;
            current_section = statement.path.first().cloned();
            if retain_source {
                statements.push(statement);
            }
            continue;
        }

        let statement = parse_assignment(
            source,
            mode,
            &mut budget,
            line_start,
            content_end,
            full_end,
            cursor,
            current_section.as_deref(),
            &mut root,
            &mut first_offsets,
        )?;
        if retain_source {
            statements.push(statement);
        }
    }

    Ok(Config::from_parsed(ParsedConfig {
        mode,
        filename: filename.map(str::to_owned),
        source: retain_source.then(|| source.to_vec()),
        root,
        assertions: BTreeMap::new(),
        statements,
        open_tables,
        explicit_tables,
        options: options.clone(),
    }))
}

struct SectionContext<'source, 'state> {
    source: &'source [u8],
    mode: Mode,
    budget: &'state mut ParseBudget<'source>,
    line_start: usize,
    content_end: usize,
    full_end: usize,
    open: usize,
    root: &'state mut Table,
    first_offsets: &'state mut BTreeMap<Vec<String>, usize>,
    open_tables: &'state mut BTreeSet<Vec<String>>,
    explicit_tables: &'state mut BTreeSet<Vec<String>>,
}

fn parse_section<'source, 'state>(context: SectionContext<'source, 'state>) -> Result<Statement> {
    let SectionContext {
        source,
        mode,
        budget,
        line_start,
        content_end,
        full_end,
        open,
        root,
        first_offsets,
        open_tables,
        explicit_tables,
    } = context;
    let mut cursor = open + 1;
    while cursor < content_end && is_hspace(source[cursor]) {
        cursor += 1;
    }
    let key_start = cursor;
    let key_end = scan_line_key(source, cursor, content_end);
    if key_end == key_start || !valid_line_key(&source[key_start..key_end]) {
        return Err(budget.error(
            ErrorKind::InvalidKey,
            key_start.min(content_end),
            "invalid section key",
        ));
    }
    let key = std::str::from_utf8(&source[key_start..key_end])
        .map_err(|_| budget.error(ErrorKind::InvalidUtf8, key_start, "invalid UTF-8"))?
        .to_owned();
    cursor = key_end;
    while cursor < content_end && is_hspace(source[cursor]) {
        cursor += 1;
    }
    if source.get(cursor) != Some(&b']') {
        return Err(budget.error(
            ErrorKind::InvalidKey,
            cursor.min(content_end),
            "invalid section key",
        ));
    }
    cursor += 1;
    while cursor < content_end && is_hspace(source[cursor]) {
        cursor += 1;
    }
    if cursor < content_end {
        let is_comment =
            source[cursor] == b'#' || (mode == Mode::ModeIni && source[cursor] == b';');
        if !is_comment {
            return Err(budget.error(
                ErrorKind::UnexpectedToken,
                cursor,
                "unexpected section content",
            ));
        }
        if cursor == 0 || !is_hspace(source[cursor - 1]) {
            return Err(budget.error(
                ErrorKind::UnexpectedToken,
                cursor,
                "comment marker requires separation",
            ));
        }
        budget.comment(cursor, full_end)?;
    }

    let path = vec![key.clone()];
    budget.reserve(LimitDimension::KeyBytes, key.len() as u64, key_start)?;
    let first = first_offsets.get(&path).copied();
    match root.get(&key) {
        Some(OwnedValue::String(_))
        | Some(OwnedValue::Integer(_))
        | Some(OwnedValue::Float(_))
        | Some(OwnedValue::Boolean(_))
        | Some(OwnedValue::Null)
        | Some(OwnedValue::Array(_)) => {
            let mut error = *budget.error(
                ErrorKind::ScalarTableConflict,
                key_start,
                "section conflicts with a scalar",
            );
            if let Some(first) = first {
                error = error.with_first_position(budget.position(first));
            }
            return Err(error.into());
        }
        Some(OwnedValue::Table(_)) | None => {}
    }
    if !root.contains_key(&key) {
        budget.reserve(LimitDimension::TableEntries, 1, key_start)?;
        root.insert(key.clone(), OwnedValue::table(Table::new()));
        first_offsets.insert(path.clone(), key_start);
    }
    open_tables.insert(path.clone());
    explicit_tables.insert(path.clone());
    Ok(Statement {
        kind: StatementKind::Section,
        path,
        source_start: line_start,
        full_end,
        value_start: None,
        value_end: None,
        assertion_span: None,
        assertion_insert: 0,
    })
}

#[allow(clippy::too_many_arguments)]
fn parse_assignment(
    source: &[u8],
    mode: Mode,
    budget: &mut ParseBudget<'_>,
    line_start: usize,
    content_end: usize,
    full_end: usize,
    key_start: usize,
    current_section: Option<&str>,
    root: &mut Table,
    first_offsets: &mut BTreeMap<Vec<String>, usize>,
) -> Result<Statement> {
    let key_end = scan_line_key(source, key_start, content_end);
    if key_end == key_start || !valid_line_key(&source[key_start..key_end]) {
        return Err(budget.error(ErrorKind::InvalidKey, key_start, "invalid key"));
    }
    let key = std::str::from_utf8(&source[key_start..key_end])
        .map_err(|_| budget.error(ErrorKind::InvalidUtf8, key_start, "invalid UTF-8"))?
        .to_owned();
    let mut cursor = key_end;
    let had_space = cursor < content_end && is_hspace(source[cursor]);
    while cursor < content_end && is_hspace(source[cursor]) {
        cursor += 1;
    }
    if source.get(cursor) != Some(&b'=') {
        let error_offset = if had_space {
            cursor
        } else if key_end == content_end {
            key_start
        } else {
            key_end
        };
        return Err(budget.error(
            ErrorKind::UnexpectedToken,
            error_offset.min(content_end),
            "assignment requires an equals sign",
        ));
    }
    cursor += 1;
    while cursor < content_end && is_hspace(source[cursor]) {
        cursor += 1;
    }
    let value_source_start = cursor;
    let (value, value_start, value_end) =
        if mode == Mode::ModeIni && source.get(cursor) == Some(&b'"') {
            parse_quoted_value(source, budget, cursor, content_end)?
        } else {
            parse_raw_value(source, mode, budget, cursor, content_end)?
        };

    let path = if let Some(section) = current_section {
        vec![section.to_owned(), key.clone()]
    } else {
        vec![key.clone()]
    };
    budget.reserve(LimitDimension::KeyBytes, key.len() as u64, key_start)?;
    budget.reserve(
        LimitDimension::StringBytes,
        value.as_str().map_or(0, str::len) as u64,
        value_start,
    )?;
    budget.reserve(LimitDimension::TotalValues, 1, value_start)?;
    let table = if let Some(section) = current_section {
        match root.get_mut(section) {
            Some(OwnedValue::Table(table)) => table,
            _ => {
                return Err(budget.error(
                    ErrorKind::ScalarTableConflict,
                    key_start,
                    "section is not a table",
                ))
            }
        }
    } else {
        root
    };
    if let Some(existing) = table.get(&key) {
        let kind = if matches!(existing, OwnedValue::Table(_)) {
            ErrorKind::ScalarTableConflict
        } else {
            ErrorKind::DuplicateKey
        };
        let mut error = *budget.error(kind, key_start, "duplicate or conflicting assignment");
        if let Some(first) = first_offsets.get(&path).copied() {
            error = error.with_first_position(budget.position(first));
        }
        return Err(error.into());
    }
    budget.reserve(LimitDimension::TableEntries, 1, key_start)?;
    table.insert(key, value);
    first_offsets.insert(path.clone(), key_start);

    let mut comment_start = value_end;
    while comment_start < content_end && is_hspace(source[comment_start]) {
        comment_start += 1;
    }
    if comment_start < content_end {
        let is_comment = source[comment_start] == b'#'
            || (mode == Mode::ModeIni && source[comment_start] == b';');
        if !is_comment {
            let kind = if mode == Mode::ModeIni && source.get(value_start) == Some(&b'"') {
                ErrorKind::InvalidString
            } else {
                ErrorKind::UnexpectedToken
            };
            return Err(budget.error(kind, comment_start, "unexpected assignment content"));
        }
        if comment_start == value_end && (value_end == 0 || !is_hspace(source[value_end - 1])) {
            let kind = if mode == Mode::ModeIni && source.get(value_start) == Some(&b'"') {
                ErrorKind::InvalidString
            } else {
                ErrorKind::UnexpectedToken
            };
            return Err(budget.error(kind, comment_start, "comment marker requires separation"));
        }
        budget.comment(comment_start, full_end)?;
    }

    Ok(Statement {
        kind: StatementKind::Assignment,
        path,
        source_start: line_start,
        full_end,
        value_start: Some(value_start),
        value_end: Some(value_end),
        assertion_span: None,
        assertion_insert: value_source_start,
    })
}

fn parse_raw_value(
    source: &[u8],
    mode: Mode,
    budget: &mut ParseBudget<'_>,
    start: usize,
    content_end: usize,
) -> Result<(OwnedValue, usize, usize)> {
    let mut end = content_end;
    let mut cursor = start;
    while cursor < content_end {
        if (source[cursor] == b'#' || (mode == Mode::ModeIni && source[cursor] == b';'))
            && cursor > 0
            && is_hspace(source[cursor - 1])
        {
            end = cursor;
            break;
        }
        let (character, width) = next_char(source, cursor)
            .ok_or_else(|| budget.error(ErrorKind::InvalidUtf8, cursor, "invalid UTF-8"))?;
        if is_control(character) && character != '\t' {
            return Err(budget.error(
                ErrorKind::UnexpectedToken,
                cursor,
                "control scalar is not permitted",
            ));
        }
        cursor += width;
    }
    let (trimmed_start, trimmed_end) = trim_hspace(source, start, end);
    let text = std::str::from_utf8(&source[trimmed_start..trimmed_end])
        .map_err(|_| budget.error(ErrorKind::InvalidUtf8, trimmed_start, "invalid UTF-8"))?
        .to_owned();
    Ok((OwnedValue::string(text), trimmed_start, trimmed_end))
}

fn parse_quoted_value(
    source: &[u8],
    budget: &mut ParseBudget<'_>,
    start: usize,
    content_end: usize,
) -> Result<(OwnedValue, usize, usize)> {
    let mut cursor = start + 1;
    let mut output = String::new();
    while cursor < content_end {
        match source[cursor] {
            b'"' => {
                return Ok((OwnedValue::string(output), start, cursor + 1));
            }
            b'\\' => {
                let (character, next) = decode_ini_escape(source, budget, cursor, content_end)?;
                output.push(character);
                cursor = next;
            }
            _ => {
                let (character, width) = next_char(source, cursor)
                    .ok_or_else(|| budget.error(ErrorKind::InvalidUtf8, cursor, "invalid UTF-8"))?;
                if character == '\n' || character == '\r' || is_control(character) {
                    return Err(budget.error(
                        ErrorKind::InvalidString,
                        cursor,
                        "raw control scalar is not permitted in a quoted value",
                    ));
                }
                output.push(character);
                cursor += width;
            }
        }
    }
    Err(budget.error(
        ErrorKind::InvalidString,
        start,
        "quoted value is not terminated",
    ))
}

fn decode_ini_escape(
    source: &[u8],
    budget: &ParseBudget<'_>,
    slash: usize,
    end: usize,
) -> Result<(char, usize)> {
    let marker = source.get(slash + 1).copied();
    match marker {
        Some(b'\\') => Ok(('\\', slash + 2)),
        Some(b'"') => Ok(('"', slash + 2)),
        Some(b'n') => Ok(('\n', slash + 2)),
        Some(b'r') => Ok(('\r', slash + 2)),
        Some(b't') => Ok(('\t', slash + 2)),
        Some(b'u') => {
            let value = parse_hex_u16(source, slash + 2, budget, slash, end)?;
            decode_utf16_escape(source, slash, slash + 6, value, budget, end)
        }
        _ => Err(budget.error(ErrorKind::InvalidEscape, slash, "invalid escape")),
    }
}

fn decode_utf16_escape(
    source: &[u8],
    slash: usize,
    next: usize,
    value: u16,
    budget: &ParseBudget<'_>,
    end: usize,
) -> Result<(char, usize)> {
    if (0xd800..=0xdbff).contains(&value) {
        if source.get(next..next + 2) != Some(b"\\u") {
            return Err(budget.error(ErrorKind::InvalidEscape, slash, "unpaired high surrogate"));
        }
        let low = parse_hex_u16(source, next + 2, budget, slash, end)?;
        if !(0xdc00..=0xdfff).contains(&low) {
            return Err(budget.error(ErrorKind::InvalidEscape, slash, "invalid surrogate pair"));
        }
        let scalar = 0x1_0000 + ((u32::from(value) - 0xd800) << 10) + (u32::from(low) - 0xdc00);
        let character = char::from_u32(scalar).ok_or_else(|| {
            budget.error(ErrorKind::InvalidEscape, slash, "invalid surrogate pair")
        })?;
        return Ok((character, next + 6));
    }
    if (0xdc00..=0xdfff).contains(&value) {
        return Err(budget.error(ErrorKind::InvalidEscape, slash, "unpaired low surrogate"));
    }
    let character = char::from_u32(u32::from(value))
        .ok_or_else(|| budget.error(ErrorKind::InvalidEscape, slash, "invalid Unicode scalar"))?;
    Ok((character, next))
}

fn parse_hex_u16(
    source: &[u8],
    start: usize,
    budget: &ParseBudget<'_>,
    slash: usize,
    end: usize,
) -> Result<u16> {
    if start + 4 > end {
        return Err(budget.error(ErrorKind::InvalidEscape, slash, "incomplete Unicode escape"));
    }
    let mut value = 0_u16;
    for byte in &source[start..start + 4] {
        let digit = (*byte as char).to_digit(16).ok_or_else(|| {
            budget.error(ErrorKind::InvalidEscape, slash, "invalid Unicode escape")
        })?;
        value = (value << 4) | digit as u16;
    }
    Ok(value)
}

fn scan_line_key(source: &[u8], start: usize, end: usize) -> usize {
    let mut cursor = start;
    while cursor < end {
        let byte = source[cursor];
        if byte.is_ascii_alphanumeric() || matches!(byte, b'_' | b'-') {
            cursor += 1;
        } else {
            break;
        }
    }
    cursor
}

fn valid_line_key(key: &[u8]) -> bool {
    !key.is_empty()
        && (key[0].is_ascii_alphabetic() || matches!(key[0], b'_' | b'-'))
        && key[1..]
            .iter()
            .all(|byte| byte.is_ascii_alphanumeric() || matches!(byte, b'_' | b'-'))
}
