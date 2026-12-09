______________________________________________________________________

## title: "CFX Language Specification" created: 2026-08-29 last_updated: 2026-12-06 language: CFX

# CFX Language Specification

CFX is a typed configuration language for `.cfx` files. A document defines a
root table with string keys.

This specification describes how to write a document, what values it produces,
how errors are reported, and how a document is written back to text. It also
defines how to count input and output against configured limits.

## Reading guide

### Words used in rules

- **MUST** means you are required to do it.
- **MUST NOT** means it is forbidden.
- **SHOULD** means you are expected to do it unless you have a good reason to
  skip it.
- **SHOULD NOT** means you are expected to avoid it unless you have a good
  reason to do it.
- **MAY** means it is optional.

Consider the consequences before departing from a recommendation. Rules stated
without these words still apply.

### Glossary

| Term | Meaning |
| --- | --- |
| Source | The original text of the document. |
| EBNF | Extended Backus–Naur Form, the notation used to write the grammar. |
| Parser | Software that checks the source and reads its structure and values. |
| Assignment | A statement that sets a key to a value, such as `name = "Ada"`. |
| Root table | The top-level collection of keys and values. |
| UTF-8 byte order | Compare the bytes from left to right. At the first difference, the smaller byte sorts first. If one sequence is a prefix of the other, the shorter one sorts first. |
| Bare key | A key written without quotes. |
| Horizontal whitespace | ASCII space or tab. |
| LF, CR, and CRLF | LF is a line feed, CR is a carriage return, and CRLF is the two in sequence, CR first. |
| UTF-8 BOM | An optional three-byte marker at the start of a UTF-8 file. BOM stands for byte order mark. |
| Unicode scalar value | A Unicode code point outside the surrogate range U+D800 through U+DFFF. A column counts one position per scalar. |
| Byte offset | The number of bytes from the start of the file to a position. The first byte is at offset 0. |
| Error code | The fixed name for a type of error, such as `duplicate-key`. |
| Parsed result | The tables and values read from the document, including any type checks attached to assignments. |
| Canonical output | Text written in a standard form, with prescribed ordering and formatting. |
| Source-preserving output | A copy of the original text, including its formatting and comments. |
| Resource limits | Configured maximums for quantities such as input bytes or table entries. |
| Path | A key or a dot-separated list of keys that leads to a value or section, such as `server.port`. |
| Type assertion | A check attached to an assignment that requires the value to be of an accepted type. For example, `port:int = 80` requires an integer. |
| Escape sequence | A backslash and the characters that follow it to represent a character, such as `\n` for a line feed. |
| Binary64 | The IEEE 754 double-precision floating-point format. |

## Grammar

Each grammar rule defines a named pattern. Quoted text matches itself. A comma
joins items in order, `|` separates alternatives, `[ ]` marks an optional item,
and `{ }` allows zero or more repetitions. Parentheses group items. Text between
two question marks describes a pattern in words. A rule ends with a semicolon.

The `%x` notation gives a Unicode character or inclusive range in hexadecimal.
Inside quotes, `\t`, `\n`, and `\r` stand for tab, LF, and CR. The
`end-of-input` rule checks that no input remains.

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
spaces-tabs-line-endings-and-comments = { hspace-char | line-end | line-comment | block-comment } ;
spaces-tabs-and-block-comments = { hspace-char | block-comment } ;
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
path = key, { spaces-tabs-and-block-comments, ".", spaces-tabs-and-block-comments, key } ;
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
array = "[", spaces-tabs-line-endings-and-comments, [ value, spaces-tabs-line-endings-and-comments,
    { ",", spaces-tabs-line-endings-and-comments, value, spaces-tabs-line-endings-and-comments }, [
    ",", spaces-tabs-line-endings-and-comments ] ], "]" ;
pair = key, spaces-tabs-and-block-comments, "=", spaces-tabs-line-endings-and-comments, value ;
inline-table = "{", spaces-tabs-line-endings-and-comments, [ pair,
    spaces-tabs-line-endings-and-comments, { ",", spaces-tabs-line-endings-and-comments, pair,
    spaces-tabs-line-endings-and-comments }, [ ",", spaces-tabs-line-endings-and-comments ] ], "}"
    ;
