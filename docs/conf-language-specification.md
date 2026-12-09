______________________________________________________________________

## title: "CONF Language Specification" created: 2026-08-29 last_updated: 2026-12-06 language: CONF

# CONF Language Specification

CONF is a line-oriented configuration language for `.conf` files. A document
contains raw string assignments in a root table or in named sections one level
below it.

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
| Assignment | A statement that sets a key to a value, such as `name = Ada`. |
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
| Raw value | Value text read without quote or escape processing. Spaces and tabs at the edges are removed. |

## Values and tables

### Value types

Implementations MUST use the identifiers below when naming value types in
portable APIs, error reports, test fixtures, or saved forms of the parsed
result.

| Stable identifier | Meaning | Produced by CONF |
| --- | --- | --- |
| `string` | A valid UTF-8 sequence representing Unicode scalars. | yes |
| `table` | A string-keyed collection of values. | structural |

CONF assignments produce `string` values only. The root and each named section
are tables.

### Parsed result

The parsed result is the root table, including its string values and named
sections. Entries in a table have no required order.

Comments, whitespace, source order, and source spelling are not part of CONF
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

Two valid CONF documents are equivalent if they produce equal root tables.

Formatting, comments, and source spelling do not affect this comparison.
Statement order matters only insofar as it determines which table receives each
assignment.

## Encoding and source positions

### Input encoding

1. Input MUST be valid UTF-8.
1. At most one UTF-8 BOM is accepted, and only at byte offset zero. The BOM is
   excluded from semantic content, retained by source-preserving output, and
   omitted by canonical output.
1. LF and CRLF line endings are accepted. A bare CR is not a line ending and is
   rejected.
1. A final line MAY omit its line ending.
1. A `control-scalar` is U+0000 through U+001F or U+007F through U+009F; it
   includes NUL and DEL. Raw control scalars are rejected except U+0009 when
   matched as horizontal whitespace. LF and CRLF are permitted only as line
   endings. Other Unicode scalars are permitted where the surrounding production
   permits text.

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
(* CONF grammar. *)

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
raw-value = value-char, { value-char } ;
blank-body = hspace ;
comment-body = hspace, "#", { comment-char } ;
inline-comment = nonempty-hspace, "#", { comment-char } ;
section-body = hspace, "[", hspace, key, hspace, "]", ( hspace | inline-comment ) ;
assignment-body = hspace, key, hspace, "=", hspace, [ raw-value ], ( hspace | inline-comment ) ;
line-body = blank-body | comment-body | section-body | assignment-body ;
line = line-body, line-end ;
final-line = nonempty-hspace | comment-body | section-body | assignment-body ;
document = [ bom ], { line }, [ final-line ], end-of-input ;

(* The raw-value/inline-comment boundary is selected at the first # whose immediately preceding
   source scalar is horizontal whitespace. UTF-8 validity, control-character policy, and source
   positions are defined by this specification. *)
```

## Whitespace, comments, and text

### Keys

A bare key MUST contain one or more ASCII characters. The first character MUST
be an ASCII letter, underscore, or hyphen. Remaining characters MUST be ASCII
letters, decimal digits, underscores, or hyphens. Keys are case-sensitive. CONF
does not reserve the spellings `true`, `false`, or `null`.

Quoted keys are not part of CONF. A quote at key position is an `invalid-key`
error rather than an alternate spelling. Dots are not key characters and
therefore cannot form nested paths.

### Whitespace

Horizontal whitespace MAY precede a statement, surround a key, surround the
assignment separator, and surround a section name inside brackets. Horizontal
whitespace at both edges of a raw value is removed before the string is stored.
Interior spaces are preserved. A tab inside the raw value after trimming is an
`unexpected-token` error.

Blank lines contain only horizontal whitespace and a line ending, or only
horizontal whitespace at end of input. Blank lines have no semantic effect and
may be retained by a source-preserving representation.

### Comments

- A `#` after optional indentation starts a full-line comment.
- An inline `#` starts a comment only when it is preceded immediately by
  horizontal whitespace.
- A `#` without preceding horizontal whitespace is part of the raw value.
- A comment ends before LF, CRLF, or at end of input.
- The comment marker, text, indentation, line ending, and placement may be
  retained by a source-preserving representation.

Apply the inline-comment rule to the original source before trimming. In
`key= #note`, the value is empty. In `key=#note`, the value is `#note`.

## Document structure

### Document

A document is an ordered sequence of blank lines, comments, section
declarations, and assignments. Assignments belong to the root table until the
first section header. Each section header selects the table for subsequent
assignments. Statements are processed from left to right.

### Assignments

An assignment has a key, an equals sign, and an optional raw value. The key and
equals sign are required. A missing value is the empty string. A raw value ends
at the first line ending or at an inline comment marker. After comment removal,
its horizontal edge whitespace is removed; all remaining characters and internal
whitespace are preserved exactly as the semantic string.

