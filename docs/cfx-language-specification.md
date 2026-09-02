---
title: "CFX Language Specification"
status: Approved
created: 2026-08-29
last_updated: 2026-08-29
author: cfx team
language: CFX
version: v0.1.0
---

# CFX Language Specification

This document defines CFX as an independent, deterministic, typed configuration data language.
CFX remains an alpha language in the `v0.x.x` series and may evolve only through the
specification-first process.

The specification is **Approved** and authoritative for CFX v0.1.0. Its fixture IDs in
`testdata/spec/cfx/manifest.tsv` are approved conformance references. Future accepted
syntax or semantic changes require a separately approved version.

## Scope and identity

- The language name is **CFX**, derived from **Config Extended**.
- The conventional file extension is `.cfx`.
- CFX is a configuration data language, not a schema language.
- The root is a string-keyed table.
- The execution model is data-only: parsing does not import files, read the environment,
  interpolate values, execute code, or resolve secrets.
- Filename-based selection is defined by the project mode-selection contract in Plan 050. A memory or stream
  input requires explicit CFX selection.

The grammar and all CFX language rules are in this document. The EBNF below defines the syntactic
productions; the surrounding sections define lexical context, semantics, diagnostics, limits,
canonical encoding, and the language-level lossless identity guarantee. Cross-language API and
editing rules are deliberately governed by Plans 050 and 060 rather than repeated here.

## Implementation evidence (non-normative)

The pre-baseline Go implementation was inspected on 2026-08-29. Its behavior is evidence for
decisions, not a compatibility requirement for CFX.

| Area | Observed pre-baseline behavior | CFX decision | Evidence |
|---|---|---|---|
| Encoding | A leading BOM is rejected and invalid UTF-8 can survive quoted strings. | One leading BOM is accepted under the rules above; invalid UTF-8 fails at its first invalid byte. | `internal/lexer/lexer.go:78-101`; `internal/lexer/lexer_test.go:338-348` |
| Newlines | Bare CR is treated as a line ending. | Only LF and CRLF are accepted. | `internal/lexer/lexer.go:88-101` |
| Keys and paths | Bare ASCII keys and dotted sections exist; quoted keys and dotted assignments do not. | Quoted Unicode keys, literal dots, dotted assignments, and exact path conflicts are specified here. | `internal/parser/extended.go:44-68,341-372`; `internal/parser/parser_test.go:156-170` |
| Comments | Only `#` line comments exist; comments inside compounds are rejected. | `#`, `//`, and non-nested block comments are accepted at the grammar-defined trivia positions. | `internal/lexer/lexer.go:109-113`; `internal/parser/extended.go:230-339` |
| Strings | Basic strings have a limited escape set and multiline strings are absent. | Basic and triple-quoted multiline strings use the escape and delimiter rules above. | `internal/parser/extended.go:148-208`; `internal/parser/parser_test.go:118-143` |
| Numbers | Host conversion does not define portable overflow, underflow, or negative-zero behavior. | Signed 64-bit integers and finite binary64 floats use the exact lexical and conversion rules above. | `internal/parser/extended.go:210-227`; `internal/parser/parser_test.go:145-154` |
| Assertions | A limited set of assertions is validated and discarded. | Eight assertion names are retained as normalized assignment metadata without creating schemas. | `internal/parser/extended.go:70-115,375-399`; `internal/parser/parser_test.go:188-200` |
| Semantic values | The existing parser decodes `null`, arrays, and inline tables, but not under a portable specification. | Null, arrays, inline tables, and their exact depth/value rules are normative here. | `internal/parser/extended.go:118-145,230-339`; `internal/parser/parser_test.go:118-143,202-239` |
| Diagnostics and positions | Errors expose token line/column values; stable categories, byte offsets, Unicode columns, and first-definition positions are not defined. | Stable categories, byte offsets, Unicode columns, and first-definition positions are normative. | `internal/parser/parser.go:90-113`; `internal/cfxdata/cfxdata.go:205-230` |
| Limits | Array and nesting limits are fixed parser constants. | Input, value, table, string, depth, and output accounting are configurable as specified above. | `internal/parser/extended.go:230-235,246-250,279-283` |
| Canonical ordering | The existing marshal path is deterministic but is not the CFX canonical contract. | CFX defines exact section/key ordering, float spelling, escaping, and empty-document behavior. | `marshal.go`; `marshal_test.go:225-242` |
| Lossless rendering | No source-backed syntax document or identity renderer exists. | The language-level identity guarantee is required; edit operations remain governed by Plan 060. | `marshal.go`; `marshal_test.go:225-242` |

