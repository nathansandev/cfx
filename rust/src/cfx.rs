use crate::config::{
    array_index_component, array_index_path_component, assertion_accepts, display_path,
    known_assertion, Config, ParsedConfig, Statement, StatementKind,
};
use crate::error::{ErrorKind, Result};
use crate::limits::{LimitDimension, MAX_SAFE_RECURSION_DEPTH};
use crate::parser::{is_control, is_hspace, is_line_end_at, next_char, ParseBudget};
use crate::value::{OwnedValue, Table};
use std::collections::{BTreeMap, BTreeSet};

pub(crate) fn parse(
    source: &[u8],
    options: &crate::limits::Options,
    filename: Option<&str>,
    retain_source: bool,
) -> Result<Config> {
    CfxParser::new(source, options, filename, retain_source)?.parse()
}

pub fn parse_cfx(source: &[u8]) -> Result<Config> {
    crate::parser::parse_bytes(source, crate::Mode::ModeCfx)
}

struct CfxParser<'source> {
    source: &'source [u8],
    position: usize,
    budget: ParseBudget<'source>,
    root: Table,
    assertions: BTreeMap<String, String>,
    first_offsets: BTreeMap<Vec<String>, usize>,
    statements: Vec<Statement>,
    open_tables: BTreeSet<Vec<String>>,
    open_arrays: BTreeSet<Vec<String>>,
    explicit_tables: BTreeSet<Vec<String>>,
    table_kinds: BTreeMap<Vec<String>, TableKind>,
    current_section: Option<Vec<String>>,
    current_section_positions: Vec<usize>,
    array_scope: Option<ArrayScope>,
    options: crate::limits::Options,
    filename: Option<String>,
    retain_source: bool,
}

#[derive(Clone, Copy, Debug, Eq, PartialEq)]
enum TableKind {
    Open,
    Closed,
}

#[derive(Clone, Debug)]
struct ArrayScope {
    base: Vec<String>,
    positions: Vec<usize>,
}

impl<'source> CfxParser<'source> {
    fn new(
        source: &'source [u8],
        options: &crate::limits::Options,
        filename: Option<&str>,
        retain_source: bool,
    ) -> Result<Self> {
        Ok(Self {
            source,
            position: if source.starts_with(&crate::encode::UTF8_BOM) {
                crate::encode::UTF8_BOM.len()
            } else {
                0
            },
            budget: ParseBudget::new(source, options, filename, retain_source)?,
            root: Table::new(),
            assertions: BTreeMap::new(),
            first_offsets: BTreeMap::new(),
            statements: Vec::new(),
            open_tables: BTreeSet::new(),
            open_arrays: BTreeSet::new(),
            explicit_tables: BTreeSet::new(),
            table_kinds: BTreeMap::new(),
            current_section: None,
            current_section_positions: Vec::new(),
            array_scope: None,
            options: options.clone(),
            filename: filename.map(str::to_owned),
            retain_source,
        })
    }

    fn parse(mut self) -> Result<Config> {
        while self.position < self.source.len() {
            self.skip_trivia()?;
            if self.position >= self.source.len() {
                break;
            }
            let start = statement_line_start(self.source, self.position);
            let statement = if self.is_array_separator() {
                self.parse_array_separator(start)?
            } else if self.peek() == Some(b'[') {
                if self.source.get(self.position + 1) == Some(&b'[') {
                    self.parse_array_section(start)?
                } else {
                    self.parse_section(start)?
                }
            } else {
                self.parse_assignment(start)?
            };
            let mut statement = statement;
            statement.full_end = self.finish_statement()?;
            if self.retain_source {
                self.statements.push(statement);
            }
        }

        Ok(Config::from_parsed(ParsedConfig {
            mode: crate::Mode::ModeCfx,
            filename: self.filename,
            source: self.retain_source.then(|| self.source.to_vec()),
            root: self.root,
            assertions: self.assertions,
            statements: self.statements,
            open_tables: self.open_tables,
            explicit_tables: self.explicit_tables,
            options: self.options,
        }))
    }

    fn parse_section(&mut self, start: usize) -> Result<Statement> {
        self.position += 1;
        self.skip_inline_trivia()?;
        let (raw_path, raw_positions) = self.parse_path()?;
        self.skip_inline_trivia()?;
        if self.peek() != Some(b']') {
            return Err(self.budget.error(
                ErrorKind::UnexpectedToken,
                self.position,
                "section is missing its closing bracket",
            ));
        }
        self.position += 1;
        let (path, keep_array_scope) = self.resolve_section_path(&raw_path, &raw_positions)?;
        let positions = path_positions(&path, &raw_positions);
        self.current_section = Some(path.clone());
        self.current_section_positions = positions;
        if !keep_array_scope {
            self.array_scope = None;
        }
        Ok(Statement {
            kind: StatementKind::Section,
            path,
            source_start: start,
            full_end: self.position,
            value_start: None,
            value_end: None,
            assertion_span: None,
            assertion_insert: 0,
        })
    }

    fn parse_array_section(&mut self, start: usize) -> Result<Statement> {
        self.position += 2;
        self.skip_inline_trivia()?;
        let (raw_path, raw_positions) = self.parse_path()?;
        self.skip_inline_trivia()?;
        if self.peek() != Some(b']') {
            return Err(self.budget.error(
                ErrorKind::UnexpectedToken,
                self.position,
                "array section is missing its closing bracket",
            ));
        }
        self.position += 1;
        self.skip_inline_trivia()?;
        if self.peek() != Some(b']') {
            return Err(self.budget.error(
                ErrorKind::UnexpectedToken,
                self.position,
                "array section is missing its closing bracket",
            ));
        }
        self.position += 1;
        let (base, entry_path, _index) = self.open_array_section(&raw_path, &raw_positions)?;
        let path = entry_path.clone();
        let positions = path_positions(&path, &raw_positions);
        self.current_section = Some(path.clone());
        self.current_section_positions = positions.clone();
        self.array_scope = Some(ArrayScope {
            base: base.clone(),
            positions,
        });
        Ok(Statement {
            kind: StatementKind::ArraySection,
            path,
            source_start: start,
            full_end: self.position,
            value_start: None,
            value_end: None,
            assertion_span: None,
            assertion_insert: 0,
        })
    }

