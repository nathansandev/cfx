use crate::limits::Options;
use crate::mode::Mode;
use crate::value::{
    owned_value_equal, ConversionResult, FromValue, OwnedValue, Table, TableView, Value,
};
use std::collections::{BTreeMap, BTreeSet};

#[derive(Clone, Copy, Debug, Eq, PartialEq)]
pub(crate) enum StatementKind {
    Assignment,
    Section,
    ArraySection,
    ArraySeparator,
}

#[derive(Clone, Debug)]
pub(crate) struct Statement {
    pub kind: StatementKind,
    pub path: Vec<String>,
    pub source_start: usize,
    pub full_end: usize,
    pub value_start: Option<usize>,
    pub value_end: Option<usize>,
    pub assertion_span: Option<(usize, usize)>,
    pub assertion_insert: usize,
}

pub(crate) struct ParsedConfig {
    pub(crate) mode: Mode,
    pub(crate) filename: Option<String>,
    pub(crate) source: Option<Vec<u8>>,
    pub(crate) root: Table,
    pub(crate) assertions: BTreeMap<String, String>,
    pub(crate) statements: Vec<Statement>,
    pub(crate) open_tables: BTreeSet<Vec<String>>,
    pub(crate) explicit_tables: BTreeSet<Vec<String>>,
    pub(crate) options: Options,
}

#[derive(Clone, Copy, Debug)]
pub(crate) struct SourceEdit {
    pub(crate) start: usize,
    pub(crate) end: usize,
    pub(crate) replacement_len: usize,
}

#[derive(Clone, Debug)]
pub struct Config {
    root: OwnedValue,
    mode: Mode,
    filename: Option<String>,
    assertions: BTreeMap<String, String>,
    source: Option<Vec<u8>>,
    statements: Vec<Statement>,
    open_tables: BTreeSet<Vec<String>>,
    explicit_tables: BTreeSet<Vec<String>>,
    options: Options,
    revision: u64,
    edits: Vec<SourceEdit>,
}

impl Default for Config {
    fn default() -> Self {
        Self::empty()
    }
}

impl Config {
    pub fn new(root: Table) -> Self {
        Self::with_mode(Mode::ModeAuto, root)
    }

    pub fn empty() -> Self {
        Self::new(Table::new())
    }

    pub fn with_mode(mode: Mode, root: Table) -> Self {
        Self {
            root: OwnedValue::Table(root),
            mode,
            filename: None,
            assertions: BTreeMap::new(),
            source: None,
            statements: Vec::new(),
            open_tables: BTreeSet::new(),
            explicit_tables: BTreeSet::new(),
            options: Options {
                mode,
                ..Options::default()
            },
            revision: 0,
            edits: Vec::new(),
        }
    }

    pub fn with_metadata(
        mode: Mode,
        filename: Option<String>,
        root: Table,
        assertions: BTreeMap<String, String>,
    ) -> Self {
        Self {
            root: OwnedValue::Table(root),
            mode,
            filename,
            assertions,
            source: None,
            statements: Vec::new(),
            open_tables: BTreeSet::new(),
            explicit_tables: BTreeSet::new(),
            options: Options {
                mode,
                ..Options::default()
            },
            revision: 0,
            edits: Vec::new(),
        }
    }

    pub(crate) fn from_parsed(parsed: ParsedConfig) -> Self {
        let ParsedConfig {
            mode,
            filename,
            source,
            root,
            assertions,
            statements,
            open_tables,
            explicit_tables,
            options,
        } = parsed;
        Self {
            root: OwnedValue::Table(root),
            mode,
            filename,
            assertions,
            source,
            statements,
            open_tables,
            explicit_tables,
            options,
            revision: 0,
            edits: Vec::new(),
        }
    }

    pub fn mode(&self) -> Mode {
        self.mode
    }

    pub fn filename(&self) -> Option<&str> {
        self.filename.as_deref()
    }

