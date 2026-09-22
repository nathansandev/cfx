use crate::encode::{validate_line_endings, validate_utf8};
use crate::error::{Error, ErrorKind, Result};
use crate::mode::{resolve_memory_mode, Mode};

#[derive(Clone, Copy, Debug, Eq, Hash, PartialEq)]
pub enum TokenKind {
    Eof,
    Bom,
    Whitespace,
    Newline,
    Comment,
    BareKey,
    QuotedKey,
    String,
    Integer,
    Float,
    Boolean,
    Null,
    Punctuation,
    Error,
}

impl TokenKind {
    pub const fn is_trivia(self) -> bool {
        matches!(self, Self::Whitespace | Self::Newline | Self::Comment)
    }
}

#[derive(Clone, Debug, Eq, PartialEq)]
pub struct Token {
    pub kind: TokenKind,
    pub start: usize,
    pub end: usize,
    pub line: usize,
    pub column: usize,
    pub text: String,
}

pub struct Lexer<'source> {
    source: &'source [u8],
    mode: Mode,
    filename: Option<String>,
}

impl<'source> Lexer<'source> {
    pub fn new(source: &'source [u8], mode: Mode) -> Self {
        Self {
            source,
            mode,
            filename: None,
        }
    }

    pub fn with_filename(source: &'source [u8], mode: Mode, filename: &str) -> Self {
        Self {
            source,
            mode,
            filename: Some(filename.to_owned()),
        }
    }

    pub fn tokenize(self) -> Result<Vec<Token>> {
        match std::panic::catch_unwind(std::panic::AssertUnwindSafe(|| self.tokenize_inner())) {
            Ok(result) => result,
            Err(_) => Err(Box::new(Error::new(
                ErrorKind::UnexpectedToken,
                "lexer failed without producing tokens",
            ))),
        }
    }

    fn tokenize_inner(self) -> Result<Vec<Token>> {
        resolve_memory_mode(self.mode)?;
        validate_utf8(self.source, self.filename.as_deref())?;
        validate_line_endings(self.source, self.filename.as_deref())?;

        match self.mode {
            Mode::ModeConf | Mode::ModeIni => Ok(lex_line(self.source, self.mode)),
            Mode::ModeCfx => Ok(lex_cfx(self.source)),
            Mode::ModeAuto => Err(Box::new(Error::new(
                ErrorKind::InvalidMode,
                "memory and stream APIs require a concrete mode",
            ))),
        }
    }
}

pub fn lex(source: &[u8], mode: Mode) -> Result<Vec<Token>> {
    Lexer::new(source, mode).tokenize()
}

pub fn lex_with_filename(source: &[u8], mode: Mode, filename: &str) -> Result<Vec<Token>> {
    Lexer::with_filename(source, mode, filename).tokenize()
}

fn lex_line(source: &[u8], mode: Mode) -> Vec<Token> {
    let mut tokens = Vec::new();
    let mut offset = 0;
    let mut line = 1;
    let mut column = 1;

    if source.starts_with(&crate::encode::UTF8_BOM) {
        tokens.push(make_token(source, TokenKind::Bom, 0, 3, line, column));
        offset = 3;
    }

    while offset < source.len() {
        let start = offset;
        let token_line = line;
        let token_column = column;
        let byte = source[offset];
        let kind;

        if byte == b'\n' {
            offset += 1;
            kind = TokenKind::Newline;
        } else if byte == b'\r' {
            offset += 2;
            kind = TokenKind::Newline;
        } else if byte == b' ' || byte == b'\t' {
            offset += 1;
            while offset < source.len() && (source[offset] == b' ' || source[offset] == b'\t') {
                offset += 1;
            }
            kind = TokenKind::Whitespace;
        } else if byte == b'#' || (mode == Mode::ModeIni && byte == b';') {
            offset += 1;
            while offset < source.len() && source[offset] != b'\n' && source[offset] != b'\r' {
                offset += char_width(&source[offset..]);
            }
            kind = TokenKind::Comment;
        } else if byte == b'"' {
            offset = scan_line_string(source, offset);
            kind = TokenKind::String;
        } else if is_line_punctuation(byte) {
            offset += 1;
            kind = TokenKind::Punctuation;
        } else if is_forbidden_control(source, offset) {
            offset += char_width(&source[offset..]);
            kind = TokenKind::Error;
        } else {
            while offset < source.len()
                && !is_line_token_boundary(source, offset, mode)
                && !is_forbidden_control(source, offset)
            {
                offset += char_width(&source[offset..]);
            }
            kind = TokenKind::BareKey;
        }

        tokens.push(make_token(
            source,
            kind,
            start,
            offset,
            token_line,
            token_column,
        ));
        advance_position(&source[start..offset], &mut line, &mut column);
    }

    tokens.push(make_token(
        source,
        TokenKind::Eof,
        source.len(),
        source.len(),
        line,
        column,
    ));
    tokens
}