    fn parse_array_separator(&mut self, start: usize) -> Result<Statement> {
        if self.array_scope.is_none() {
            return Err(self.budget.error(
                ErrorKind::UnexpectedToken,
                self.position,
                "array entry separator is outside an array section",
            ));
        }
        let (base, positions) = self
            .array_scope
            .as_ref()
            .map(|scope| (scope.base.clone(), scope.positions.clone()))
            .unwrap_or_default();
        let separator = self.position;
        self.position += 3;
        let index = self.append_array_entry(&base, separator)?;
        let entry_path = append_index(&base, index);
        self.current_section = Some(entry_path.clone());
        self.current_section_positions = positions;
        Ok(Statement {
            kind: StatementKind::ArraySeparator,
            path: entry_path,
            source_start: start,
            full_end: self.position,
            value_start: None,
            value_end: None,
            assertion_span: None,
            assertion_insert: 0,
        })
    }

    fn parse_assignment(&mut self, start: usize) -> Result<Statement> {
        let (local_path, local_positions) = self.parse_path()?;
        let assignment_start = local_positions.first().copied().unwrap_or(start);
        let mut path = self.current_section.clone().unwrap_or_default();
        let mut positions = self.current_section_positions.clone();
        path.extend(local_path);
        positions.extend(local_positions);
        let mut assertion_insert = self.position;
        while assertion_insert > start && is_hspace(self.source[assertion_insert - 1]) {
            assertion_insert -= 1;
        }
        let mut assertion_span = None;
        let mut assertion = None;
        self.skip_inline_trivia()?;
        if self.peek() == Some(b':') {
            let colon = self.position;
            self.position += 1;
            self.skip_inline_trivia()?;
            let assertion_start = self.position;
            while self.peek().is_some_and(|byte| byte.is_ascii_alphabetic()) {
                self.position += 1;
            }
            if self.position == assertion_start {
                return Err(self.budget.error(
                    ErrorKind::UnexpectedToken,
                    assertion_start,
                    "assertion name is missing",
                ));
            }
            assertion_span = Some((colon, self.position));
            let assertion_name = std::str::from_utf8(&self.source[assertion_start..self.position])
                .map_err(|_| {
                    self.budget
                        .error(ErrorKind::InvalidUtf8, assertion_start, "invalid UTF-8")
                })?
                .to_owned();
            assertion = Some((assertion_name, assertion_start));
            self.skip_inline_trivia()?;
        }
        if self.peek() != Some(b'=') {
            return Err(self.budget.error(
                ErrorKind::UnexpectedToken,
                self.position,
                "assignment requires an equals sign",
            ));
        }
        self.position += 1;
        self.skip_inline_trivia()?;
        self.ensure_parent_path(&path, &positions, assignment_start)?;
        let value_start = self.position;
        let value = self.parse_value(path.len().saturating_sub(1) as u64)?;
        let value_end = self.position;

        if let Some((name, assertion_offset)) = &assertion {
            let normalized = name.to_ascii_lowercase();
            if !known_assertion(&normalized) {
                return Err(self.budget.error(
                    ErrorKind::UnknownTypeAssertion,
                    *assertion_offset,
                    "unknown type assertion",
                ));
            }
            if !assertion_accepts(&normalized, &value) {
                return Err(self.budget.error(
                    ErrorKind::TypeAssertionMismatch,
                    *assertion_offset,
                    "type assertion does not accept value",
                ));
            }
            self.assertions.insert(display_path(&path), normalized);
        }
        self.insert_assignment(&path, &positions, value, assignment_start)?;
        Ok(Statement {
            kind: StatementKind::Assignment,
            path,
            source_start: start,
            full_end: value_end,
            value_start: Some(value_start),
            value_end: Some(value_end),
            assertion_span,
            assertion_insert,
        })
    }

    fn parse_path(&mut self) -> Result<(Vec<String>, Vec<usize>)> {
        let mut parts = Vec::new();
        let mut positions = Vec::new();
        loop {
            self.skip_inline_trivia()?;
            let (part, offset) = self.parse_key()?;
            parts.push(part);
            positions.push(offset);
            self.skip_inline_trivia()?;
            if self.peek() != Some(b'.') {
                break;
            }
            self.position += 1;
        }
        Ok((parts, positions))
    }

    fn parse_key(&mut self) -> Result<(String, usize)> {
        let start = self.position;
        match self.peek() {
            Some(b'"') => {
                if self.source.get(start..start + 3) == Some(b"\"\"\"") {
                    return Err(self.budget.error(
                        ErrorKind::InvalidKey,
                        start,
                        "quoted key must use a basic string",
                    ));
                }
                let value = self.parse_string(false)?;
                if value.is_empty() || value.chars().any(is_control) {
                    return Err(self.budget.error(
                        ErrorKind::InvalidKey,
                        start,
                        "quoted key is empty or contains a control scalar",
                    ));
                }
                Ok((value, start))
            }
            Some(byte) if is_bare_start(byte) => {
                self.position += 1;
                while self.peek().is_some_and(is_bare_char) {
                    self.position += 1;
                }
                let value = std::str::from_utf8(&self.source[start..self.position])
                    .map_err(|_| {
                        self.budget
                            .error(ErrorKind::InvalidUtf8, start, "invalid UTF-8")
                    })?
                    .to_owned();
                if value == "---" {
                    return Err(self.budget.error(
                        ErrorKind::UnexpectedToken,
                        start,
                        "array entry separator is not a key",
                    ));
                }
                Ok((value, start))
            }
            _ => Err(self
                .budget
                .error(ErrorKind::InvalidKey, start, "invalid key")),
        }
    }