Quotes, backslashes, brackets, braces, commas, colons, and numeric-looking text
have no special value meaning in CONF. They are ordinary raw characters unless
they are rejected by the encoding or control-character rules.

### Sections

A section declaration consists of a non-empty bare key enclosed in brackets. The
section name is trimmed of horizontal whitespace inside the brackets. A section
name cannot contain a dot, quote, bracket, line ending, or control character.

The root table exists before parsing begins. A root assignment adds a key to it.
A section selects a single-level child table. Reopening the same section extends
that table. An assignment whose key already names a table, or a section whose
name already names a scalar, fails with `scalar-table-conflict`.

### Duplicates

Two assignments with the same key in the same table are a `duplicate-key` error,
regardless of whether their source spelling differs in whitespace. The same key
may appear once in the root and once in a section. Repeated section declarations
are not duplicates; they select the existing section and permit new keys.
Repeating an assignment in a reopened section is still a duplicate.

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
| `unexpected-token` | The input does not match the grammar at this point. | The first token or character that violates the rule. |
| `invalid-key` | A key or section name violates the key rules. | The first invalid byte or character, or the quote or bracket specified by the relevant rule. |
| `duplicate-key` | An assignment duplicates a key in its table. | The second declaration's key. The first declaration position is required in the diagnostic when it exists. |
| `scalar-table-conflict` | A name in the root table is used for both a value and a section. | The second conflicting key or section name. The first declaration position is required when it exists. |
| `resource-limit` | The input or output exceeds a configured limit. | The first byte, declaration, token, or source range that would put the count over the limit. |
| `unsupported-representation` | Writing a value would change its CONF string value. | No source position is required. |

A CONF parser MUST use the category spellings above.

## Resource limits

An implementation may enforce configured limits on input or output. These limits
affect whether an operation succeeds. The grammar and the values it defines stay
the same.

### What counts toward each limit

Use the counts below regardless of how much memory an implementation uses.

- **Input bytes** count the complete original input, including an accepted BOM.
  A parser with an input limit stops at the first input byte that would exceed
  the limit. Count the original bytes before decoding strings or keys.
- **Nesting depth** does not apply. CONF rejects constructs beyond the specified
  root plus one section level and does not use this dimension.
- **Total values** count one string per assignment, before storing it. The root
  table, section tables, comments, whitespace, and punctuation add nothing to
  this count.
- **Table entries** count each key/value member inserted into any semantic table
  once, in one global document counter. Reopening a section adds only new
  members. A rejected duplicate adds no entry. The root table itself is not an
  entry.
- **Array elements** do not apply. CONF has no arrays.
- **String bytes** count UTF-8 bytes in decoded semantic string values after
  CONF edge trimming. The count is global across the document; an empty string
  contributes zero.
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
1. Root assignments are emitted before sections.
1. Root keys and section names are sorted by the UTF-8 bytes of the decoded
   names.
1. Assignments within each section are sorted by decoded UTF-8 bytes.
1. Non-empty assignments use exactly one ASCII space on each side of `=`. An
   empty assignment is emitted as `key =` with no trailing horizontal
   whitespace. Section headers contain no interior padding (`[name]`).
1. Emit exactly one blank line between the root assignments and the first
   section when both are present, and between consecutive sections. Omit leading
   and trailing blank lines.
1. An empty root table encodes as zero bytes. Nonempty output ends with exactly
   one LF.
1. A value is emitted as raw text without quoting or escaping. A leading `#`
   would start a comment because canonical assignments place a space after `=`.
   Canonical encoding fails with `unsupported-representation` if a value begins
   with `#`, has edge whitespace, contains an inline comment boundary or a
   control character, or contains invalid UTF-8.

Canonical output MUST reparse to an equivalent parsed result.

## Source-preserving output

Source-preserving rendering is separate from the parsed result. If an
implementation provides it, rendering an unmodified valid CONF source MUST
reproduce the input byte-for-byte, including BOM, line endings, final-newline
state, indentation, blank lines, comments, raw value spelling, and statement
order.

Host APIs and editing operations are outside this specification.

## Features outside this format

CONF does not define:

- typed scalars, arrays, inline tables, or nested tables;
- quoted keys, quoted values, escape processing, or continuation lines;
- dotted keys or dotted sections;
- colon assignment separators;
- interpolation, imports, environment access, execution, or secret resolution;
- last-write-wins duplicate handling;
- implicit conversion to numbers, booleans, dates, or null.

## Dialect compatibility

CONF is independent of CFX and application-specific `.conf` formats such as
Apache and NGINX configuration.

| Source | Owner | Scope and relevant behavior | Review date |
| --- | --- | --- | --- |
| [Apache configuration files](https://httpd.apache.org/docs/2.4/configuring.html) | Apache Software Foundation | Apache server directives, line continuation, quoting, includes, and expansion. | 2026-08-29 |
| [NGINX Beginner's Guide](https://nginx.org/en/docs/beginners_guide.html) | NGINX / F5 | NGINX directives terminated by semicolons, nested brace blocks, contexts, and hash comments. | 2026-08-29 |
