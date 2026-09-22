---
title: "CFX Language Specification"
status: Approved
created: 2026-08-29
last_updated: 2026-09-22
author: cfx team
language: CFX
---

# CFX Language Specification

This document defines CFX as an independent, deterministic, typed configuration data language.
CFX remains an alpha language and may evolve only through the specification-first process.

The specification is **Approved** and is the complete, self-contained authority for CFX. Its
executable specification fixtures are the flat files in
`tests/fixtures/spec/cfx/{valid,invalid,canonical,lossless,limits}/`. Future accepted syntax or
semantic changes require a separately approved specification change.

This document contains the CFX grammar, lexical rules, semantic values and declaration rules,
diagnostics, resource accounting, and textual encodings. It is complete for CFX. It does not
define host-language APIs or application behavior.

## Scope and identity

- The language name is **CFX**, derived from **Config Extended**.
- CFX is the evolving repository-owned configuration data language for `.cfx` files.
- CFX is a configuration data language, not a schema language.
- CONF and INI are separate closed languages in the same library family; CFX is not a superset
  claim over external `.conf` or `.ini` dialects.
- The root is a string-keyed table.
- The execution model is data-only: parsing does not import files, read the environment,
  interpolate values, execute code, or resolve secrets.

The grammar and all CFX language rules are in this document. The EBNF below defines the syntactic
productions; the surrounding sections define lexical context, semantics, diagnostics, resource
accounting, canonical encoding, and source-preserving rendering. Host APIs and editing operations
are outside the language definition. CFX includes anonymous array-of-tables sections with the
entry-boundary rules defined below.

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
| Source-preserving rendering | No source-preserving identity renderer exists. | Source-preserving rendering is defined below; editing is outside this language specification. | `marshal.go`; `marshal_test.go:225-242` |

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
(* CFX grammar. *)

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
array-section-body = hspace, "[", "[", inline-trivia, path, inline-trivia, "]", inline-trivia,
                     "]", inline-trivia, [ line-comment ] ;
array-separator-body = hspace, "-", "-", "-", inline-trivia, [ line-comment ] ;
assignment-body = hspace, path, inline-trivia, [ ":", inline-trivia, type-name ], inline-trivia,
                   "=", inline-trivia, value, inline-trivia, [ line-comment ] ;
statement = array-section-body | array-separator-body | section-body | assignment-body ;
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
    content, retained by source-preserving rendering, and omitted by canonical encoding.
3. LF and CRLF line endings are accepted. A bare CR is rejected.
4. A final statement MAY end at end of input without a line ending.
5. A `control-scalar` is U+0000 through U+001F or U+007F through U+009F; it includes NUL and DEL.
   Raw control scalars are rejected except U+0009 in horizontal whitespace or a multiline body, and
   LF/CRLF in line-ending positions. A defined escape may represent a control character semantically.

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
escape decoding. A lexical error is positioned at the first offending byte. A syntax error is
positioned at the first token that makes the production impossible. Duplicate and conflict
diagnostics are positioned at the start of the second declaration path, not at the first
declaration or at the leaf or later component where the conflict is discovered. For a dotted
assignment, the path starts at its first key component. For a section path, it starts at the first
key component after the opening bracket. The source position of the first declaration is retained
when one exists. A resource-profile failure is positioned before the allocation or append that
would exceed the selected profile.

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

At a CFX statement position, a bare scan that consists of exactly three hyphens is the `---`
array-entry separator punctuation. The scan is maximal before classification. Consequently
`--- = 5` is not an assignment, while `---- = 5` and `---abc = 5` remain assignments with bare
keys. This punctuation rule is CFX-specific; CONF and INI retain their existing lexers.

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

The following lowercase ASCII identifiers are the stable CFX value-kind spellings. They are
identifiers, not host-language enum ordinals. Implementations MAY use native enum or class names
internally, but any portable API, diagnostic, fixture, or serialized semantic result that names a
value kind MUST use one of these spellings. A fixture record such as an assertion metadata record
is not itself a value kind.

| Stable identifier | Meaning |
|---|---|
| `string` | A valid UTF-8 sequence representing Unicode scalars. |
| `integer` | A signed 64-bit integer in the inclusive range -2^63 through 2^63-1. |
| `float` | A finite IEEE 754 binary64 value. The sign of zero is retained. |
| `boolean` | One of the two Boolean values, true or false. |
| `null` | The single null value. |
| `array` | An ordered, heterogeneous sequence of values. |
| `table` | A string-keyed collection of values. Tables are semantically unordered. |

