use crate::document::{
    array_index_component, array_index_path_component, assertion_accepts, display_path,
    known_assertion,
};
use crate::error::{Error, ErrorKind, Position, Result};
use crate::limits::{
    LimitDimension, NormalizedLimits, DEFAULT_MAX_NESTING_DEPTH, MAX_SAFE_RECURSION_DEPTH,
};
use crate::mode::Mode;
use crate::value::{OwnedValue, Table};
use std::io::Write;

pub const UTF8_BOM: [u8; 3] = [0xef, 0xbb, 0xbf];

pub fn has_bom(source: &[u8]) -> bool {
    source.starts_with(&UTF8_BOM)
}

pub fn position_at(source: &[u8], requested_offset: usize) -> Position {
    let offset = requested_offset.min(source.len());
    let mut position = 0;
    let mut line = 1;
    let mut column = 1;

    if has_bom(source) && offset >= UTF8_BOM.len() {
        position = UTF8_BOM.len();
    }

    while position < offset {
        if source[position] == b'\n' {
            line += 1;
            column = 1;
            position += 1;
            continue;
        }
        if source[position] == b'\r' {
            if position + 1 < offset && source[position + 1] == b'\n' {
                line += 1;
                column = 1;
                position += 2;
            } else {
                column += 1;
                position += 1;
            }
            continue;
        }

        position += crate::parser::next_char(&source[..offset], position)
            .map_or(1, |(_, width)| width);
        column += 1;
    }

    Position::new(offset, line, column)
}

pub fn validate_utf8(source: &[u8], filename: Option<&str>) -> Result<()> {
    if let Err(error) = std::str::from_utf8(source) {
        let offset = error.valid_up_to();
        let position = position_at(source, offset);
        let mut structured =
            Error::at(ErrorKind::InvalidUtf8, position, "input is not valid UTF-8");
        if let Some(filename) = filename {
            structured = structured.with_filename(filename);
        }
        return Err(Box::new(structured));
    }
    Ok(())
}

pub fn validate_line_endings(source: &[u8], filename: Option<&str>) -> Result<()> {
    let mut offset = 0;
    while offset < source.len() {
        if source[offset] == b'\r' {
            if source.get(offset + 1) != Some(&b'\n') {
                let position = position_at(source, offset);
                let mut structured = Error::at(
                    ErrorKind::UnexpectedToken,
                    position,
                    "bare carriage return is not a line ending",
                );
                if let Some(filename) = filename {
                    structured = structured.with_filename(filename);
                }
                return Err(Box::new(structured));
            }
            offset += 2;
        } else {
            offset += 1;
        }
    }
    Ok(())
}

pub fn encode_bytes(source: &[u8], limits: &NormalizedLimits) -> Result<Vec<u8>> {
    if source.len() as u64 > limits.output_bytes {
        return Err(output_limit(limits.output_bytes));
    }
    Ok(source.to_vec())
}

pub fn write_bytes<W: Write>(
    writer: &mut W,
    source: &[u8],
    limits: &NormalizedLimits,
    filename: Option<&str>,
) -> Result<()> {
    if source.len() as u64 > limits.output_bytes {
        return Err(output_limit(limits.output_bytes));
    }

    if let Err(cause) = writer.write_all(source) {
        let mut structured = Error::new(ErrorKind::IoFailure, "writing output").with_cause(cause);
        if let Some(filename) = filename {
            structured = structured.with_filename(filename);
        }
        return Err(Box::new(structured));
    }
    Ok(())
}

pub fn encode_document(document: &crate::Document) -> Result<Vec<u8>> {
    let limits = document.options().normalize_limits()?;
    encode_document_with_limits(document, &limits)
}

pub fn encode_document_with_options(
    document: &crate::Document,
    options: &crate::limits::Options,
) -> Result<Vec<u8>> {
    let limits = options.normalize_limits()?;
    encode_document_with_limits(document, &limits)
}

