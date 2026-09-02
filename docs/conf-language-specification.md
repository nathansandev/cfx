---
title: "CONF Language Specification"
status: Approved
created: 2026-08-29
last_updated: 2026-08-29
author: cfx team
language: CONF
version: v0.1.0
---

# CONF Language Specification

This document defines the repository-owned CONF language. It is a conservative, line-oriented
configuration language; it is not a claim to parse every file whose name ends in `.conf`.

The specification is **Approved** and authoritative for CONF v0.1.0. Its fixture IDs in
`testdata/spec/conf/manifest.tsv` are approved conformance references. Future accepted
syntax or semantic changes require a separately approved version.

## Scope and identity

- The language name is **CONF**.
- The conventional file extension is `.conf`.
- CONF values are strings and tables only.
- The root is a string-keyed table.
- Sections select one level of named tables. A section may be reopened to add new assignments.
- CONF has no typed values, arrays, nested or dotted sections, includes, interpolation, execution,
  or schema declarations.
- Filename-based selection is defined by the project mode-selection contract in Plan 050. A memory or stream
  input requires explicit CONF selection.

CONF is intentionally narrower than application-specific directive, shell, server, and registry
configuration languages. The compatibility boundary is summarized in the compatibility section
below. The source notes used during authoring are cached locally in `tmp/web-references/`.

## Implementation evidence (non-normative)

The pre-baseline Go implementation was inspected on 2026-08-29. Its behavior is evidence for
decisions, not a compatibility requirement for CONF.

| Area | Observed pre-baseline behavior | CONF decision | Evidence |
|---|---|---|---|
| Mode and language boundary | The package exposes `ModeClassic` and `ModeExtended`; `.conf` selects Classic and `.cfx` selects Extended. | CONF, INI, and CFX are separate language modes; historical Go mode behavior does not define CONF. | `options.go:3-18`; `internal/parser/parser.go:22-39` |
| Encoding | A leading BOM is rejected and invalid UTF-8 is not completely rejected. | One leading BOM is accepted with the rules above; invalid UTF-8 fails at its first invalid byte. | `internal/lexer/lexer.go:78-101`; `internal/lexer/lexer_test.go:338-348` |
| Newlines | LF, CRLF, and bare CR are treated as line endings. | LF and CRLF are accepted; bare CR is rejected. | `internal/lexer/lexer.go:88-101` |
| Inline comments | Every `#` truncates a raw value, including `a#b`. | Only `#` preceded by horizontal whitespace starts an inline comment; `a#b` remains raw text. | `internal/lexer/lexer.go:109-113`; `internal/parser/classic.go:111-125` |
| Values and keys | Values are trimmed raw strings; quoted keys and dotted paths are not supported. | The exact raw-string and bare-key rules in this document are normative; quoted keys and dotted paths remain rejected. | `internal/parser/classic.go:44-107`; `internal/parser/parser_test.go:30-114` |
| Diagnostics and limits | Diagnostics and resource accounting are implementation-specific and incomplete. | Stable categories, positions, configurable dimensions, and failure positions are defined above. | `internal/parser/parser.go:90-113`; `internal/cfxdata/cfxdata.go:205-230` |
| Lossless rendering | No source-backed syntax document exists. | The language-level identity guarantee is required; edit operations remain governed by Plan 060. | `marshal.go`; `marshal_test.go:225-242` |

## Conformance terms

The words **MUST**, **MUST NOT**, **SHOULD**, **SHOULD NOT**, and **MAY** have the meanings defined
by the specification-governance policy. In this document, a requirement without an explicit
qualification is normative.

The grammar and all CONF language rules are in this document. The EBNF below defines the syntactic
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
3. LF and CRLF line endings are accepted. A bare CR is not a line ending and is rejected.
4. A final line MAY omit its line ending.
5. A `control-scalar` is U+0000 through U+001F or U+007F through U+009F; it includes NUL and DEL.
   Raw control scalars are rejected except U+0009 when matched as horizontal whitespace. LF and
   CRLF are permitted only as line endings. Other Unicode scalars are permitted where the surrounding
   production permits text.