    pub fn root(&self) -> Value<'_> {
        self.root.as_value()
    }

    pub fn root_table(&self) -> TableView<'_> {
        match self.root.as_value().as_table() {
            Some(table) => table,
            None => TableView::empty(),
        }
    }

    pub fn lookup_path<S: AsRef<str>>(&self, path: &[S]) -> Option<Value<'_>> {
        let components = normalize_path_for_lookup(&self.root, path)?;
        let mut current = self.root();
        for component in components {
            current = match current.as_table() {
                Some(table) => table.get(&component)?,
                None => current.as_array()?.get(array_index_component(&component)?)?,
            };
        }
        Some(current)
    }

    pub fn lookup(&self, dotted_path: &str) -> Option<Value<'_>> {
        if dotted_path.is_empty() {
            return Some(self.root());
        }
        let components = parse_path_text(dotted_path)?;
        self.lookup_path(&components)
    }

    pub fn get(&self, dotted_path: &str) -> Option<Value<'_>> {
        self.lookup(dotted_path)
    }

    pub fn get_path<S: AsRef<str>>(&self, path: &[S]) -> Option<Value<'_>> {
        self.lookup_path(path)
    }

    pub fn lookup_typed<'doc, T>(&'doc self, dotted_path: &str) -> ConversionResult<T>
    where
        T: FromValue<'doc>,
    {
        self.lookup(dotted_path)
            .ok_or_else(|| {
                crate::value::ConversionError::new(
                    crate::value::ConversionErrorKind::MissingPath,
                    "value",
                    crate::value::ValueKind::Null,
                )
            })?
            .convert()
    }

    pub fn root_typed<'doc, T>(&'doc self) -> ConversionResult<T>
    where
        T: FromValue<'doc>,
    {
        self.root().convert()
    }

    pub fn lookup_path_typed<'doc, T, S>(&'doc self, path: &[S]) -> ConversionResult<T>
    where
        T: FromValue<'doc>,
        S: AsRef<str>,
    {
        self.lookup_path(path)
            .ok_or_else(|| {
                crate::value::ConversionError::new(
                    crate::value::ConversionErrorKind::MissingPath,
                    "value",
                    crate::value::ValueKind::Null,
                )
            })?
            .convert()
    }

    pub fn revision(&self) -> u64 {
        self.revision
    }

    pub fn into_root(self) -> Table {
        match self.root {
            OwnedValue::Table(root) => root,
            _ => Table::new(),
        }
    }

    pub fn assertions(&self) -> &BTreeMap<String, String> {
        &self.assertions
    }

    pub fn assertion(&self, path: &str) -> Option<&str> {
        if let Some(assertion) = self.assertions.get(path) {
            return Some(assertion);
        }
        let components = parse_path_text(path)?;
        let normalized = normalize_path_for_lookup(&self.root, &components)?;
        self.assertions
            .get(&display_path(&normalized))
            .map(String::as_str)
    }

    pub fn set_assertion(&mut self, path: impl Into<String>, assertion: impl Into<String>) {
        self.assertions
            .insert(path.into(), assertion.into().to_ascii_lowercase());
    }

    pub fn semantic_equal(&self, other: &Self) -> bool {
        owned_value_equal(&self.root, &other.root) && self.assertions == other.assertions
    }

    pub fn source(&self) -> Option<&[u8]> {
        self.source.as_deref()
    }

    pub fn render(&self) -> crate::error::Result<Vec<u8>> {
        let output = match &self.source {
            Some(source) => source.clone(),
            None => crate::encode::encode(self)?,
        };
        let limits = self.options.normalize_limits()?;
        if output.len() as u64 > limits.output_bytes {
            return Err(Box::new(crate::error::Error::new(
                crate::error::ErrorKind::ResourceLimit,
                format!("output-bytes limit of {} exceeded", limits.output_bytes),
            )));
        }
        Ok(output)
    }

    pub fn encode(&self) -> crate::error::Result<Vec<u8>> {
        crate::encode::encode(self)
    }

    pub(crate) fn root_owned(&self) -> &OwnedValue {
        &self.root
    }

    pub(crate) fn open_tables(&self) -> &BTreeSet<Vec<String>> {
        &self.open_tables
    }

    pub(crate) fn explicit_tables(&self) -> &BTreeSet<Vec<String>> {
        &self.explicit_tables
    }

    pub(crate) fn options(&self) -> &Options {
        &self.options
    }

    pub(crate) fn take_edits(&mut self) -> Vec<SourceEdit> {
        std::mem::take(&mut self.edits)
    }

    pub(crate) fn statements(&self) -> &[Statement] {
        &self.statements
    }

    pub fn replace_scalar_path(
        &mut self,
        path: &[String],
        value: OwnedValue,
    ) -> crate::error::Result<()> {
        let path = normalize_path_for_edit(&self.root, path);
        if path.is_empty() || !is_scalar(&value) {
            return Err(invalid_edit(
                "replace scalar requires a non-empty scalar path and value",
            ));
        }
        let statement = self.assignment_statement(&path)?;
        let current = lookup_owned(&self.root, &path)
            .filter(|current| is_scalar(current))
            .ok_or_else(|| invalid_edit("replace scalar requires an existing scalar value"))?;
        if owned_value_equal(current, &value) {
            return Ok(());
        }
        let (start, end) = statement_value_span(statement)?;
        let source = self
            .source
            .as_deref()
            .ok_or_else(|| invalid_edit("document has no source"))?;
        let replacement = format_edit_replacement(self.mode, &value, &source[start..end])
            .map_err(edit_format_error)?;
        self.apply_value_replacement(start, end, replacement)
    }

    pub fn insert_assignment_path(
        &mut self,
        path: &[String],
        value: OwnedValue,
    ) -> crate::error::Result<()> {
        let path = normalize_path_for_edit(&self.root, path);
        if path.is_empty() {
            return Err(invalid_edit("assignment path must not be empty"));
        }
        if lookup_owned(&self.root, &path).is_some() {
            return Err(invalid_edit("assignment path already exists"));
        }
        let mode = self.mode;
        if matches!(mode, Mode::ModeConf | Mode::ModeIni) && path.len() > 2 {
            return Err(invalid_edit(
                "line-oriented languages support only root and one-level section paths",
            ));
        }
        let parent = path[..path.len() - 1].to_vec();
        if matches!(mode, Mode::ModeConf | Mode::ModeIni)
            && path.len() == 2
            && !self
                .statements
                .iter()
                .any(|statement| is_section_kind(statement.kind) && statement.path == parent)
        {
            return Err(invalid_edit("target section does not exist"));
        }
        let source = self
            .source
            .as_deref()
            .ok_or_else(|| invalid_edit("document has no source"))?;
        let section = if mode == Mode::ModeCfx {
            (1..path.len())
                .rev()
                .find_map(|length| {
                    let candidate = path[..length].to_vec();
                    self.statements
                        .iter()
                        .rfind(|statement| {
                            is_section_kind(statement.kind) && statement.path == candidate
                        })
                        .cloned()
                        .map(|statement| (candidate, statement))
                })
        } else {
            self.statements
                .iter()
                .rfind(|statement| {
                    is_section_kind(statement.kind) && statement.path == parent
                })
                .cloned()
                .map(|statement| (parent.clone(), statement))
        };
        let newline = source_newline(source);
        let mut text = String::new();
        let prefix_len = section
            .as_ref()
            .map_or(0, |(section_path, _)| section_path.len());
        let lhs = if mode == Mode::ModeCfx {
            path[prefix_len..]
                .iter()
                .map(|part| crate::encode::format_cfx_key(part))
                .collect::<crate::error::Result<Vec<_>>>()
                .map_err(edit_format_error)?
                .join(".")
        } else {
            validate_line_edit_key(
                path.last()
                    .ok_or_else(|| invalid_edit("assignment path must not be empty"))?,
            )?
            .to_owned()
        };
        let value_text =
            crate::encode::format_edit_value(mode, &value).map_err(edit_format_error)?;
        let assignment = if value_text.is_empty() {
            format!("{lhs} =")
        } else {
            format!("{lhs} = {value_text}")
        };
        let insert_at = if let Some((_, section)) = &section {
            let next_section = self
                .statements
                .iter()
                .filter(|candidate| {
                    is_section_kind(candidate.kind) && candidate.source_start > section.source_start
                })
                .map(|candidate| candidate.source_start)
                .next();
            next_section.unwrap_or(source.len())
        } else {
            self.statements
                .iter()
                .filter(|candidate| is_section_kind(candidate.kind))
                .map(|candidate| candidate.source_start)
                .next()
                .unwrap_or(source.len())
        };
        let indent = section
            .as_ref()
            .and_then(|(section_path, section)| {
                self.statements
                    .iter()
                    .find(|candidate| {
                        candidate.kind == StatementKind::Assignment
                            && candidate.path.len() == section_path.len() + 1
                            && is_path_prefix(section_path, &candidate.path)
                            && candidate.source_start >= section.full_end
                    })
                    .map(|candidate| leading_hspace(source, candidate.source_start))
            })
            .unwrap_or_default();
        text.push_str(&indent);
        text.push_str(&assignment);
        text.push_str(newline);
        if insert_at == source.len()
            && !source.is_empty()
            && source
                .last()
                .is_some_and(|byte| *byte != b'\n' && *byte != b'\r')
            && !(source.len() == crate::encode::UTF8_BOM.len()
                && source.starts_with(&crate::encode::UTF8_BOM))
        {
            text.insert_str(0, newline);
        }
        self.apply_source_replacement(insert_at, insert_at, text.into_bytes())
    }

    pub fn remove_assignment_path(&mut self, path: &[String]) -> crate::error::Result<()> {
        let path = normalize_path_for_edit(&self.root, path);
        let statement = self.assignment_statement(&path)?.clone();
        self.remove_statement(&statement)
    }

    pub fn create_section_path(&mut self, path: &[String]) -> crate::error::Result<()> {
        let path = normalize_path_for_edit(&self.root, path);
        if path.is_empty() {
            return Err(invalid_edit("table path must not be empty"));
        }
        if let Some(OwnedValue::Table(_)) = lookup_owned(&self.root, &path) {
            if self.open_tables.contains(&path) {
                return Ok(());
            }
            return Err(invalid_edit("table path already exists"));
        }
        if lookup_owned(&self.root, &path).is_some() {
            return Err(invalid_edit("table path already exists"));
        }
        let newline = source_newline(self.source.as_deref().unwrap_or_default());
        let header = if self.mode == Mode::ModeCfx {
            let parts = path
                .iter()
                .map(|part| crate::encode::format_cfx_key(part))
                .collect::<crate::error::Result<Vec<_>>>()
                .map_err(edit_format_error)?;
            format!("[{}]{}", parts.join("."), newline)
        } else {
            if path.len() != 1 {
                return Err(invalid_edit(
                    "line-oriented languages have one-level sections",
                ));
            }
            format!(
                "[{}]{}",
                validate_line_edit_key(
                    path.first()
                        .ok_or_else(|| invalid_edit("table path must not be empty"))?,
                )?,
                newline
            )
        };
        let mut insertion = Vec::new();
        if let Some(source) = &self.source {
            if !source.is_empty()
                && !source.ends_with(newline.as_bytes())
                && source.as_slice() != crate::encode::UTF8_BOM.as_slice()
            {
                insertion.extend_from_slice(newline.as_bytes());
            }
        }
        insertion.extend_from_slice(header.as_bytes());
        let end = self.source.as_ref().map_or(0, Vec::len);
        self.apply_source_replacement(end, end, insertion)
    }

    pub fn remove_section_path(&mut self, path: &[String]) -> crate::error::Result<()> {
        let path = normalize_path_for_edit(&self.root, path);
        if path.is_empty() {
            return Err(invalid_edit("table path must not be empty"));
        }
        let direct_table = matches!(lookup_owned(&self.root, &path), Some(OwnedValue::Table(_)));
        let statements = self
            .statements
            .iter()
            .filter(|statement| {
                is_path_prefix(&path, &statement.path)
                    && (is_section_kind(statement.kind)
                        || statement.path.len() > path.len()
                        || (direct_table && statement.path == path))
            })
            .cloned()
            .collect::<Vec<_>>();
        if statements.is_empty() {
            return Err(invalid_edit("table path was not found"));
        }
        let ranges = statements
            .into_iter()
            .map(|statement| (statement.source_start, statement.full_end))
            .collect();
        self.remove_ranges(ranges)
    }

    pub fn append_array_element_path(
        &mut self,
        path: &[String],
        value: OwnedValue,
    ) -> crate::error::Result<()> {
        let path = normalize_path_for_edit(&self.root, path);
        if self.mode != Mode::ModeCfx {
            return Err(invalid_edit("array edits are only available in CFX"));
        }
        if !is_representable_cfx_value(&value, 0, self.options.normalize_limits()?.nesting_depth) {
            return Err(invalid_edit("array element is not representable"));
        }
        lookup_owned(&self.root, &path)
            .and_then(OwnedValue::as_array)
            .ok_or_else(|| invalid_edit("append-array requires an array path"))?;
        let statement = self.assignment_statement(&path)?.clone();
        let (start, end) = statement_value_span(&statement)?;
        let source = self
            .source
            .as_deref()
            .ok_or_else(|| invalid_edit("document has no source"))?;
        let (open, close) = array_bounds(source, start, end)?;
        let elements = array_element_ranges(source, open, close)?;
        let value_text =
            crate::encode::format_edit_value(self.mode, &value).map_err(edit_format_error)?;
        let multiline = source[open..close].contains(&b'\n');
        let newline = source_newline(source);
        let trailing_comma = array_has_trailing_comma(source, open, close);
        let insertion = if elements.is_empty() {
            if multiline {
                format!(
                    "{}{}{}",
                    array_indent(source, open, close),
                    value_text,
                    newline
                )
            } else {
                value_text
            }
        } else if trailing_comma {
            if multiline {
                format!(
                    "{}{},{}",
                    array_indent(source, open, close),
                    value_text,
                    newline
                )
            } else {
                format!(" {value_text},")
            }
        } else if multiline {
            format!(
                ",{}{}{}",
                newline,
                array_indent(source, open, close),
                value_text
            )
        } else {
            format!(", {value_text}")
        };
        let insertion_at = if elements.is_empty() || trailing_comma {
            close
        } else {
            elements
                .last()
                .map_or(close, |(_, element_end)| *element_end)
        };
        self.apply_source_replacement(insertion_at, insertion_at, insertion.into_bytes())
    }

    pub fn remove_array_element_path(
        &mut self,
        path: &[String],
        index: usize,
    ) -> crate::error::Result<()> {
        let path = normalize_path_for_edit(&self.root, path);
        if self.mode != Mode::ModeCfx {
            return Err(invalid_edit("array edits are only available in CFX"));
        }
        let current = lookup_owned(&self.root, &path)
            .and_then(OwnedValue::as_array)
            .ok_or_else(|| invalid_edit("remove-array-element requires an array path"))?;
        if index >= current.len() {
            return Err(invalid_edit("array index is out of range"));
        }
        let statement = self.assignment_statement(&path)?.clone();
        let (start, end) = statement_value_span(&statement)?;
        let source = self
            .source
            .as_deref()
            .ok_or_else(|| invalid_edit("document has no source"))?;
        let (open, close) = array_bounds(source, start, end)?;
        let elements = array_element_ranges(source, open, close)?;
        if elements.len() != current.len() {
            return Err(invalid_edit(
                "array element boundaries are not representable",
            ));
        }
        let (element_start, element_end) = elements[index];
        let (remove_start, remove_end) = if elements.len() == 1 {
            (element_start, element_end)
        } else if index + 1 < elements.len() {
            (element_start, elements[index + 1].0)
        } else {
            (elements[index - 1].1, element_end)
        };
        self.apply_source_replacement(remove_start, remove_end, Vec::new())
    }

    pub fn append_array_table_entry_path(
        &mut self,
        path: &[String],
        value: OwnedValue,
    ) -> crate::error::Result<()> {
        if self.mode != Mode::ModeCfx {
            return Err(invalid_edit("array entries are only available in CFX"));
        }
        let path = normalize_path_for_edit(&self.root, path);
        if path.is_empty() || !matches!(value, OwnedValue::Table(_)) {
            return Err(invalid_edit("array entry requires a non-empty array path and table value"));
        }
        if !is_representable_cfx_value(&value, 0, self.options.normalize_limits()?.nesting_depth) {
            return Err(invalid_edit("array entry is not representable"));
        }
        let array = lookup_owned(&self.root, &path)
            .and_then(OwnedValue::as_array)
            .ok_or_else(|| invalid_edit("append-array-entry requires an array path"))?;
        if array.iter().any(|entry| !matches!(entry, OwnedValue::Table(_))) {
            return Err(invalid_edit("array path does not identify an array of tables"));
        }
        if self.array_entry_statements(&path, None).is_empty() {
            return Err(invalid_edit("array section path was not found"));
        }
        let source = self
            .source
            .as_deref()
            .ok_or_else(|| invalid_edit("document has no source"))?;
        let matching = self.array_entry_statements(&path, None);
        let mut insertion_at = matching
            .iter()
            .map(|statement| statement.full_end)
            .max()
            .unwrap_or(source.len());
        for statement in &self.statements {
            if statement.source_start <= insertion_at
                || self.statement_matches_array(&path, None, statement)
            {
                continue;
            }
            insertion_at = statement.source_start;
            break;
        }
        let newline = source_newline(source);
        let entry = match value {
            OwnedValue::Table(table) => table,
            _ => unreachable!(),
        };
        let mut text = String::from("---");
        text.push_str(newline);
        for (key, child) in &entry {
            let key = crate::encode::format_cfx_key(key).map_err(edit_format_error)?;
            let value = crate::encode::format_edit_value(Mode::ModeCfx, child)
                .map_err(edit_format_error)?;
            text.push_str(&key);
            text.push_str(" = ");
            text.push_str(&value);
            text.push_str(newline);
        }
        if insertion_at > 0
            && !source[..insertion_at].ends_with(newline.as_bytes())
            && !source[..insertion_at].ends_with(crate::encode::UTF8_BOM.as_slice())
        {
            text.insert_str(0, newline);
        }
        self.apply_source_replacement(insertion_at, insertion_at, text.into_bytes())
    }

    pub fn remove_array_table_entry_path(
        &mut self,
        path: &[String],
        index: usize,
    ) -> crate::error::Result<()> {
        if self.mode != Mode::ModeCfx {
            return Err(invalid_edit("array entries are only available in CFX"));
        }
        let path = normalize_path_for_edit(&self.root, path);
        if path.is_empty() {
            return Err(invalid_edit("array entry path must not be empty"));
        }
        let array = lookup_owned(&self.root, &path)
            .and_then(OwnedValue::as_array)
            .ok_or_else(|| invalid_edit("remove-array-entry requires an array path"))?;
        if index >= array.len() || array.iter().any(|entry| !matches!(entry, OwnedValue::Table(_))) {
            return Err(invalid_edit("array entry index is out of range"));
        }
        let matching = self.array_entry_statements(&path, Some(index));
        if matching.is_empty() {
            return Err(invalid_edit("array entry was not declared as an array section"));
        }
        let next_declaration = self
            .statements
            .iter()
            .find(|statement| self.is_array_entry_declaration(&path, index + 1, statement));
        let retain_header = index == 0
            && next_declaration.is_some_and(|statement| {
                statement.kind == StatementKind::ArraySeparator
            });
        let retained_header = matching.iter().find_map(|statement| {
            (retain_header
                && statement.kind == StatementKind::ArraySection
                && statement.path.len() == path.len() + 1
                && statement.path[..path.len()] == path[..]
                && array_index_component(&statement.path[path.len()]) == Some(index))
            .then_some((statement.source_start, statement.full_end))
        });
        let mut ranges = Vec::new();
        for statement in matching {
            if retained_header == Some((statement.source_start, statement.full_end)) {
                continue;
            }
            ranges.push((statement.source_start, statement.full_end));
        }
        if retain_header {
            if let Some(separator) = next_declaration {
                ranges.push((separator.source_start, separator.full_end));
            }
        }
        self.remove_ranges(ranges)
    }

    pub fn set_assertion_path(
        &mut self,
        path: &[String],
        assertion: &str,
    ) -> crate::error::Result<()> {
        if assertion.is_empty() {
            return Err(invalid_edit("assertion name must not be empty"));
        }
        if self.mode != Mode::ModeCfx || !known_assertion(assertion) {
            return Err(invalid_edit("unknown or inapplicable type assertion"));
        }
        let path = normalize_path_for_edit(&self.root, path);
        let statement = self.assignment_statement(&path)?.clone();
        let value = lookup_owned(&self.root, &path)
            .ok_or_else(|| invalid_edit("assignment path was not found"))?;
        if !assertion_accepts(assertion, value) {
            return Err(invalid_edit("type assertion does not accept value"));
        }
        let replacement = format!(": {assertion}");
        let (start, end) = statement
            .assertion_span
            .unwrap_or((statement.assertion_insert, statement.assertion_insert));
        self.apply_source_replacement(start, end, replacement.into_bytes())
    }

    pub fn remove_assertion_path(&mut self, path: &[String]) -> crate::error::Result<()> {
        let path = normalize_path_for_edit(&self.root, path);
        let statement = self.assignment_statement(&path)?.clone();
        let (start, end) = statement
            .assertion_span
            .ok_or_else(|| invalid_edit("assertion was not found"))?;
        self.apply_source_replacement(start, end, Vec::new())
    }

    fn apply_value_replacement(
        &mut self,
        start: usize,
        end: usize,
        replacement: String,
    ) -> crate::error::Result<()> {
        let mut bytes = replacement.into_bytes();
        if start == end
            && matches!(self.mode, Mode::ModeConf | Mode::ModeIni)
            && start > 0
            && self
                .source
                .as_ref()
                .is_some_and(|source| source[start - 1] == b'=')
        {
            bytes.insert(0, b' ');
        }
        self.apply_source_replacement(start, end, bytes)
    }

    fn assignment_statement(&self, path: &[String]) -> crate::error::Result<&Statement> {
        self.statements
            .iter()
            .find(|statement| statement.kind == StatementKind::Assignment && statement.path == path)
            .ok_or_else(|| invalid_edit("assignment path was not found"))
    }

    fn array_entry_statements(
        &self,
        base: &[String],
        index: Option<usize>,
    ) -> Vec<&Statement> {
        self.statements
            .iter()
            .filter(|statement| self.statement_matches_array(base, index, statement))
            .collect()
    }

    fn statement_matches_array(
        &self,
        base: &[String],
        index: Option<usize>,
        statement: &Statement,
    ) -> bool {
        if statement.path.len() <= base.len()
            || statement.path[..base.len()] != base[..]
            || !matches!(
                statement.kind,
                StatementKind::Assignment
                    | StatementKind::Section
                    | StatementKind::ArraySection
                    | StatementKind::ArraySeparator
            )
        {
            return false;
        }
        let Some(entry_index) = array_index_component(&statement.path[base.len()]) else {
            return false;
        };
        index.is_none_or(|expected| expected == entry_index)
    }

    fn is_array_entry_declaration(
        &self,
        base: &[String],
        index: usize,
        statement: &Statement,
    ) -> bool {
        matches!(
            statement.kind,
            StatementKind::ArraySection | StatementKind::ArraySeparator
        ) && statement.path.len() == base.len() + 1
            && statement.path[..base.len()] == base[..]
            && array_index_component(&statement.path[base.len()]) == Some(index)
    }

    fn remove_statement(&mut self, statement: &Statement) -> crate::error::Result<()> {
        self.apply_source_replacement(statement.source_start, statement.full_end, Vec::new())
    }

    fn remove_ranges(&mut self, mut ranges: Vec<(usize, usize)>) -> crate::error::Result<()> {
        ranges.sort_unstable();
        let mut source = self
            .source
            .clone()
            .ok_or_else(|| invalid_edit("document has no source"))?;
        for &(start, end) in ranges.iter().rev() {
            source.drain(start..end);
        }
        let edits = ranges
            .into_iter()
            .map(|(start, end)| SourceEdit {
                start,
                end,
                replacement_len: 0,
            })
            .collect();
        self.replace_source(source, edits)
    }

    fn apply_source_replacement(
        &mut self,
        start: usize,
        end: usize,
        replacement: Vec<u8>,
    ) -> crate::error::Result<()> {
        let mut source = self
            .source
            .clone()
            .ok_or_else(|| invalid_edit("document has no source"))?;
        if start > end || end > source.len() {
            return Err(invalid_edit("source edit range is invalid"));
        }
        let replacement_len = replacement.len();
        source.splice(start..end, replacement);
        self.replace_source(
            source,
            vec![SourceEdit {
                start,
                end,
                replacement_len,
            }],
        )
    }

    fn replace_source(
        &mut self,
        source: Vec<u8>,
        edits: Vec<SourceEdit>,
    ) -> crate::error::Result<()> {
        if self.source.as_deref() == Some(source.as_slice()) {
            return Ok(());
        }
        let mut parsed = crate::parser::parse_with_retention(
            &source,
            self.mode,
            self.filename.as_deref(),
            &self.options,
            true,
        )
        .map_err(edit_parse_error)?;
        parsed.render().map_err(edit_parse_error)?;
        parsed.revision = self.revision.saturating_add(1);
        parsed.edits = edits;
        *self = parsed;
        Ok(())
    }
}

