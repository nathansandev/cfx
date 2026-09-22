---
title: "CONF Language Specification"
status: Approved
created: 2026-08-29
last_updated: 2026-09-03
author: cfx team
language: CONF
version: v0.1.0
---

# CONF Language Specification

This document defines the repository-owned CONF language. It is a conservative, line-oriented
configuration language and does not define application-specific directive languages.

The specification is **Approved** and is the complete, self-contained authority for CONF v0.1.0.
Its executable specification fixtures are the flat files in
`tests/fixtures/spec/conf/{valid,invalid,canonical,lossless,limits}/`. Future accepted syntax or
semantic changes require a separately approved version.

This document contains the CONF grammar, lexical rules, semantic values and declaration rules,
diagnostics, resource accounting, and textual encodings. It is complete for CONF. It does not
define host-language APIs or application behavior.

## Scope and identity

- The language name is **CONF**.
- CONF is a repository-owned closed configuration language for `.conf` files (v0.1.0).
- CONF is not a profile of CFX and not an alias for any external `.conf` dialect.
- CONF values are strings and tables only.
- The root is a string-keyed table.
- Sections select one level of named tables. A section may be reopened to add new assignments.
- CONF has no typed values, arrays, nested or dotted sections, includes, interpolation, execution,
  or schema declarations.

CONF is intentionally narrower than application-specific directive, shell, server, and registry
configuration languages. There is no universal `.conf` grammar and no claim of compatibility with
Apache, NGINX, or other external families. The compatibility boundary is summarized in the
compatibility section below. The source notes used during authoring are cached locally in
`tmp/web-references/`.

## Implementation evidence (non-normative)

The pre-baseline Go implementation was inspected on 2026-08-29. Its behavior is evidence for
decisions, not a compatibility requirement for CONF.

| Area | Observed pre-baseline behavior | CONF decision | Evidence |
|---|---|---|---|
| Encoding | A leading BOM is rejected and invalid UTF-8 is not completely rejected. | One leading BOM is accepted with the rules above; invalid UTF-8 fails at its first invalid byte. | `internal/lexer/lexer.go:78-101`; `internal/lexer/lexer_test.go:338-348` |
| Newlines | LF, CRLF, and bare CR are treated as line endings. | LF and CRLF are accepted; bare CR is rejected. | `internal/lexer/lexer.go:88-101` |
| Inline comments | Every `#` truncates a raw value, including `a#b`. | Only `#` preceded by horizontal whitespace starts an inline comment; `a#b` remains raw text. | `internal/lexer/lexer.go:109-113`; `internal/parser/classic.go:111-125` |
| Values and keys | Values are trimmed raw strings; quoted keys and dotted paths are not supported. | The exact raw-string and bare-key rules in this document are normative; quoted keys and dotted paths remain rejected. | `internal/parser/classic.go:44-107`; `internal/parser/parser_test.go:30-114` |
| Diagnostics and limits | Diagnostics and resource accounting are implementation-specific and incomplete. | Stable categories, positions, configurable dimensions, and failure positions are defined above. | `internal/parser/parser.go:90-113`; `internal/cfxdata/cfxdata.go:205-230` |
| Source-preserving rendering | No source-preserving identity renderer exists. | Source-preserving rendering is defined below; editing is outside this language specification. | `marshal.go`; `marshal_test.go:225-242` |

## Conformance terms

The words **MUST**, **MUST NOT**, **SHOULD**, **SHOULD NOT**, and **MAY** have the meanings defined
by the specification-governance policy. In this document, a requirement without an explicit
qualification is normative.

The grammar and all CONF language rules are in this document. The EBNF below defines the syntactic
productions; the surrounding sections define lexical context, semantics, diagnostics, resource
accounting, canonical encoding, and source-preserving rendering. Host APIs and editing operations
are outside the language definition.

The grammar's `document` production treats a final statement without a line ending as `final-line`.
The `end-of-input` terminal is a zero-width marker used only at the end of that production; it is not
an input character and is never placed inside a repetition.

## Semantic model

### Permitted value kinds

The following lowercase ASCII identifiers are the stable CONF value-kind spellings. They are
identifiers, not host-language enum ordinals. Implementations MAY use native enum or class names
internally, but any portable API, diagnostic, fixture, or serialized semantic result that names a
CONF value kind MUST use one of these spellings.

| Stable identifier | Meaning | Produced by CONF |
|---|---|---|
| `string` | A valid UTF-8 sequence representing Unicode scalars. | yes |
| `table` | A string-keyed collection of values. | structural |

CONF assignments produce `string` values only. The root table and the one-level section tables
exist in the semantic projection but are not values produced by a CONF assignment.