### Positions

- Byte offsets are zero-based offsets into the original input byte sequence. Consequently, an
  offset after an accepted BOM includes the three BOM bytes.
- Lines and columns are one-based.
- A column counts Unicode scalar values, not UTF-8 bytes or display cells. CRLF advances one line
  and one line-ending unit.
- The BOM does not advance the semantic line or column; the first non-BOM scalar is line 1,
  column 1.
- An error is positioned at the first byte or scalar that makes the current production impossible.
  A duplicate or conflict is positioned at the second declaration’s key or section name. The
  first declaration’s position is retained in structured error data when available.

## Grammar

The following grammar is repository EBNF v1. Terminals are Unicode scalar values unless stated
otherwise. `end-of-input` is a zero-width marker and is not an input character.

```ebnf
(* CONF v0.1.0 grammar. *)

unicode-scalar = ? one Unicode scalar in U+0000 through U+10FFFF, excluding U+D800 through U+DFFF ? ;
control-scalar = ? one scalar in U+0000 through U+001F or U+007F through U+009F ? ;
non-control-scalar = ? one unicode-scalar that is not a control-scalar ? ;
hspace-char = " " | "\t" ;
ascii-letter = %x41-5A | %x61-7A ;
digit = %x30-39 ;
line-end = "\n" | "\r\n" ;
end-of-input = ? position immediately after the final input byte ? ;
bom = ? UTF-8 byte sequence EF BB BF ? ;
comment-char = hspace-char | non-control-scalar ;
value-char = non-control-scalar ;
hspace = { hspace-char } ;
nonempty-hspace = hspace-char, { hspace-char } ;
key-start = ascii-letter | "_" | "-" ;
key-char = ascii-letter | digit | "_" | "-" ;
key = key-start, { key-char } ;
raw-value = { value-char } ;
blank-body = hspace ;
comment-body = hspace, "#", { comment-char } ;
inline-comment = nonempty-hspace, "#", { comment-char } ;
section-body = hspace, "[", hspace, key, hspace, "]", [ inline-comment ] ;
assignment-body = hspace, key, hspace, "=", hspace, [ raw-value ], [ inline-comment ] ;
line-body = blank-body | comment-body | section-body | assignment-body ;
line = line-body, line-end ;
final-line = nonempty-hspace | comment-body | section-body | assignment-body ;
document = [ bom ], { line }, [ final-line ], end-of-input ;

(* The raw-value/inline-comment boundary is selected at the first # whose immediately preceding
   source scalar is horizontal whitespace. UTF-8 validity, control-character policy, and source
   positions are defined by this specification. *)
```

## Lexical rules

### Keys

A bare key MUST contain one or more ASCII characters. The first character MUST be an ASCII letter,
underscore, or hyphen. Remaining characters MUST be ASCII letters, decimal digits, underscores, or
hyphens. Keys are case-sensitive. CONF does not reserve the spellings `true`, `false`, or `null`.

Quoted keys are not part of CONF v0.1.0. A quote at key position is an `invalid-key` error rather
than an alternate spelling. Dots are not key characters and therefore cannot form nested paths.

### Whitespace

Horizontal whitespace MAY precede a statement, surround a key, surround the assignment separator,
and surround a section name inside brackets. Horizontal whitespace at both edges of a raw value is
removed semantically. Internal horizontal whitespace is preserved.

Blank lines contain only horizontal whitespace and a line ending, or only horizontal whitespace at
end of input. Blank lines have no semantic effect and are retained by lossless documents.

### Comments

- A `#` after optional indentation starts a full-line comment.
- An inline `#` starts a comment only when it is preceded immediately by horizontal whitespace.
- A `#` without preceding horizontal whitespace is part of the raw value.
- A comment continues through the next LF, the CRLF line ending, or end of input.
- The comment marker, text, indentation, line ending, and placement are retained by a lossless
  document.