pub(crate) fn is_section_kind(kind: StatementKind) -> bool {
    matches!(
        kind,
        StatementKind::Section | StatementKind::ArraySection | StatementKind::ArraySeparator
    )
}

pub(crate) fn array_index_path_component(index: usize) -> String {
    format!("\0{index}")
}

pub(crate) fn array_index_component(component: &str) -> Option<usize> {
    let value = component.strip_prefix('\0')?;
    if value.is_empty() || (value.len() > 1 && value.starts_with('0')) {
        return None;
    }
    if !value.bytes().all(|byte| byte.is_ascii_digit()) {
        return None;
    }
    value.parse().ok()
}

fn public_index_component(component: &str) -> Option<usize> {
    if let Some(index) = array_index_component(component) {
        return Some(index);
    }
    if component.is_empty()
        || (component.len() > 1 && component.starts_with('0'))
        || !component.bytes().all(|byte| byte.is_ascii_digit())
    {
        return None;
    }
    component.parse().ok()
}

pub(crate) fn parse_path_text(path: &str) -> Option<Vec<String>> {
    if path.is_empty() {
        return Some(Vec::new());
    }
    let bytes = path.as_bytes();
    let mut parts = Vec::new();
    let mut offset = 0;
    while offset < bytes.len() {
        let start = offset;
        while offset < bytes.len() && bytes[offset] != b'.' && bytes[offset] != b'[' {
            offset += 1;
        }
        if start == offset {
            return None;
        }
        parts.push(path[start..offset].to_owned());
        while offset < bytes.len() && bytes[offset] == b'[' {
            let close = path[offset + 1..].find(']')? + offset + 1;
            if close == offset + 1 {
                return None;
            }
            let index = public_index_component(&path[offset + 1..close])?;
            parts.push(array_index_path_component(index));
            offset = close + 1;
        }
        if offset < bytes.len() {
            if bytes[offset] != b'.' {
                return None;
            }
            offset += 1;
            if offset == bytes.len() {
                return None;
            }
        }
    }
    Some(parts)
}