fn encode_document_with_limits(
    document: &crate::Document,
    limits: &NormalizedLimits,
) -> Result<Vec<u8>> {
    let root = match document.root_owned() {
        OwnedValue::Table(table) => table,
        _ => return Err(unsupported("document root must be a table")),
    };
    let mut output = BoundedOutput::new(limits.output_bytes);
    match document.mode() {
        Mode::ModeConf | Mode::ModeIni => encode_line_document(root, document.mode(), &mut output)?,
        Mode::ModeCfx => {
            let mut context = CfxEmitContext {
                open_tables: document.open_tables(),
                explicit_tables: document.explicit_tables(),
                assertions: document.assertions(),
                used_assertions: std::collections::BTreeSet::new(),
                output: &mut output,
                limits,
            };
            emit_cfx_table(root, &[], &mut context, 0)?;
            if context.used_assertions.len() != context.assertions.len() {
                return Err(unsupported(
                    "type assertion is not attached to an assignment",
                ));
            }
        }
        Mode::ModeAuto => {
            return Err(Box::new(Error::new(
                ErrorKind::InvalidMode,
                "canonical encoding requires a concrete mode",
            )))
        }
    }
    output.separator("\n")?;
    Ok(output.text.into_bytes())
}

struct BoundedOutput {
    text: String,
    limit: u64,
}

impl BoundedOutput {
    fn new(limit: u64) -> Self {
        Self {
            text: String::new(),
            limit,
        }
    }

    fn push(&mut self, text: &str) -> Result<()> {
        if text.len() as u64 > self.limit - self.text.len() as u64 {
            return Err(output_limit(self.limit));
        }
        self.text.push_str(text);
        Ok(())
    }

    fn separator(&mut self, separator: &str) -> Result<()> {
        if !self.text.is_empty() {
            self.push(separator)?;
        }
        Ok(())
    }
}

fn output_limit(limit: u64) -> Box<Error> {
    Box::new(Error::new(
        ErrorKind::ResourceLimit,
        format!("output-bytes limit of {limit} exceeded"),
    ))
}

pub(crate) fn format_edit_value(mode: Mode, value: &OwnedValue) -> Result<String> {
    match mode {
        Mode::ModeConf | Mode::ModeIni => {
            let mut output = BoundedOutput::new(u64::MAX);
            write_line_value(value, mode, &mut output)?;
            Ok(output.text)
        }
        Mode::ModeCfx => format_cfx_value(value),
        Mode::ModeAuto => Err(Box::new(Error::new(
            ErrorKind::InvalidMode,
            "editing requires a concrete mode",
        ))),
    }
}

pub(crate) fn format_ini_quoted(value: &str) -> Result<String> {
    let mut output = BoundedOutput::new(u64::MAX);
    write_quoted(value, QuoteStyle::Ini, &mut output)?;
    Ok(output.text)
}

pub(crate) fn format_cfx_multiline_value(value: &str) -> Result<String> {
    let mut output = BoundedOutput::new(u64::MAX);
    write_quoted(value, QuoteStyle::CfxMultiline, &mut output)?;
    Ok(output.text)
}

pub(crate) fn format_cfx_key(key: &str) -> Result<String> {
    let mut output = BoundedOutput::new(u64::MAX);
    write_cfx_key(key, &mut output)?;
    Ok(output.text)
}

fn write_cfx_key(key: &str, output: &mut BoundedOutput) -> Result<()> {
    let bare = key.as_bytes().split_first().is_some_and(|(&first, rest)| {
        (first.is_ascii_alphabetic() || matches!(first, b'_' | b'-'))
            && rest
                .iter()
                .all(|byte| byte.is_ascii_alphanumeric() || matches!(byte, b'_' | b'-'))
    });
    if bare && key != "---" {
        return output.push(key);
    }

    if key.is_empty() || key.chars().any(is_control) {
        return Err(unsupported("key cannot be represented as a CFX key"));
    }
    write_quoted(key, QuoteStyle::CfxBasic, output)
}

fn encode_line_document(table: &Table, mode: Mode, output: &mut BoundedOutput) -> Result<()> {
    // The table supplies sorted keys. Emit root assignments before sections.
    for (key, value) in table {
        if !matches!(value, OwnedValue::Table(_)) {
            output.separator("\n")?;
            write_line_assignment(key, value, mode, output)?;
        }
    }
    for (key, value) in table {
        if let OwnedValue::Table(section) = value {
            output.separator("\n\n")?;
            output.push("[")?;
            output.push(validate_line_key(key)?)?;
            output.push("]")?;
            for (key, value) in section {
                if matches!(value, OwnedValue::Table(_)) {
                    return Err(unsupported(
                        "line-oriented languages do not support nested sections",
                    ));
                }
                output.push("\n")?;
                write_line_assignment(key, value, mode, output)?;
            }
        }
    }
    Ok(())
}