CFX uses `table` both for open tables created by sections or paths and for closed inline-table
values, subject to the conflict rules in this specification.

The CFX assertion spellings `int`, `bool`, and `number` are language-specific assertion names;
they are not alternate value-kind identifiers. In particular, an assertion does not turn an
`integer` into a `float`, and a CFX assignment's assertion is not part of the underlying value.

The model is deliberately finite. It has no date, duration, bytes, expression, schema,
executable, or implementation-defined custom kind. A later kind requires a governed language
change.

### Semantic result

The semantic result of a valid CFX document is a root `table` containing the values and
declaration metadata defined by this specification. Tables have no semantic order. A CFX
assignment retains its optional type assertion as normalized declaration metadata; the assertion
name is lowercase in the semantic result.

Comments, whitespace, source order, quote or escape spelling, and line-ending style are not part of
CFX semantic values. A source-preserving representation MAY retain those details, but
this specification does not define its data structures or editing operations.

### Equality

CFX value equality is recursive and type-sensitive:

- Two `string` values are equal only when their decoded Unicode scalar sequences are identical.
- Two `integer` values are equal only when their signed 64-bit values are identical.
- Two `float` values are equal only when their IEEE 754 binary64 bit patterns are identical.
  Consequently, positive zero and negative zero are different values. Non-finite values are not
  in the model.
- Two `boolean` values are equal when their Boolean values are identical.
- All instances of `null` are equal to one another and to no other kind.
- Two `array` values are equal when they have the same length and pairwise equal elements in the
  same order.
- Two `table` values are equal when they have the same decoded key set and each corresponding
  value is equal. Table insertion or source order is ignored.

There is no numeric coercion in value equality. In particular, an `integer` with value `1` is not
equal to a `float` with value `1.0`. A value's CFX type assertion is ignored.

### Semantic equivalence

Two valid CFX documents are semantically equivalent when their semantic results, including
assignment metadata that CFX defines as semantic, compare equal:

- The root tables and all values are compared using the rules above.
- A CFX assertion is compared by its normalized lowercase name and its attachment to the
  assignment. An assertion and no assertion are different documents even when their values are
  equal.
- Assertion source spelling, whitespace, comments, line endings, statement order, and section
  versus dotted-assignment representation are ignored.
- Table openness, path-created structural parents, and inline-table representation are ignored
  when the resulting semantic projection is otherwise the same; the CFX conflict rules still
  determine whether the source was valid.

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

A document contains sections, array sections, array-entry separators, assignments, whitespace, and
comments. A top-level assignment, section declaration, array-section declaration, or array-entry
separator ends at LF, CRLF, or end of input. Compound values may contain line endings and comments
internally. A second top-level statement cannot begin on the same line after a completed statement.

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

An array section header is a path enclosed in double brackets, `[[path]]`. It creates the array at
the path when absent, appends one open table entry, and selects that entry. Repeating the same array
section header appends another entry. A `---` line appends one more open table entry to the active
array section and selects it. The separator is valid only while an array-section scope is active;
otherwise it is an `unexpected-token` error.

While an array-section scope is active, assignments, comments, blank lines, and headers whose paths
resolve through that array retain the scope. A header such as `[servers.tls]` after `[[servers]]`
selects `tls` in the last `servers` entry. A header that moves to another table closes the scope.
Path descent through an array-section array always selects its last entry. Arrays written as ordinary
assignments, including inline arrays of tables, are opaque to path descent and cannot be extended by
array-section headers.

### Arrays

Arrays are ordered and may contain any CFX value, including nested arrays and tables. Elements are
separated by commas. A final comma before the closing bracket is optional. Whitespace and all
comment forms are allowed between the opening delimiter, elements, commas, and closing delimiter.
An omitted element, doubled comma, or missing closing delimiter is an `unexpected-token` error.
An array created by `[[path]]` or `---` is still the ordinary `array` value kind. Its elements are
open tables, and an indexed semantic path uses the spelling `path[0].member`. Inline arrays remain
ordinary values and do not acquire open-entry path semantics.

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
names are ASCII and case-insensitive. The semantic result stores the lowercase name; source-preserving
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
`unknown-type-assertion` positioned at its name. Value equality ignores assertions; semantic
equivalence and canonical output include the normalized assertion.

Assertions attached to array-section entries use indexed paths such as `products[0].name`. The
index is zero-based and identifies the corresponding table in the array. The same indexed spelling
is used by semantic assertion metadata and canonical emission.

