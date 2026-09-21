// Package cfx provides Go APIs for parsing, serializing, and decoding CFX configuration
// documents.
//
// The CFX project defines three configuration languages—CONF, INI, and CFX—through the language
// specifications under docs/. Each language specification is complete and authoritative for that
// language. The project charter is also authoritative.
// This package implements those specifications; it remains alpha software in the v0.x.x series
// until the project charter says otherwise.
//
// The language family is data-only. Its parsers do not import files, read the environment,
// interpolate values, execute code, or resolve secrets.
package cfx
