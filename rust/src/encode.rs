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

        match std::str::from_utf8(&source[position..offset]) {
            Ok(text) => {
                if let Some(character) = text.chars().next() {
                    position += character.len_utf8();
                    column += 1;
                } else {
                    position += 1;
                    column += 1;
                }
            }
            Err(error) => {
                let valid = error.valid_up_to();
                if valid != 0 {
                    let text = &source[position..position + valid];
                    column += std::str::from_utf8(text)
                        .unwrap_or_default()
                        .chars()
                        .count();
                    position += valid;
                } else {
                    position += 1;
                    column += 1;
                }
            }
        }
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
        return Err(Box::new(Error::new(
            ErrorKind::ResourceLimit,
            format!("output-bytes limit of {} exceeded", limits.output_bytes),
        )));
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
        return Err(Box::new(Error::new(
            ErrorKind::ResourceLimit,
            format!("output-bytes limit of {} exceeded", limits.output_bytes),
        )));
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
    let output = match document.mode() {
        Mode::ModeConf => encode_line_document(document.root_owned(), Mode::ModeConf)?,
        Mode::ModeIni => encode_line_document(document.root_owned(), Mode::ModeIni)?,
        Mode::ModeCfx => encode_cfx_document(
            document.root_owned(),
            document.assertions(),
            document.open_tables(),
            document.explicit_tables(),
            limits,
        )?,
        Mode::ModeAuto => {
            return Err(Box::new(Error::new(
                ErrorKind::InvalidMode,
                "canonical encoding requires a concrete mode",
            )))
        }
    };
    if output.len() as u64 > limits.output_bytes {
        return Err(Box::new(Error::new(
            ErrorKind::ResourceLimit,
            format!("output-bytes limit of {} exceeded", limits.output_bytes),
        )));
    }
    Ok(output)
}

pub(crate) fn format_edit_value(mode: Mode, value: &OwnedValue) -> Result<String> {
    match mode {
        Mode::ModeConf => match value {
            OwnedValue::String(value) => format_conf_value(value),
            _ => Err(unsupported("CONF assignments require strings")),
        },
        Mode::ModeIni => match value {
            OwnedValue::String(value) => format_ini_value(value),
            _ => Err(unsupported("INI assignments require strings")),
        },
        Mode::ModeCfx => format_cfx_value(value),
        Mode::ModeAuto => Err(Box::new(Error::new(
            ErrorKind::InvalidMode,
            "editing requires a concrete mode",
        ))),
    }
}

pub(crate) fn format_ini_quoted(value: &str) -> String {
    format!("\"{}\"", escape_ini(value))
}

pub(crate) fn format_cfx_multiline_value(value: &str) -> String {
    format!("\"\"\"{}\"\"\"", escape_cfx_multiline(value))
}

pub(crate) fn format_cfx_key(key: &str) -> Result<String> {
    if !key.is_empty()
        && key.as_bytes()[0].is_ascii_alphabetic()
        && key
            .as_bytes()
            .iter()
            .all(|byte| byte.is_ascii_alphanumeric() || matches!(byte, b'_' | b'-'))
        || (!key.is_empty()
            && matches!(key.as_bytes()[0], b'_' | b'-')
            && key
                .as_bytes()
                .iter()
                .skip(1)
                .all(|byte| byte.is_ascii_alphanumeric() || matches!(byte, b'_' | b'-')))
    {
        if key != "---" {
            return Ok(key.to_owned());
        }
    }
    if key.is_empty()
        || key
            .chars()
            .any(|character| character == '\n' || character == '\r' || is_control(character))
    {
        return Err(unsupported("key cannot be represented as a CFX key"));
    }
    Ok(format!("\"{}\"", escape_cfx_basic(key)))
}

