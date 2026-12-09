______________________________________________________________________

## title: "INI Language Specification" created: 2026-08-29 last_updated: 2026-12-06 language: INI

# INI Language Specification

This specification defines the INI dialect for `.ini` files. A document contains
string assignments in a root table or in named sections one level below it.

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
| Parsed result | The tables and values read from the document. |
| Canonical output | Text written in a standard form, with prescribed ordering and formatting. |
| Source-preserving output | A copy of the original text, including its formatting and comments. |
| Resource limits | Configured maximums for quantities such as input bytes or table entries. |
| Escape sequence | A backslash and the characters that follow it to represent a character in a quoted value, such as `\t` for a tab. |
| Surrogate pair | Two UTF-16 code units, a high surrogate followed by a low surrogate, that together represent one Unicode scalar value. |

## Values and tables

### Value types

Implementations MUST use the identifiers below when naming value types in
portable APIs, error reports, test fixtures, or saved forms of the parsed
result.

| Stable identifier | Meaning | Produced by INI |
| --- | --- | --- |
| `string` | A valid UTF-8 sequence representing Unicode scalars. | yes |
| `table` | A string-keyed collection of values. | structural |

INI assignments produce `string` values only. The root and each named section
are tables.

### Parsed result

The parsed result is the root table, including its string values and named
sections. Entries in a table have no required order.

Comments, whitespace, source order, and source spelling are not part of INI
parsed values. A source-preserving representation MAY retain those details, but
this specification does not define its data structures or editing operations.

### When values are equal

Compare strings and tables as follows.

- Two `string` values are equal only when their decoded Unicode scalar sequences
  are identical.
- Two `table` values are equal when they have the same set of decoded keys and
  each corresponding value is equal. The order of the entries does not affect
  equality.

Compare strings as written after parsing, with no conversion to numbers or
booleans.

### When documents are equivalent

Two valid INI documents are equivalent if they produce equal root tables.

Formatting, comments, and source spelling do not affect this comparison.
Statement order matters only insofar as it determines which table receives each
assignment.

## Encoding and source positions

### Input encoding

1. Input MUST be valid UTF-8.
1. At most one UTF-8 BOM is accepted, and only at byte offset zero. The BOM is
   excluded from semantic content, retained by source-preserving output, and
   omitted by canonical output.
1. LF and CRLF line endings are accepted. A bare CR is rejected.
1. A final line MAY omit its line ending.
1. A `control-scalar` is U+0000 through U+001F or U+007F through U+009F; it
   includes NUL and DEL. Raw control scalars are rejected except U+0009 when
   matched as horizontal whitespace. LF and CRLF are permitted only as line
   endings. Quoted escapes are the permitted way to represent controlled
   semantic characters.

### Positions

A location has three fields. Count byte offsets from 0. Count lines and columns
from 1, with one column per Unicode scalar. If an error has no location, omit
all three fields.

Byte offsets include an accepted three-byte UTF-8 BOM. The first scalar after
the BOM is at line 1, column 1. Each LF or CRLF advances the line by one and
resets the column to 1. The byte offset at end of input equals the input length.
An invalid UTF-8 byte takes the column immediately after the preceding valid
scalars on its line.

