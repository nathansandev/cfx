use crate::config::{
    array_index_component, display_path, normalize_path_for_edit, normalize_path_for_lookup,
    parse_path_text, Config, SourceEdit, StatementKind,
};
use crate::error::{Error, ErrorKind, Result};
use crate::lexer::{lex, lex_with_filename, Token, TokenKind};
use crate::limits::Options;
use crate::mode::Mode;
use crate::value::{OwnedValue, Value};
use std::collections::{BTreeMap, HashMap};
use std::path::Path;

#[derive(Clone, Copy, Debug, Eq, Hash, Ord, PartialEq, PartialOrd)]
pub struct NodeId(u64);

impl NodeId {
    pub const fn get(self) -> u64 {
        self.0
    }
}

#[derive(Clone, Copy, Debug, Eq, Hash, PartialEq)]
pub enum NodeKind {
    Document,
    Bom,
    Trivia,
    BlankLine,
    Comment,
    Section,
    ArraySection,
    ArraySeparator,
    Assignment,
    Path,
    Key,
    Assertion,
    Value,
    String,
    Integer,
    Float,
    Boolean,
    Null,
    Array,
    ArrayElement,
    InlineTable,
    TableEntry,
    Token,
}

pub type CstNodeId = NodeId;
pub type CstNodeKind = NodeKind;
pub type CstToken = Token;
pub type CstTokenKind = TokenKind;

#[derive(Clone, Debug)]
struct NodeRecord {
    kind: NodeKind,
    start: usize,
    end: usize,
    children: Vec<NodeId>,
    path: Vec<String>,
    path_text: String,
    key: String,
    active: bool,
}

pub struct SyntaxDocument {
    source: Vec<u8>,
    filename: Option<String>,
    mode: Mode,
    options: Options,
    tokens: Vec<Token>,
    token_ids: Vec<NodeId>,
    nodes: BTreeMap<NodeId, NodeRecord>,
    root: NodeId,
    semantic: Config,
    next_id: u64,
    revision: u64,
}

impl SyntaxDocument {
    pub fn new(source: &[u8], mode: Mode) -> Result<Self> {
        Self::with_filename(source, mode, None)
    }

    pub fn with_filename(source: &[u8], mode: Mode, filename: Option<&str>) -> Result<Self> {
        let options = Options {
            mode,
            ..Options::default()
        };
        Self::with_options(source, filename, &options)
    }

    /// Parse and retain source using the specified language mode and limits.
    pub fn with_options(source: &[u8], filename: Option<&str>, options: &Options) -> Result<Self> {
        let mode = options.mode;
        let semantic = crate::parser::parse_with_retention(source, mode, filename, options, true)?;
        Self::from_parts(source, filename, mode, options.clone(), semantic)
    }

    pub fn from_config(config: &Config) -> Result<Self> {
        let source = config.source().ok_or_else(|| {
            Box::new(Error::new(
                ErrorKind::InvalidEditOperation,
                "config has no source",
            ))
        })?;
        Self::from_parts(
            source,
            config.filename(),
            config.mode(),
            config.options().clone(),
            config.clone(),
        )
    }