The grammar's `end-of-input` terminal is a zero-width marker used only at the end of the
`document` production. `statement-separator` requires a line ending, so a completed top-level
statement cannot be followed by another top-level statement on the same physical line.

## Conformance terms

The words **MUST**, **MUST NOT**, **SHOULD**, **SHOULD NOT**, and **MAY** have the meanings defined
by the specification-governance policy. In this document, a requirement without an explicit
qualification is normative.

## Grammar

The following grammar is repository EBNF v1. Terminals are Unicode scalar values unless stated
otherwise. `end-of-input` is a zero-width marker and is not an input character.

```ebnf
(* CFX v0.1.0 grammar. *)

unicode-scalar = ? one Unicode scalar in U+0000 through U+10FFFF, excluding U+D800 through U+DFFF ? ;
control-scalar = ? one scalar in U+0000 through U+001F or U+007F through U+009F ? ;
non-control-scalar = ? one unicode-scalar that is not a control-scalar ? ;
hspace-char = " " | "\t" ;
line-end = "\n" | "\r\n" ;
end-of-input = ? position immediately after the final input byte ? ;
bom = ? UTF-8 byte sequence EF BB BF ? ;
comment-char = hspace-char | non-control-scalar ;
block-char = ? one LF, CRLF, hspace-char, or non-control-scalar that does not begin "*/" ? ;
string-char = ? one non-control-scalar other than quote or backslash ? ;
multiline-line-end = "\n" | "\r\n" ;
multiline-char = hspace-char | multiline-text-char ;
multiline-text-char = ? one non-control-scalar other than backslash and a double quote that does
                       not begin an unescaped triple-quote sequence ? ;
ascii-letter = %x41-5A | %x61-7A ;
nonzero-digit = %x31-39 ;
digit = %x30-39 ;
hex-digit = digit | %x41-46 | %x61-66 ;
hspace = { hspace-char } ;
line-comment = ( "#" | "/", "/" ), { comment-char } ;
block-comment = "/", "*", { block-char }, "*", "/" ;
trivia = { hspace-char | line-end | line-comment | block-comment } ;
inline-trivia = { hspace-char | block-comment } ;
key-start = ascii-letter | "_" | "-" ;
key-char = ascii-letter | digit | "_" | "-" ;
bare-key = key-start, { key-char } ;
unicode-escape = "u", hex-digit, hex-digit, hex-digit, hex-digit ;
unicode-long-escape = "U", hex-digit, hex-digit, hex-digit, hex-digit,
                      hex-digit, hex-digit, hex-digit, hex-digit ;
escape = %x5C, ( %x22 | %x5C | "b" | "f" | "n" | "r" | "t" |
                  unicode-escape | unicode-long-escape ) ;
basic-string = %x22, { string-char | escape }, %x22 ;
multiline-string = %x22, %x22, %x22, { multiline-char | multiline-line-end | escape },
                   %x22, %x22, %x22 ;
string = multiline-string | basic-string ;
quoted-key = %x22, quoted-key-content, %x22 ;
quoted-key-content = ( string-char | escape ), { string-char | escape } ;
key = bare-key | quoted-key ;
path = key, { inline-trivia, ".", inline-trivia, key } ;
type-name = ascii-letter, { ascii-letter } ;
integer-absolute = "0" | nonzero-digit, { digit } ;
integer = [ "-" ], integer-absolute ;
exponent = ( "e" | "E" ), [ "+" | "-" ], digit, { digit } ;
decimal-float = integer-absolute, ".", digit, { digit }, [ exponent ] ;
exponent-float = integer-absolute, exponent ;
float = [ "-" ], ( decimal-float | exponent-float ) ;
numeric-character = digit | "." | "e" | "E" | "+" | "-" ;
numeric-candidate = numeric-character, { numeric-character } ;
non-finite-literal = "NaN" | "nan" | [ "-" ], ( "Inf" | "inf" | "Infinity" | "infinity" ) ;
boolean = "true" | "false" ;
null = "null" ;
value = string | integer | float | boolean | null | array | inline-table ;
array = "[", trivia, [ value, trivia, { ",", trivia, value, trivia }, [ ",", trivia ] ], "]" ;
pair = key, inline-trivia, "=", trivia, value ;
inline-table = "{", trivia, [ pair, trivia, { ",", trivia, pair, trivia }, [ ",", trivia ] ], "}" ;
section-body = hspace, "[", inline-trivia, path, inline-trivia, "]", inline-trivia, [ line-comment ] ;
assignment-body = hspace, path, inline-trivia, [ ":", inline-trivia, type-name ], inline-trivia,
                  "=", inline-trivia, value, inline-trivia, [ line-comment ] ;
statement = section-body | assignment-body ;
statement-separator = line-end, trivia ;
document = [ bom ], trivia, [ statement, { statement-separator, statement } ], trivia, end-of-input ;

(* non-finite-literal and numeric-candidate are diagnostic-only rejected-token productions. A
   numeric candidate is scanned maximally before classification. Comments, quoted-key emptiness,
   Unicode scalar validation, numeric range behavior, and semantic conflicts are defined above. *)
```