pub(crate) fn display_path(path: &[String]) -> String {
    let mut output = String::new();
    for (index, component) in path.iter().enumerate() {
        if let Some(array_index) = array_index_component(component) {
            output.push_str(&format!("[{array_index}]"));
        } else {
            if index != 0 {
                output.push('.');
            }
            output.push_str(component);
        }
    }
    output
}

pub(crate) fn normalize_path_for_lookup<S: AsRef<str>>(
    root: &OwnedValue,
    path: &[S],
) -> Option<Vec<String>> {
    let mut current = root;
    let mut normalized = Vec::with_capacity(path.len());
    for raw in path {
        let raw = raw.as_ref();
        if raw.is_empty() {
            return None;
        }
        match current {
            OwnedValue::Table(table) => {
                if array_index_component(raw).is_some() {
                    return None;
                }
                current = table.get(raw)?;
                normalized.push(raw.to_owned());
            }
            OwnedValue::Array(values) => {
                let index = public_index_component(raw)?;
                current = values.get(index)?;
                normalized.push(array_index_path_component(index));
            }
            _ => return None,
        }
    }
    Some(normalized)
}

pub(crate) fn normalize_path_for_edit(root: &OwnedValue, path: &[String]) -> Vec<String> {
    let mut current = Some(root);
    let mut normalized = Vec::with_capacity(path.len());
    for raw in path {
        match current {
            Some(OwnedValue::Table(table)) if array_index_component(raw).is_none() => {
                normalized.push(raw.clone());
                current = table.get(raw);
            }
            Some(OwnedValue::Array(values)) => {
                if let Some(index) = public_index_component(raw) {
                    normalized.push(array_index_path_component(index));
                    current = values.get(index);
                } else {
                    normalized.push(raw.clone());
                    current = None;
                }
            }
            _ => {
                normalized.push(raw.clone());
                current = None;
            }
        }
    }
    normalized
}