    fn from_parts(
        source: &[u8],
        filename: Option<&str>,
        mode: Mode,
        options: Options,
        semantic: Config,
    ) -> Result<Self> {
        let tokens = match filename {
            Some(filename) => lex_with_filename(source, mode, filename)?,
            None => lex(source, mode)?,
        };
        let root = NodeId(1);
        let mut nodes = BTreeMap::new();
        let mut token_ids = Vec::with_capacity(tokens.len());
        for (index, token) in tokens.iter().enumerate() {
            let id = NodeId(index as u64 + 2);
            token_ids.push(id);
            nodes.insert(
                id,
                NodeRecord {
                    kind: NodeKind::Token,
                    start: token.start,
                    end: token.end,
                    children: Vec::new(),
                    path: Vec::new(),
                    path_text: String::new(),
                    key: String::new(),
                    active: true,
                },
            );
        }
        let mut next_id = token_ids.last().map_or(2, |id| id.get().saturating_add(1));
        for statement in semantic.statements() {
            let id = NodeId(next_id);
            next_id = next_id.saturating_add(1);
            let path_text = if statement.kind == StatementKind::ArraySection {
                statement
                    .path
                    .iter()
                    .rposition(|component| array_index_component(component).is_some())
                    .map_or_else(
                        || display_path(&statement.path),
                        |index| display_path(&statement.path[..index]),
                    )
            } else {
                display_path(&statement.path)
            };
            let key = statement
                .path
                .iter()
                .rev()
                .find(|component| array_index_component(component).is_none())
                .cloned()
                .unwrap_or_default();
            nodes.insert(
                id,
                NodeRecord {
                    kind: match statement.kind {
                        StatementKind::Assignment => NodeKind::Assignment,
                        StatementKind::Section => NodeKind::Section,
                        StatementKind::ArraySection => NodeKind::ArraySection,
                        StatementKind::ArraySeparator => NodeKind::ArraySeparator,
                    },
                    start: statement.source_start,
                    end: statement.full_end,
                    children: Vec::new(),
                    path: statement.path.clone(),
                    path_text,
                    key,
                    active: true,
                },
            );
        }
        nodes.insert(
            root,
            NodeRecord {
                kind: NodeKind::Document,
                start: 0,
                end: source.len(),
                children: token_ids.clone(),
                path: Vec::new(),
                path_text: String::new(),
                key: String::new(),
                active: true,
            },
        );
        Ok(Self {
            source: source.to_vec(),
            filename: filename.map(str::to_owned),
            mode,
            options,
            tokens,
            token_ids,
            nodes,
            root,
            semantic,
            next_id,
            revision: 0,
        })
    }

    pub fn source(&self) -> &[u8] {
        &self.source
    }

    pub fn source_text(&self) -> &str {
        std::str::from_utf8(&self.source).unwrap_or_default()
    }

    pub fn filename(&self) -> Option<&str> {
        self.filename.as_deref()
    }

    pub fn mode(&self) -> Mode {
        self.mode
    }

    pub fn revision(&self) -> u64 {
        self.revision
    }

    pub fn config(&self) -> Result<Config> {
        Ok(self.semantic.clone())
    }

    pub fn values(&self) -> &Config {
        &self.semantic
    }

    pub fn copy_values(&self) -> Config {
        self.semantic.clone()
    }

    pub fn tokens(&self) -> &[Token] {
        &self.tokens
    }