fn lex_cfx(source: &[u8]) -> Vec<Token> {
    let mut tokens = Vec::new();
    let mut offset = 0;
    let mut line = 1;
    let mut column = 1;

    if source.starts_with(&crate::encode::UTF8_BOM) {
        tokens.push(make_token(source, TokenKind::Bom, 0, 3, line, column));
        offset = 3;
    }

    while offset < source.len() {
        let start = offset;
        let token_line = line;
        let token_column = column;
        let byte = source[offset];
        let kind;

        if byte == b'\n' {
            offset += 1;
            kind = TokenKind::Newline;
        } else if byte == b'\r' {
            offset += 2;
            kind = TokenKind::Newline;
        } else if byte == b' ' || byte == b'\t' {
            offset += 1;
            while offset < source.len() && (source[offset] == b' ' || source[offset] == b'\t') {
                offset += 1;
            }
            kind = TokenKind::Whitespace;
        } else if byte == b'#' {
            offset = scan_line_comment(source, offset + 1);
            kind = TokenKind::Comment;
        } else if byte == b'/' && source.get(offset + 1) == Some(&b'/') {
            offset = scan_line_comment(source, offset + 2);
            kind = TokenKind::Comment;
        } else if byte == b'/' && source.get(offset + 1) == Some(&b'*') {
            let (end, closed) = scan_block_comment(source, offset + 2);
            offset = end;
            kind = if closed {
                TokenKind::Comment
            } else {
                TokenKind::Error
            };
        } else if byte == b'"' {
            offset = scan_cfx_string(source, offset);
            kind = TokenKind::String;
        } else if byte == b'-'
            && source
                .get(offset + 1)
                .is_some_and(|next| *next == b'.' || *next == b'+' || is_digit(*next))
        {
            offset = scan_hyphen_numeric_or_key(source, offset);
            kind = numeric_kind(source, start, offset);
        } else if is_digit(byte)
            || (byte == b'.' && source.get(offset + 1).is_some_and(|next| is_digit(*next)))
            || (byte == b'+'
                && source
                    .get(offset + 1)
                    .is_some_and(|next| is_numeric_candidate_char(*next)))
        {
            offset = scan_numeric_candidate(source, offset);
            kind = numeric_kind(source, start, offset);
        } else if is_bare_start(byte) {
            offset = scan_bare_token(source, offset);
            let text = &source[start..offset];
            kind = if text == b"---" {
                TokenKind::Punctuation
            } else {
                match text {
                    b"true" => TokenKind::Boolean,
                    b"false" => TokenKind::Boolean,
                    b"null" => TokenKind::Null,
                    _ => TokenKind::BareKey,
                }
            };
        } else if is_cfx_punctuation(byte) {
            offset += 1;
            kind = TokenKind::Punctuation;
        } else {
            offset += char_width(&source[offset..]);
            kind = TokenKind::Error;
        }

        tokens.push(make_token(
            source,
            kind,
            start,
            offset,
            token_line,
            token_column,
        ));
        advance_position(&source[start..offset], &mut line, &mut column);
    }

    tokens.push(make_token(
        source,
        TokenKind::Eof,
        source.len(),
        source.len(),
        line,
        column,
    ));
    tokens
}

fn make_token(
    source: &[u8],
    kind: TokenKind,
    start: usize,
    end: usize,
    line: usize,
    column: usize,
) -> Token {
    Token {
        kind,
        start,
        end,
        line,
        column,
        text: String::from_utf8_lossy(&source[start..end]).into_owned(),
    }
}

fn advance_position(source: &[u8], line: &mut usize, column: &mut usize) {
    let mut offset = 0;
    while offset < source.len() {
        if source[offset] == b'\n' {
            *line += 1;
            *column = 1;
            offset += 1;
        } else if source[offset] == b'\r' && source.get(offset + 1) == Some(&b'\n') {
            *line += 1;
            *column = 1;
            offset += 2;
        } else {
            offset += char_width(&source[offset..]);
            *column += 1;
        }
    }
}

fn char_width(source: &[u8]) -> usize {
    std::str::from_utf8(source)
        .ok()
        .and_then(|text| text.chars().next())
        .map_or(1, char::len_utf8)
}

fn is_forbidden_control(source: &[u8], offset: usize) -> bool {
    let character = std::str::from_utf8(&source[offset..])
        .ok()
        .and_then(|text| text.chars().next());
    match character {
        Some('\t' | '\n' | '\r') => false,
        Some(character) => {
            (character <= '\u{001f}') || ('\u{007f}'..='\u{009f}').contains(&character)
        }
        None => true,
    }
}