## Encoding and source positions

### Input encoding

1. Input MUST be valid UTF-8.
2. At most one UTF-8 BOM is accepted, and only at byte offset zero. It is excluded from semantic
   content, retained by a lossless document, and omitted by canonical encoding.
3. LF and CRLF line endings are accepted. A bare CR is rejected.
4. A final statement MAY end at end of input without a line ending.
5. A `control-scalar` is U+0000 through U+001F or U+007F through U+009F; it includes NUL and DEL.
   Raw control scalars are rejected except U+0009 in horizontal whitespace or a multiline body, and
   LF/CRLF in line-ending positions. A defined escape may represent a control character semantically.

### Positions

- Byte offsets are zero-based offsets into the original input byte sequence. An offset after an
  accepted BOM includes the three BOM bytes.
- Lines and columns are one-based.
- A column counts Unicode scalar values, not UTF-8 bytes or display cells. CRLF advances one line
  and one line-ending unit.
- The BOM does not advance the semantic line or column; the first non-BOM scalar is line 1,
  column 1.
- A lexical error is positioned at the first offending byte. A syntax error is positioned at the
  first token that makes the production impossible. Duplicate declarations are positioned at the
  second key or section path; the first-definition position is retained in structured error data.

## Lexical rules

### Whitespace and comments

Whitespace is permitted wherever the grammar uses `trivia` or `inline-trivia`.

- `#` and `//` begin line comments. A line comment ends immediately before LF, CRLF, or end of
  input. A line comment is recognized only where whitespace is permitted.
- `/*` begins a block comment and the first following `*/` ends it. Block comments do not nest and
  may contain LF or CRLF. An unterminated block comment is an `unexpected-token` error positioned
  at its opening delimiter.
- A stray `*/` outside a block comment is an `unexpected-token` error positioned at the `*`.
- Comment markers inside basic strings, multiline strings, and quoted keys are literal characters.
- Comments may occur between tokens and inside arrays and inline tables wherever `trivia` is
  allowed.

### Keys and paths

A bare key starts with an ASCII letter, underscore, or hyphen and continues with ASCII letters,
decimal digits, underscores, or hyphens. Bare keys are case-sensitive. The words `true`, `false`,
and `null` are reserved as value literals when a value is expected but remain valid bare keys in key
position.

A quoted key is a basic double-quoted string used as one key component. Its decoded content MUST be
non-empty and MUST NOT contain a control character. Bare and quoted components that decode to the
same Unicode scalar sequence identify the same semantic key. A dot inside a quoted key is literal;
it does not split a path. Quoted keys are never multiline.

A path is one or more key components separated by dots. Dots and surrounding inline trivia are
separators only outside quoted keys. A path component may therefore contain a literal dot only
when it is quoted.

### Strings

Basic strings use double quotes and cannot contain raw line endings. Multiline strings use exactly
three double quotes as both delimiters and may contain LF and CRLF. The first unescaped triple
quote closes a multiline string. There is no indentation stripping: every source scalar between
the delimiters is part of the string after line-ending normalization.

