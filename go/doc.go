// Package cfx parses, edits, and serializes CONF, INI, and CFX configuration.
//
// CONF and INI store string values. CFX supports typed values, arrays, and
// tables. Select a format with ModeConf, ModeIni, or ModeCfx, or use ModeAuto
// with a file API to select the format from the file extension.
//
// Use ParseFile, ParseBytes, or ParseReader to read values. Use ParseSyntaxFile,
// ParseSyntaxBytes, or ParseSyntaxReader to retain the source for editing.
// Encode serializes a Config and Marshal serializes Go data. Version reports
// the release version embedded in the build.
//
// Parsing treats configuration as data. It does not import files, read the
// environment, interpolate values, execute code, or resolve secrets.
package cfx