section-body = hspace, "[", spaces-tabs-and-block-comments, path, spaces-tabs-and-block-comments,
    "]", spaces-tabs-and-block-comments, [ line-comment ] ;
array-section-body = hspace, "[", "[", spaces-tabs-and-block-comments, path,
    spaces-tabs-and-block-comments, "]", spaces-tabs-and-block-comments,
                     "]", spaces-tabs-and-block-comments, [ line-comment ] ;
array-separator-body = hspace, "-", "-", "-", spaces-tabs-and-block-comments, [ line-comment ] ;
assignment-body = hspace, path, spaces-tabs-and-block-comments, [ ":",
    spaces-tabs-and-block-comments, type-name ], spaces-tabs-and-block-comments,
                   "=", spaces-tabs-and-block-comments, value, spaces-tabs-and-block-comments, [
    line-comment ] ;
statement = array-section-body | array-separator-body | section-body | assignment-body ;
statement-separator = line-end, spaces-tabs-line-endings-and-comments ;
document = [ bom ], spaces-tabs-line-endings-and-comments, [ statement, { statement-separator,
    statement } ], spaces-tabs-line-endings-and-comments, end-of-input ;

(* The Numbers section explains how numeric-candidate and non-finite-literal
   help identify number errors. Neither rule adds a valid value to the grammar. *)
```

## Encoding and source positions

### Input encoding

1. Input MUST be valid UTF-8.
1. At most one UTF-8 BOM is accepted, and only at byte offset zero. It is
   excluded from semantic content, retained by source-preserving output, and
   omitted by canonical output.
1. LF and CRLF line endings are accepted. A bare CR is rejected.
1. A final statement MAY end at end of input without a line ending.
1. A `control-scalar` is U+0000 through U+001F or U+007F through U+009F; it
   includes NUL and DEL. Raw control scalars are rejected except U+0009 in
   horizontal whitespace or a multiline body, and LF/CRLF in line-ending
   positions. A defined escape may represent a control character semantically.

### Positions

A location has three fields. Count byte offsets from 0. Count lines and columns
from 1, with one column per Unicode scalar. If an error has no location, omit
all three fields.

Byte offsets include an accepted three-byte UTF-8 BOM. The first scalar after
the BOM is at line 1, column 1. Each LF or CRLF advances the line by one and
resets the column to 1. The byte offset at end of input equals the input length.
An invalid UTF-8 byte takes the column immediately after the preceding valid
scalars on its line.

Report positions in the original text, before removing spaces or decoding
escapes. Report an invalid byte at that byte and a grammar error at the first
token that violates the rule. For a duplicate or conflict, report the start of
the second path and also report the first declaration’s location if available. A
path starts at its first key, after the opening brackets for a section header.

## Whitespace, comments, and text

### Whitespace and comments

The grammar names the exact characters and comments allowed between parts of the
input.

| Grammar rule | What it allows |
| --- | --- |
| `spaces-tabs-line-endings-and-comments` | Any sequence of spaces, tabs, line endings, line comments, and block comments. |
| `spaces-tabs-and-block-comments` | Any sequence of spaces, tabs, and block comments. A block comment may itself contain line endings. |

- `#` and `//` begin line comments. A line comment ends immediately before LF,
  CRLF, or end of input. The grammar shows where line comments may appear.
- `/*` begins a block comment and the first following `*/` ends it. Block
  comments do not nest and may contain LF or CRLF. An unterminated block comment
  is an `unexpected-token` error positioned at its opening delimiter.
- A stray `*/` outside a block comment is an `unexpected-token` error positioned
  at the `*`.
- Comment markers inside basic strings, multiline strings, and quoted keys are
  literal characters.

### Keys and paths

A bare key starts with an ASCII letter, underscore, or hyphen and continues with
ASCII letters, decimal digits, underscores, or hyphens. Bare keys are
case-sensitive. The words `true`, `false`, and `null` are reserved as value
literals when a value is expected but remain valid bare keys in key position.

A quoted key is a basic double-quoted string used as one key component. Its
decoded content MUST be non-empty and MUST NOT contain a control character. Bare
and quoted components that decode to the same Unicode scalar sequence identify
the same semantic key. A dot inside a quoted key is literal; it does not split a
path. Quoted keys are never multiline.