CONF does not produce `integer`, `float`, `boolean`, `null`, or `array` values. Those identifiers
are not CONF value kinds. The model is deliberately finite. It has no date, duration, bytes,
expression, schema, executable, or implementation-defined custom kind. A later kind requires a
governed language change.

### Semantic result

The semantic result of a valid CONF document is a root `table` containing the string values and
table structure defined by this specification. Tables have no semantic order.

Comments, whitespace, source order, and source spelling are not part of CONF semantic values. A
source-preserving representation MAY retain those details, but this specification does not define
its data structures or editing operations.

### Equality

CONF value equality is recursive and type-sensitive:

- Two `string` values are equal only when their decoded Unicode scalar sequences are identical.
- Two `table` values are equal when they have the same decoded key set and each corresponding
  value is equal. Table insertion or source order is ignored.

There is no coercion in value equality. A CONF value is never compared as a number, Boolean, or
other non-string kind.

### Semantic equivalence

Two valid CONF documents are semantically equivalent when their semantic results compare equal:

- The root tables and all values are compared using the rules above.
- Whitespace, comments, line endings, statement order, and other source trivia are ignored.
- Application context and host implementation are not part of the semantic result.

## Encoding and source positions

### Input encoding

1. Input MUST be valid UTF-8.
2. At most one UTF-8 BOM is accepted, and only at byte offset zero. The BOM is excluded from
    semantic content, retained by source-preserving rendering, and omitted by canonical encoding.
3. LF and CRLF line endings are accepted. A bare CR is not a line ending and is rejected.
4. A final line MAY omit its line ending.
5. A `control-scalar` is U+0000 through U+001F or U+007F through U+009F; it includes NUL and DEL.
   Raw control scalars are rejected except U+0009 when matched as horizontal whitespace. LF and
   CRLF are permitted only as line endings. Other Unicode scalars are permitted where the surrounding
   production permits text.

### Positions

Every positioned parse failure MUST identify a zero-based byte offset, a one-based source line,
and a one-based column counted in Unicode scalar positions rather than UTF-8 bytes or display
cells. A position is either present with all three values or absent.

Byte offsets include the three bytes of an accepted UTF-8 BOM. The BOM does not advance semantic
line or column numbering, so the first non-BOM scalar is line 1, column 1. LF advances one line;
CRLF advances one line and consumes one line-ending unit. A final end-of-input position is allowed
at offset equal to the input length. For an invalid byte that is not a Unicode scalar, its
column is the next scalar position after the complete valid scalars on that line.

The first offending position is selected from the original source, before semantic trimming.
An error is positioned at the first byte or scalar that makes the current production impossible.
A duplicate or conflict is positioned at the second declaration's key or section name, not the
first; the source position of the first declaration is retained when one exists. A resource-profile
failure is positioned before the source range whose accounting would exceed the selected profile.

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
end of input. Blank lines have no semantic effect and may be retained by a source-preserving
representation.

### Comments

- A `#` after optional indentation starts a full-line comment.
- An inline `#` starts a comment only when it is preceded immediately by horizontal whitespace.
- A `#` without preceding horizontal whitespace is part of the raw value.
- A comment continues through the next LF, the CRLF line ending, or end of input.
- The comment marker, text, indentation, line ending, and placement may be retained by a
  source-preserving representation.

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
for positioned parse failures. Diagnostic prose MAY differ. Category comparison MUST use the
identifier, never diagnostic prose, localization, or host exception text. No numeric ordering of
these categories is portable. The category names below are the exact CONF spellings.

| Stable category | Use | Required source target or position |
|---|---|---|
| `invalid-utf8` | The first invalid UTF-8 byte. | The first invalid byte. |
| `unexpected-token` | A token cannot begin the required production. | The first token or scalar that makes the production impossible. |
| `invalid-key` | A key or section name violates the key rules. | The first offending key byte/scalar or delimiter selected by this specification. |
| `duplicate-key` | An assignment duplicates a key in its table. | The second declaration's key. The first declaration position is required in the diagnostic when it exists. |
| `scalar-table-conflict` | An assignment and section disagree about a name’s kind. | The second conflicting key or section name. The first declaration position is required when it exists. |
| `resource-limit` | An explicitly selected resource profile is exceeded. | The first byte, declaration, token, or source range whose accounting would exceed the profile. |
| `unsupported-representation` | A semantic value cannot be emitted without changing its CONF string value. | No source position is required. |

A CONF parser MUST NOT emit any other category spelling. In particular, CONF has no quoted-string
production, so `invalid-string` and `invalid-escape` do not apply.