fn encode_line_document(root: &OwnedValue, mode: Mode) -> Result<Vec<u8>> {
    let table = match root {
        OwnedValue::Table(table) => table,
        _ => return Err(unsupported("document root must be a table")),
    };
    let mut blocks = Vec::<String>::new();
    let mut root_lines = Vec::new();
    let mut sections = Vec::<(&String, &Table)>::new();
    for (key, value) in table {
        match value {
            OwnedValue::Table(section) => sections.push((key, section)),
            _ => {
                let key = validate_line_key(key)?;
                let text = match mode {
                    Mode::ModeConf => match value {
                        OwnedValue::String(value) => format_conf_value(value)?,
                        _ => return Err(unsupported("CONF assignments require strings")),
                    },
                    Mode::ModeIni => match value {
                        OwnedValue::String(value) => format_ini_value(value)?,
                        _ => return Err(unsupported("INI assignments require strings")),
                    },
                    _ => return Err(unsupported("line-oriented mode is invalid")),
                };
                if text.is_empty() {
                    root_lines.push(format!("{key} ="));
                } else {
                    root_lines.push(format!("{key} = {text}"));
                }
            }
        }
    }
    root_lines.sort_by(|left, right| line_key(left).cmp(line_key(right)));
    if !root_lines.is_empty() {
        blocks.push(root_lines.join("\n"));
    }
    sections.sort_by(|left, right| left.0.as_bytes().cmp(right.0.as_bytes()));
    for (name, section) in sections {
        let mut lines = vec![format!("[{}]", validate_line_key(name)?)];
        for (key, value) in section {
            if matches!(value, OwnedValue::Table(_)) {
                return Err(unsupported(
                    "line-oriented languages do not support nested sections",
                ));
            }
            let key = validate_line_key(key)?;
            let text = match mode {
                Mode::ModeConf => match value {
                    OwnedValue::String(value) => format_conf_value(value)?,
                    _ => return Err(unsupported("CONF assignments require strings")),
                },
                Mode::ModeIni => match value {
                    OwnedValue::String(value) => format_ini_value(value)?,
                    _ => return Err(unsupported("INI assignments require strings")),
                },
                _ => return Err(unsupported("line-oriented mode is invalid")),
            };
            if text.is_empty() {
                lines.push(format!("{key} ="));
            } else {
                lines.push(format!("{key} = {text}"));
            }
        }
        blocks.push(lines.join("\n"));
    }
    if blocks.is_empty() {
        Ok(Vec::new())
    } else {
        Ok(format!("{}\n", blocks.join("\n\n")).into_bytes())
    }
}

fn encode_cfx_document(
    root: &OwnedValue,
    assertions: &std::collections::BTreeMap<String, String>,
    open_tables: &std::collections::BTreeSet<Vec<String>>,
    explicit_tables: &std::collections::BTreeSet<Vec<String>>,
    limits: &NormalizedLimits,
) -> Result<Vec<u8>> {
    let table = match root {
        OwnedValue::Table(table) => table,
        _ => return Err(unsupported("document root must be a table")),
    };
    let mut blocks = Vec::new();
    let mut used_assertions = std::collections::BTreeSet::new();
    {
        let mut context = CfxEmitContext {
            open_tables,
            explicit_tables,
            assertions,
            used_assertions: &mut used_assertions,
            blocks: &mut blocks,
            limits,
        };
        emit_cfx_table(table, &[], &mut context, 0)?;
    }
    if used_assertions.len() != assertions.len() {
        return Err(unsupported(
            "type assertion is not attached to an assignment",
        ));
    }
    if blocks.is_empty() {
        Ok(Vec::new())
    } else {
        Ok(format!("{}\n", blocks.join("\n\n")).into_bytes())
    }
}

struct CfxEmitContext<'a> {
    open_tables: &'a std::collections::BTreeSet<Vec<String>>,
    explicit_tables: &'a std::collections::BTreeSet<Vec<String>>,
    assertions: &'a std::collections::BTreeMap<String, String>,
    used_assertions: &'a mut std::collections::BTreeSet<String>,
    blocks: &'a mut Vec<String>,
    limits: &'a NormalizedLimits,
}