fn invalid_edit(message: impl Into<String>) -> Box<crate::error::Error> {
    Box::new(crate::error::Error::new(
        crate::error::ErrorKind::InvalidEditOperation,
        message,
    ))
}

fn edit_parse_error(error: Box<crate::error::Error>) -> Box<crate::error::Error> {
    if error.kind() == crate::error::ErrorKind::ResourceLimit {
        error
    } else {
        invalid_edit(format!("edited source is invalid: {error}"))
    }
}

fn edit_format_error(error: Box<crate::error::Error>) -> Box<crate::error::Error> {
    if error.kind() == crate::error::ErrorKind::ResourceLimit {
        error
    } else {
        invalid_edit(format!("replacement is not representable: {error}"))
    }
}

fn format_edit_replacement(
    mode: Mode,
    value: &OwnedValue,
    old_source: &[u8],
) -> crate::error::Result<String> {
    match (mode, value) {
        (Mode::ModeIni, OwnedValue::String(value)) if old_source.first() == Some(&b'"') => {
            crate::encode::format_ini_quoted(value)
        }
        (Mode::ModeCfx, OwnedValue::String(value)) if old_source.starts_with(b"\"\"\"") => {
            crate::encode::format_cfx_multiline_value(value)
        }
        _ => crate::encode::format_edit_value(mode, value),
    }
}