The inline rule is evaluated against the original source. Thus, the `#` in a raw value that is
adjacent to a non-whitespace character remains part of that value. In an otherwise empty value,
the marker after separator whitespace is an inline comment and the semantic value is empty; a
marker immediately following `=` is raw text.

The grammar permits the raw-value and inline-comment alternatives to meet at the same source
characters. Implementations MUST resolve that boundary by scanning left to right: the first `#`
whose immediately preceding source scalar is horizontal whitespace begins the comment, and all
preceding source characters belong to raw-value. A `#` without that boundary remains raw text.

## Syntax and semantics

### Document

A document is an ordered sequence of blank lines, comments, section declarations, and assignments.
Statements are processed from left to right.

### Assignments

An assignment has a key, an equals sign, and an optional raw value. The key and equals sign are
required. A missing value is the empty string. A raw value ends at the first line ending or at an
inline comment marker. After comment removal, its horizontal edge whitespace is removed; all
remaining characters and internal whitespace are preserved exactly as the semantic string.

Quotes, backslashes, brackets, braces, commas, colons, and numeric-looking text have no special
value meaning in CONF. They are ordinary raw characters unless they are rejected by the encoding or
control-character rules.

### Sections

A section declaration consists of a non-empty bare key enclosed in brackets. The section name is
trimmed of horizontal whitespace inside the brackets. A section name cannot contain a dot, quote,
bracket, line ending, or control character.

The root table exists before parsing begins. A root assignment adds a key to it. A section selects a
single-level child table. Reopening the same section extends that table. An assignment whose key
already names a table, or a section whose name already names a scalar, fails with
`scalar-table-conflict`.

### Duplicates

Two assignments with the same key in the same table are a `duplicate-key` error, regardless of
whether their source spelling differs in whitespace. The same key may appear once in the root and
once in a section. Repeated section declarations are not duplicates; they select the existing
section and permit new keys. Repeating an assignment in a reopened section is still a duplicate.

## Stable diagnostics

CONF implementations MUST expose a stable category, byte offset, line, and Unicode-scalar column
for positioned parse failures. Diagnostic prose MAY differ. The categories used by this
specification are:

| Category | Use |
|---|---|
| `invalid-utf8` | The first invalid UTF-8 byte. |
| `unexpected-token` | A token cannot begin the required production. |
| `invalid-key` | A key or section name violates the key rules. |
| `duplicate-key` | An assignment duplicates a key in its table. |
| `scalar-table-conflict` | An assignment and section disagree about a name’s kind. |
| `resource-limit` | A configured input, value, entry, string, comment, or output bound is exceeded. |
| `unsupported-representation` | A semantic value cannot be emitted without changing its CONF string value. |
| `invalid-mode` | The caller selects a mode that is not CONF or uses auto selection without a filename. |
| `io-failure` | Explicit file or stream I/O fails. |

The error position is the first offending key, section name, byte, or token according to the rules
above. Error messages MUST NOT be used for conformance comparison.

## Resource limits

CONF identifies these limit dimensions: input bytes, total semantic values, table entries, key
bytes, string bytes, retained comment bytes, and output bytes. Arrays and nesting beyond the root
plus one section level do not apply. The shared contract publishes common defaults and option names
after the three language specifications are approved; this specification defines the accounting
units and failure positions independently of that later harmonization.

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

Canonical encoding serializes semantic CONF documents without comments or source trivia.

1. The output is valid UTF-8 with LF line endings.
2. Root assignments are emitted before sections.
3. Root keys and section names are sorted by decoded UTF-8 bytes in lexicographic order.
4. Assignments within each section are sorted by decoded UTF-8 bytes.
5. Non-empty assignments use exactly one ASCII space on each side of `=`. An empty assignment is
   emitted as `key =` with no trailing horizontal whitespace. Section headers contain no interior
   padding (`[name]`).