    fn parse_value(&mut self, depth: u64) -> Result<OwnedValue> {
        match self.peek() {
            Some(b'"') => {
                let start = self.position;
                let value = self.parse_string(true)?;
                self.budget
                    .reserve(LimitDimension::StringBytes, value.len() as u64, start)?;
                self.budget.reserve(LimitDimension::TotalValues, 1, start)?;
                Ok(OwnedValue::string(value))
            }
            Some(b'[') => self.parse_array(depth),
            Some(b'{') => self.parse_inline_table(depth),
            Some(b'-')
                if self
                    .source
                    .get(self.position + 1)
                    .is_some_and(|byte| byte.is_ascii_alphabetic()) =>
            {
                self.parse_word_value()
            }
            Some(byte) if byte == b'+' || byte == b'-' || byte == b'.' || byte.is_ascii_digit() => {
                self.parse_number()
            }
            Some(byte) if is_bare_start(byte) => self.parse_word_value(),
            _ => Err(self.budget.error(
                ErrorKind::UnexpectedToken,
                self.position,
                "value is missing or invalid",
            )),
        }
    }

    fn parse_string(&mut self, allow_multiline: bool) -> Result<String> {
        let start = self.position;
        let multiline = allow_multiline && self.source.get(start..start + 3) == Some(b"\"\"\"");
        if multiline {
            self.position += 3;
        } else {
            self.position += 1;
        }
        let mut output = String::new();
        while self.position < self.source.len() {
            if multiline {
                if self.source.get(self.position..self.position + 3) == Some(b"\"\"\"") {
                    self.position += 3;
                    return Ok(output);
                }
            } else if self.peek() == Some(b'"') {
                self.position += 1;
                return Ok(output);
            }
            match self.peek() {
                Some(b'\\') => {
                    let (character, next) = self.decode_escape(self.position)?;
                    output.push(character);
                    self.position = next;
                }
                Some(b'\n') if multiline => {
                    output.push('\n');
                    self.position += 1;
                }
                Some(b'\r') if multiline => {
                    output.push('\n');
                    self.position += 2;
                }
                Some(_) => {
                    let (character, width) =
                        next_char(self.source, self.position).ok_or_else(|| {
                            self.budget.error(
                                ErrorKind::InvalidUtf8,
                                self.position,
                                "invalid UTF-8",
                            )
                        })?;
                    if (!multiline && (character == '\n' || character == '\r'))
                        || (is_control(character) && (!multiline || character != '\t'))
                    {
                        return Err(self.budget.error(
                            ErrorKind::InvalidString,
                            self.position,
                            "raw scalar is not permitted in this string",
                        ));
                    }
                    output.push(character);
                    self.position += width;
                }
                None => break,
            }
        }
        Err(self
            .budget
            .error(ErrorKind::InvalidString, start, "string is not terminated"))
    }

    fn decode_escape(&self, slash: usize) -> Result<(char, usize)> {
        let marker = self.source.get(slash + 1).copied();
        match marker {
            Some(b'"') => Ok(('"', slash + 2)),
            Some(b'\\') => Ok(('\\', slash + 2)),
            Some(b'b') => Ok(('\u{0008}', slash + 2)),
            Some(b'f') => Ok(('\u{000c}', slash + 2)),
            Some(b'n') => Ok(('\n', slash + 2)),
            Some(b'r') => Ok(('\r', slash + 2)),
            Some(b't') => Ok(('\t', slash + 2)),
            Some(b'u') => {
                let value = self.hex_value(slash + 2, 4, slash)?;
                if (0xd800..=0xdfff).contains(&value) {
                    return Err(self.budget.error(
                        ErrorKind::InvalidEscape,
                        slash,
                        "Unicode escape is a surrogate",
                    ));
                }
                let character = char::from_u32(value).ok_or_else(|| {
                    self.budget.error(
                        ErrorKind::InvalidEscape,
                        slash,
                        "Unicode escape is not a scalar",
                    )
                })?;
                Ok((character, slash + 6))
            }
            Some(b'U') => {
                let value = self.hex_value(slash + 2, 8, slash)?;
                if value > 0x10ffff || (0xd800..=0xdfff).contains(&value) {
                    return Err(self.budget.error(
                        ErrorKind::InvalidEscape,
                        slash,
                        "Unicode escape is not a scalar",
                    ));
                }
                let character = char::from_u32(value).ok_or_else(|| {
                    self.budget.error(
                        ErrorKind::InvalidEscape,
                        slash,
                        "Unicode escape is not a scalar",
                    )
                })?;
                Ok((character, slash + 10))
            }
            _ => Err(self
                .budget
                .error(ErrorKind::InvalidEscape, slash, "invalid escape")),
        }
    }

    fn hex_value(&self, start: usize, count: usize, slash: usize) -> Result<u32> {
        if start + count > self.source.len() {
            return Err(self.budget.error(
                ErrorKind::InvalidEscape,
                slash,
                "incomplete Unicode escape",
            ));
        }
        let mut value = 0_u32;
        for byte in &self.source[start..start + count] {
            let digit = (*byte as char).to_digit(16).ok_or_else(|| {
                self.budget
                    .error(ErrorKind::InvalidEscape, slash, "invalid Unicode escape")
            })?;
            value = (value << 4) | digit;
        }
        Ok(value)
    }