A path consists of one or more key components separated by dots. Spaces, tabs,
and block comments may surround a separating dot. A dot within a quoted
component is part of the key.

At the start of a statement, read the entire unquoted word before deciding what
it means. Exactly three hyphens mark a new array entry. For example, `--- = 5`
is invalid, while `---- = 5` and `---abc = 5` are valid assignments.

### Strings

Basic strings use double quotes and cannot contain raw line endings. Multiline
strings use exactly three double quotes as both delimiters and may contain LF
and CRLF. The first unescaped triple quote closes a multiline string. The parser
decodes escapes and normalizes raw CRLF to LF. It preserves indentation and
other body whitespace.

At a string value position, the lexer tests the triple-double-quote delimiter
before the basic double-quote delimiter. This longest-delimiter rule makes
`""""""` one empty multiline string; it is not three empty basic strings. An
incomplete triple-quote prefix is diagnosed as an `invalid-string` rather than
being reinterpreted as a basic string. At a quoted-key position only the basic
delimiter is available.

The valid escapes in both string forms are backslash, double quote, `b`, `f`,
`n`, `r`, `t`, `u` followed by four hexadecimal digits, and `U` followed by
eight hexadecimal digits. The Unicode escape value MUST be a Unicode scalar and
MUST NOT be a surrogate. An unknown escape, malformed hexadecimal sequence, lone
surrogate, or out-of-range scalar is an `invalid-escape` positioned at the
introducing backslash. Raw control characters are rejected in basic strings and
keys; the multiline body additionally permits raw U+0009 tab, as specified by
`multiline-char`. Other raw controls are `invalid-string` errors positioned at
the offending scalar. A missing closing delimiter is an `invalid-string`
positioned at its opening delimiter. Escaping one quote prevents it from
contributing to a closing triple-quote sequence.

A raw LF or CRLF in a basic string is an `invalid-string` at the start of the
line ending.

## Values and tables

Implementations MUST use the identifiers below when naming value types in
portable APIs, error reports, test fixtures, or saved forms of the parsed
result.

| Stable identifier | Meaning |
| --- | --- |
| `string` | A valid UTF-8 sequence representing Unicode scalars. |
| `integer` | A signed 64-bit integer in the inclusive range -2^63 through 2^63-1. |
| `float` | A finite IEEE 754 binary64 value. The sign of zero is retained. |
| `boolean` | One of the two Boolean values, true or false. |
| `null` | The single null value. |
| `array` | An ordered list whose values may have different types. |
| `table` | A string-keyed collection of values. The order of entries does not affect the table. |

CFX uses `table` both for open tables created by sections or paths and for
closed inline-table values, subject to the conflict rules in this specification.

The CFX assertion spellings `int`, `bool`, and `number` are language-specific
assertion names; they are not alternate value-kind identifiers. In particular,
an assertion does not turn an `integer` into a `float`, and a CFX assignment's
assertion is not part of the underlying value.

### Parsed result

The parsed result contains the root table and every type assertion attached to
an assignment. Store assertion names in lowercase. Comments, whitespace outside
values, line endings, and how a value was spelled are details of the source.

### When values are equal

Compare values by type. For arrays and tables, apply the same rules to the
values they contain.

- Two `string` values are equal only when their decoded Unicode scalar sequences
  are identical.
- Two `integer` values are equal only when their signed 64-bit values are
  identical.
- Two `float` values are equal only when their IEEE 754 binary64 bit patterns
  are identical. Consequently, positive zero and negative zero are different
  values. Non-finite values are not in the model.
- Two `boolean` values are equal when their Boolean values are identical.
- All instances of `null` are equal to one another and to no other kind.
- Two `array` values are equal when they have the same length and pairwise equal
  elements in the same order.
- Two `table` values are equal when they have the same set of decoded keys and
  each corresponding value is equal. The order of the entries does not affect
  equality.

Compare numbers in their original types, so the integer `1` and the float `1.0`
differ. Ignore type assertions when comparing individual values.

### When documents are equivalent

Two valid CFX documents are equivalent if they produce equal root tables and the
same type assertions on the same assignments. Compare assertion names in
lowercase. An assignment with an assertion differs from the same assignment
without one.