fn write_line_assignment(
    key: &str,
    value: &OwnedValue,
    mode: Mode,
    output: &mut BoundedOutput,
) -> Result<()> {
    output.push(validate_line_key(key)?)?;
    output.push(" =")?;
    if value.as_str() != Some("") {
        output.push(" ")?;
        write_line_value(value, mode, output)?;
    }
    Ok(())
}

fn write_line_value(value: &OwnedValue, mode: Mode, output: &mut BoundedOutput) -> Result<()> {
    match mode {
        Mode::ModeConf => match value {
            OwnedValue::String(value) => output.push(validate_conf_value(value)?),
            _ => Err(unsupported("CONF assignments require strings")),
        },
        Mode::ModeIni => match value {
            OwnedValue::String(value) if ini_unquoted(value) => output.push(value),
            OwnedValue::String(value) => write_quoted(value, QuoteStyle::Ini, output),
            _ => Err(unsupported("INI assignments require strings")),
        },
        _ => Err(unsupported("line-oriented mode is invalid")),
    }
}

struct CfxEmitContext<'a> {
    open_tables: &'a std::collections::BTreeSet<Vec<String>>,
    explicit_tables: &'a std::collections::BTreeSet<Vec<String>>,
    assertions: &'a std::collections::BTreeMap<String, String>,
    used_assertions: std::collections::BTreeSet<String>,
    output: &'a mut BoundedOutput,
    limits: &'a NormalizedLimits,
}

fn emit_cfx_table(
    table: &Table,
    path: &[String],
    context: &mut CfxEmitContext<'_>,
    depth: u64,
) -> Result<()> {
    check_depth(context.limits, depth)?;
    let mut direct = Vec::new();
    let mut children = Vec::new();
    let mut block_arrays = Vec::new();
    for (key, value) in table {
        let mut child_path = path.to_vec();
        child_path.push(key.clone());
        if matches!(value, OwnedValue::Table(_)) && context.open_tables.contains(&child_path) {
            children.push((key, value, child_path));
        } else if should_emit_block_array(path, key, value, context.assertions) {
            block_arrays.push((key, value));
        } else {
            direct.push((key, value));
        }
    }
    direct.sort_by(|left, right| left.0.as_bytes().cmp(right.0.as_bytes()));
    children.sort_by(|left, right| left.0.as_bytes().cmp(right.0.as_bytes()));
    block_arrays.sort_by(|left, right| left.0.as_bytes().cmp(right.0.as_bytes()));

    let array_entry = is_array_entry_path(path);
    if !direct.is_empty() {
        // An entry's assignments follow its header or separator on the next line.
        context.output.separator(if array_entry { "\n" } else { "\n\n" })?;
        if !path.is_empty() && !array_entry {
            write_header(path, false, context.output)?;
            context.output.push("\n")?;
        }
        for (index, (key, value)) in direct.into_iter().enumerate() {
            if index != 0 {
                context.output.push("\n")?;
            }
            write_cfx_assignment(key, value, path, context, depth)?;
        }
    } else if !path.is_empty()
        && !array_entry
        && context.explicit_tables.contains(path)
        && children.is_empty()
        && block_arrays.is_empty()
    {
        context.output.separator("\n\n")?;
        write_header(path, false, context.output)?;
    }

    let mut sections = Vec::with_capacity(children.len() + block_arrays.len());
    sections.extend(
        children
            .into_iter()
            .map(|(key, value, path)| (key, value, path, false)),
    );
    sections.extend(
        block_arrays
            .into_iter()
            .map(|(key, value)| (key, value, Vec::new(), true)),
    );
    sections.sort_by(|left, right| left.0.as_bytes().cmp(right.0.as_bytes()));
    for (key, value, child_path, is_block_array) in sections {
        if is_block_array {
            emit_cfx_block_array(path, key, value, context)?;
            continue;
        }
        let child = match value {
            OwnedValue::Table(child) => child,
            _ => return Err(unsupported("invalid CFX table value")),
        };
        emit_cfx_table(child, &child_path, context, depth.saturating_add(1))?;
    }
    Ok(())
}

