---
title: "INI Language Specification"
status: Approved
created: 2026-08-29
last_updated: 2026-09-03
author: cfx team
language: INI
version: v0.1.0
---

# INI Language Specification

This document defines the repository-owned INI language. It adopts a strict, documented common
core and does not define application-specific dialect behavior.

The specification is **Approved** and is the complete, self-contained authority for INI v0.1.0.
Its executable specification fixtures are the flat files in
`tests/fixtures/spec/ini/{valid,invalid,canonical,lossless,limits}/`. Future accepted syntax or
semantic changes require a separately approved version.

This document contains the INI grammar, lexical rules, semantic values and declaration rules,
diagnostics, resource accounting, and textual encodings. It is complete for INI. It does not
define host-language APIs or application behavior.

## Scope and identity

- The language name is **INI**.
- INI is a repository-owned closed configuration language for `.ini` files (v0.1.0).
- INI is not a profile of CFX and not an alias for Python `configparser`, EditorConfig, or any
  other external INI-like dialect.
- INI values are strings and tables only.
- The root is a string-keyed table. Sections select one level of child tables.
- Section names and keys are case-sensitive.
- Reopening a section extends the existing section. Duplicate assignments are errors.
- Assignment uses `=` only. A colon is not an alternate separator.
- INI has no interpolation, inheritance, repeated-key arrays, continuation lines, platform
  registry semantics, executable directives, or implicit type conversion.

There is no universal INI grammar and no claim of compatibility with external dialects. The
compatibility boundary is summarized in the compatibility section below. The source notes used
during authoring are cached locally in `tmp/web-references/`. An application-specific behavior is
not part of INI v0.1.0 merely because it is common in one implementation.

## Conformance terms

The words **MUST**, **MUST NOT**, **SHOULD**, **SHOULD NOT**, and **MAY** have the meanings defined
by the specification-governance policy. In this document, a requirement without an explicit
qualification is normative.

The grammar and all INI language rules are in this document. The EBNF below defines the syntactic
productions; the surrounding sections define lexical context, semantics, diagnostics, resource
accounting, canonical encoding, and source-preserving rendering. Host APIs and editing operations
are outside the language definition.

The grammar's `document` production treats a final statement without a line ending as `final-line`.
The `end-of-input` terminal is a zero-width marker used only at the end of that production; it is not
an input character and is never placed inside a repetition.

## Semantic model

### Permitted value kinds

The following lowercase ASCII identifiers are the stable INI value-kind spellings. They are
identifiers, not host-language enum ordinals. Implementations MAY use native enum or class names
internally, but any portable API, diagnostic, fixture, or serialized semantic result that names an
INI value kind MUST use one of these spellings.

| Stable identifier | Meaning | Produced by INI |
|---|---|---|
| `string` | A valid UTF-8 sequence representing Unicode scalars. | yes |
| `table` | A string-keyed collection of values. | structural |

INI assignments produce `string` values only. The root table and the one-level section tables
exist in the semantic projection but are not values produced by an INI assignment.

INI does not produce `integer`, `float`, `boolean`, `null`, or `array` values. Those identifiers
are not INI value kinds. The model is deliberately finite. It has no date, duration, bytes,
expression, schema, executable, or implementation-defined custom kind. A later kind requires a
governed language change.

### Semantic result

The semantic result of a valid INI document is a root `table` containing the string values and
table structure defined by this specification. Tables have no semantic order.

Comments, whitespace, source order, and source spelling are not part of INI semantic values. A
source-preserving representation MAY retain those details, but this specification does not define
its data structures or editing operations.

### Equality

INI value equality is recursive and type-sensitive:

- Two `string` values are equal only when their decoded Unicode scalar sequences are identical.
- Two `table` values are equal when they have the same decoded key set and each corresponding
  value is equal. Table insertion or source order is ignored.

There is no coercion in value equality. An INI value is never compared as a number, Boolean, or
other non-string kind.

### Semantic equivalence

Two valid INI documents are semantically equivalent when their semantic results compare equal:

- The root tables and all values are compared using the rules above.
- Whitespace, comments, line endings, statement order, quote or escape spelling, and other source
  trivia are ignored.
- Application context and host implementation are not part of the semantic result.

## Encoding and source positions

### Input encoding