At a string value position, the lexer tests the triple-double-quote delimiter before the basic
double-quote delimiter. This longest-delimiter rule makes `""""""` one empty multiline string;
it is not three empty basic strings. An incomplete triple-quote prefix is diagnosed as an
`invalid-string` rather than being reinterpreted as a basic string. At a quoted-key position only
the basic delimiter is available.

The valid escapes in both string forms are backslash, double quote, `b`, `f`, `n`, `r`, `t`,
`u` followed by four hexadecimal digits, and `U` followed by eight hexadecimal digits. The Unicode
escape value MUST be a Unicode scalar and MUST NOT be a surrogate. An unknown escape, malformed
hexadecimal sequence, lone surrogate, or out-of-range scalar is an `invalid-escape` positioned at
the introducing backslash. Raw control characters are rejected in basic strings and keys; the
multiline body additionally permits raw U+0009 tab, as specified by `multiline-char`. Other raw
controls are `invalid-string` errors positioned at the offending scalar. A missing closing delimiter
is an `invalid-string` positioned at its opening delimiter. Escaping one quote prevents it from
contributing to a closing triple-quote sequence.

When a string delimiter has no matching closing delimiter, the `invalid-string` position is the
opening delimiter. A raw LF or CRLF inside a basic string is instead positioned at that line-ending
scalar. This distinction keeps unterminated multiline strings deterministic even when end of input
follows a valid multiline body prefix.

## Semantic values

CFX has these semantic value kinds:

| Kind | Definition |
|---|---|
| string | A valid UTF-8 string of Unicode scalars. |
| integer | A signed 64-bit integer. |
| float | A finite IEEE 754 binary64 value, including a distinguishable negative zero. |
| boolean | `true` or `false`. |
| null | The single literal `null`. |
| array | An ordered heterogeneous sequence of values. |
| table | A string-keyed collection of values. Tables are semantically unordered. |

Syntax documents retain source order and representation. Semantic tables do not.

## Numbers

Integers are base-ten, optionally negative, with no leading zero except the single digit zero. A
plus sign, hexadecimal prefix, octal prefix, binary prefix, underscore, decimal point, or exponent
does not belong to an integer.

Floats require either a decimal point followed by at least one digit or an exponent. A decimal
point is preceded by at least one digit. The exponent has an optional sign and at least one digit.
Leading zeros are not allowed in the integer part except for zero. A trailing decimal point and a
leading decimal point are invalid.

Numeric text is converted using correctly rounded round-to-nearest, ties-to-even binary64
conversion. An integer outside signed 64-bit range is `integer-overflow`. A float whose result is
non-finite is `non-finite-float`. A nonzero finite mathematical value that rounds to zero is
`float-underflow`; subnormal results that do not round to zero are permitted. Non-finite spellings
are not values and produce `non-finite-float` when recognized in value position. The exact
case-sensitive reserved spellings are `NaN`, `nan`, `Inf`, `inf`, `Infinity`, and `infinity`, with
an optional leading `-` for the infinity spellings. Other spellings, including `INF` and a leading
`+`, are not non-finite literals and are diagnosed according to the ordinary token rules. Negative
zero is preserved for a float and is not interchangeable with positive zero in float equality or
canonical output.

The `non-finite-literal` grammar production exists only so the lexer can recognize and classify a
reserved rejected token; it never produces a semantic value or a successful parse.

At a value position, a numeric-looking candidate is scanned maximally before classification: the
candidate includes the optional sign and contiguous ASCII digits, decimal point, and exponent
characters that could belong to one numeric token. A candidate is never accepted as a valid prefix
while leaving a numeric character to be parsed as a separate token. Therefore `01` is one invalid
numeric candidate and reports `invalid-number` at its first digit, not an unexpected trailing `1`.
The same maximal-token rule applies before reporting integer overflow, float underflow, or
non-finite-float.

## Syntax and document semantics

### Documents and statements

A document contains sections, assignments, whitespace, and comments. A top-level assignment or
section declaration ends at LF, CRLF, or end of input. Compound values may contain line endings and
comments internally. A second top-level statement cannot begin on the same line after a completed
statement.

### Assignments