## Duplicate and conflict rules

- A repeated assignment to the same table and key is `duplicate-key`.
- Reopening a section-created table is allowed.
- A section or dotted assignment that targets a closed inline table is
  `duplicate-or-conflicting-section`.
- A scalar or array used as a table path component is `scalar-table-conflict`.
- A `---` separator without an active array-section scope is `unexpected-token`.
- An array-section header conflicting with a scalar, table, closed inline table, or opaque array
  uses `scalar-table-conflict` or `duplicate-or-conflicting-section` according to the conflicting
  declaration.
- A table and a scalar cannot occupy the same semantic leaf.
- Duplicate keys inside an inline table are `duplicate-key`.
- The source position of the first declaration is retained for duplicate and conflict diagnostics
  when one exists.

## Stable diagnostics

CFX implementations MUST expose a stable category, byte offset, line, and Unicode-scalar column
for positioned parse failures. Diagnostic prose MAY differ. Category comparison MUST use the
identifier, never diagnostic prose, localization, or host exception text. No numeric ordering of
these categories is portable. The category names below are the exact CFX spellings.

| Stable category | Use | Required source target or position |
|---|---|---|
| `invalid-utf8` | The first invalid UTF-8 byte. | The first invalid byte. |
| `unexpected-token` | A token cannot begin the required production, including malformed compounds or comments. | The first token or scalar that makes the production impossible. |
| `invalid-key` | A key component violates bare or quoted-key rules. | The first offending key byte/scalar or delimiter selected by this specification. |
| `invalid-string` | A string is unterminated or contains a forbidden raw character. | The opening delimiter, offending scalar, or line ending selected by this specification. |
| `invalid-escape` | A string escape or Unicode scalar escape is invalid. | The backslash introducing the escape. |
| `invalid-number` | Numeric text violates the lexical grammar. | The first byte of the maximally scanned numeric candidate. |
| `integer-overflow` | An integer is outside signed 64-bit range. | The first byte of the maximally scanned candidate. |
| `float-underflow` | A nonzero finite float rounds to zero. | The first byte of the maximally scanned candidate. |
| `non-finite-float` | A float conversion is non-finite or an explicit non-finite spelling is used. | The first byte of the maximally scanned candidate or spelling. |
| `duplicate-key` | An assignment duplicates a key in its table. | The start of the second assignment path. The first declaration position is required in the diagnostic when it exists. |
| `duplicate-or-conflicting-section` | A section/path targets a closed table or otherwise repeats a section declaration incompatibly. | The start of the second section/path. The conflicting declaration position is required when it exists. |
| `scalar-table-conflict` | A scalar or array conflicts with a required table path. | The start of the second assignment or section path. The first declaration position is required when it exists. |
| `type-assertion-mismatch` | A known assertion does not accept the assigned value kind. | The assertion name. |
| `unknown-type-assertion` | An assertion name is not supported. | The assertion name. |
| `resource-limit` | An explicitly selected resource profile is exceeded. | The first byte, opening delimiter, declaration, token, or source range whose accounting would exceed the profile. |
| `unsupported-representation` | A semantic value cannot be emitted without changing its CFX meaning. | No source position is required. |

A CFX parser MUST NOT emit any other category spelling.

## Resource accounting

Resource limits do not change CFX grammar or semantic values. An explicit specification profile MAY
impose finite limits. This specification defines the logical accounting and failure positions used
when such a profile is selected; profile defaults and configuration interfaces are not language
rules.

### Accounting rules

The following counters are logical counters, not host allocation sizes:

- **Input bytes** count the complete original input, including an accepted BOM. A selected profile
  rejects at the first input byte whose inclusion would exceed its limit. Input accounting is
  independent of decoded string or key expansion.
- **Nesting depth** applies to CFX container and path transitions below the root. The root has
  depth zero; an array or table value at the first level has depth one. A path-created table and
  each nested array or table transition count once.
- **Total values** count each semantic value node once, before it is stored. The root is
  structural and every scalar, array, inline table, and path-created/open table below it
  contributes once. An array-section array and each appended open table entry contribute once.
  CFX table members' values are counted recursively. Type assertions, comments,
  whitespace, and source delimiters do not count.
- **Table entries** count each key/value member inserted into any semantic table once, in one
  global document counter. A path-created table member and each inline-table member count when
  created. Reopening a section adds only new members. A duplicate does not create a successful
  member. The root table itself is not an entry.