1. Input MUST be valid UTF-8.
2. At most one UTF-8 BOM is accepted, and only at byte offset zero. The BOM is excluded from
    semantic content, retained by source-preserving rendering, and omitted by canonical encoding.
3. LF and CRLF line endings are accepted. A bare CR is rejected.
4. A final line MAY omit its line ending.
5. A `control-scalar` is U+0000 through U+001F or U+007F through U+009F; it includes NUL and DEL.
   Raw control scalars are rejected except U+0009 when matched as horizontal whitespace. LF and
   CRLF are permitted only as line endings. Quoted escapes are the permitted way to represent
   controlled semantic characters.

### Positions

Every positioned parse failure MUST identify a zero-based byte offset, a one-based source line,
and a one-based column counted in Unicode scalar positions rather than UTF-8 bytes or display
cells. A position is either present with all three values or absent.

Byte offsets include the three bytes of an accepted UTF-8 BOM. The BOM does not advance semantic
line or column numbering, so the first non-BOM scalar is line 1, column 1. LF advances one line;
CRLF advances one line and consumes one line-ending unit. A final end-of-input position is allowed
at offset equal to the input length. For an invalid byte that is not a Unicode scalar, its
column is the next scalar position after the complete valid scalars on that line.

The first offending position is selected from the original source, before semantic trimming or
escape decoding. An error is positioned at the first byte or scalar that makes the current
production impossible. A duplicate or conflict is positioned at the second declaration's key or
section name, not the first; the source position of the first declaration is retained when one
exists. A resource-profile failure is positioned before the source range whose accounting would
exceed the selected profile.

## Grammar

The following grammar is repository EBNF v1. Terminals are Unicode scalar values unless stated
otherwise. `end-of-input` is a zero-width marker and is not an input character.

```ebnf
(* INI v0.1.0 grammar. *)

unicode-scalar = ? one Unicode scalar in U+0000 through U+10FFFF, excluding U+D800 through U+DFFF ? ;
control-scalar = ? one scalar in U+0000 through U+001F or U+007F through U+009F ? ;
non-control-scalar = ? one unicode-scalar that is not a control-scalar ? ;
hspace-char = " " | "\t" ;
ascii-letter = %x41-5A | %x61-7A ;
digit = %x30-39 ;
hex-digit = digit | %x41-46 | %x61-66 ;
line-end = "\n" | "\r\n" ;
end-of-input = ? position immediately after the final input byte ? ;
bom = ? UTF-8 byte sequence EF BB BF ? ;
comment-char = hspace-char | non-control-scalar ;
quoted-char = ? one non-control-scalar other than quote or backslash ? ;
unquoted-char = non-control-scalar ;
hspace = { hspace-char } ;
nonempty-hspace = hspace-char, { hspace-char } ;
key-start = ascii-letter | "_" | "-" ;
key-char = ascii-letter | digit | "_" | "-" ;
key = key-start, { key-char } ;
unicode-escape = "u", hex-digit, hex-digit, hex-digit, hex-digit ;
escape = %x5C, ( %x22 | %x5C | "n" | "r" | "t" | unicode-escape ) ;
quoted-value = %x22, { quoted-char | escape }, %x22 ;
unquoted-start = ? one non-control-scalar other than quote ? ;
unquoted-value = unquoted-start, { unquoted-char } ;
blank-body = hspace ;
comment-body = hspace, ( "#" | ";" ), { comment-char } ;
inline-comment = nonempty-hspace, ( "#" | ";" ), { comment-char } ;
section-body = hspace, "[", hspace, key, hspace, "]", hspace, [ inline-comment ] ;
assignment-body = hspace, key, hspace, "=", hspace,
                  [ quoted-value | unquoted-value ], hspace, [ inline-comment ] ;
line-body = blank-body | comment-body | section-body | assignment-body ;
line = line-body, line-end ;
final-line = nonempty-hspace | comment-body | section-body | assignment-body ;
document = [ bom ], { line }, [ final-line ], end-of-input ;

(* A quote as the first non-whitespace scalar after = selects quoted-value. The original-source
   comment boundary, UTF-8 validity, control-character policy, and surrogate-pair validation are
   defined by this specification. *)
```

## Lexical rules

### Keys and sections

A bare key MUST contain one or more ASCII characters. Its first character MUST be an ASCII letter,
underscore, or hyphen. Remaining characters MUST be ASCII letters, decimal digits, underscores, or
hyphens. Keys are case-sensitive. Key spellings that resemble Boolean or numeric values remain
keys because INI has no reserved value words.