    fn parse_number(&mut self) -> Result<OwnedValue> {
        let start = self.position;
        while self.position < self.source.len()
            && matches!(
                self.source[self.position],
                b'0'..=b'9' | b'.' | b'e' | b'E' | b'+' | b'-'
            )
        {
            self.position += 1;
        }
        let text = std::str::from_utf8(&self.source[start..self.position]).map_err(|_| {
            self.budget
                .error(ErrorKind::InvalidUtf8, start, "invalid UTF-8")
        })?;
        if text.as_bytes().first() == Some(&b'+') {
            return Err(self.budget.error(
                ErrorKind::InvalidNumber,
                start,
                "leading plus is invalid",
            ));
        }
        let unsigned = text.strip_prefix("-").unwrap_or(text);
        let exponent = unsigned.find('e').or_else(|| unsigned.find('E'));
        let decimal = unsigned.contains('.');
        let integer_part = exponent
            .map_or(unsigned, |index| &unsigned[..index])
            .split('.')
            .next()
            .unwrap_or_default();
        let fraction_part = if decimal {
            let decimal_start = unsigned.find('.').map_or(unsigned.len(), |index| index + 1);
            let decimal_end = exponent.unwrap_or(unsigned.len());
            if decimal_start <= decimal_end {
                &unsigned[decimal_start..decimal_end]
            } else {
                ""
            }
        } else {
            ""
        };
        let exponent_part = exponent.map(|index| &unsigned[index + 1..]);
        let valid_integer = !integer_part.is_empty()
            && integer_part.bytes().all(|byte| byte.is_ascii_digit())
            && (integer_part == "0" || integer_part.as_bytes().first() != Some(&b'0'));
        let valid_fraction = !decimal
            || (!fraction_part.is_empty()
                && fraction_part.bytes().all(|byte| byte.is_ascii_digit()));
        let valid_exponent = exponent_part.is_none_or(|part| {
            let digits = part
                .strip_prefix("+")
                .or_else(|| part.strip_prefix("-"))
                .unwrap_or(part);
            !digits.is_empty() && digits.bytes().all(|byte| byte.is_ascii_digit())
        });
        let valid_float =
            valid_integer && valid_fraction && valid_exponent && (decimal || exponent.is_some());
        if !valid_integer || (decimal || exponent.is_some()) && !valid_float {
            return Err(self
                .budget
                .error(ErrorKind::InvalidNumber, start, "invalid number"));
        }
        if !decimal && exponent.is_none() {
            let value = text.parse::<i64>().map_err(|_| {
                self.budget.error(
                    ErrorKind::IntegerOverflow,
                    start,
                    "integer is outside int64 range",
                )
            })?;
            self.budget.reserve(LimitDimension::TotalValues, 1, start)?;
            return Ok(OwnedValue::integer(value));
        }
        let value = text.parse::<f64>().map_err(|_| {
            self.budget
                .error(ErrorKind::NonFiniteFloat, start, "float is not finite")
        })?;
        if !value.is_finite() {
            return Err(self
                .budget
                .error(ErrorKind::NonFiniteFloat, start, "float is not finite"));
        }
        if value == 0.0
            && text
                .bytes()
                .any(|byte| byte.is_ascii_digit() && byte != b'0')
        {
            return Err(self.budget.error(
                ErrorKind::FloatUnderflow,
                start,
                "float underflows to zero",
            ));
        }
        self.budget.reserve(LimitDimension::TotalValues, 1, start)?;
        Ok(OwnedValue::float(value))
    }

    fn parse_word_value(&mut self) -> Result<OwnedValue> {
        let start = self.position;
        while self.peek().is_some_and(is_bare_char) {
            self.position += 1;
        }
        let text = std::str::from_utf8(&self.source[start..self.position]).map_err(|_| {
            self.budget
                .error(ErrorKind::InvalidUtf8, start, "invalid UTF-8")
        })?;
        if text == "---" {
            return Err(self.budget.error(
                ErrorKind::UnexpectedToken,
                start,
                "array entry separator is not a value",
            ));
        }
        let value = match text {
            "true" => OwnedValue::boolean(true),
            "false" => OwnedValue::boolean(false),
            "null" => OwnedValue::null(),
            "NaN" | "nan" | "Inf" | "inf" | "Infinity" | "infinity" | "-Inf" | "-inf"
            | "-Infinity" | "-infinity" => {
                return Err(self.budget.error(
                    ErrorKind::NonFiniteFloat,
                    start,
                    "non-finite floats are not values",
                ));
            }
            _ => {
                return Err(self
                    .budget
                    .error(ErrorKind::UnexpectedToken, start, "unknown value"));
            }
        };
        self.budget.reserve(LimitDimension::TotalValues, 1, start)?;
        Ok(value)
    }

    fn parse_array(&mut self, depth: u64) -> Result<OwnedValue> {
        let start = self.position;
        let next_depth = depth.checked_add(1).ok_or_else(|| {
            self.budget.error(
                ErrorKind::ResourceLimit,
                start,
                "nesting depth is too large",
            )
        })?;
        if next_depth > MAX_SAFE_RECURSION_DEPTH {
            return Err(self.budget.error(
                ErrorKind::ResourceLimit,
                start,
                "nesting depth exceeds the safe recursion ceiling",
            ));
        }
        self.budget
            .check(LimitDimension::NestingDepth, next_depth, 0, start)?;
        self.position += 1;
        self.budget.reserve(LimitDimension::TotalValues, 1, start)?;
        let mut values = Vec::new();
        self.skip_trivia()?;
        if self.peek() == Some(b']') {
            self.position += 1;
            return Ok(OwnedValue::array(values));
        }
        loop {
            self.budget.check(
                LimitDimension::ArrayElements,
                values.len() as u64,
                1,
                self.position,
            )?;
            values.push(self.parse_value(next_depth)?);
            self.skip_trivia()?;
            if self.peek() == Some(b',') {
                self.position += 1;
                self.skip_trivia()?;
                if self.peek() == Some(b']') {
                    self.position += 1;
                    break;
                }
                continue;
            }
            if self.peek() == Some(b']') {
                self.position += 1;
                break;
            }
            return Err(self.budget.error(
                ErrorKind::UnexpectedToken,
                self.position,
                "array element separator is missing",
            ));
        }
        Ok(OwnedValue::array(values))
    }

