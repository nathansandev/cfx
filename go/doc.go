// Package cfx provides Go APIs for parsing, serializing, and decoding the
// repository-owned CONF, INI, and CFX configuration languages.
//
// # Project identity
//
// The CFX project is a specification-first library family. CONF (.conf) and
// INI (.ini) are closed v0.1.0 languages. CFX (.cfx, Config Extended) is the
// evolving language. Each language specification under docs/ is complete and
// authoritative for that language. This package implements those
// specifications; it remains alpha software.
//
// There is no universal external .conf or .ini compatibility claim. Modes are
// ModeAuto, ModeConf, ModeIni, and ModeCfx. Completeness of the current feature
// set is not an API stability promise.
//
// # Native API notes
//
// This Go package is one of four independent native implementations (Go, C,
// C++, Rust). It does not call the experimental C ABI in abi/cfx.h. Shared
// conformance fixtures live under tests/fixtures/spec/. Semantic parse,
// lossless CST, canonical and lossless marshal, structured errors, and
// configurable limits are part of this package surface.
//
// The language family is data-only. Parsers do not import files, read the
// environment, interpolate values, execute code, or resolve secrets.
package cfx