Quoted keys are not part of INI v0.1.0. A quote at key position is an `invalid-key` error. Section
names use the same bare-key grammar, are trimmed of horizontal whitespace inside brackets, and
cannot contain dots, quotes, brackets, line endings, or control characters.

### Whitespace and comments

Horizontal whitespace MAY precede statements, surround a key and the `=` separator, and surround a
section name inside brackets. Unquoted value edge whitespace is removed semantically. Whitespace
inside a quoted value is preserved.

`#` and `;` begin full-line comments after optional indentation. They begin inline comments only
outside a quoted value and only when immediately preceded by horizontal whitespace. A marker
without preceding horizontal whitespace is part of an unquoted value. Comments end at LF, CRLF,
or end of input and may be retained byte-for-byte by a source-preserving representation.

The grammar permits the unquoted-value and inline-comment alternatives to meet at the same source
characters. Implementations MUST resolve that boundary by scanning left to right: a marker outside a
quoted value begins an inline comment only when its immediately preceding source scalar is horizontal
whitespace. A marker without that boundary remains part of unquoted-value, including one immediately
following `=`.

## Syntax and semantics

### Document and sections

A document is an ordered sequence of blank lines, comments, section declarations, and assignments.
The root table exists before parsing. A section declaration selects a one-level child table;
reopening that section selects the same table and permits new assignments. An empty section name is
invalid.

### Assignments

An assignment requires a bare key and `=`. A line containing a key without `=` is invalid; INI does
not support valueless options. The value is either an unquoted value, a double-quoted value, or the
empty value. A missing value after `=`—including before an inline comment or line ending—is valid
and has semantic value `""`.

An unquoted value extends to the first line ending or recognized inline comment. Its horizontal edge
whitespace is removed semantically. All remaining permitted characters, including quote marks,
backslashes, commas, brackets, and colons, are literal. A marker immediately following `=` is not
preceded by horizontal whitespace and is therefore literal.

A quoted value begins when the first non-whitespace character after `=` is `"`. It ends at the
next unescaped `"`. After the closing quote, only horizontal whitespace, an inline comment, or the
line ending is allowed. An empty quoted value is valid. Single quotes do not delimit a value; they
are ordinary characters in an unquoted value.

The leading quote is a lexical dispatch decision, not a preference. Once selected, quoted-value
cannot fall back to unquoted-value after a malformed escape, missing closing quote, or trailing
non-comment content. Horizontal whitespace after a valid closing quote is permitted before the
optional inline comment or line ending.

### Quoted-value escapes

The only valid escapes are `\\`, `\"`, `\n`, `\r`, `\t`, and `\u` followed by exactly four
hexadecimal digits. A `\u` escape representing a UTF-16 high surrogate MUST be immediately followed
by a second `\u` escape representing a low surrogate; the pair decodes to one Unicode scalar.
Lone surrogates, invalid pairs, non-hexadecimal digits, and unknown escapes are `invalid-escape`
errors positioned at the backslash introducing the escape. A raw control scalar or line ending in a
quoted value is an `invalid-string` positioned at that scalar. A missing closing quote is an
`invalid-string` positioned at the opening quote, and non-whitespace content after a closing quote is
an `invalid-string` positioned at its first scalar. Raw control characters are not permitted inside
quoted values.

### Duplicates and conflicts

Two assignments with the same key in the same table are `duplicate-key` errors. The same key may
occur once in the root and once in a section. Repeated section declarations are allowed and are not
duplicate sections. An assignment whose key names an existing table, or a section whose name names
an existing scalar, is a `scalar-table-conflict` error.

## Stable diagnostics

INI implementations MUST expose a stable category, byte offset, line, and Unicode-scalar column
for positioned parse failures. Diagnostic prose MAY differ. Category comparison MUST use the
identifier, never diagnostic prose, localization, or host exception text. No numeric ordering of
these categories is portable. The category names below are the exact INI spellings.