fn is_line_punctuation(byte: u8) -> bool {
    matches!(
        byte,
        b'[' | b']' | b'=' | b'.' | b':' | b'{' | b'}' | b',' | b'+' | b'-'
    )
}

fn is_line_token_boundary(source: &[u8], offset: usize, mode: Mode) -> bool {
    let byte = source[offset];
    byte == b'\n'
        || byte == b'\r'
        || byte == b' '
        || byte == b'\t'
        || byte == b'"'
        || byte == b'#'
        || (mode == Mode::ModeIni && byte == b';')
}

fn scan_line_string(source: &[u8], start: usize) -> usize {
    let mut offset = start + 1;
    while offset < source.len() {
        match source[offset] {
            b'\\' => {
                offset += 1;
                if offset < source.len() {
                    offset += char_width(&source[offset..]);
                }
            }
            b'"' => return offset + 1,
            b'\n' | b'\r' => return offset,
            _ => offset += char_width(&source[offset..]),
        }
    }
    offset
}

fn scan_line_comment(source: &[u8], mut offset: usize) -> usize {
    while offset < source.len() && source[offset] != b'\n' && source[offset] != b'\r' {
        offset += char_width(&source[offset..]);
    }
    offset
}

fn scan_block_comment(source: &[u8], mut offset: usize) -> (usize, bool) {
    while offset + 1 < source.len() {
        if source[offset] == b'*' && source[offset + 1] == b'/' {
            return (offset + 2, true);
        }
        offset += char_width(&source[offset..]);
    }
    (source.len(), false)
}

fn scan_cfx_string(source: &[u8], start: usize) -> usize {
    let multiline = source.get(start..start + 3) == Some(b"\"\"\"");
    let mut offset = if multiline { start + 3 } else { start + 1 };
    while offset < source.len() {
        if source[offset] == b'\\' {
            offset += 1;
            if offset < source.len() {
                offset += char_width(&source[offset..]);
            }
            continue;
        }
        if multiline {
            if source.get(offset..offset + 3) == Some(b"\"\"\"") {
                return offset + 3;
            }
            offset += char_width(&source[offset..]);
        } else {
            match source[offset] {
                b'"' => return offset + 1,
                b'\n' | b'\r' => return offset,
                _ => offset += char_width(&source[offset..]),
            }
        }
    }
    offset
}

fn scan_numeric_candidate(source: &[u8], mut offset: usize) -> usize {
    while offset < source.len() && is_numeric_candidate_char(source[offset]) {
        offset += 1;
    }
    offset
}

fn scan_hyphen_numeric_or_key(source: &[u8], start: usize) -> usize {
    let mut offset = scan_numeric_candidate(source, start);
    if all_bare_key_bytes(&source[start..offset]) {
        while offset < source.len() && is_bare_char(source[offset]) {
            offset += 1;
        }
    }
    offset
}

fn scan_bare_token(source: &[u8], mut offset: usize) -> usize {
    while offset < source.len() && is_bare_char(source[offset]) {
        offset += 1;
    }
    offset
}

fn numeric_kind(source: &[u8], start: usize, end: usize) -> TokenKind {
    if source[start..end]
        .iter()
        .any(|byte| matches!(byte, b'.' | b'e' | b'E'))
    {
        TokenKind::Float
    } else {
        TokenKind::Integer
    }
}

fn is_cfx_punctuation(byte: u8) -> bool {
    matches!(byte, b'[' | b']' | b'{' | b'}' | b',' | b':' | b'=' | b'.')
}

fn is_numeric_candidate_char(byte: u8) -> bool {
    matches!(byte, b'0'..=b'9' | b'.' | b'e' | b'E' | b'+' | b'-')
}

fn is_bare_start(byte: u8) -> bool {
    byte == b'_' || byte == b'-' || byte.is_ascii_alphabetic()
}

fn is_bare_char(byte: u8) -> bool {
    is_bare_start(byte) || byte.is_ascii_digit()
}

fn is_digit(byte: u8) -> bool {
    byte.is_ascii_digit()
}

fn all_bare_key_bytes(source: &[u8]) -> bool {
    !source.is_empty()
        && is_bare_start(source[0])
        && source[1..].iter().all(|byte| is_bare_char(*byte))
}

#[cfg(test)]
mod tests {
    use super::{lex, TokenKind};
    use crate::error::ErrorKind;
    use crate::Mode;

