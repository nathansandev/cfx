---
title: "INI Language Specification"
status: Approved
created: 2026-08-29
last_updated: 2026-08-29
author: cfx team
language: INI
version: v0.1.0
---

# INI Language Specification

This document defines the repository-owned INI language. It adopts a strict, documented common
core and does not claim compatibility with every application-specific dialect called INI.

The specification is **Approved** and authoritative for INI v0.1.0. Its fixture IDs in
`testdata/spec/ini/manifest.tsv` are approved conformance references. Future accepted
syntax or semantic changes require a separately approved version.

## Scope and identity

- The language name is **INI**.
- The conventional file extension is `.ini`.
- INI values are strings and tables only.
- The root is a string-keyed table. Sections select one level of child tables.
- Section names and keys are case-sensitive.
- Reopening a section extends the existing section. Duplicate assignments are errors.
- Assignment uses `=` only. A colon is not an alternate separator.
- INI has no interpolation, inheritance, repeated-key arrays, continuation lines, platform
  registry semantics, executable directives, or implicit type conversion.
- Filename-based selection is defined by the project mode-selection contract in Plan 050. A memory or stream
  input requires explicit INI selection.

The compatibility boundary is summarized in the compatibility section below. The source notes used
during authoring are cached locally in `tmp/web-references/`. An application-specific behavior is
not part of INI v0.1.0 merely because it is common in one implementation.

## Conformance terms

The words **MUST**, **MUST NOT**, **SHOULD**, **SHOULD NOT**, and **MAY** have the meanings defined
by the specification-governance policy. In this document, a requirement without an explicit
qualification is normative.

The grammar and all INI language rules are in this document. The EBNF below defines the syntactic
productions; the surrounding sections define lexical context, semantics, diagnostics, canonical
encoding, and the language-level lossless identity guarantee. Cross-language API and editing rules
are deliberately governed by Plans 050 and 060 rather than repeated here.

The grammar's `document` production treats a final statement without a line ending as `final-line`.
The `end-of-input` terminal is a zero-width marker used only at the end of that production; it is not
an input character and is never placed inside a repetition.

## Encoding and source positions

### Input encoding

1. Input MUST be valid UTF-8.
2. At most one UTF-8 BOM is accepted, and only at byte offset zero. The BOM is excluded from
   semantic content, retained by a lossless document, and omitted by canonical encoding.
3. LF and CRLF line endings are accepted. A bare CR is rejected.
4. A final line MAY omit its line ending.
5. A `control-scalar` is U+0000 through U+001F or U+007F through U+009F; it includes NUL and DEL.
   Raw control scalars are rejected except U+0009 when matched as horizontal whitespace. LF and
   CRLF are permitted only as line endings. Quoted escapes are the permitted way to represent
   controlled semantic characters.

### Positions

- Byte offsets are zero-based offsets into the original input byte sequence. An offset after an
  accepted BOM includes the three BOM bytes.
- Lines and columns are one-based.
- A column counts Unicode scalar values, not UTF-8 bytes or display cells. CRLF advances one line
  and one line-ending unit.
- The BOM does not advance the semantic line or column; the first non-BOM scalar is line 1,
  column 1.
- An error is positioned at the first byte or scalar that makes the current production
  impossible. A duplicate or conflict is positioned at the second declaration’s key or section
  name, and the first declaration’s position is retained in structured error data when available.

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
or end of input and are retained byte-for-byte by a lossless document.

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
for positioned parse failures. Diagnostic prose MAY differ. The categories used by this
specification are:

| Category | Use |
|---|---|
| `invalid-utf8` | The first invalid UTF-8 byte. |
| `unexpected-token` | A token cannot begin the required production, including a colon separator or continuation line. |
| `invalid-key` | A key or section name violates the key rules. |
| `invalid-string` | A quoted value is malformed or has trailing non-comment content. |
| `invalid-escape` | A quoted value contains an invalid escape or Unicode escape sequence. |
| `duplicate-key` | An assignment duplicates a key in its table. |
| `scalar-table-conflict` | An assignment and section disagree about a name’s kind. |
| `resource-limit` | A configured input, value, entry, string, comment, or output bound is exceeded. |
| `unsupported-representation` | A semantic value cannot be emitted without changing its INI string value. |
| `invalid-mode` | The caller selects a mode that is not INI or uses auto selection without a filename. |
| `io-failure` | Explicit file or stream I/O fails. |