fn leading_hspace(source: &[u8], offset: usize) -> String {
    if offset > source.len() {
        return String::new();
    }
    let mut line_start = offset;
    while line_start > 0 && source[line_start - 1] != b'\n' && source[line_start - 1] != b'\r' {
        line_start -= 1;
    }
    let mut end = line_start;
    while end < offset && matches!(source[end], b' ' | b'\t') {
        end += 1;
    }
    String::from_utf8_lossy(&source[line_start..end]).into_owned()
}

pub(crate) fn known_assertion(assertion: &str) -> bool {
    assertion.is_ascii()
        && matches!(
            assertion.to_ascii_lowercase().as_str(),
            "string" | "int" | "float" | "bool" | "number" | "null" | "array" | "table"
        )
}

pub(crate) fn assertion_accepts(assertion: &str, value: &OwnedValue) -> bool {
    match assertion.to_ascii_lowercase().as_str() {
        "string" => matches!(value, OwnedValue::String(_)),
        "int" => matches!(value, OwnedValue::Integer(_)),
        "float" => match value {
            OwnedValue::Float(_) => true,
            OwnedValue::Integer(integer) => {
                let converted = *integer as f64;
                converted.is_finite() && (converted as i128) == i128::from(*integer)
            }
            _ => false,
        },
        "bool" => matches!(value, OwnedValue::Boolean(_)),
        "number" => matches!(value, OwnedValue::Integer(_) | OwnedValue::Float(_)),
        "null" => matches!(value, OwnedValue::Null),
        "array" => matches!(value, OwnedValue::Array(_)),
        "table" => matches!(value, OwnedValue::Table(_)),
        _ => false,
    }
}