fn write_cfx_assignment(
    key: &str,
    value: &OwnedValue,
    path: &[String],
    context: &mut CfxEmitContext<'_>,
    depth: u64,
) -> Result<()> {
    write_cfx_key(key, context.output)?;
    let mut value_path = path.to_vec();
    value_path.push(key.to_owned());
    let assertion_path = display_path(&value_path);
    if let Some(assertion) = context.assertions.get(&assertion_path) {
        if !known_assertion(assertion) {
            return Err(unsupported("unknown type assertion"));
        }
        if !assertion_accepts(assertion, value) {
            return Err(unsupported("type assertion does not accept value"));
        }
        context.used_assertions.insert(assertion_path);
        context.output.push(":")?;
        context.output.push(&assertion.to_ascii_lowercase())?;
    }
    context.output.push(" = ")?;
    write_cfx_value(value, context.limits, depth, context.output)
}

fn should_emit_block_array(
    path: &[String],
    key: &str,
    value: &OwnedValue,
    assertions: &std::collections::BTreeMap<String, String>,
) -> bool {
    let OwnedValue::Array(values) = value else {
        return false;
    };
    if values.is_empty()
        || values.iter().any(|value| !matches!(value, OwnedValue::Table(_)))
        || path.iter().any(|component| array_index_component(component).is_some())
    {
        return false;
    }
    let mut array_path = path.to_vec();
    array_path.push(key.to_owned());
    !assertions.contains_key(&display_path(&array_path))
}

fn emit_cfx_block_array(
    path: &[String],
    key: &str,
    value: &OwnedValue,
    context: &mut CfxEmitContext<'_>,
) -> Result<()> {
    let OwnedValue::Array(values) = value else {
        return Err(unsupported("array-section value is not an array"));
    };
    let mut array_path = path.to_vec();
    array_path.push(key.to_owned());
    let entry_depth = array_path.len() as u64 + 1;
    check_depth(context.limits, entry_depth)?;
    context
        .limits
        .check(LimitDimension::ArrayElements, 0, values.len() as u64, None)?;
    context.output.separator("\n\n")?;
    write_header(&array_path, true, context.output)?;
    for (index, value) in values.iter().enumerate() {
        if index != 0 {
            context.output.push("\n\n---")?;
        }
        let entry = match value {
            OwnedValue::Table(table) => table,
            _ => return Err(unsupported("array-section entry is not a table")),
        };
        let entry_path = append_index(&array_path, index);
        emit_cfx_table(entry, &entry_path, context, entry_depth)?;
    }
    Ok(())
}

fn write_header(path: &[String], array: bool, output: &mut BoundedOutput) -> Result<()> {
    output.push(if array { "[[" } else { "[" })?;
    for (index, key) in path
        .iter()
        .filter(|component| array_index_component(component).is_none())
        .enumerate()
    {
        if index != 0 {
            output.push(".")?;
        }
        write_cfx_key(key, output)?;
    }
    output.push(if array { "]]" } else { "]" })
}

fn is_array_entry_path(path: &[String]) -> bool {
    path.last().is_some_and(|component| array_index_component(component).is_some())
}

fn append_index(path: &[String], index: usize) -> Vec<String> {
    let mut output = path.to_vec();
    output.push(array_index_path_component(index));
    output
}

fn validate_conf_value(value: &str) -> Result<&str> {
    if value.chars().any(is_control)
        || value.as_bytes().first().copied().is_some_and(is_hspace)
        || value.as_bytes().last().copied().is_some_and(is_hspace)
    {
        return Err(unsupported("CONF string is not canonically representable"));
    }
    if value.as_bytes().first() == Some(&b'#')
        || value
            .as_bytes()
            .windows(2)
            .any(|window| is_hspace(window[0]) && window[1] == b'#')
    {
        return Err(unsupported("CONF string would create a comment"));
    }
    Ok(value)
}

fn ini_unquoted(value: &str) -> bool {
    !value
        .as_bytes()
        .first()
        .is_some_and(|byte| matches!(byte, b' ' | b'\t' | b'"' | b'#' | b';'))
        && !value.as_bytes().last().copied().is_some_and(is_hspace)
        && !value.chars().any(is_control)
        && !value
            .as_bytes()
            .windows(2)
            .any(|window| is_hspace(window[0]) && matches!(window[1], b'#' | b';'))
}