    fn parse_inline_table(&mut self, depth: u64) -> Result<OwnedValue> {
        let start = self.position;
        let next_depth = depth.checked_add(1).ok_or_else(|| {
            self.budget.error(
                ErrorKind::ResourceLimit,
                start,
                "nesting depth is too large",
            )
        })?;
        if next_depth > MAX_SAFE_RECURSION_DEPTH {
            return Err(self.budget.error(
                ErrorKind::ResourceLimit,
                start,
                "nesting depth exceeds the safe recursion ceiling",
            ));
        }
        self.budget
            .check(LimitDimension::NestingDepth, next_depth, 0, start)?;
        self.position += 1;
        self.budget.reserve(LimitDimension::TotalValues, 1, start)?;
        let mut table = Table::new();
        let mut first = BTreeMap::<String, usize>::new();
        self.skip_trivia()?;
        if self.peek() == Some(b'}') {
            self.position += 1;
            return Ok(OwnedValue::table(table));
        }
        loop {
            let (key, key_offset) = self.parse_key()?;
            self.budget
                .reserve(LimitDimension::KeyBytes, key.len() as u64, key_offset)?;
            self.skip_inline_trivia()?;
            if self.peek() != Some(b'=') {
                return Err(self.budget.error(
                    ErrorKind::UnexpectedToken,
                    self.position,
                    "inline table entry requires an equals sign",
                ));
            }
            self.position += 1;
            self.skip_trivia()?;
            let value = self.parse_value(next_depth)?;
            if table.contains_key(&key) {
                let mut error =
                    *self
                        .budget
                        .error(ErrorKind::DuplicateKey, key_offset, "duplicate inline key");
                if let Some(first) = first.get(&key) {
                    error = error.with_first_position(self.budget.position(*first));
                }
                return Err(error.into());
            }
            self.budget
                .reserve(LimitDimension::TableEntries, 1, key_offset)?;
            first.insert(key.clone(), key_offset);
            table.insert(key, value);
            self.skip_trivia()?;
            if self.peek() == Some(b',') {
                self.position += 1;
                self.skip_trivia()?;
                if self.peek() == Some(b'}') {
                    self.position += 1;
                    break;
                }
                continue;
            }
            if self.peek() == Some(b'}') {
                self.position += 1;
                break;
            }
            return Err(self.budget.error(
                ErrorKind::UnexpectedToken,
                self.position,
                "inline table entry separator is missing",
            ));
        }
        Ok(OwnedValue::table(table))
    }

    fn insert_assignment(
        &mut self,
        path: &[String],
        positions: &[usize],
        value: OwnedValue,
        source_start: usize,
    ) -> Result<()> {
        self.ensure_parent_path(path, positions, source_start)?;
        let key_offset = positions.last().copied().unwrap_or(source_start);
        self.budget.reserve(
            LimitDimension::KeyBytes,
            path.last().map_or(0, String::len) as u64,
            key_offset,
        )?;
        self.budget
            .reserve(LimitDimension::TableEntries, 1, key_offset)?;
        let parent = &path[..path.len().saturating_sub(1)];
        let key = path.last().cloned().ok_or_else(|| {
            self.budget.error(
                ErrorKind::InvalidKey,
                source_start,
                "assignment path is empty",
            )
        })?;
        let existing_kind = lookup_owned(&self.root, path).map(|existing| match existing {
            OwnedValue::Table(_) if self.table_kinds.get(path) == Some(&TableKind::Closed) => {
                ErrorKind::DuplicateOrConflictingSection
            }
            OwnedValue::Table(_) => ErrorKind::ScalarTableConflict,
            _ => ErrorKind::DuplicateKey,
        });
        if let Some(kind) = existing_kind {
            let mut error = *self
                .budget
                .error(kind, source_start, "duplicate or conflicting key");
            if let Some(first) = self.first_offsets.get(path).copied() {
                error = error.with_first_position(self.budget.position(first));
            }
            return Err(error.into());
        }
        self.first_offsets
            .insert(path.to_vec(), source_start);
        if matches!(value, OwnedValue::Table(_)) {
            self.table_kinds.insert(path.to_vec(), TableKind::Closed);
        }
        let table = lookup_table_mut(&mut self.root, parent).ok_or_else(|| {
            self.budget.error(
                ErrorKind::ScalarTableConflict,
                source_start,
                "assignment parent is not a table",
            )
        })?;
        table.insert(key, value);
        Ok(())
    }

    fn ensure_parent_path(
        &mut self,
        path: &[String],
        positions: &[usize],
        diagnostic_offset: usize,
    ) -> Result<()> {
        let parent = &path[..path.len().saturating_sub(1)];
        self.ensure_open_path(parent, positions, false, diagnostic_offset)
    }