fn is_representable_cfx_value(value: &OwnedValue, depth: u64, max_depth: u64) -> bool {
    if depth > max_depth {
        return false;
    }
    match value {
        OwnedValue::Float(value) => value.is_finite(),
        OwnedValue::Array(values) => values
            .iter()
            .all(|value| is_representable_cfx_value(value, depth.saturating_add(1), max_depth)),
        OwnedValue::Table(table) => table.iter().all(|(key, value)| {
            !key.is_empty()
                && !key.chars().any(|character| {
                    character == '\n' || character == '\r' || character.is_control()
                })
                && is_representable_cfx_value(value, depth.saturating_add(1), max_depth)
        }),
        _ => true,
    }
}

fn array_bounds(source: &[u8], start: usize, end: usize) -> crate::error::Result<(usize, usize)> {
    if start >= end || end > source.len() || source.get(start) != Some(&b'[') {
        return Err(invalid_edit("array value range is invalid"));
    }
    let mut square = 0_u64;
    let mut curly = 0_u64;
    let mut offset = start;
    while offset < end {
        if source.get(offset..offset + 2) == Some(b"//") || source.get(offset) == Some(&b'#') {
            offset = skip_line_comment(source, offset, end);
            continue;
        }
        if source.get(offset..offset + 2) == Some(b"/*") {
            let comment_start = offset;
            offset += 2;
            while offset + 1 < end && source.get(offset..offset + 2) != Some(b"*/") {
                offset += 1;
            }
            if offset + 1 >= end {
                return Err(invalid_edit(format!(
                    "array contains an unterminated comment at byte {comment_start}"
                )));
            }
            offset += 2;
            continue;
        }
        if source[offset] == b'"' {
            offset = skip_cfx_string(source, offset, end)?;
            continue;
        }
        match source[offset] {
            b'[' => square = square.saturating_add(1),
            b'{' => curly = curly.saturating_add(1),
            b'}' => curly = curly.saturating_sub(1),
            b']' => {
                if square == 1 && curly == 0 {
                    return Ok((start, offset));
                }
                square = square.saturating_sub(1);
            }
            _ => {}
        }
        offset += 1;
    }
    Err(invalid_edit("array value is not terminated"))
}

fn array_element_ranges(
    source: &[u8],
    open: usize,
    close: usize,
) -> crate::error::Result<Vec<(usize, usize)>> {
    let tokens = crate::lexer::lex(source, Mode::ModeCfx)
        .map_err(|_| invalid_edit("array tokens could not be scanned"))?;
    let mut ranges = Vec::new();
    let mut item_start = None;
    let mut item_end = 0;
    let mut square = 0_u64;
    let mut curly = 0_u64;
    for token in tokens {
        if token.start <= open || token.end > close {
            continue;
        }
        if token.kind.is_trivia() {
            continue;
        }
        if token.kind == crate::lexer::TokenKind::Punctuation
            && token.text == ","
            && square == 0
            && curly == 0
        {
            if let Some(start) = item_start.take() {
                ranges.push((start, item_end));
            }
            continue;
        }
        if token.kind == crate::lexer::TokenKind::Punctuation
            && token.text == "]"
            && square == 0
            && curly == 0
        {
            break;
        }
        if item_start.is_none() {
            item_start = Some(token.start);
        }
        item_end = token.end;
        if token.kind == crate::lexer::TokenKind::Punctuation {
            match token.text.as_str() {
                "[" => square = square.saturating_add(1),
                "]" => square = square.saturating_sub(1),
                "{" => curly = curly.saturating_add(1),
                "}" => curly = curly.saturating_sub(1),
                _ => {}
            }
        }
    }
    if let Some(start) = item_start {
        ranges.push((start, item_end));
    }
    Ok(ranges)
}