| Stable category | Use | Required source target or position |
|---|---|---|
| `invalid-utf8` | The first invalid UTF-8 byte. | The first invalid byte. |
| `unexpected-token` | A token cannot begin the required production, including a colon separator or continuation line. | The first token or scalar that makes the production impossible. |
| `invalid-key` | A key or section name violates the key rules. | The first offending key byte/scalar or delimiter selected by this specification. |
| `invalid-string` | A quoted value is malformed or has trailing non-comment content. | The opening delimiter, offending scalar, or line ending selected by this specification. |
| `invalid-escape` | A quoted value contains an invalid escape or Unicode escape sequence. | The backslash introducing the escape. |
| `duplicate-key` | An assignment duplicates a key in its table. | The second declaration's key. The first declaration position is required in the diagnostic when it exists. |
| `scalar-table-conflict` | An assignment and section disagree about a name’s kind. | The second conflicting key or section name. The first declaration position is required when it exists. |
| `resource-limit` | An explicitly selected resource profile is exceeded. | The first byte, declaration, token, or source range whose accounting would exceed the profile. |
| `unsupported-representation` | A semantic value cannot be emitted without changing its INI string value. | No source position is required. |

An INI parser MUST NOT emit any other category spelling.

Error comparison uses category and source position, not localized message text.

## Resource accounting

Resource limits do not change INI grammar or semantic values. An explicit specification profile
MAY impose finite limits. This specification defines the logical accounting and failure positions
used when such a profile is selected; profile defaults and configuration interfaces are not
language rules.

### Accounting rules

The following counters are logical counters, not host allocation sizes:

- **Input bytes** count the complete original input, including an accepted BOM. A selected profile
  rejects at the first input byte whose inclusion would exceed its limit. Input accounting is
  independent of decoded string or key expansion.
- **Nesting depth** does not apply. INI rejects constructs beyond the specified root plus one
  section level and does not use this dimension.
- **Total values** count each semantic value node once, before it is stored. Each assignment
  contributes one `string`; the root and one-level section tables are structural and do not
  contribute a value node. Comments, whitespace, and source delimiters do not count.
- **Table entries** count each key/value member inserted into any semantic table once, in one
  global document counter. Reopening a section adds only new members. A duplicate does not create
  a successful member. The root table itself is not an entry.
- **Array elements** do not apply. INI has no arrays.
- **String bytes** count UTF-8 bytes in decoded semantic string values after quote and escape
  processing and after INI unquoted-value edge trimming. The count is global across the document;
  an empty string contributes zero.
- **Key bytes** count UTF-8 bytes in decoded semantic key components, including section names.
  The count is global; brackets and other structural delimiters are not decoded key bytes.
- **Retained comment bytes** count source bytes of comments retained by a source-preserving
  representation, including the marker, comment text, and its source line-ending bytes. A parse
  that discards comments does not charge this counter.
- **Output bytes** count emitted UTF-8/source bytes in the canonical or source-preserving result.
  If a selected profile would be exceeded, the result is unsuccessful. Output accounting is based
  on bytes, not characters.

When a selected profile rejects input, the failure is positioned before the source range whose
accounting would exceed the profile. For an input-byte limit, this is the first input byte whose
inclusion would exceed the limit. For the other limits, it is the declaration or source range
whose accounting would exceed the profile.

The specification corpus uses the `small-input` accepted profile and the `one-byte-input` rejected
profile to exercise the input-byte boundary.

## Canonical encoding

Canonical encoding serializes the semantic result without comments or source trivia.

1. The output is valid UTF-8 with LF line endings.
2. Section headers contain no interior padding (`[name]`). Root assignments are emitted before
   sections.
3. Root keys and section names are sorted by decoded UTF-8 bytes in lexicographic order.
4. Assignments within each section are sorted by decoded UTF-8 bytes.
5. Assignments use exactly one ASCII space on each side of `=`.
6. Root assignments and sections are separated by exactly one empty LF line. Consecutive sections
   are separated by exactly one empty LF line. No leading or trailing empty line is emitted.
7. An empty value is emitted as `key =` with no trailing horizontal whitespace. A value is emitted
   unquoted only when it is nonempty, has no edge whitespace, does not begin with `"`, `#`, or `;`,
   contains no control character, and contains no comment marker preceded by horizontal whitespace.
   Otherwise it is emitted as a double-quoted value. Within a quoted value, backslash and double
   quote are always escaped, raw LF/CR/tab use `\n`, `\r`, and `\t`, and all other permitted
   non-control Unicode scalars are emitted literally. Other semantic control characters use
   `\u` followed by four uppercase hexadecimal digits.
8. An empty semantic result encodes as zero bytes. A non-empty document ends with exactly one
   LF.