    fn ensure_open_path(
        &mut self,
        path: &[String],
        positions: &[usize],
        explicit: bool,
        diagnostic_offset: usize,
    ) -> Result<()> {
        for length in 1..=path.len() {
            let prefix = &path[..length];
            let offset = path_position(path, positions, length - 1);
            self.budget
                .check(LimitDimension::NestingDepth, length as u64, 0, offset)?;
            match lookup_owned(&self.root, prefix) {
                Some(OwnedValue::Table(_)) => {
                    if self.table_kinds.get(prefix) == Some(&TableKind::Closed) {
                        let mut error = *self.budget.error(
                            ErrorKind::DuplicateOrConflictingSection,
                            diagnostic_offset,
                            "section enters a closed table",
                        );
                        if let Some(first) = self.first_offsets.get(prefix).copied() {
                            error = error.with_first_position(self.budget.position(first));
                        }
                        return Err(error.into());
                    }
                }
                Some(OwnedValue::Array(_))
                    if self.open_arrays.contains(prefix)
                        && path
                            .get(length)
                            .is_some_and(|component| array_index_component(component).is_some()) =>
                {
                }
                Some(_) => {
                    let mut error = *self.budget.error(
                        ErrorKind::ScalarTableConflict,
                        diagnostic_offset,
                        "path requires a table",
                    );
                    if let Some(first) = self.first_offsets.get(prefix).copied() {
                        error = error.with_first_position(self.budget.position(first));
                    }
                    return Err(error.into());
                }
                None => {
                    let key = prefix.last().ok_or_else(|| {
                        self.budget
                            .error(ErrorKind::InvalidKey, offset, "section path is empty")
                    })?;
                    if array_index_component(key).is_some() {
                        return Err(self.budget.error(
                            ErrorKind::ScalarTableConflict,
                            diagnostic_offset,
                            "array index does not identify an open table",
                        ));
                    }
                    self.budget
                        .reserve(LimitDimension::KeyBytes, key.len() as u64, offset)?;
                    self.budget
                        .reserve(LimitDimension::TotalValues, 1, offset)?;
                    self.budget
                        .reserve(LimitDimension::TableEntries, 1, offset)?;
                    let parent = &prefix[..prefix.len() - 1];
                    let table = lookup_table_mut(&mut self.root, parent).ok_or_else(|| {
                        self.budget.error(
                            ErrorKind::ScalarTableConflict,
                            diagnostic_offset,
                            "missing parent path is not a table",
                        )
                    })?;
                    table.insert(key.clone(), OwnedValue::table(Table::new()));
                    self.open_tables.insert(prefix.to_vec());
                    self.table_kinds.insert(prefix.to_vec(), TableKind::Open);
                    self.first_offsets
                        .insert(prefix.to_vec(), offset);
                }
            }
        }
        if explicit {
            self.explicit_tables.insert(path.to_vec());
        }
        Ok(())
    }

    fn resolve_section_path(
        &mut self,
        raw_path: &[String],
        raw_positions: &[usize],
    ) -> Result<(Vec<String>, bool)> {
        if raw_path.is_empty() {
            return Err(self
                .budget
                .error(ErrorKind::InvalidKey, self.position, "section path is empty"));
        }
        let path_start = raw_positions.first().copied().unwrap_or(self.position);
        let mut selected = Vec::with_capacity(raw_path.len() + 1);
        for (index, part) in raw_path.iter().enumerate() {
            selected.push(part.clone());
            match lookup_owned(&self.root, &selected) {
                Some(OwnedValue::Table(_)) => {
                    if self.table_kinds.get(&selected) == Some(&TableKind::Closed) {
                        let mut error = *self.budget.error(
                            ErrorKind::DuplicateOrConflictingSection,
                            path_start,
                            "section enters a closed table",
                        );
                        if let Some(first) = self.first_offsets.get(&selected).copied() {
                            error = error.with_first_position(self.budget.position(first));
                        }
                        return Err(error.into());
                    }
                }
                Some(OwnedValue::Array(values)) => {
                    if !self.open_arrays.contains(&selected) || values.is_empty() {
                        let mut error = *self.budget.error(
                            ErrorKind::ScalarTableConflict,
                            path_start,
                            "path component is not an open table",
                        );
                        if let Some(first) = self.first_offsets.get(&selected).copied() {
                            error = error.with_first_position(self.budget.position(first));
                        }
                        return Err(error.into());
                    }
                    let entry_index = values.len() - 1;
                    selected.push(array_index_path_component(entry_index));
                    if !matches!(lookup_owned(&self.root, &selected), Some(OwnedValue::Table(_))) {
                        return Err(self.budget.error(
                            ErrorKind::ScalarTableConflict,
                            path_start,
                            "array path does not identify a table",
                        ));
                    }
                }
                Some(_) => {
                    let mut error = *self.budget.error(
                        ErrorKind::ScalarTableConflict,
                        path_start,
                        "path component is not a table",
                    );
                    if let Some(first) = self.first_offsets.get(&selected).copied() {
                        error = error.with_first_position(self.budget.position(first));
                    }
                    return Err(error.into());
                }
                None => {
                    selected.extend(raw_path[index + 1..].iter().cloned());
                    let positions = path_positions(&selected, raw_positions);
                    self.ensure_open_path(&selected, &positions, true, path_start)?;
                    let keep_scope = self
                        .array_scope
                        .as_ref()
                        .is_some_and(|scope| path_contains_array_scope(&selected, &scope.base));
                    return Ok((selected, keep_scope));
                }
            }
        }
        let positions = path_positions(&selected, raw_positions);
        self.ensure_open_path(&selected, &positions, true, path_start)?;
        let keep_scope = self
            .array_scope
            .as_ref()
            .is_some_and(|scope| path_contains_array_scope(&selected, &scope.base));
        Ok((selected, keep_scope))
    }