fn format_cfx_value(value: &OwnedValue) -> Result<String> {
    let limits = NormalizedLimits {
        input_bytes: u64::MAX,
        nesting_depth: DEFAULT_MAX_NESTING_DEPTH,
        total_values: u64::MAX,
        table_entries: u64::MAX,
        array_elements: u64::MAX,
        string_bytes: u64::MAX,
        key_bytes: u64::MAX,
        retained_comment_bytes: u64::MAX,
        output_bytes: u64::MAX,
    };
    let mut output = BoundedOutput::new(limits.output_bytes);
    write_cfx_value(value, &limits, 0, &mut output)?;
    Ok(output.text)
}

fn check_depth(limits: &NormalizedLimits, depth: u64) -> Result<()> {
    if depth > MAX_SAFE_RECURSION_DEPTH {
        return Err(Box::new(Error::new(
            ErrorKind::ResourceLimit,
            "nesting depth exceeds the safe recursion ceiling",
        )));
    }
    limits.check(LimitDimension::NestingDepth, depth, 0, None)
}

fn write_cfx_value(
    value: &OwnedValue,
    limits: &NormalizedLimits,
    depth: u64,
    output: &mut BoundedOutput,
) -> Result<()> {
    match value {
        OwnedValue::String(value) => {
            let style = if value.contains('\n') {
                QuoteStyle::CfxMultiline
            } else {
                QuoteStyle::CfxBasic
            };
            write_quoted(value, style, output)
        }
        OwnedValue::Integer(value) => output.push(&value.to_string()),
        OwnedValue::Float(value) => output.push(&format_float(*value)?),
        OwnedValue::Boolean(value) => output.push(if *value { "true" } else { "false" }),
        OwnedValue::Null => output.push("null"),
        OwnedValue::Array(values) => {
            let depth = depth + 1;
            check_depth(limits, depth)?;
            limits.check(LimitDimension::ArrayElements, 0, values.len() as u64, None)?;
            output.push("[")?;
            for (index, value) in values.iter().enumerate() {
                if index != 0 {
                    output.push(", ")?;
                }
                write_cfx_value(value, limits, depth, output)?;
            }
            output.push("]")
        }
        OwnedValue::Table(table) => {
            let depth = depth + 1;
            check_depth(limits, depth)?;
            if table.is_empty() {
                return output.push("{}");
            }
            output.push("{ ")?;
            for (index, (key, value)) in table.iter().enumerate() {
                if index != 0 {
                    output.push(", ")?;
                }
                write_cfx_key(key, output)?;
                output.push(" = ")?;
                write_cfx_value(value, limits, depth, output)?;
            }
            output.push(" }")
        }
    }
}

fn format_float(value: f64) -> Result<String> {
    if !value.is_finite() {
        return Err(unsupported("non-finite float cannot be encoded"));
    }
    if value == 0.0 {
        return Ok(if value.is_sign_negative() {
            "-0.0".to_owned()
        } else {
            "0.0".to_owned()
        });
    }
    let raw = format!("{:?}", value);
    let (negative, body) = raw
        .strip_prefix("-")
        .map_or((false, raw.as_str()), |body| (true, body));
    let (mantissa, exponent) =
        if let Some((mantissa, exponent)) = body.split_once('e').or_else(|| body.split_once('E')) {
            let exponent = exponent
                .parse::<i32>()
                .map_err(|_| unsupported("float exponent cannot be encoded"))?;
            (mantissa, exponent)
        } else {
            (body, 0_i32)
        };
    let (integer, fraction) = mantissa
        .split_once('.')
        .map_or((mantissa, ""), |parts| parts);
    let mut digits = format!("{integer}{fraction}");
    let mut scale = exponent - fraction.len() as i32;
    while digits.as_bytes().first() == Some(&b'0') {
        digits.remove(0);
    }
    while digits.len() > 1 && digits.as_bytes().last() == Some(&b'0') {
        digits.pop();
        scale += 1;
    }
    if digits.is_empty() {
        return Ok(if negative { "-0.0" } else { "0.0" }.to_owned());
    }
    let decimal_exponent = scale + digits.len() as i32 - 1;
    let mut output = if (-6..=20).contains(&decimal_exponent) {
        let decimal_position = decimal_exponent + 1;
        if decimal_position <= 0 {
            format!("0.{}{}", "0".repeat((-decimal_position) as usize), digits)
        } else if decimal_position as usize >= digits.len() {
            format!(
                "{}{}.0",
                digits,
                "0".repeat(decimal_position as usize - digits.len())
            )
        } else {
            let position = decimal_position as usize;
            format!("{}.{}", &digits[..position], &digits[position..])
        }
    } else {
        let exponent = decimal_exponent;
        if digits.len() == 1 {
            format!("{}e{exponent}", digits)
        } else {
            format!("{}.{}e{exponent}", &digits[..1], &digits[1..])
        }
    };
    if negative {
        output.insert(0, '-');
    }
    Ok(output)
}