- **Array elements** count each element of its containing CFX array. The count is per array, not a
  replacement for any global value limit. Nested arrays each have their own element counter, and
  an empty array has zero elements. Each `[[path]]` or `---` entry charges one element in its
  containing array before the entry is appended.
- **String bytes** count UTF-8 bytes in decoded semantic string values after quote and escape
  processing. The count is global across the document; an empty string contributes zero. CFX
  assertion names and other metadata are not string values.
- **Key bytes** count UTF-8 bytes in decoded semantic key components. Bare keys, quoted key
  components, section names, dotted path components, and inline-table keys are counted. The count
  is global; structural path-separator dots, brackets, quotes, and escape source bytes are not
  decoded key bytes, while a literal dot inside a quoted key component is a decoded key byte.
- **Retained comment bytes** count source bytes of comments retained by a source-preserving
  representation, including the marker, comment text, and its source line-ending bytes. A parse
  that discards comments does not charge this counter.
- **Output bytes** count bytes before appending them to the canonical or source-preserving result. If a
  limit would be exceeded, the operation fails with no successful output. Output accounting is
  based on emitted UTF-8/source bytes, not characters.

When a selected profile rejects input, the failure is positioned before the source range whose
accounting would exceed the profile. For an input-byte limit, this is the first input byte whose
inclusion would exceed the limit. For nesting depth, it is the opening delimiter or path-created
table transition whose inclusion would exceed the limit.

The specification corpus uses the `small-input` accepted profile and the `one-byte-input` rejected
profile to exercise the input-byte boundary; the `shallow-array` and `deep-array` profiles are
explicit test profiles.

## Canonical encoding

Canonical encoding serializes the semantic result without comments or source trivia.

1. Output is valid UTF-8 with LF line endings.
2. At every table level, direct assignments, including inline table and inline array values, are
   emitted before section blocks.
3. Direct assignment keys are sorted by decoded key components using lexicographic UTF-8 byte
   order.
4. After direct assignments, all section blocks opened from that table level are emitted in one
   sequence sorted by decoded child path using the same byte order. Ordinary child tables and
   array-section blocks participate in this one ordering sequence. Section paths compare
   component by component.
5. Every open child table, whether created by a section or by a dotted assignment, is emitted using
   a canonical section header. Dotted assignments are therefore normalized into their path-created
   table and leaf assignment representation. Structural parent tables introduced only to reach a
   descendant are not emitted as empty sections; the descendant section header carries the full path.
   A table-valued direct assignment is emitted as an inline table; closed inline tables are never
   converted into sections. A nonempty array whose direct elements are all tables is emitted at a
   table level that has not descended through an array entry as an array-section block: the first
   entry uses `[[path]]`, later entries use `---`, and each entry's direct members precede its child
   sections. Empty arrays, mixed arrays, and arrays nested inside another array remain inline. If
   retaining an array-level assertion requires an inline assignment, that assignment remains inline
   because the array-section header has no assertion position.
6. Bare keys are used when representable; otherwise canonical basic quoted keys use minimal
   escaping. Quoted and bare spellings of equal decoded keys therefore canonicalize identically.
   Section headers contain no interior padding (`[path]`), and path dots have no surrounding padding.
7. Assignments use exactly one ASCII space on each side of `=`. A type assertion, when present, is
   adjacent to its path with `:` and is emitted using a lowercase assertion name.
8. Booleans and null use lowercase spellings.
9. Arrays use comma-space separators, no trailing comma, and no interior padding except where a
   multiline value is required. Inline tables use `key = value` pairs, a single space after `{`
   and before `}` when nonempty, comma-space separators, and no trailing comma.
10. Basic strings are used when the semantic string contains no LF. A string containing LF uses the
   canonical multiline form with LF body line endings and no indentation stripping. Basic-string
   escapes are minimal. In multiline bodies, every `"` and `\\` is escaped, control characters use
   the defined lowercase names, and Unicode escapes use uppercase hexadecimal digits. This rule is
   deterministic even when quote characters occur adjacent to the closing delimiter.
11. Finite floats use the shortest decimal representation that round-trips to the same binary64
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
12. At each document level, direct-assignment output and section-block output are separated by
     exactly one empty LF line. Consecutive section blocks are separated by exactly one empty LF line.
     Array-section entries retain array order, have one empty LF line before each later `---`
     separator, and use the same block spacing before and after the array-section block. No leading
     or trailing empty line is emitted.