    pub fn root(&self) -> SyntaxNode<'_> {
        SyntaxNode {
            document: self,
            id: self.root,
        }
    }

    pub fn node(&self, id: NodeId) -> Option<SyntaxNode<'_>> {
        self.nodes
            .get(&id)
            .filter(|record| record.active)
            .map(|_| SyntaxNode { document: self, id })
    }

    pub fn token_node(&self, index: usize) -> Option<SyntaxNode<'_>> {
        self.token_ids.get(index).and_then(|id| self.node(*id))
    }

    pub fn lookup(&self, dotted_path: &str) -> Option<SyntaxNode<'_>> {
        if dotted_path.is_empty() {
            return Some(self.root());
        }
        let components = parse_path_text(dotted_path)?;
        self.lookup_path(&components)
    }

    pub fn lookup_path<S: AsRef<str>>(&self, path: &[S]) -> Option<SyntaxNode<'_>> {
        if path.is_empty() {
            return Some(self.root());
        }
        let normalized = normalize_path_for_lookup(self.semantic.root_owned(), path)?;
        self.nodes.iter().find_map(|(id, record)| {
            (record.active
                && record.path.len() == normalized.len()
                && record
                    .path
                    .iter()
                    .zip(&normalized)
                    .all(|(left, right)| left == right))
            .then_some(SyntaxNode {
                document: self,
                id: *id,
            })
        })
    }

    pub fn render(&self) -> Result<Vec<u8>> {
        let limits = self.options.normalize_limits()?;
        if self.source.len() as u64 > limits.output_bytes {
            return Err(Box::new(Error::new(
                ErrorKind::ResourceLimit,
                format!("output-bytes limit of {} exceeded", limits.output_bytes),
            )));
        }
        Ok(self.source.clone())
    }

    pub fn encode(&self) -> Result<Vec<u8>> {
        self.semantic.encode()
    }

    pub fn replace_scalar(&mut self, path: &str, replacement: OwnedValue) -> Result<()> {
        self.replace_scalar_path(&split_path(path)?, replacement)
    }

    pub fn replace_scalar_path(&mut self, path: &[String], replacement: OwnedValue) -> Result<()> {
        let mut next = self.semantic.clone();
        next.replace_scalar_path(path, replacement)?;
        self.commit(next)
    }

    pub fn insert_assignment(&mut self, path: &str, replacement: OwnedValue) -> Result<()> {
        self.insert_assignment_path(&split_path(path)?, replacement)
    }

    pub fn insert_assignment_path(
        &mut self,
        path: &[String],
        replacement: OwnedValue,
    ) -> Result<()> {
        let mut next = self.semantic.clone();
        next.insert_assignment_path(path, replacement)?;
        self.commit(next)
    }

    pub fn remove_assignment(&mut self, path: &str) -> Result<()> {
        self.remove_assignment_path(&split_path(path)?)
    }

    pub fn remove_assignment_path(&mut self, path: &[String]) -> Result<()> {
        let mut next = self.semantic.clone();
        next.remove_assignment_path(path)?;
        self.commit(next)
    }

    pub fn create_section(&mut self, path: &str) -> Result<()> {
        self.create_section_path(&split_path(path)?)
    }

    pub fn create_section_path(&mut self, path: &[String]) -> Result<()> {
        let mut next = self.semantic.clone();
        next.create_section_path(path)?;
        self.commit(next)
    }

    pub fn remove_section(&mut self, path: &str) -> Result<()> {
        self.remove_section_path(&split_path(path)?)
    }

    pub fn remove_section_path(&mut self, path: &[String]) -> Result<()> {
        let mut next = self.semantic.clone();
        next.remove_section_path(path)?;
        self.commit(next)
    }

    pub fn append_array_element(&mut self, path: &str, replacement: OwnedValue) -> Result<()> {
        self.append_array_element_path(&split_path(path)?, replacement)
    }

    pub fn append_array_element_path(
        &mut self,
        path: &[String],
        replacement: OwnedValue,
    ) -> Result<()> {
        let mut next = self.semantic.clone();
        let path = normalize_path_for_edit(next.root_owned(), path);
        next.append_array_element_path(&path, replacement)?;
        self.commit(next)
    }

    pub fn remove_array_element(&mut self, path: &str, index: usize) -> Result<()> {
        self.remove_array_element_path(&split_path(path)?, index)
    }

    pub fn remove_array_element_path(&mut self, path: &[String], index: usize) -> Result<()> {
        let mut next = self.semantic.clone();
        let path = normalize_path_for_edit(next.root_owned(), path);
        next.remove_array_element_path(&path, index)?;
        self.commit(next)
    }

    pub fn append_array_table_entry(&mut self, path: &str, replacement: OwnedValue) -> Result<()> {
        self.append_array_table_entry_path(&split_path(path)?, replacement)
    }

    pub fn append_array_table_entry_path(
        &mut self,
        path: &[String],
        replacement: OwnedValue,
    ) -> Result<()> {
        let mut next = self.semantic.clone();
        let path = normalize_path_for_edit(next.root_owned(), path);
        next.append_array_table_entry_path(&path, replacement)?;
        self.commit(next)
    }

    pub fn remove_array_table_entry(&mut self, path: &str, index: usize) -> Result<()> {
        self.remove_array_table_entry_path(&split_path(path)?, index)
    }

    pub fn remove_array_table_entry_path(&mut self, path: &[String], index: usize) -> Result<()> {
        let mut next = self.semantic.clone();
        let path = normalize_path_for_edit(next.root_owned(), path);
        next.remove_array_table_entry_path(&path, index)?;
        self.commit(next)
    }

    pub fn set_assertion(&mut self, path: &str, assertion: &str) -> Result<()> {
        self.set_assertion_path(&split_path(path)?, assertion)
    }

    pub fn set_assertion_path(&mut self, path: &[String], assertion: &str) -> Result<()> {
        let mut next = self.semantic.clone();
        next.set_assertion_path(path, assertion)?;
        self.commit(next)
    }

    pub fn remove_assertion(&mut self, path: &str) -> Result<()> {
        self.remove_assertion_path(&split_path(path)?)
    }

    pub fn remove_assertion_path(&mut self, path: &[String]) -> Result<()> {
        let mut next = self.semantic.clone();
        next.remove_assertion_path(path)?;
        self.commit(next)
    }

    fn commit(&mut self, mut next_semantic: Config) -> Result<()> {
        let candidate_source = next_semantic.render()?;
        if candidate_source == self.source {
            return Ok(());
        }
        let edits = next_semantic.take_edits();
        let candidate = Self::from_parts(
            &candidate_source,
            self.filename.as_deref(),
            self.mode,
            self.options.clone(),
            next_semantic,
        )?;
        self.reconcile(candidate, &edits);
        self.revision = self.revision.saturating_add(1);
        Ok(())
    }

    fn reconcile(&mut self, mut candidate: Self, edits: &[SourceEdit]) {
        let mut surviving = HashMap::new();
        for (id, record) in &mut self.nodes {
            if *id == self.root || !record.active {
                continue;
            }
            if let Some((start, end)) = mapped_range(record.start, record.end, edits) {
                surviving.insert((record.kind, start, end), *id);
            }
            record.active = false;
        }
        let mut remap = HashMap::new();
        let mut next_id = self.next_id;
        for (placeholder, mut record) in candidate.nodes.into_iter() {
            if placeholder == candidate.root {
                continue;
            }
            let id = surviving
                .remove(&(record.kind, record.start, record.end))
                .unwrap_or_else(|| {
                    let id = NodeId(next_id);
                    next_id = next_id.saturating_add(1);
                    id
                });
            record.active = true;
            remap.insert(placeholder, id);
            self.nodes.insert(id, record);
        }
        if let Some(root) = self.nodes.get_mut(&self.root) {
            root.start = 0;
            root.end = candidate.source.len();
            root.children = candidate
                .token_ids
                .iter()
                .filter_map(|id| remap.get(id).copied())
                .collect();
            root.active = true;
        }
        candidate.token_ids = candidate
            .token_ids
            .iter()
            .filter_map(|id| remap.get(id).copied())
            .collect();
        self.source = candidate.source;
        self.filename = candidate.filename;
        self.mode = candidate.mode;
        self.options = candidate.options;
        self.tokens = candidate.tokens;
        self.token_ids = candidate.token_ids;
        self.semantic = candidate.semantic;
        self.next_id = next_id;
    }

    fn record(&self, id: NodeId) -> Option<&NodeRecord> {
        self.nodes.get(&id)
    }
}

