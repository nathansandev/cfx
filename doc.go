// Package cfx implements parsing and serialization for the CFX configuration
// format.
//
// CFX v0.2 is data-only. It does not read files beyond the explicitly requested path,
// does not access environment variables, cannot execute code, and does not dereference
// imports. Parsing and serialization are deterministic and suitable for bootstrap and
// configuration tools. Bare keys start with an ASCII letter, underscore, or hyphen and
// may continue with ASCII digits. Non-ASCII bare keys are rejected to keep tokenization
// deterministic.
//
// The package exposes separate document-oriented Parse functions and
// encoding/json-style Unmarshal functions for decoding into Go values. Marshal
// serializes Go values and parsed document values with sorted keys.

package cfx