fn array_has_trailing_comma(source: &[u8], open: usize, close: usize) -> bool {
    let tokens = match crate::lexer::lex(source, Mode::ModeCfx) {
        Ok(tokens) => tokens,
        Err(_) => return false,
    };
    let mut square = 0_u64;
    let mut curly = 0_u64;
    let mut trailing = false;
    for token in tokens {
        if token.start <= open || token.end > close || token.kind.is_trivia() {
            continue;
        }
        if token.kind == crate::lexer::TokenKind::Punctuation
            && token.text == "]"
            && square == 0
            && curly == 0
        {
            break;
        }
        if token.kind == crate::lexer::TokenKind::Punctuation {
            if token.text == "," && square == 0 && curly == 0 {
                trailing = true;
                continue;
            }
            trailing = false;
            match token.text.as_str() {
                "[" => square = square.saturating_add(1),
                "]" => square = square.saturating_sub(1),
                "{" => curly = curly.saturating_add(1),
                "}" => curly = curly.saturating_sub(1),
                _ => {}
            }
        } else {
            trailing = false;
        }
    }
    trailing
}

fn array_indent(source: &[u8], open: usize, close: usize) -> String {
    let ranges = array_element_ranges(source, open, close).unwrap_or_default();
    let offset = ranges
        .first()
        .map_or(open.saturating_add(1), |(start, _)| *start);
    leading_hspace(source, offset)
}

fn skip_line_comment(source: &[u8], mut offset: usize, end: usize) -> usize {
    if source.get(offset..offset + 2) == Some(b"//") {
        offset += 2;
    } else {
        offset += 1;
    }
    while offset < end && source[offset] != b'\n' && source[offset] != b'\r' {
        offset += 1;
    }
    offset
}

fn skip_cfx_string(source: &[u8], start: usize, end: usize) -> crate::error::Result<usize> {
    let multiline = source.get(start..start + 3) == Some(b"\"\"\"");
    let mut offset = if multiline { start + 3 } else { start + 1 };
    while offset < end {
        if source[offset] == b'\\' {
            offset = offset.saturating_add(2);
            continue;
        }
        if multiline {
            if source.get(offset..offset + 3) == Some(b"\"\"\"") {
                return Ok(offset + 3);
            }
        } else if source[offset] == b'"' {
            return Ok(offset + 1);
        }
        offset += 1;
    }
    Err(invalid_edit("array contains an unterminated string"))
}

fn is_scalar(value: &OwnedValue) -> bool {
    !matches!(value, OwnedValue::Array(_) | OwnedValue::Table(_))
}

fn lookup_owned<'value>(value: &'value OwnedValue, path: &[String]) -> Option<&'value OwnedValue> {
    let mut current = value;
    for component in path {
        match current {
            OwnedValue::Table(table) => current = table.get(component)?,
            OwnedValue::Array(values) => current = values.get(public_index_component(component)?)?,
            _ => return None,
        }
    }
    Some(current)
}

fn statement_value_span(statement: &Statement) -> crate::error::Result<(usize, usize)> {
    match (statement.value_start, statement.value_end) {
        (Some(start), Some(end)) => Ok((start, end)),
        _ => Err(invalid_edit("assignment has no editable value")),
    }
}

fn is_path_prefix(prefix: &[String], path: &[String]) -> bool {
    prefix.len() <= path.len() && prefix.iter().zip(path).all(|(left, right)| left == right)
}

fn source_newline(source: &[u8]) -> &'static str {
    if source.windows(2).any(|window| window == b"\r\n") {
        "\r\n"
    } else {
        "\n"
    }
}

fn validate_line_edit_key(key: &str) -> crate::error::Result<&str> {
    let bytes = key.as_bytes();
    if bytes.is_empty()
        || !(bytes[0].is_ascii_alphabetic() || matches!(bytes[0], b'_' | b'-'))
        || !bytes[1..]
            .iter()
            .all(|byte| byte.is_ascii_alphanumeric() || matches!(byte, b'_' | b'-'))
    {
        return Err(invalid_edit(
            "key is not representable in a line-oriented language",
        ));
    }
    Ok(key)
}

impl PartialEq for Config {
    fn eq(&self, other: &Self) -> bool {
        self.semantic_equal(other)
    }
}

impl Eq for Config {}

#[cfg(test)]
mod tests {
    use super::Config;
    use crate::value::{OwnedValue, Table};

    #[test]
    fn document_owns_values_and_returns_lifetime_bound_views() {
        let mut root = Table::new();
        root.insert("name".to_owned(), OwnedValue::string("before"));
        let document = Config::new(root);
        let name = document.lookup("name").unwrap();
        assert_eq!(name.as_str(), Some("before"));
        assert_eq!(document.root_table().len(), 1);
    }

    #[test]
    fn document_equality_ignores_mode_and_filename_but_keeps_assertions() {
        let mut root = Table::new();
        root.insert("answer".to_owned(), OwnedValue::integer(42));
        let mut left = Config::with_mode(crate::Mode::ModeConf, root.clone());
        let right = Config::with_metadata(
            crate::Mode::ModeCfx,
            Some("other.cfx".to_owned()),
            root,
            Default::default(),
        );
        assert_eq!(left, right);
        left.set_assertion("answer", "int");
        assert_ne!(left, right);
    }
}