Ignore comments, formatting, and differences in how an equal table was written.
For example, a section and a dotted assignment can produce the same table. The
rules for valid section and path declarations still apply before comparing the
results.

## Numbers

Integers are base-ten, optionally negative, with no leading zero except the
single digit zero. A plus sign, hexadecimal prefix, octal prefix, binary prefix,
underscore, decimal point, or exponent does not belong to an integer.

Floats require either a decimal point followed by at least one digit or an
exponent. A decimal point is preceded by at least one digit. The exponent has an
optional sign and at least one digit. Leading zeros are not allowed in the
integer part except for zero. A trailing decimal point and a leading decimal
point are invalid.

An integer outside the signed 64-bit range produces `integer-overflow`. Float
literals are converted to binary64 using round-to-nearest, ties-to-even. A float
whose result is non-finite is `non-finite-float`. A nonzero finite mathematical
value that rounds to zero is `float-underflow`; subnormal results that do not
round to zero are permitted. Non-finite spellings are not values and produce
`non-finite-float` when recognized in value position. The exact case-sensitive
reserved spellings are `NaN`, `nan`, `Inf`, `inf`, `Infinity`, and `infinity`,
with an optional leading `-` for the infinity spellings. Other spellings,
including `INF` and a leading `+`, are not non-finite literals and are diagnosed
according to the ordinary token rules. Negative zero is preserved for a float
and is not interchangeable with positive zero in float equality or canonical
output.

The `non-finite-literal` grammar production exists only so the lexer can
recognize and classify a reserved rejected token; it never produces a semantic
value or a successful parse.

When a value starts like a number, read the whole run of adjacent number
characters before checking whether it is valid. The `numeric-character` rule
lists those characters. A candidate is never accepted as a valid prefix while
leaving a numeric character to be parsed as a separate token. Therefore `01` is
one invalid numeric candidate and reports `invalid-number` at its first digit,
not an unexpected trailing `1`. Read the whole run before reporting integer
overflow, float underflow, or a non-finite float.

## Document structure

### Documents and statements

A document contains sections, array sections, array-entry separators,
assignments, whitespace, and comments. A top-level assignment, section
declaration, array-section declaration, or array-entry separator ends at LF,
CRLF, or end of input. Compound values may contain line endings and comments
internally. A second top-level statement cannot begin on the same line after a
completed statement.

### Assignments

An assignment consists of a path, an optional local type assertion, `=`, and one
value. The path identifies the containing table and the final key. Missing
intermediate tables are created for dotted assignments and section paths. An
assignment at an existing final key is a `duplicate-key` error, including when
the source spelling of an equivalent quoted or bare key differs.

Assignments retain their optional type assertion as declaration metadata. The
assertion does not change the underlying value kind and does not declare a
schema.

### Sections

A section header consists of a path enclosed in brackets. It selects or creates
an open table at that path. Reopening a section selects the same table and
permits assignments not already present. Section paths are not assignments and
do not create a value at a leaf beyond the table itself.

A table created by a section or dotted assignment may be extended. An
inline-table value is a closed table value and cannot be reopened or extended by
a later section or dotted assignment; such a declaration is
`duplicate-or-conflicting-section`. A scalar or array at an intermediate path
causes `scalar-table-conflict` when a child path or section requires a table.

An array section header is a path enclosed in double brackets, `[[path]]`. It
creates the array at the path when absent, appends one open table entry, and
selects that entry. Repeating the same array section header appends another
entry. A `---` line appends one more open table entry to the active array
section and selects it. The separator is valid only while an array section is
active; otherwise it is an `unexpected-token` error.

While an array section is active, assignments, comments, blank lines, and
headers whose paths resolve through that array keep it active. A header such as
`[servers.tls]` after `[[servers]]` selects `tls` in the last `servers` entry. A
header that moves to another table ends that array section. A path that passes
through an array created with `[[path]]` always uses the last entry. A path
cannot pass through an array written in an assignment, even if it contains
tables. An array-section header cannot add entries to such an array.

### Arrays

Arrays are ordered and may contain any CFX value, including nested arrays and
tables. Elements are separated by commas. A final comma before the closing
bracket is optional. Whitespace and all comment forms are allowed between the
opening delimiter, elements, commas, and closing delimiter. An omitted element,
doubled comma, or missing closing delimiter is an `unexpected-token` error. An
array created by `[[path]]` or `---` is still the ordinary `array` value kind.
Its elements are open tables. An indexed path such as `path[0].member`
identifies a member of the first table.