Error comparison uses category and structured position, not localized message text.

## Resource limits

INI identifies these limit dimensions: input bytes, total semantic values, table entries, key
bytes, string bytes, retained comment bytes, and output bytes. Arrays and nesting beyond the root
plus one section level do not apply. The shared contract publishes common defaults and option names
after the three language specifications are approved; this specification defines accounting units
and failure positions independently of that later harmonization.

- The input-byte limit counts the complete input, including an accepted BOM.
- The total-value limit counts one string value per assignment; the root and section tables are
  not string values.
- The table-entry limit counts each assignment in its containing table once.
- Key and string limits count UTF-8 bytes of decoded semantic text.
- The retained-comment limit counts comment bytes retained by a syntax document, including its
  marker and source line-ending bytes.
- Output limits count emitted bytes before returning canonical or lossless output.
- A limit MUST be checked before the allocation or append that would exceed it.

For an input-byte limit, failure is positioned at the first input byte whose inclusion would exceed
the limit. For the other limits, failure is positioned at the declaration or source range whose
accounting would exceed the limit.
The conformance corpus uses the `small-input` accepted profile and the `one-byte-input` rejected profile
to exercise the input-byte boundary; these conformance profiles do not establish the shared default
values finalized by Plan 050.

## Canonical encoding

Canonical encoding serializes semantic INI documents without comments or source trivia.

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
8. An empty semantic document encodes as zero bytes. A non-empty document ends with exactly one
   LF.

Canonical output MUST reparse to an equivalent semantic document. The canonical quote form is
 double quotes; the canonical escapes are `\\`, `\"`, `\n`, `\r`, and `\t`, while other permitted
 non-control Unicode scalars are emitted literally. Other semantic control characters use `\u`
 followed by four uppercase hexadecimal digits. Comments are never emitted by semantic canonical encoding.

## Lossless document contract

A lossless INI document retains the complete source buffer and token/trivia ranges needed for
identity rendering. Rendering an unmodified valid document MUST reproduce the input byte-for-byte,
including BOM, line endings, final-newline state, indentation, blank lines, comment marker choice,
quote style, escape spelling, raw value spelling, and statement order.

The syntax document also retains the semantic projection. Editing behavior, source-slice ownership,
comment association, and invalidation rules are defined by Plan 060; this document only fixes
byte-identical identity rendering for an unmodified valid document. Semantic-only callers are not
required to construct a syntax document.

## Executable examples and coverage

The fixture manifest is [`testdata/spec/ini/manifest.tsv`](../testdata/spec/ini/manifest.tsv).
Each row names an input fixture and its exact expected artifacts. The manifest is consumed directly
by implementation conformance tests; the Go conformance test is planned at the repository root as
`spec_test.go`. No standalone validator command exists.

The conformance corpus covers
root and section assignments, quoted and unquoted strings, both comment markers, inline marker
boundaries, escapes, repeated sections, duplicates, conflicts, rejected dialect features, valid and invalid UTF-8,
BOM handling, canonical quoting and ordering, lossless identity, and accepted/rejected limit profiles. Every fixture
has an exact expected artifact recorded in the manifest.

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

- Independent specification review: resolved — final repository verification by `docs-verifier`, 2026-08-29; all acceptance criteria and 22 manifest rows passed.
- Adversarial specification review: resolved — final repository verification by `adversarial-docs-reviewer`, 2026-08-29; no remaining specification, fixture, or command contradiction was found.
- Project-owner decision: approved — project-owner instruction to verify and archive Plans 010, 020, 030, and 040, 2026-08-29.
- Conformance impact: 22 manifest-linked fixtures, including quoted-value boundaries, deterministic canonical quoting, lossless identity, invalid UTF-8, and limit profiles.
- Approved artifact paths: `docs/ini-language-specification.md` and `testdata/spec/ini/`.