    fn open_array_section(
        &mut self,
        raw_path: &[String],
        raw_positions: &[usize],
    ) -> Result<(Vec<String>, Vec<String>, usize)> {
        let leaf = raw_path.last().cloned().ok_or_else(|| {
            self.budget
                .error(ErrorKind::InvalidKey, self.position, "array section path is empty")
        })?;
        let parent_raw = &raw_path[..raw_path.len() - 1];
        let parent_positions = &raw_positions[..raw_positions.len().saturating_sub(1)];
        let resolved_parent = if parent_raw.is_empty() {
            Vec::new()
        } else {
            self.resolve_section_path(parent_raw, parent_positions)?.0
        };
        let base = append_component(&resolved_parent, leaf.clone());
        let path_start = raw_positions.first().copied().unwrap_or(self.position);
        let leaf_offset = raw_positions.last().copied().unwrap_or(self.position);
        self.budget.check(
            LimitDimension::NestingDepth,
            base.len() as u64 + 1,
            0,
            leaf_offset,
        )?;
        let existing = lookup_owned(&self.root, &base);
        match existing {
            Some(OwnedValue::Array(_)) if self.open_arrays.contains(&base) => {}
            Some(_) => {
                let mut error = *self.budget.error(
                    ErrorKind::DuplicateOrConflictingSection,
                    path_start,
                    "array section conflicts with an existing value",
                );
                if let Some(first) = self.first_offsets.get(&base).copied() {
                    error = error.with_first_position(self.budget.position(first));
                }
                return Err(error.into());
            }
            None => {
                self.budget
                    .reserve(LimitDimension::KeyBytes, leaf.len() as u64, leaf_offset)?;
                self.budget
                    .reserve(LimitDimension::TotalValues, 1, leaf_offset)?;
                self.budget
                    .reserve(LimitDimension::TableEntries, 1, leaf_offset)?;
                let table = lookup_table_mut(&mut self.root, &resolved_parent).ok_or_else(|| {
                    self.budget.error(
                        ErrorKind::ScalarTableConflict,
                        path_start,
                        "array section parent is not a table",
                    )
                })?;
                table.insert(leaf, OwnedValue::array(Vec::new()));
                self.open_arrays.insert(base.clone());
                self.first_offsets
                    .insert(base.clone(), path_start);
            }
        }
        let index = self.append_array_entry(&base, leaf_offset)?;
        let entry_path = append_index(&base, index);
        Ok((base, entry_path, index))
    }

    fn append_array_entry(&mut self, base: &[String], offset: usize) -> Result<usize> {
        let current_len = match lookup_owned(&self.root, base) {
            Some(OwnedValue::Array(values)) if self.open_arrays.contains(base) => values.len(),
            _ => {
                return Err(self.budget.error(
                    ErrorKind::ScalarTableConflict,
                    offset,
                    "array section path is not open",
                ))
            }
        };
        self.budget
            .reserve(LimitDimension::TotalValues, 1, offset)?;
        self.budget
            .check(LimitDimension::ArrayElements, current_len as u64, 1, offset)?;
        let array = lookup_owned_mut(&mut self.root, base).ok_or_else(|| {
            self.budget.error(
                ErrorKind::ScalarTableConflict,
                offset,
                "array section path was not installed",
            )
        })?;
        let values = match array {
            OwnedValue::Array(values) => values,
            _ => unreachable!(),
        };
        values.push(OwnedValue::table(Table::new()));
        let entry_path = append_index(base, current_len);
        self.open_tables.insert(entry_path.clone());
        self.table_kinds
            .insert(entry_path.clone(), TableKind::Open);
        self.first_offsets
            .insert(entry_path, offset);
        Ok(current_len)
    }

    fn skip_trivia(&mut self) -> Result<()> {
        loop {
            while self.position < self.source.len()
                && (is_hspace(self.source[self.position])
                    || is_line_end_at(self.source, self.position).is_some())
            {
                self.position += if is_line_end_at(self.source, self.position).is_some() {
                    is_line_end_at(self.source, self.position).unwrap_or(1)
                } else {
                    1
                };
            }
            if self.source.get(self.position) == Some(&b'#') {
                let start = self.position;
                while self.position < self.source.len()
                    && is_line_end_at(self.source, self.position).is_none()
                {
                    self.position +=
                        next_char(self.source, self.position).map_or(1, |(_, width)| width);
                }
                if let Some(width) = is_line_end_at(self.source, self.position) {
                    self.position += width;
                }
                self.budget.comment(start, self.position)?;
                continue;
            }
            if self.source.get(self.position..self.position + 2) == Some(b"//") {
                let start = self.position;
                self.position += 2;
                while self.position < self.source.len()
                    && is_line_end_at(self.source, self.position).is_none()
                {
                    self.position +=
                        next_char(self.source, self.position).map_or(1, |(_, width)| width);
                }
                if let Some(width) = is_line_end_at(self.source, self.position) {
                    self.position += width;
                }
                self.budget.comment(start, self.position)?;
                continue;
            }
            if self.source.get(self.position..self.position + 2) == Some(b"/*") {
                let start = self.position;
                self.position += 2;
                let mut closed = false;
                while self.position + 1 < self.source.len() {
                    if self.source.get(self.position..self.position + 2) == Some(b"*/") {
                        self.position += 2;
                        closed = true;
                        break;
                    }
                    self.position +=
                        next_char(self.source, self.position).map_or(1, |(_, width)| width);
                }
                if !closed {
                    return Err(self.budget.error(
                        ErrorKind::UnexpectedToken,
                        start,
                        "block comment is not terminated",
                    ));
                }
                self.budget.comment(start, self.position)?;
                continue;
            }
            if self.source.get(self.position..self.position + 2) == Some(b"*/") {
                return Err(self.budget.error(
                    ErrorKind::UnexpectedToken,
                    self.position,
                    "stray block comment terminator",
                ));
            }
            break;
        }
        Ok(())
    }

    fn skip_inline_trivia(&mut self) -> Result<()> {
        loop {
            while self.position < self.source.len() && is_hspace(self.source[self.position]) {
                self.position += 1;
            }
            if self.source.get(self.position..self.position + 2) != Some(b"/*") {
                break;
            }
            let start = self.position;
            self.position += 2;
            while self.position + 1 < self.source.len()
                && self.source.get(self.position..self.position + 2) != Some(b"*/")
            {
                self.position +=
                    next_char(self.source, self.position).map_or(1, |(_, width)| width);
            }
            if self.position + 1 >= self.source.len() {
                return Err(self.budget.error(
                    ErrorKind::UnexpectedToken,
                    start,
                    "block comment is not terminated",
                ));
            }
            self.position += 2;
            self.budget.comment(start, self.position)?;
        }
        Ok(())
    }