6. Root assignments and sections are separated by exactly one empty LF line. Consecutive sections
   are separated by exactly one empty LF line. No leading or trailing empty line is emitted.
7. An empty semantic document encodes as zero bytes. A non-empty document ends with exactly one
   LF.
8. A value is emitted as raw text without quoting or escaping. If that would change the semantic
   string because of edge whitespace, a comment boundary, a line ending, a forbidden control, or
   another unrepresentable byte, canonical encoding fails with `unsupported-representation`.

Canonical output MUST reparse to an equivalent semantic document. Comments are never emitted by
semantic canonical encoding.

## Lossless document contract

A lossless CONF document retains the complete source buffer and the token/trivia ranges needed for
identity rendering. Rendering an unmodified valid document MUST reproduce the input byte-for-byte,
including BOM, line endings, final-newline state, indentation, blank lines, comments, raw value
spelling, and statement order.

The syntax document also retains the semantic projection. Editing behavior, source-slice ownership,
comment association, and invalidation rules are defined by Plan 060; this document only fixes
byte-identical identity rendering for an unmodified valid document. Semantic-only callers are not
required to construct a syntax document.

## Executable examples and coverage

The fixture manifest is [`testdata/spec/conf/manifest.tsv`](../testdata/spec/conf/manifest.tsv).
Each row names an input fixture and its exact expected artifacts. The manifest is consumed directly
by implementation conformance tests; the Go conformance test is planned at the repository root as
`spec_test.go`. No standalone validator command exists.

The conformance corpus
covers root and section assignments, empty and raw values, whitespace, comments, literal comment
markers, duplicates, conflicts, repeated sections, valid and invalid UTF-8, BOM handling, final-line handling,
canonical ordering, lossless identity, and accepted/rejected limit profiles. Every fixture has an exact expected
artifact recorded in the manifest.

## Explicit non-features

CONF v0.1.0 does not define:

- typed scalars, arrays, inline tables, or nested tables;
- quoted keys, quoted values, escape processing, or continuation lines;
- dotted keys or dotted sections;
- colon assignment separators;
- interpolation, imports, environment access, execution, or secret resolution;
- last-write-wins duplicate handling;
- implicit conversion to numbers, booleans, dates, or null.

## Compatibility evidence and versioning

There is no universal `.conf` grammar. The reviewed sources are evidence for the compatibility
boundary, not CONF syntax:

| Source | Owner | Scope and relevant behavior | Disposition and rationale | Review date |
|---|---|---|---|---|
| [Apache configuration files](https://httpd.apache.org/docs/2.4/configuring.html) | Apache Software Foundation | Apache server directives, line continuation, quoting, includes, and expansion. | Adopted only as evidence of one `.conf` family; directive, continuation, include, and expansion semantics are rejected because CONF is a bounded data language. | 2026-08-29 |
| [NGINX Beginner's Guide](https://nginx.org/en/docs/beginners_guide.html) | NGINX / F5 | NGINX directives terminated by semicolons, nested brace blocks, contexts, and hash comments. | Adopted only as evidence of a distinct `.conf` family; directives, semicolons, blocks, and server contexts are rejected because they are application-specific. | 2026-08-29 |

CONF v0.1.0 is closed after approval. Later changes may correct contradictions or clarify text, but
changes to accepted syntax or semantics require a separately approved version.

## Approval record

- Independent specification review: resolved — final repository verification by `docs-verifier`, 2026-08-29; all acceptance criteria and 18 manifest rows passed.
- Adversarial specification review: resolved — final repository verification by `adversarial-docs-reviewer`, 2026-08-29; no remaining CONF specification, fixture, or command contradiction was found.
- Project-owner decision: approved — project-owner instruction to verify and archive Plans 010, 020, 030, and 040, 2026-08-29.
- Conformance impact: 18 manifest-linked fixtures, including invalid UTF-8, deterministic error positions, canonical output, lossless identity, and limit profiles.
- Approved artifact paths: `docs/conf-language-specification.md` and `testdata/spec/conf/`.
