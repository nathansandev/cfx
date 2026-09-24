// Package cfx provides Go APIs for parsing, serializing, and decoding the
// repository-owned CONF, INI, and CFX configuration languages.
//
// # Project identity
//
// The CFX project is a configuration-language library family. CONF (.conf) and
// INI (.ini) syntax and semantics are closed at language version v0.1.0. CFX
// (.cfx, Config Extended) is the typed configuration data language. Each
// language specification under docs/ is complete and authoritative for that
// language. This package implements those specifications.
//
// There is no universal external .conf or .ini compatibility claim. Modes are
// ModeAuto, ModeConf, ModeIni, and ModeCfx.
//
// Version reports the CFX project release version from the Go module version
// or Git build metadata. CONF and INI syntax and semantics remain closed at
// language version v0.1.0; their specification document release labels follow
// the CFX repository Git tag.
//
// # Native API notes
//
// This Go package is one of four independent native implementations (Go, C,
// C++, Rust). It does not call the C ABI in abi/cfx.h. Shared
// conformance fixtures live under tests/fixtures/spec/. Semantic parse,
// lossless CST, canonical and lossless marshal, structured errors, and
// configurable limits are part of this package surface.
//
// The language family is data-only. Parsers do not import files, read the
// environment, interpolate values, execute code, or resolve secrets.
package cfx