fn mapped_range(start: usize, end: usize, edits: &[SourceEdit]) -> Option<(usize, usize)> {
    let mut mapped_start = start;
    let mut mapped_end = end;
    for edit in edits {
        if start >= edit.end {
            let removed = edit.end - edit.start;
            mapped_start = mapped_start - removed + edit.replacement_len;
            mapped_end = mapped_end - removed + edit.replacement_len;
        } else if end > edit.start {
            return None;
        }
    }
    Some((mapped_start, mapped_end))
}

pub fn parse_syntax_bytes(source: &[u8], mode: Mode) -> Result<SyntaxDocument> {
    SyntaxDocument::new(source, mode)
}

/// Read a file and retain its source for inspection and editing.
pub fn parse_syntax_file(path: impl AsRef<Path>, options: &Options) -> Result<SyntaxDocument> {
    let path = path.as_ref();
    let (source, options) = crate::parser::read_source_file(path, options)?;
    SyntaxDocument::with_options(&source, path.to_str(), &options)
}

pub fn parse_syntax_with_filename(
    source: &[u8],
    mode: Mode,
    filename: Option<&str>,
) -> Result<SyntaxDocument> {
    SyntaxDocument::with_filename(source, mode, filename)
}

pub struct SyntaxNode<'doc> {
    document: &'doc SyntaxDocument,
    id: NodeId,
}

