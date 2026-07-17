// Package cfx implements the CFX format.
//
// CFX v0.1 is data-only. It does not read files beyond the explicitly requested path,
// does not access environment variables, cannot execute code, and does not dereference
// imports. Parsing is deterministic and suitable for bootstrap and configuration tools.
// Bare keys start with an ASCII letter, underscore, or hyphen and may continue
// with ASCII digits. Non-ASCII bare keys are rejected to keep tokenization
// deterministic.

package cfx