An assignment consists of a path, an optional local type assertion, `=`, and one value. The path
identifies the containing table and leaf key. Missing intermediate tables are created for dotted
assignments and section paths. An assignment at an existing leaf is a `duplicate-key` error,
including when the source spelling of an equivalent quoted or bare key differs.

Assignments retain their optional type assertion as declaration metadata. The assertion does not
change the underlying value kind and does not declare a schema.

### Sections

A section header consists of a path enclosed in brackets. It selects or creates an open table at
that path. Reopening a section selects the same table and permits assignments not already present.
Section paths are not assignments and do not create a value at a leaf beyond the table itself.

A table created by a section or dotted assignment may be extended. An inline-table value is a
closed table value and cannot be reopened or extended by a later section or dotted assignment; such
a declaration is `duplicate-or-conflicting-section`. A scalar or array at an intermediate path
causes `scalar-table-conflict` when a child path or section requires a table.

### Arrays

Arrays are ordered and may contain any CFX value, including nested arrays and tables. Elements are
separated by commas. A final comma before the closing bracket is optional. Whitespace and all
comment forms are allowed between the opening delimiter, elements, commas, and closing delimiter.
An omitted element, doubled comma, or missing closing delimiter is an `unexpected-token` error.

### Inline tables

Inline tables contain comma-separated key/value pairs enclosed in braces. Keys are single path
components; dotted keys are not permitted inside an inline table. A final comma is optional.
Keys are compared after decoding, and duplicates are `duplicate-key` errors. Whitespace and all
comment forms are allowed at the full-trivia gaps between delimiters, pairs, values, and commas.
The gap between an inline-table key and its `=` uses inline trivia, so only horizontal whitespace
and block comments are allowed there. An inline table is a table value for type-assertion purposes
but remains a closed table for section/path updates.

## Type assertions

An assertion follows a path, is separated by a colon, and is local to that assignment. Assertion
names are ASCII and case-insensitive. The semantic document stores the lowercase name; lossless
rendering retains the original spelling. The supported names and accepted kinds are:

| Assertion | Accepted value kinds |
|---|---|
| `string` | string |
| `int` | integer |
| `float` | float, or an integer exactly representable as binary64 |
| `bool` | boolean |
| `number` | integer or float |
| `null` | null |
| `array` | array |
| `table` | table, including an inline table value |

Assertions validate without coercion. An integer accepted by `float` remains an integer. An
integer is exactly representable as binary64 only when conversion to binary64 and conversion back
to signed integer reproduce the original value. A known assertion applied to another kind is a
`type-assertion-mismatch` positioned at the assertion name. An unknown assertion is an
`unknown-type-assertion` positioned at its name. Value equality ignores assertions; document
equivalence and canonical document output include the normalized assertion.

## Duplicate and conflict rules

- A repeated assignment to the same table and key is `duplicate-key`.
- Reopening a section-created table is allowed.
- A section or dotted assignment that targets a closed inline table is
  `duplicate-or-conflicting-section`.
- A scalar or array used as a table path component is `scalar-table-conflict`.
- A table and a scalar cannot occupy the same semantic leaf.
- Duplicate keys inside an inline table are `duplicate-key`.
- The first-definition position is included in structured duplicate and conflict diagnostics.

## Stable diagnostics

CFX implementations MUST expose a stable category, byte offset, line, and Unicode-scalar column
for positioned parse failures. Diagnostic prose MAY differ. The categories used by this
specification are:

| Category | Use |
|---|---|
| `invalid-utf8` | The first invalid UTF-8 byte. |
| `unexpected-token` | A token cannot begin the required production, including malformed compounds or comments. |
| `invalid-key` | A key component violates bare or quoted-key rules. |
| `invalid-string` | A string is unterminated or contains a forbidden raw character. |
| `invalid-escape` | A string escape or Unicode scalar escape is invalid. |
| `invalid-number` | Numeric text violates the lexical grammar. |
| `integer-overflow` | An integer is outside signed 64-bit range. |
| `float-underflow` | A nonzero finite float rounds to zero. |
| `non-finite-float` | A float conversion is non-finite or an explicit non-finite spelling is used. |
| `duplicate-key` | An assignment duplicates a key in its table. |
| `duplicate-or-conflicting-section` | A section/path targets a closed table or otherwise repeats a section declaration incompatibly. |
| `scalar-table-conflict` | A scalar or array conflicts with a required table path. |
| `type-assertion-mismatch` | A known assertion does not accept the assigned value kind. |
| `unknown-type-assertion` | An assertion name is not supported. |
| `resource-limit` | A configured input, depth, value, entry, string, comment, or output bound is exceeded. |
| `unsupported-representation` | A semantic value cannot be emitted without changing its CFX meaning. |
| `invalid-mode` | The caller selects a mode that is not CFX or uses auto selection without a filename. |
| `io-failure` | Explicit file or stream I/O fails. |