    fn finish_statement(&mut self) -> Result<usize> {
        self.skip_inline_trivia()?;
        if self.source.get(self.position) == Some(&b'#')
            || self.source.get(self.position..self.position + 2) == Some(b"//")
        {
            let start = self.position;
            if self.source[start] == b'/' {
                self.position += 2;
            } else {
                self.position += 1;
            }
            while self.position < self.source.len()
                && is_line_end_at(self.source, self.position).is_none()
            {
                self.position +=
                    next_char(self.source, self.position).map_or(1, |(_, width)| width);
            }
            let comment_end = self
                .position
                .checked_add(is_line_end_at(self.source, self.position).unwrap_or(0))
                .unwrap_or(self.position);
            self.budget.comment(start, comment_end)?;
        }
        if let Some(width) = is_line_end_at(self.source, self.position) {
            self.position += width;
        } else if self.position < self.source.len() {
            return Err(self.budget.error(
                ErrorKind::UnexpectedToken,
                self.position,
                "top-level statements require a line separator",
            ));
        }
        Ok(self.position)
    }

    fn peek(&self) -> Option<u8> {
        self.source.get(self.position).copied()
    }

    fn is_array_separator(&self) -> bool {
        self.source.get(self.position..self.position + 3) == Some(b"---")
            && self
                .source
                .get(self.position + 3)
                .is_none_or(|byte| !is_bare_char(*byte))
    }
}

fn lookup_owned<'value>(root: &'value Table, path: &[String]) -> Option<&'value OwnedValue> {
    let (first, rest) = path.split_first()?;
    lookup_value(root.get(first)?, rest)
}

fn lookup_value<'value>(value: &'value OwnedValue, path: &[String]) -> Option<&'value OwnedValue> {
    let (component, rest) = match path.split_first() {
        Some(parts) => parts,
        None => return Some(value),
    };
    match value {
        OwnedValue::Table(table) => lookup_value(table.get(component)?, rest),
        OwnedValue::Array(values) => {
            lookup_value(values.get(array_index_component(component)?)?, rest)
        }
        _ => None,
    }
}

fn lookup_owned_mut<'value>(root: &'value mut Table, path: &[String]) -> Option<&'value mut OwnedValue> {
    let (first, rest) = path.split_first()?;
    lookup_value_mut(root.get_mut(first)?, rest)
}

fn lookup_value_mut<'value>(
    value: &'value mut OwnedValue,
    path: &[String],
) -> Option<&'value mut OwnedValue> {
    let (component, rest) = match path.split_first() {
        Some(parts) => parts,
        None => return Some(value),
    };
    match value {
        OwnedValue::Table(table) => lookup_value_mut(table.get_mut(component)?, rest),
        OwnedValue::Array(values) => {
            lookup_value_mut(values.get_mut(array_index_component(component)?)?, rest)
        }
        _ => None,
    }
}

fn lookup_table_mut<'value>(root: &'value mut Table, path: &[String]) -> Option<&'value mut Table> {
    if path.is_empty() {
        return Some(root);
    }
    match lookup_owned_mut(root, path) {
        Some(OwnedValue::Table(table)) => Some(table),
        _ => None,
    }
}

fn is_bare_start(byte: u8) -> bool {
    byte == b'_' || byte == b'-' || byte.is_ascii_alphabetic()
}

fn is_bare_char(byte: u8) -> bool {
    is_bare_start(byte) || byte.is_ascii_digit()
}

fn append_component(path: &[String], component: String) -> Vec<String> {
    let mut output = path.to_vec();
    output.push(component);
    output
}

fn append_index(path: &[String], index: usize) -> Vec<String> {
    append_component(path, array_index_path_component(index))
}

fn path_positions(path: &[String], raw_positions: &[usize]) -> Vec<usize> {
    let mut raw_index: usize = 0;
    path.iter()
        .map(|component| {
            if array_index_component(component).is_some() {
                raw_positions
                    .get(raw_index.saturating_sub(1))
                    .copied()
                    .unwrap_or_default()
            } else {
                let position = raw_positions.get(raw_index).copied().unwrap_or_default();
                raw_index += 1;
                position
            }
        })
        .collect()
}

fn path_position(path: &[String], positions: &[usize], index: usize) -> usize {
    path_positions(path, positions)
        .get(index)
        .copied()
        .unwrap_or_default()
}

fn path_contains_array_scope(path: &[String], base: &[String]) -> bool {
    path.len() > base.len()
        && path[..base.len()] == base[..]
        && array_index_component(&path[base.len()]).is_some()
}

fn statement_line_start(source: &[u8], mut offset: usize) -> usize {
    let beginning = if source.starts_with(&crate::encode::UTF8_BOM) {
        crate::encode::UTF8_BOM.len()
    } else {
        0
    };
    while offset > beginning && source[offset - 1] != b'\n' && source[offset - 1] != b'\r' {
        offset -= 1;
    }
    offset.max(beginning)
}

#[cfg(test)]
mod tests {
    use super::parse_cfx;
    use crate::ErrorKind;

    #[test]
    fn parses_compounds_paths_and_assertions() {
        let document =
            parse_cfx(b"[server]\nport: int = 80\nvalue = [true, { \"x.y\" = 2, }]\n").unwrap();
        assert_eq!(
            document.lookup("server.port").unwrap().as_integer(),
            Some(80)
        );
        assert_eq!(document.assertion("server.port"), Some("int"));
        assert_eq!(
            document
                .lookup("server.value")
                .unwrap()
                .as_array()
                .unwrap()
                .len(),
            2
        );
    }

    #[test]
    fn reports_numeric_errors_at_the_candidate_start() {
        let error = parse_cfx(b"value = 01\n").unwrap_err();
        assert_eq!(error.kind(), ErrorKind::InvalidNumber);
        assert_eq!(error.position().unwrap().offset, 8);
    }

    #[test]
    fn canonical_encoding_normalizes_sections_and_floats() {
        let document = parse_cfx(b"z = 1e20\na.b = 2\n[a]\nx = 1.500\n").unwrap();
        assert_eq!(
            document.encode().unwrap(),
            b"z = 100000000000000000000.0\n\n[a]\nb = 2\nx = 1.5\n"
        );
    }
}