13. An empty document encodes as zero bytes. A non-empty document ends with exactly one LF.

Canonical output MUST reparse to an equivalent semantic result. It MUST fail with
`unsupported-representation` if a value cannot be encoded without changing its semantic kind or
value.

## Source-preserving rendering

Source-preserving rendering is separate from the semantic result. If an implementation provides
it, rendering an unmodified valid CFX source MUST preserve:

- the BOM and exact line endings;
- final-newline presence, whitespace, blank lines, and comments of all three forms;
- source order, key spelling, quote style, escape spelling, and numeric lexemes;
- section versus dotted-assignment representation;
- array and inline-table layout, comments, and trailing commas;
- array-section headers, entry separators, entry boundaries, and the exact source spelling of paths;
- multiline-string delimiters, body bytes, and type-assertion spelling.

The semantic result retains normalized assertion metadata but does not retain source trivia. This
specification does not define source-preserving data structures or editing operations.

## Executable examples and coverage

The executable fixture corpus uses five flat category directories in
[`tests/fixtures/spec/cfx/`](../tests/fixtures/spec/cfx/). A source file and its artifacts are
sibling files with one stem. Valid cases use `<stem>.expected.values`, invalid cases use
`<stem>.expected.error`, canonical cases use both expected values and `<stem>.expected.output`,
ordinary lossless cases use expected output, and limits cases use `<stem>.limits` plus expected
values or an expected error. An optional lossless modification case also carries
`<stem>.changes` together with post-change `<stem>.expected.values` and
`<stem>.expected.output`. The `.changes` file holds plain-text configuration-modification
instructions for a host configuration-modification API; it is not CFX grammar. The specification
tests scan these directories deterministically; there is no separate index or validator command.

The specification corpus covers all scalar kinds, numeric boundaries, quoted Unicode keys, literal dots,
dotted paths and sections, array sections and `---` scope transitions, indexed entry assertions,
arrays, inline tables, trailing commas, all eight assertion names, positive and negative assertion
cases, exact integer-to-float boundaries, assertion mismatches and unknown names, all comment forms,
all defined escape families and Unicode scalar boundaries, multiline strings, duplicate and path
conflicts, invalid strings, numbers, valid and invalid UTF-8, BOM handling, canonical ordering,
source-preserving identity, optional configuration-modification cases under lossless, and per-case
limit settings. Every source has its expected artifact beside it.

## Explicit non-features

CFX does not define:

- schemas, struct declarations, inheritance, or implicit table merging;
- imports, includes, environment access, interpolation, or secret resolution;
- expressions, functions, conditionals, or executable directives;
- implicit dates, durations, or other value kinds;
- automatic string-to-number conversion;
- non-finite numeric values;
- implementation-specific custom tags;
- incremental stream parsing without a separately approved stream contract.

## Evolution

CFX evolves through the specification-first process. Every accepted feature requires synchronized
grammar, semantics, canonical and source-preserving rendering rules, diagnostics, limits, and
specification cases. A clarification that does not change accepted semantics may correct the
specification without changing the language. No implementation may add syntax outside this process.

## Bare-key compatibility

At a CFX statement position, the exact three-hyphen scan is the `---` array-entry separator. Thus
`--- = 5` is not an assignment and must be renamed. Bare keys beginning with the same characters
remain available when their maximal scan is different, so `---- = 5` and `---abc = 5` remain valid.
This punctuation rule is CFX-specific; CONF and INI retain their existing lexers.

## Approval record

- Independent specification review: resolved: final repository verification by `docs-verifier`, 2026-08-29; all acceptance criteria and 55 fixture cases passed.
- Adversarial specification review: resolved: final repository verification by `adversarial-docs-reviewer`, 2026-08-29; the float-notation contradiction and implementation-evidence gap were resolved, with no remaining findings.
- Project-owner decision: approved: project-owner instruction to verify and archive Plans 010, 020, 030, and 040, 2026-08-29.
- Conformance impact: the fixture corpus includes array-section syntax, separator scope, indexed
  assertions, canonical block output, source-preserving edits, and array-entry resource accounting.
- Implementation status: Go, C, C++, and Rust are exercised against the shared CFX fixture corpus.
- Approved artifact paths: `docs/cfx-language-specification.md` and `tests/fixtures/spec/cfx/`.
- Language-boundary correction: 2026-09-03: application integration, host binding, profile
  configuration, API error context, and editing architecture were removed from this specification.