## Resource limits

CFX applies these limit dimensions: input bytes, nesting depth, total semantic value nodes, table
entries, array elements, decoded string bytes, decoded key bytes, retained comment bytes, and
output bytes. Common default values and public option names are finalized by Plan 050 after the
language specifications are approved; the accounting below is independent of that later
harmonization.

- The root table is structural. Every scalar, array, inline table, and path-created table below it
  counts as one semantic value node exactly once.
- Each table assignment counts one table entry. Inline-table entries count in the inline table’s
  table-entry total as well as in the total value-node accounting for their values.
- Each array element counts toward the array-element limit of its containing array.
- Nesting depth counts container transitions below the root; an array or table value at the first
  level has depth one.
- String and key limits count UTF-8 bytes after escape decoding. Input and retained-comment limits
  count source bytes, including an accepted BOM where applicable.
- Output limits count bytes before canonical or lossless output is returned.
- A limit MUST be checked before the allocation or append that would exceed it.

For an input-byte limit, failure is positioned at the first input byte whose inclusion would exceed
the limit. For nesting depth, failure is positioned at the opening delimiter or path-created table
transition whose inclusion would exceed the limit. For the other limits, failure is positioned at
the token or source range whose accounting would exceed the limit.
The conformance corpus uses the `small-input` accepted profile and the `one-byte-input` rejected profile
to exercise the input-byte boundary; these conformance profiles do not establish the shared default
values finalized by Plan 050.

## Canonical encoding

Canonical encoding serializes the semantic document without comments or source trivia.

1. Output is valid UTF-8 with LF line endings.
2. At every table level, direct assignments are emitted before child section tables.
3. Direct assignments and child paths are each sorted by decoded key components using lexicographic
   UTF-8 byte order. Section paths compare component by component.
4. Every open child table, whether created by a section or by a dotted assignment, is emitted using
   a canonical section header. Dotted assignments are therefore normalized into their path-created
   table and leaf assignment representation. Structural parent tables introduced only to reach a
   descendant are not emitted as empty sections; the descendant section header carries the full path.
   A table-valued direct assignment is emitted as an inline table; closed inline tables are never
   converted into sections.
5. Bare keys are used when representable; otherwise canonical basic quoted keys use minimal
   escaping. Quoted and bare spellings of equal decoded keys therefore canonicalize identically.
   Section headers contain no interior padding (`[path]`), and path dots have no surrounding padding.
6. Assignments use exactly one ASCII space on each side of `=`. A type assertion, when present, is
   adjacent to its path with `:` and is emitted using a lowercase assertion name.
7. Booleans and null use lowercase spellings.
8. Arrays use comma-space separators, no trailing comma, and no interior padding except where a
   multiline value is required. Inline tables use `key = value` pairs, a single space after `{`
   and before `}` when nonempty, comma-space separators, and no trailing comma.
9. Basic strings are used when the semantic string contains no LF. A string containing LF uses the
   canonical multiline form with LF body line endings and no indentation stripping. Basic-string
   escapes are minimal. In multiline bodies, every `"` and `\\` is escaped, control characters use
   the defined lowercase names, and Unicode escapes use uppercase hexadecimal digits. This rule is
   deterministic even when quote characters occur adjacent to the closing delimiter.
