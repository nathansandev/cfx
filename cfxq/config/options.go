package config

import (
	cfx "github.com/nathansandev/cfx/go"
)

// Limits mirrors the finite CFX resource limits consumed by parse and marshal.
// Zero selects the library default for each dimension. Negative values are
// rejected by the CFX library.
type Limits struct {
	MaxInputBytes           int64
	MaxNestingDepth         int64
	MaxTotalValues          int64
	MaxTableEntries         int64
	MaxArrayElements        int64
	MaxStringBytes          int64
	MaxKeyBytes             int64
	MaxRetainedCommentBytes int64
	MaxOutputBytes          int64
}

// toOptions builds CFX options for a concrete language mode.
func (l Limits) toOptions(mode cfx.Mode) cfx.Options {
	return cfx.Options{
		Mode:                    mode,
		MaxInputBytes:           l.MaxInputBytes,
		MaxNestingDepth:         l.MaxNestingDepth,
		MaxTotalValues:          l.MaxTotalValues,
		MaxTableEntries:         l.MaxTableEntries,
		MaxArrayElements:        l.MaxArrayElements,
		MaxStringBytes:          l.MaxStringBytes,
		MaxKeyBytes:             l.MaxKeyBytes,
		MaxRetainedCommentBytes: l.MaxRetainedCommentBytes,
		MaxOutputBytes:          l.MaxOutputBytes,
	}
}