### Inline tables

Inline tables contain comma-separated key/value pairs enclosed in braces. Keys
are single path components; dotted keys are not permitted inside an inline
table. A final comma is optional. Keys are compared after decoding, and
duplicates are `duplicate-key` errors. Spaces, tabs, line endings, and both
kinds of comments are allowed between entries and around commas, inside the
braces, and after `=` before a value. Between a key and its `=`, the grammar
allows spaces, tabs, and block comments. An inline table is a table value for
type-assertion purposes but remains a closed table for section/path updates.

## Type assertions

An assertion follows a path, is separated by a colon, and is local to that
assignment. Assertion names are ASCII and case-insensitive. The parsed result
stores the lowercase name; source-preserving rendering retains the original
spelling. The supported names and accepted kinds are:

| Assertion | Accepted value kinds |
| --- | --- |
| `string` | string |
| `int` | integer |
| `float` | float, or an integer exactly representable as binary64 |
| `bool` | boolean |
| `number` | integer or float |
| `null` | null |
| `array` | array |
| `table` | table, including an inline table value |

An assertion checks the type without converting the value. An integer accepted
by `float` remains an integer. An integer is exactly representable as binary64
only when conversion to binary64 and conversion back to signed integer reproduce
the original value. A known assertion applied to another kind is a
`type-assertion-mismatch` positioned at the assertion name. An unknown assertion
is an `unknown-type-assertion` positioned at its name. Value equality ignores
assertions; semantic equivalence and canonical output include the normalized
assertion.

Assertions attached to array-section entries use indexed paths such as
`products[0].name`. The index is zero-based and identifies the corresponding
table in the array. Use the same index when storing the assertion and writing
canonical output.

## Duplicate and conflict rules

- A repeated assignment to the same table and key is `duplicate-key`.
- Reopening a section-created table is allowed.
- A section or dotted assignment that targets a closed inline table is
  `duplicate-or-conflicting-section`.
- A scalar or array used as a table path component is `scalar-table-conflict`.
- A `---` separator without an active array section is `unexpected-token`.
- An array-section header conflicting with a scalar, table, closed inline table,
  or array written in an assignment uses `scalar-table-conflict` or
  `duplicate-or-conflicting-section` according to the conflicting declaration.
- A table and a scalar cannot occupy the same final key.
- Duplicate keys inside an inline table are `duplicate-key`.
- The source position of the first declaration is retained for duplicate and
  conflict diagnostics when one exists.

## Error codes and locations