Error messages MUST NOT be used for specification comparison.

## Resource accounting

Resource limits do not change CONF grammar or semantic values. An explicit specification profile MAY
impose finite limits. This specification defines the logical accounting and failure positions used
when such a profile is selected; profile defaults and configuration interfaces are not language
rules.

### Accounting rules

The following counters are logical counters, not host allocation sizes:

- **Input bytes** count the complete original input, including an accepted BOM. A selected profile
  rejects at the first input byte whose inclusion would exceed its limit. Input accounting is
  independent of decoded string or key expansion.
- **Nesting depth** does not apply. CONF rejects constructs beyond the specified root plus one
  section level and does not use this dimension.
- **Total values** count each semantic value node once, before it is stored. Each assignment
  contributes one `string`; the root and one-level section tables are structural and do not
  contribute a value node. Comments, whitespace, and source delimiters do not count.
- **Table entries** count each key/value member inserted into any semantic table once, in one
  global document counter. Reopening a section adds only new members. A duplicate does not create
  a successful member. The root table itself is not an entry.
- **Array elements** do not apply. CONF has no arrays.
- **String bytes** count UTF-8 bytes in decoded semantic string values after CONF edge trimming.
  The count is global across the document; an empty string contributes zero.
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
2. Root assignments are emitted before sections.
3. Root keys and section names are sorted by decoded UTF-8 bytes in lexicographic order.
4. Assignments within each section are sorted by decoded UTF-8 bytes.
5. Non-empty assignments use exactly one ASCII space on each side of `=`. An empty assignment is
   emitted as `key =` with no trailing horizontal whitespace. Section headers contain no interior
   padding (`[name]`).
6. Root assignments and sections are separated by exactly one empty LF line. Consecutive sections
   are separated by exactly one empty LF line. No leading or trailing empty line is emitted.
7. An empty semantic result encodes as zero bytes. A non-empty document ends with exactly one
   LF.
8. A value is emitted as raw text without quoting or escaping. If that would change the semantic
   string because of edge whitespace, a comment boundary, a line ending, a forbidden control, or
   another unrepresentable byte, canonical encoding fails with `unsupported-representation`.

Canonical output MUST reparse to an equivalent semantic result. Comments are never emitted by
semantic canonical encoding.

## Source-preserving rendering

Source-preserving rendering is separate from the semantic result. If an implementation provides it,
rendering an unmodified valid CONF source MUST reproduce the input byte-for-byte,
including BOM, line endings, final-newline state, indentation, blank lines, comments, raw value
spelling, and statement order.

The semantic result does not include source trivia. This specification does not define
source-preserving data structures or editing operations.

## Executable examples and coverage

The executable fixture corpus is the five flat category directories under
[`tests/fixtures/spec/conf/`](../tests/fixtures/spec/conf/). A source file and its artifacts are
sibling files with one stem. Valid cases use `<stem>.expected.values`, invalid cases use
`<stem>.expected.error`, canonical cases use both expected values and `<stem>.expected.output`,
ordinary lossless cases use expected output, and limits cases use `<stem>.limits` plus expected
values or an expected error. An optional lossless modification case also carries
`<stem>.changes` together with post-change `<stem>.expected.values` and
`<stem>.expected.output`. The `.changes` file holds plain-text configuration-modification
instructions for a host configuration-modification API; it is not CONF grammar. The Go
language-local specification test scans these directories deterministically; there is no separate
index or validator command.

The specification corpus covers root and section assignments, empty and raw values, whitespace,
comments, literal comment markers, duplicates, conflicts, repeated sections, valid and invalid UTF-8,
BOM handling, final-line handling, canonical ordering, source-preserving identity, optional
configuration-modification cases under lossless, and accepted/rejected limit settings. Every source
has its expected artifact beside it.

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

- Independent specification review: resolved — final repository verification by `docs-verifier`, 2026-08-29; all acceptance criteria and 18 fixture cases passed.
- Adversarial specification review: resolved — final repository verification by `adversarial-docs-reviewer`, 2026-08-29; no remaining CONF specification, fixture, or command contradiction was found.
- Project-owner decision: approved — project-owner instruction to verify and archive Plans 010, 020, 030, and 040, 2026-08-29.
- Conformance impact: 18 fixture cases, including invalid UTF-8, deterministic error positions, expected canonical output, lossless identity, and per-case limit settings.
- Approved artifact paths: `docs/conf-language-specification.md` and `tests/fixtures/spec/conf/`.
- Language-boundary correction: 2026-09-03 — application integration, host binding, profile
  configuration, API error context, and editing architecture were removed from this specification.