Canonical output MUST reparse to an equivalent semantic result. The canonical quote form is
 double quotes; the canonical escapes are `\\`, `\"`, `\n`, `\r`, and `\t`, while other permitted
 non-control Unicode scalars are emitted literally. Other semantic control characters use `\u`
 followed by four uppercase hexadecimal digits. Comments are never emitted by semantic canonical encoding.

## Source-preserving rendering

Source-preserving rendering is separate from the semantic result. If an implementation provides it,
rendering an unmodified valid INI source MUST reproduce the input byte-for-byte,
including BOM, line endings, final-newline state, indentation, blank lines, comment marker choice,
quote style, escape spelling, raw value spelling, and statement order.

The semantic result does not include source trivia. This specification does not define
source-preserving data structures or editing operations.

## Executable examples and coverage

The executable fixture corpus is the five flat category directories under
[`tests/fixtures/spec/ini/`](../tests/fixtures/spec/ini/). A source file and its artifacts are
sibling files with one stem. Valid cases use `<stem>.expected.values`, invalid cases use
`<stem>.expected.error`, canonical cases use both expected values and `<stem>.expected.output`,
ordinary lossless cases use expected output, and limits cases use `<stem>.limits` plus expected
values or an expected error. An optional lossless modification case also carries
`<stem>.changes` together with post-change `<stem>.expected.values` and
`<stem>.expected.output`. The `.changes` file holds plain-text configuration-modification
instructions for a host configuration-modification API; it is not INI grammar. The Go
language-local specification test scans these directories deterministically; there is no separate
index or validator command.

The specification corpus covers root and section assignments, quoted and unquoted strings, both comment
markers, inline marker boundaries, escapes, repeated sections, duplicates, conflicts, rejected dialect
features, valid and invalid UTF-8, BOM handling, canonical quoting and ordering, source-preserving
identity, optional configuration-modification cases under lossless, and accepted/rejected limit
settings. Every source has its expected artifact beside it.

## Explicit non-features

INI v0.1.0 does not define:

- colon assignment separators or valueless options;
- quoted keys, quoted section names, or single-quoted string delimiters;
- interpolation, inheritance, includes, environment access, or execution;
- repeated-key arrays or last-write-wins duplicates;
- multiline continuation values;
- platform registry semantics;
- implicit Boolean, number, date, duration, or null conversion;
- case-insensitive lookup or key normalization.

## Compatibility evidence and versioning

There is no universal INI grammar. The reviewed sources are evidence of dialect variation, not INI
v0.1.0 rules:

| Source | Owner | Scope and relevant behavior | Disposition and rationale | Review date |
|---|---|---|---|---|
| [Python `configparser`](https://docs.python.org/3/library/configparser.html) | Python Software Foundation and Python core developers | A configurable INI-like parser with selectable delimiters, comments, duplicate handling, case transformation, interpolation, and continuations. | Adopted only as evidence of configurable dialect choices; its defaults, extensions, and API behavior are not general INI rules. | 2026-08-29 |
| [EditorConfig Specification 0.17.2](https://spec.editorconfig.org/) | EditorConfig Team | An INI-like application format with sections, `=` pairs, comment lines, trimmed values, globs, discovery, and precedence. | Adopted only as evidence of a separate specified format; globs, discovery, precedence, properties, and plugin semantics are rejected as general INI rules. | 2026-08-29 |

INI v0.1.0 is closed after approval. Later changes may correct contradictions or clarify text, but
changes to accepted syntax or semantics require a separately approved version.

## Approval record

- Independent specification review: resolved — final repository verification by `docs-verifier`, 2026-08-29; all acceptance criteria and 22 fixture cases passed.
- Adversarial specification review: resolved — final repository verification by `adversarial-docs-reviewer`, 2026-08-29; no remaining specification, fixture, or command contradiction was found.
- Project-owner decision: approved — project-owner instruction to verify and archive Plans 010, 020, 030, and 040, 2026-08-29.
- Conformance impact: 22 fixture cases, including quoted-value boundaries, deterministic canonical quoting, lossless identity, invalid UTF-8, and per-case limit settings.
- Approved artifact paths: `docs/ini-language-specification.md` and `tests/fixtures/spec/ini/`.
- Language-boundary correction: 2026-09-03 — application integration, host binding, profile
  configuration, API error context, and editing architecture were removed from this specification.