#[derive(Clone, Copy, PartialEq, Eq)]
enum QuoteStyle {
    Ini,
    CfxBasic,
    CfxMultiline,
}

fn write_quoted(value: &str, style: QuoteStyle, output: &mut BoundedOutput) -> Result<()> {
    let delimiter = if style == QuoteStyle::CfxMultiline {
        "\"\"\""
    } else {
        "\""
    };
    output.push(delimiter)?;
    let mut bytes = [0; 4];
    for character in value.chars() {
        match character {
            '\\' => output.push("\\\\")?,
            '"' => output.push("\\\"")?,
            '\u{0008}' if style != QuoteStyle::Ini => output.push("\\b")?,
            '\u{000c}' if style != QuoteStyle::Ini => output.push("\\f")?,
            '\n' if style == QuoteStyle::CfxMultiline => output.push("\n")?,
            '\n' => output.push("\\n")?,
            '\r' => output.push("\\r")?,
            '\t' => output.push("\\t")?,
            character if is_control(character) => {
                output.push(&format!("\\u{:04X}", character as u32))?;
            }
            character => output.push(character.encode_utf8(&mut bytes))?,
        }
    }
    output.push(delimiter)
}

fn validate_line_key(key: &str) -> Result<&str> {
    let bytes = key.as_bytes();
    if bytes.is_empty()
        || !(bytes[0].is_ascii_alphabetic() || matches!(bytes[0], b'_' | b'-'))
        || !bytes[1..]
            .iter()
            .all(|byte| byte.is_ascii_alphanumeric() || matches!(byte, b'_' | b'-'))
    {
        return Err(unsupported(
            "key is not representable in a line-oriented language",
        ));
    }
    Ok(key)
}

fn is_control(character: char) -> bool {
    character <= '\u{001f}' || ('\u{007f}'..='\u{009f}').contains(&character)
}

fn is_hspace(byte: u8) -> bool {
    matches!(byte, b' ' | b'\t')
}

fn unsupported(message: impl Into<String>) -> Box<Error> {
    Box::new(Error::new(ErrorKind::UnsupportedRepresentation, message))
}

#[cfg(test)]
mod tests {
    use super::{format_cfx_value, position_at, validate_line_endings, validate_utf8};
    use crate::error::ErrorKind;
    use crate::OwnedValue;

    #[test]
    fn positions_count_scalars_and_ignore_bom_for_line_columns() {
        let source = [0xef, 0xbb, 0xbf, b'\xc3', b'\xa9', b'\r', b'\n', b'x'];
        assert_eq!(position_at(&source, 3), crate::Position::new(3, 1, 1));
        assert_eq!(position_at(&source, 8), crate::Position::new(8, 2, 2));
    }

    #[test]
    fn encoding_failures_have_stable_kinds_and_positions() {
        let invalid = validate_utf8(&[b'a', 0xff], Some("settings.cfx")).unwrap_err();
        assert_eq!(invalid.kind(), ErrorKind::InvalidUtf8);
        assert_eq!(invalid.position(), Some(crate::Position::new(1, 1, 2)));

        let bare_cr = validate_line_endings(b"a\rb", None).unwrap_err();
        assert_eq!(bare_cr.kind(), ErrorKind::UnexpectedToken);
        assert_eq!(bare_cr.position(), Some(crate::Position::new(1, 1, 2)));
    }

    #[test]
    fn cfx_string_encoding_preserves_multiline_line_feeds() {
        let multiline = OwnedValue::string("first\nsecond\t\u{0008}\u{000c}\r\u{0080}");
        assert_eq!(
            format_cfx_value(&multiline).unwrap(),
            "\"\"\"first\nsecond\\t\\b\\f\\r\\u0080\"\"\""
        );

        let basic = OwnedValue::string("first\tsecond");
        assert_eq!(format_cfx_value(&basic).unwrap(), "\"first\\tsecond\"");
    }
}