Use the original text to locate an error. Report the first byte or character
that violates the rule. For a duplicate or conflict, report the second key or
section name and also report the first declaration’s location if available. See
[Resource limits](#resource-limits) for the location of a limit error.

## Grammar

Each grammar rule defines a named pattern. Quoted text matches itself. A comma
joins items in order, `|` separates alternatives, `[ ]` marks an optional item,
and `{ }` allows zero or more repetitions. Parentheses group items. Text between
two question marks describes a pattern in words. A rule ends with a semicolon.

The `%x` notation gives a Unicode character or inclusive range in hexadecimal.
Inside quotes, `\t`, `\n`, and `\r` stand for tab, LF, and CR. The
`end-of-input` rule checks that no input remains.

```ebnf
(* INI grammar. *)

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

## Whitespace, comments, and text

### Keys and sections

A bare key MUST contain one or more ASCII characters. Its first character MUST
be an ASCII letter, underscore, or hyphen. Remaining characters MUST be ASCII
letters, decimal digits, underscores, or hyphens. Keys are case-sensitive. Key
spellings that resemble Boolean or numeric values remain keys because INI has no
reserved value words.

Quoted keys are not part of INI. A quote at key position is an `invalid-key`
error. Section names use the same bare-key grammar, are trimmed of horizontal
whitespace inside brackets, and cannot contain dots, quotes, brackets, line
endings, or control characters.

### Whitespace and comments

Horizontal whitespace MAY precede statements, surround a key and the `=`
separator, and surround a section name inside brackets. Remove spaces and tabs
at the edges of an unquoted value. Whitespace inside a quoted value is
preserved.

`#` and `;` begin full-line comments after optional indentation. They begin
inline comments only outside a quoted value and only when immediately preceded
by horizontal whitespace. A marker without preceding horizontal whitespace is
part of an unquoted value. Comments end at LF, CRLF, or end of input and may be
retained byte-for-byte by a source-preserving representation.

Check for the comment in the original line before removing spaces and tabs
around the value. In `key= #note`, the value is empty. In `key=#note`, the value
is `#note`.

## Document structure

### Document and sections

A document is an ordered sequence of blank lines, comments, section
declarations, and assignments. Assignments belong to the root table until the
first section header. Each section header selects the table for subsequent
assignments. The root table exists before parsing. A section declaration selects
a one-level child table; reopening that section selects the same table and
permits new assignments. An empty section name is invalid.

### Assignments

An assignment requires a bare key and `=`. A line containing a key without `=`
is invalid; INI does not support valueless options. The value is either an
unquoted value, a double-quoted value, or the empty value. An assignment with no
value after `=` produces the empty string.

An unquoted value extends to the first line ending or recognized inline comment.
Its horizontal edge whitespace is trimmed. Interior tabs are rejected as
`unexpected-token`. Permitted characters are literal, including quotes,
backslashes, commas, brackets, and colons.

A quoted value begins when the first non-whitespace character after `=` is `"`.
It ends at the next unescaped `"`. After the closing quote, the line may contain
horizontal whitespace and an inline comment. Empty quoted values are valid.
Single quotes are literal in unquoted values.

A leading double quote commits the parser to `quoted-value`. A malformed escape,
missing closing quote, or trailing non-comment text causes a parse failure.

### Quoted-value escapes

The only valid escapes are `\\`, `\"`, `\n`, `\r`, `\t`, and `\u` followed by
exactly four hexadecimal digits. A `\u` escape representing a UTF-16 high
surrogate MUST be immediately followed by a second `\u` escape representing a
low surrogate; the pair decodes to one Unicode scalar. Lone surrogates, invalid
pairs, non-hexadecimal digits, and unknown escapes are `invalid-escape` errors
positioned at the backslash introducing the escape. A raw control scalar or line
ending in a quoted value is an `invalid-string` positioned at that scalar. A
missing closing quote is an `invalid-string` positioned at the opening quote,
and non-whitespace content after a closing quote is an `invalid-string`
positioned at its first scalar.

### Duplicates and conflicts

Two assignments with the same key in the same table are `duplicate-key` errors.
The same key may occur once in the root and once in a section. Repeated section
declarations are allowed and are not duplicate sections. An assignment whose key
names an existing table, or a section whose name names an existing scalar, is a
`scalar-table-conflict` error.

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
| `unexpected-token` | The input does not match the grammar at this point, including a colon separator or continuation line. | The first token or character that violates the rule. |
| `invalid-key` | A key or section name violates the key rules. | The first invalid byte or character, or the quote or bracket specified by the relevant rule. |
| `invalid-string` | A quoted value is malformed or has trailing non-comment content. | The opening delimiter, offending scalar, or line ending selected by this specification. |
| `invalid-escape` | A quoted value contains an invalid escape or Unicode escape sequence. | The backslash introducing the escape. |
| `duplicate-key` | An assignment duplicates a key in its table. | The second declaration's key. The first declaration position is required in the diagnostic when it exists. |
| `scalar-table-conflict` | A name in the root table is used for both a value and a section. | The second conflicting key or section name. The first declaration position is required when it exists. |
| `resource-limit` | The input or output exceeds a configured limit. | The first byte, declaration, token, or source range that would put the count over the limit. |
| `unsupported-representation` | Writing a value would change its INI string value. | No source position is required. |

An INI parser MUST use the category spellings above.

## Resource limits

An implementation may enforce configured limits on input or output. These limits
affect whether an operation succeeds. The grammar and the values it defines stay
the same.

### What counts toward each limit

Use the counts below regardless of how much memory an implementation uses.

- **Input bytes** count the complete original input, including an accepted BOM.
  A parser with an input limit stops at the first input byte that would exceed
  the limit. Count the original bytes before decoding strings or keys.
- **Nesting depth** does not apply. INI rejects constructs beyond the specified
  root plus one section level and does not use this dimension.
- **Total values** count one string per assignment, before storing it. The root
  table, section tables, comments, whitespace, and punctuation add nothing to
  this count.
- **Table entries** count each key/value member inserted into any semantic table
  once, in one global document counter. Reopening a section adds only new
  members. A rejected duplicate adds no entry. The root table itself is not an
  entry.
- **Array elements** do not apply. INI has no arrays.
- **String bytes** count UTF-8 bytes in decoded semantic string values after
  quote and escape processing and after INI unquoted-value edge trimming. The
  count is global across the document; an empty string contributes zero.
- **Key bytes** count UTF-8 bytes in decoded keys and key components, including
  section names. The count is global; brackets and other structural delimiters
  are not decoded key bytes.
- **Retained comment bytes** count source bytes of comments retained by a
  source-preserving representation, including the marker, comment text, and its
  source line-ending bytes. A parse that discards comments does not charge this
  counter.
- **Output bytes** count emitted UTF-8/source bytes in the canonical or
  source-preserving result. If a configured limit would be exceeded, the result
  is unsuccessful. Output accounting is based on bytes, not characters.

Report a limit error where the input first puts the count over the limit. For an
input-byte limit, report the first byte that would exceed it. For the other
limits, it is the declaration or source range that would put the count over the
limit.

## Canonical output

Canonical output writes the parsed result in a standard form and omits comments.

1. The output is valid UTF-8 with LF line endings.
1. Section headers contain no interior padding (`[name]`). Root assignments are
   emitted before sections.
1. Root keys and section names are sorted by the UTF-8 bytes of the decoded
   names.
1. Assignments within each section are sorted by decoded UTF-8 bytes.
1. Assignments with nonempty values use exactly one ASCII space on each side of
   `=`.
1. Emit exactly one blank line between the root assignments and the first
   section when both are present, and between consecutive sections. Omit leading
   and trailing blank lines.
1. An empty value is emitted as `key =` with no trailing horizontal whitespace.
   A value is emitted unquoted only when it is nonempty, has no edge whitespace,
   does not begin with `"`, `#`, or `;`, contains no control character, and
   contains no comment marker preceded by horizontal whitespace. Otherwise it is
   emitted as a double-quoted value. Within a quoted value, backslash and double
   quote are always escaped, LF, CR, and tab use `\n`, `\r`, and `\t`, and all
   other permitted non-control Unicode scalars are emitted literally. Other
   semantic control characters use `\u` followed by four uppercase hexadecimal
   digits.
1. An empty root table encodes as zero bytes. Nonempty output ends with exactly
   one LF.

Canonical output MUST reparse to an equivalent parsed result.

## Source-preserving output

Source-preserving rendering is separate from the parsed result. If an
implementation provides it, rendering an unmodified valid INI source MUST
reproduce the input byte-for-byte, including BOM, line endings, final-newline
state, indentation, blank lines, comment marker choice, quote style, escape
spelling, raw value spelling, and statement order.

Host APIs and editing operations are outside this specification.

## Features outside this format

INI does not define:

- colon assignment separators or valueless options;
- quoted keys, quoted section names, or single-quoted string delimiters;
- interpolation, inheritance, includes, environment access, or execution;
- repeated-key arrays or last-write-wins duplicates;
- multiline continuation values;
- platform registry semantics;
- implicit Boolean, number, date, duration, or null conversion;
- case-insensitive lookup or key normalization.

## Dialect compatibility

The INI dialect defined here is independent of CFX, Python `configparser`, and
EditorConfig.

| Source | Owner | Scope and relevant behavior | Review date |
| --- | --- | --- | --- |
| [Python `configparser`](https://docs.python.org/3/library/configparser.html) | Python Software Foundation and Python core developers | A configurable INI-like parser with selectable delimiters, comments, duplicate handling, case transformation, interpolation, and continuations. | 2026-08-29 |
| [EditorConfig Specification 0.17.2](https://spec.editorconfig.org/) | EditorConfig Team | An INI-like application format with sections, `=` pairs, comment lines, trimmed values, globs, discovery, and precedence. | 2026-08-29 |