10. Finite floats use the shortest decimal representation that round-trips to the same binary64
      under round-to-nearest, ties-to-even, subject first to the required notation selected below.
      The notation rule takes precedence over total character length: fixed notation is used for
      decimal exponents from -6 through 20 inclusive, and scientific notation is used otherwise.
      Within the selected notation, ties choose the shortest representation and then the
      lexicographically smallest normalized spelling. A normalized candidate has no leading zeros
      in its significand, no trailing fractional zeros, a lowercase `e` when scientific notation is
      used, no leading plus sign, and no leading zeros in its exponent. A scientific notation
      spelling has one digit before the decimal point. Fixed notation places the decimal point
      according to the selected decimal exponent and retains `.0` when its fractional part would
      otherwise be empty. A float spelling always contains a decimal point or exponent. Negative
      zero is emitted as `-0.0`.
11. At each document level, direct-assignment output and child-section output are separated by
    exactly one empty LF line. Consecutive section blocks are separated by exactly one empty LF line.
    No leading or trailing empty line is emitted.
12. An empty document encodes as zero bytes. A non-empty document ends with exactly one LF.

Canonical output MUST reparse to an equivalent document. It MUST fail with
`unsupported-representation` if a value cannot be encoded without changing its semantic kind or
value.

## Lossless document contract

A lossless CFX document retains the complete source buffer and concrete syntax information needed
for byte-identical identity rendering. Rendering an unmodified valid document MUST preserve:

- the BOM and exact line endings;
- final-newline presence, whitespace, blank lines, and comments of all three forms;
- source order, key spelling, quote style, escape spelling, and numeric lexemes;
- section versus dotted-assignment representation;
- array and inline-table layout, comments, and trailing commas;
- multiline-string delimiters, body bytes, and type-assertion spelling.

The semantic projection retains normalized assertion metadata but does not retain source trivia.
Editing, comment association, source-slice ownership, and invalidation rules are defined by Plan 060;
this document only fixes byte-identical identity rendering for an unmodified valid document.
Semantic-only callers are not required to construct a syntax document.

## Executable examples and coverage

The fixture manifest is [`testdata/spec/cfx/manifest.tsv`](../testdata/spec/cfx/manifest.tsv).
Each row names an input fixture and its exact expected artifacts. The manifest is consumed directly
by implementation conformance tests; the Go conformance test is planned at the repository root as
`spec_test.go`. No standalone validator command exists.

The conformance corpus covers
all scalar kinds, numeric boundaries, quoted Unicode keys, literal dots, dotted paths and sections,
arrays, inline tables, trailing commas, all eight assertion names, positive and negative assertion
cases, exact integer-to-float boundaries, assertion mismatches and unknown names, all comment forms,
all defined escape families and Unicode scalar boundaries, multiline strings, duplicate and path
conflicts, invalid strings, numbers, valid and invalid UTF-8, BOM handling, canonical ordering, lossless identity, and
limit profiles. Every fixture has an exact expected artifact recorded in the manifest.

## Explicit non-features

CFX v0.1.0 does not define:

- schemas, struct declarations, inheritance, or implicit table merging;
- imports, includes, environment access, interpolation, or secret resolution;
- expressions, functions, conditionals, or executable directives;
- implicit dates, durations, or other value kinds;
- automatic string-to-number conversion;
- non-finite numeric values;
- implementation-specific custom tags;
- incremental stream parsing without a separately approved stream contract.

## Versioning and evolution

CFX v0.1.0 is the initial evolving baseline. Future additive or intentionally breaking changes use
a new `v0.x.0` document and describe their differences from the previous version. A clarification
that does not change accepted semantics may use a correction release. No implementation may add
syntax outside this specification-first process, and every new feature requires updated grammar,
semantics, canonical and lossless rules, diagnostics, limits, and conformance cases.

## Approval record

- Independent specification review: resolved — final repository verification by `docs-verifier`, 2026-08-29; all acceptance criteria and 55 manifest rows passed.
- Adversarial specification review: resolved — final repository verification by `adversarial-docs-reviewer`, 2026-08-29; the float-notation contradiction and implementation-evidence gap were resolved, with no remaining findings.
- Project-owner decision: approved — project-owner instruction to verify and archive Plans 010, 020, 030, and 040, 2026-08-29.
- Conformance impact: 55 manifest-linked fixtures, including all eight assertion names, numeric boundaries, invalid UTF-8, comment forms, canonical float notation, lossless identity, and limit profiles.
- Approved artifact paths: `docs/cfx-language-specification.md` and `testdata/spec/cfx/`.