fn emit_cfx_table(
    table: &Table,
    path: &[String],
    context: &mut CfxEmitContext<'_>,
    depth: u64,
) -> Result<()> {
    if depth > MAX_SAFE_RECURSION_DEPTH {
        return Err(Box::new(Error::new(
            ErrorKind::ResourceLimit,
            "nesting depth exceeds the safe recursion ceiling",
        )));
    }
    context
        .limits
        .check(LimitDimension::NestingDepth, depth, 0, None)?;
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

    if !direct.is_empty() {
        let mut lines = Vec::new();
        for (key, value) in direct {
            lines.push(format_cfx_assignment(key, value, path, context, depth)?);
        }
        if path.is_empty() || is_array_entry_path(path) {
            context.blocks.push(lines.join("\n"));
        } else {
            let header = format_cfx_path(path)?;
            let mut block = vec![format!("[{header}]")];
            block.extend(lines);
            context.blocks.push(block.join("\n"));
        }
    } else if !path.is_empty()
        && !is_array_entry_path(path)
        && context.explicit_tables.contains(path)
        && children.is_empty()
        && block_arrays.is_empty()
    {
        let header = format_cfx_path(path)?;
        context.blocks.push(format!("[{header}]"));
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

fn emit_cfx_array_entry(
    table: &Table,
    path: &[String],
    context: &mut CfxEmitContext<'_>,
    depth: u64,
) -> Result<()> {
    context
        .limits
        .check(LimitDimension::NestingDepth, depth, 0, None)?;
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
    let mut direct_lines = Vec::new();
    for (key, value) in direct {
        direct_lines.push(format_cfx_assignment(key, value, path, context, depth)?);
    }
    if !direct_lines.is_empty() {
        context.blocks.push(direct_lines.join("\n"));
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

fn format_cfx_assignment(
    key: &str,
    value: &OwnedValue,
    path: &[String],
    context: &mut CfxEmitContext<'_>,
    depth: u64,
) -> Result<String> {
    let mut value_path = path.to_vec();
    value_path.push(key.to_owned());
    let mut lhs = format_cfx_key(key)?;
    let assertion_path = display_path(&value_path);
    if let Some(assertion) = context.assertions.get(&assertion_path) {
        if !known_assertion(assertion) {
            return Err(unsupported("unknown type assertion"));
        }
        if !assertion_accepts(assertion, value) {
            return Err(unsupported("type assertion does not accept value"));
        }
        context.used_assertions.insert(assertion_path);
        lhs.push(':');
        lhs.push_str(&assertion.to_ascii_lowercase());
    }
    Ok(format!(
        "{lhs} = {}",
        format_cfx_value_with_limits(value, context.limits, depth)?
    ))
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
    if values.is_empty() || values.iter().any(|value| !matches!(value, OwnedValue::Table(_))) {
        return Err(unsupported("array-section value is not an array of tables"));
    }
    let mut array_path = path.to_vec();
    array_path.push(key.to_owned());
    context
        .limits
        .check(LimitDimension::NestingDepth, array_path.len() as u64, 0, None)?;
    context
        .limits
        .check(LimitDimension::ArrayElements, 0, values.len() as u64, None)?;
    let header = format_cfx_path(&array_path)?;
    let mut output = format!("[[{header}]]\n");
    for (index, value) in values.iter().enumerate() {
        if index != 0 {
            output.push_str("\n---\n");
        }
        let entry = match value {
            OwnedValue::Table(table) => table,
            _ => return Err(unsupported("array-section entry is not a table")),
        };
        let entry_path = append_index(&array_path, index);
        let before = context.blocks.len();
        emit_cfx_array_entry(entry, &entry_path, context, entry_path.len() as u64)?;
        let entry_blocks = context.blocks.split_off(before);
        if !entry_blocks.is_empty() {
            if output.ends_with('\n')
                && entry_blocks
                    .first()
                    .is_some_and(|block| block.starts_with('['))
            {
                output.push('\n');
            }
            output.push_str(&entry_blocks.join("\n\n"));
            if !output.ends_with('\n') {
                output.push('\n');
            }
        }
    }
    context.blocks.push(output.trim_end_matches('\n').to_owned());
    Ok(())
}

fn format_cfx_path(path: &[String]) -> Result<String> {
    path.iter()
        .filter(|component| array_index_component(component).is_none())
        .map(|key| format_cfx_key(key))
        .collect::<Result<Vec<_>>>()
        .map(|parts| parts.join("."))
}

fn is_array_entry_path(path: &[String]) -> bool {
    path.last().is_some_and(|component| array_index_component(component).is_some())
}

fn append_index(path: &[String], index: usize) -> Vec<String> {
    let mut output = path.to_vec();
    output.push(array_index_path_component(index));
    output
}

fn format_conf_value(value: &str) -> Result<String> {
    if value.is_empty() {
        return Ok(String::new());
    }
    if value
        .chars()
        .any(|character| is_control(character) || character == '\n' || character == '\r')
        || value
            .as_bytes()
            .first()
            .is_some_and(|byte| matches!(byte, b' ' | b'\t'))
        || value
            .as_bytes()
            .last()
            .is_some_and(|byte| matches!(byte, b' ' | b'\t'))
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
    Ok(value.to_owned())
}

fn format_ini_value(value: &str) -> Result<String> {
    if value.is_empty() {
        return Ok(String::new());
    }
    let unquoted = !value
        .as_bytes()
        .first()
        .is_some_and(|byte| matches!(byte, b' ' | b'\t' | b'"' | b'#' | b';'))
        && !value
            .as_bytes()
            .last()
            .is_some_and(|byte| matches!(byte, b' ' | b'\t'))
        && !value.chars().any(is_control)
        && !value
            .as_bytes()
            .windows(2)
            .any(|window| is_hspace(window[0]) && matches!(window[1], b'#' | b';'));
    if unquoted {
        return Ok(value.to_owned());
    }
    Ok(format!("\"{}\"", escape_ini(value)))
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
    format_cfx_value_with_limits(value, &limits, 0)
}

fn format_cfx_value_with_limits(
    value: &OwnedValue,
    limits: &NormalizedLimits,
    depth: u64,
) -> Result<String> {
    if depth > MAX_SAFE_RECURSION_DEPTH {
        return Err(Box::new(Error::new(
            ErrorKind::ResourceLimit,
            "nesting depth exceeds the safe recursion ceiling",
        )));
    }
    limits.check(LimitDimension::NestingDepth, depth, 0, None)?;
    match value {
        OwnedValue::String(value) => {
            if value.contains('\n') {
                Ok(format!("\"\"\"{}\"\"\"", escape_cfx_multiline(value)))
            } else {
                Ok(format!("\"{}\"", escape_cfx_basic(value)))
            }
        }
        OwnedValue::Integer(value) => Ok(value.to_string()),
        OwnedValue::Float(value) => format_float(*value),
        OwnedValue::Boolean(value) => Ok(value.to_string()),
        OwnedValue::Null => Ok("null".to_owned()),
        OwnedValue::Array(values) => values
            .iter()
            .map(|value| format_cfx_value_with_limits(value, limits, depth.saturating_add(1)))
            .collect::<Result<Vec<_>>>()
            .map(|values| format!("[{}]", values.join(", "))),
        OwnedValue::Table(table) => {
            if table.is_empty() {
                return Ok("{}".to_owned());
            }
            let mut parts = Vec::new();
            for (key, value) in table {
                parts.push(format!(
                    "{} = {}",
                    format_cfx_key(key)?,
                    format_cfx_value_with_limits(value, limits, depth.saturating_add(1))?
                ));
            }
            Ok(format!("{{ {} }}", parts.join(", ")))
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

fn escape_ini(value: &str) -> String {
    let mut output = String::new();
    for character in value.chars() {
        match character {
            '\\' => output.push_str("\\\\"),
            '"' => output.push_str("\\\""),
            '\n' => output.push_str("\\n"),
            '\r' => output.push_str("\\r"),
            '\t' => output.push_str("\\t"),
            character if is_control(character) => {
                output.push_str(&format!("\\u{:04X}", character as u32));
            }
            character => output.push(character),
        }
    }
    output
}

fn escape_cfx_basic(value: &str) -> String {
    let mut output = String::new();
    for character in value.chars() {
        match character {
            '\\' => output.push_str("\\\\"),
            '"' => output.push_str("\\\""),
            '\u{0008}' => output.push_str("\\b"),
            '\u{000c}' => output.push_str("\\f"),
            '\n' => output.push_str("\\n"),
            '\r' => output.push_str("\\r"),
            '\t' => output.push_str("\\t"),
            character if is_control(character) => {
                output.push_str(&format!("\\u{:04X}", character as u32));
            }
            character => output.push(character),
        }
    }
    output
}

fn escape_cfx_multiline(value: &str) -> String {
    let mut output = String::new();
    for character in value.chars() {
        match character {
            '\\' => output.push_str("\\\\"),
            '"' => output.push_str("\\\""),
            '\u{0008}' => output.push_str("\\b"),
            '\u{000c}' => output.push_str("\\f"),
            '\n' => output.push('\n'),
            '\r' => output.push_str("\\r"),
            '\t' => output.push_str("\\t"),
            character if is_control(character) => {
                output.push_str(&format!("\\u{:04X}", character as u32));
            }
            character => output.push(character),
        }
    }
    output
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

fn line_key(line: &str) -> &str {
    line.split_once(" =").map_or(line, |(key, _)| key)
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