    #[test]
    fn tokenizes_cfx_trivia_scalars_and_punctuation() {
        let tokens = lex(b"# line\nname = [1, 2, true, null]\n", Mode::ModeCfx).unwrap();
        assert!(tokens
            .iter()
            .any(|token| token.kind == TokenKind::Comment && token.text == "# line"));
        let kinds = tokens
            .iter()
            .filter(|token| !token.kind.is_trivia())
            .map(|token| token.kind)
            .collect::<Vec<_>>();
        assert_eq!(kinds[0], TokenKind::BareKey);
        assert_eq!(kinds[1], TokenKind::Punctuation);
        assert_eq!(kinds[2], TokenKind::Punctuation);
        assert_eq!(kinds[3], TokenKind::Integer);
        assert_eq!(kinds[4], TokenKind::Punctuation);
        assert_eq!(kinds[5], TokenKind::Integer);
        assert_eq!(kinds[6], TokenKind::Punctuation);
        assert_eq!(kinds[7], TokenKind::Boolean);
        assert_eq!(kinds[8], TokenKind::Punctuation);
        assert_eq!(kinds[9], TokenKind::Null);
        assert_eq!(kinds[10], TokenKind::Punctuation);
        assert_eq!(kinds[11], TokenKind::Eof);
    }

    #[test]
    fn line_modes_use_their_comment_markers_and_track_crlf() {
        let conf = lex(b"name = value # conf\r\n", Mode::ModeConf).unwrap();
        let ini = lex(b"name = value ; ini\r\n", Mode::ModeIni).unwrap();
        assert!(conf
            .iter()
            .any(|token| { token.kind == TokenKind::Comment && token.text == "# conf" }));
        assert!(ini
            .iter()
            .any(|token| { token.kind == TokenKind::Comment && token.text == "; ini" }));
        let eof = conf.last().unwrap();
        assert_eq!((eof.line, eof.column), (2, 1));
    }

    #[test]
    fn bom_and_unicode_positions_are_source_based() {
        let source = [0xef, 0xbb, 0xbf, b'\xc3', b'\xa9', b' ', b'=', b' ', b'1'];
        let tokens = lex(&source, Mode::ModeCfx).unwrap();
        assert_eq!(tokens[0].kind, TokenKind::Bom);
        let unicode = tokens.iter().find(|token| token.text == "é").unwrap();
        assert_eq!((unicode.start, unicode.line, unicode.column), (3, 1, 1));
    }

    #[test]
    fn invalid_utf8_and_bare_cr_return_structured_errors() {
        let invalid = lex(&[b'a', 0xff], Mode::ModeCfx).unwrap_err();
        assert_eq!(invalid.kind(), ErrorKind::InvalidUtf8);
        assert_eq!(invalid.position().unwrap().offset, 1);

        let bare_cr = lex(b"a\rb", Mode::ModeCfx).unwrap_err();
        assert_eq!(bare_cr.kind(), ErrorKind::UnexpectedToken);
        assert_eq!(bare_cr.position().unwrap().offset, 1);
    }

    #[test]
    fn raw_nul_is_retained_as_an_error_token() {
        let tokens = lex(&[0], Mode::ModeCfx).unwrap();
        assert_eq!(tokens[0].kind, TokenKind::Error);
        assert_eq!(tokens[0].text.as_bytes(), &[0]);
        assert_eq!(tokens[1].kind, TokenKind::Eof);
    }

    #[test]
    fn cfx_scans_only_an_exact_separator_as_punctuation() {
        let tokens = lex(b"--- ---x ----\n", Mode::ModeCfx).unwrap();
        let significant = tokens
            .iter()
            .filter(|token| !token.kind.is_trivia() && token.kind != TokenKind::Eof)
            .collect::<Vec<_>>();
        assert_eq!(significant[0].kind, TokenKind::Punctuation);
        assert_eq!(significant[0].text, "---");
        assert_eq!(significant[1].kind, TokenKind::BareKey);
        assert_eq!(significant[1].text, "---x");
        assert_eq!(significant[2].kind, TokenKind::BareKey);
        assert_eq!(significant[2].text, "----");

        let quoted = lex(b"\"---\" = 5\n", Mode::ModeCfx).unwrap();
        assert_eq!(quoted[0].kind, TokenKind::String);
        assert_eq!(quoted[0].text, "\"---\"");

        let conf = lex(b"---\n", Mode::ModeConf).unwrap();
        assert_eq!(conf[0].kind, TokenKind::Punctuation);
        assert_eq!(conf[0].text, "-");

        let ini = lex(b"---\n", Mode::ModeIni).unwrap();
        assert_eq!(ini[0].kind, TokenKind::Punctuation);
        assert_eq!(ini[0].text, "-");
    }
}