impl<'doc> SyntaxNode<'doc> {
    pub const fn id(&self) -> NodeId {
        self.id
    }

    pub fn is_valid(&self) -> bool {
        self.document
            .record(self.id)
            .is_some_and(|record| record.active)
    }

    pub fn valid(&self) -> bool {
        self.is_valid()
    }

    pub fn is_removed(&self) -> bool {
        !self.is_valid()
    }

    pub fn removed(&self) -> bool {
        self.is_removed()
    }

    pub fn kind(&self) -> NodeKind {
        self.document
            .record(self.id)
            .map_or(NodeKind::Token, |record| record.kind)
    }

    pub fn range(&self) -> Option<(usize, usize)> {
        self.document
            .record(self.id)
            .map(|record| (record.start, record.end))
    }

    pub fn bytes(&self) -> Option<&'doc [u8]> {
        let (start, end) = self.range()?;
        self.document.source.get(start..end)
    }

    pub fn text(&self) -> Option<&'doc str> {
        let (start, end) = self.range()?;
        self.document.source_text().get(start..end)
    }

    pub fn path(&self) -> Option<&'doc str> {
        self.document
            .record(self.id)
            .and_then(|record| (!record.path_text.is_empty()).then_some(record.path_text.as_str()))
    }

    pub fn key(&self) -> Option<&'doc str> {
        self.document
            .record(self.id)
            .and_then(|record| (!record.key.is_empty()).then_some(record.key.as_str()))
    }

    pub fn value(&self) -> Option<Value<'doc>> {
        let record = self.document.record(self.id)?;
        self.document.semantic.lookup_path(&record.path)
    }

    pub fn is_root(&self) -> bool {
        self.id == self.document.root
    }

    pub fn children(&self) -> Vec<SyntaxNode<'doc>> {
        self.document
            .record(self.id)
            .map(|record| {
                record
                    .children
                    .iter()
                    .filter_map(|id| self.document.node(*id))
                    .collect()
            })
            .unwrap_or_default()
    }
}

impl<'doc> Clone for SyntaxNode<'doc> {
    fn clone(&self) -> Self {
        *self
    }
}

impl<'doc> Copy for SyntaxNode<'doc> {}

fn split_path(path: &str) -> Result<Vec<String>> {
    let parts = parse_path_text(path).ok_or_else(|| {
        Box::new(Error::new(
            ErrorKind::InvalidEditOperation,
            "path is malformed",
        ))
    })?;
    if parts.is_empty() {
        return Err(Box::new(Error::new(
            ErrorKind::InvalidEditOperation,
            "path must not be empty",
        )));
    }
    Ok(parts)
}

#[cfg(test)]
mod tests {
    use super::{NodeKind, SyntaxDocument};
    use crate::Mode;

    #[test]
    fn syntax_document_owns_source_and_exposes_stable_root_identity() {
        let mut source = b"name = value\n".to_vec();
        let document = SyntaxDocument::new(&source, Mode::ModeConf).unwrap();
        source[0] = b'x';

        let root = document.root();
        assert_eq!(root.kind(), NodeKind::Document);
        assert_eq!(root.text(), Some("name = value\n"));
        assert_eq!(document.node(root.id()).unwrap().id(), root.id());
        assert_eq!(root.range(), Some((0, 13)));
        assert_eq!(root.children().len(), document.tokens().len());
        assert_eq!(document.token_node(0).unwrap().id().get(), 2);
    }
}