For a parse error with a location, implementations MUST report the error code,
byte offset, line, and column. See
[Encoding and source positions](#encoding-and-source-positions) for how to count
each position. Implementations MAY phrase the accompanying error message
differently. Compare errors by the code shown in the table, regardless of
message text or any number an implementation assigns to the code.

| Error code | When it occurs | Where to report it |
| --- | --- | --- |
| `invalid-utf8` | Input contains invalid UTF-8. | The first invalid byte. |
| `unexpected-token` | The input does not match the grammar at this point, including malformed compounds or comments. | The first token or character that violates the rule. |
| `invalid-key` | A key component violates bare or quoted-key rules. | The first invalid byte or character, or the quote or bracket specified by the relevant rule. |
| `invalid-string` | A string is unterminated or contains a forbidden raw character. | The opening delimiter, offending scalar, or line ending selected by this specification. |
| `invalid-escape` | A string escape or Unicode scalar escape is invalid. | The backslash introducing the escape. |
| `invalid-number` | Numeric text violates the lexical grammar. | The first byte of the full sequence of number characters. |
| `integer-overflow` | An integer is outside signed 64-bit range. | The first byte of the full sequence of number characters. |
| `float-underflow` | A nonzero finite float rounds to zero. | The first byte of the full sequence of number characters. |
| `non-finite-float` | A float conversion is non-finite or an explicit non-finite spelling is used. | The first byte of the full sequence of number characters or spelling. |
| `duplicate-key` | An assignment duplicates a key in its table. | The start of the second assignment path. The first declaration position is required in the diagnostic when it exists. |
| `duplicate-or-conflicting-section` | A section/path targets a closed table or otherwise repeats a section declaration incompatibly. | The start of the second section/path. The conflicting declaration position is required when it exists. |
| `scalar-table-conflict` | A scalar or array conflicts with a required table path. | The start of the second assignment or section path. The first declaration position is required when it exists. |
| `type-assertion-mismatch` | A known assertion does not accept the assigned value kind. | The assertion name. |
| `unknown-type-assertion` | An assertion name is not supported. | The assertion name. |
| `resource-limit` | The input or output exceeds a configured limit. | The first byte, opening delimiter, declaration, token, or source range that would put the count over the limit. |
| `unsupported-representation` | Writing a value would change its CFX meaning. | No source position is required. |

A parser that reports a categorized parse error MUST use one of the category
spellings listed above. In the C implementation, float candidates of 256 bytes
or more exceed the conversion buffer. The library returns
`CFX_STATUS_UNSUPPORTED_REPRESENTATION` before numeric conversion or underflow
classification.

## Resource limits

An implementation may enforce configured limits on input or output. These limits
affect whether an operation succeeds. The grammar and the values it defines stay
the same.

### What counts toward each limit

Use the counts below regardless of how much memory an implementation uses.

- **Input bytes** count the complete original input, including an accepted BOM.
  A parser with an input limit stops at the first input byte that would exceed
  the limit. Count the original bytes before decoding strings or keys.
- **Nesting depth** applies to CFX container and path transitions below the
  root. The root has depth zero; an array or table value at the first level has
  depth one. A path-created table and each nested array or table transition
  count once.
- **Total values** count each semantic value node once, before it is stored. The
  root is structural and every scalar, array, inline table, and
  path-created/open table below it contributes once. An array-section array and
  each appended open table entry contribute once. CFX table members' values are
  counted recursively. Type assertions, comments, whitespace, and source
  delimiters do not count.
- **Table entries** count each key/value member inserted into any semantic table
  once, in one global document counter. A path-created table member and each
  inline-table member count when created. Reopening a section adds only new
  members. A duplicate does not create a successful member. The root table
  itself is not an entry.
- **Array elements** count each element of its containing CFX array. The count
  is per array, not a replacement for any global value limit. Nested arrays each
  have their own element counter, and an empty array has zero elements. Each
  `[[path]]` or `---` entry charges one element in its containing array before
  the entry is appended.
- **String bytes** count UTF-8 bytes in decoded semantic string values after
  quote and escape processing. The count is global across the document; an empty
  string contributes zero. CFX assertion names and other metadata are not string
  values.
- **Key bytes** count UTF-8 bytes in decoded keys and key components. Bare keys,
  quoted key components, section names, dotted path components, and inline-table
  keys are counted. The count is global; structural path-separator dots,
  brackets, quotes, and escape source bytes are not decoded key bytes, while a
  literal dot inside a quoted key component is a decoded key byte.
- **Retained comment bytes** count source bytes of comments retained by a
  source-preserving representation, including the marker, comment text, and its
  source line-ending bytes. A parse that discards comments does not charge this
  counter.
- **Output bytes** count bytes before appending them to the canonical or
  source-preserving result. If a limit would be exceeded, the operation fails
  with no successful output. Output accounting is based on emitted UTF-8/source
  bytes, not characters.

Report a limit error where the input first puts the count over the limit. For an
input-byte limit, report the first byte that would exceed it. For nesting depth,
it is the opening delimiter or path-created table transition whose inclusion
would exceed the limit.

## Canonical output

Canonical output writes the parsed result in a standard form and omits comments.

1. Output is valid UTF-8 with LF line endings.
1. At every table level, direct assignments, including inline table and inline
   array values, are emitted before section blocks.
1. Direct assignment keys are sorted by decoded key components in UTF-8 byte
   order.
1. After direct assignments, all section blocks opened from that table level are
   emitted in one sequence sorted by decoded child path using the same byte
   order. Ordinary child tables and array-section blocks participate in this one
   ordering sequence. Section paths compare component by component.
1. Every open child table, whether created by a section or by a dotted
   assignment, is emitted using a canonical section header. Dotted assignments
   are therefore normalized into their path-created table and leaf assignment
   representation. Structural parent tables introduced only to reach a
   descendant are not emitted as empty sections; the descendant section header
   carries the full path. A table-valued direct assignment is emitted as an
   inline table; closed inline tables are never converted into sections. A
   nonempty array whose direct elements are all tables is emitted at a table
   level that has not descended through an array entry as an array-section
   block: the first entry uses `[[path]]`, later entries use `---`, and each
   entry's direct members precede its child sections. Empty arrays, mixed
   arrays, and arrays nested inside another array remain inline. If retaining an
   array-level assertion requires an inline assignment, that assignment remains
   inline because the array-section header has no assertion position.
1. Emit bare keys wherever possible, except that `---` is always quoted. Use a
   basic quoted key with minimal escaping for other keys that require quotes.
   Section headers contain no interior padding (`[path]`), and path dots have no
   surrounding padding.
1. Assignments use exactly one ASCII space on each side of `=`. A type
   assertion, when present, is adjacent to its path with `:` and is emitted
   using a lowercase assertion name.
1. Booleans and null use lowercase spellings.
1. Arrays use comma-space separators, no trailing comma, and no interior padding
   except where a multiline value is required. Inline tables use `key = value`
   pairs, a single space after `{` and before `}` when nonempty, comma-space
   separators, and no trailing comma.
1. Basic strings are used when the semantic string contains no LF. A string
   containing LF uses the canonical multiline form with LF body line endings and
   no indentation stripping. Basic-string escapes are minimal. In multiline
   bodies, every `"` and `\\` is escaped, control characters use the defined
   lowercase names, and Unicode escapes use uppercase hexadecimal digits. This
   rule is deterministic even when quote characters occur adjacent to the
   closing delimiter.
1. Finite floats use the shortest decimal representation that round-trips to the
   same binary64 under round-to-nearest, ties-to-even, subject first to the
   required notation selected below. The notation rule takes precedence over
   total character length: fixed notation is used for decimal exponents from -6
   through 20 inclusive, and scientific notation is used otherwise. Within the
   selected notation, ties choose the shortest representation and then the
   lexicographically smallest normalized spelling. A normalized candidate has no
   leading zeros in its significand, no trailing fractional zeros, a lowercase
   `e` when scientific notation is used, no leading plus sign, and no leading
   zeros in its exponent. A scientific notation spelling has one digit before
   the decimal point. Fixed notation places the decimal point according to the
   selected decimal exponent and retains `.0` when its fractional part would
   otherwise be empty. A float spelling always contains a decimal point or
   exponent. Negative zero is emitted as `-0.0`.
1. At each document level, direct-assignment output and section-block output are
   separated by exactly one empty LF line. Consecutive section blocks are
   separated by exactly one empty LF line. Array-section entries retain array
   order, have one empty LF line before each later `---` separator, and use the
   same block spacing before and after the array-section block. No leading or
   trailing empty line is emitted.
1. An empty root table encodes as zero bytes. Nonempty output ends with exactly
   one LF.

Canonical output MUST reparse to an equivalent parsed result. It MUST fail with
`unsupported-representation` if a value cannot be encoded without changing its
semantic kind or value.

## Source-preserving output

Source-preserving rendering is separate from the parsed result. If an
implementation provides it, rendering an unmodified valid CFX source MUST
reproduce the input byte-for-byte, including

- the BOM and exact line endings;
- final-newline presence, whitespace, blank lines, and comments of all three
  forms;
- source order, key spelling, quote style, escape spelling, and numeric
  spellings;
- section versus dotted-assignment representation;
- array and inline-table layout, comments, and trailing commas;
- array-section headers, entry separators, entry boundaries, and the exact
  source spelling of paths;
- multiline-string delimiters, body bytes, and type-assertion spelling.

The parsed result keeps lowercase assertion names. Source-preserving output
keeps their original spelling. Host APIs and editing operations are outside this
specification.

## Features outside this format

CFX does not define:

- schemas, struct declarations, inheritance, or implicit table merging;
- imports, includes, environment access, interpolation, or secret resolution;
- expressions, functions, conditionals, or executable directives;
- implicit dates, durations, or other value kinds;
- automatic string-to-number conversion;
- non-finite numeric values;
- implementation-specific custom tags;
- an incremental stream parsing protocol.
