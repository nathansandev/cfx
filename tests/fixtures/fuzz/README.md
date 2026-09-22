# Fuzz seed fixtures

The shared fuzz corpus is grouped first by language and then by operation:

```text
tests/fixtures/fuzz/{conf,ini,cfx}/{lexer,parser,marshal}/
```

Each language starts with five baseline lexer seeds, six baseline parser seeds, and
eleven baseline marshal seeds. CFX additionally includes array-section seeds for
the `[[path]]` and `---` syntax. Files are raw language inputs; their extensions
identify the grammar.
The seeds cover the features defined by the three language specifications rather
than importing assumptions from another project's corpus.

CONF and INI numeric seeds intentionally exercise numeric-looking strings,
because both languages keep assignment values as strings. CFX numeric seeds
exercise signed integers, finite binary64 floats, exponent notation, and the
specified range boundaries.
