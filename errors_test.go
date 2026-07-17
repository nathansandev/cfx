package cfx

import (
	"errors"
	"strings"
	"testing"
)

func TestErrorFormat(t *testing.T) {
	tests := []struct {
		name string
		err  *Error
		want string
	}{
		{
			name: "full position",
			err:  PositionError("test.conf", 10, 5, "unexpected character"),
			want: "test.conf:10:5: unexpected character",
		},
		{
			name: "line only",
			err:  &Error{Line: 3, Column: 1, Message: "bad key"},
			want: "3:1: bad key",
		},
		{
			name: "no position",
			err:  &Error{Message: "mode required"},
			want: "mode required",
		},
		{
			name: "with cause",
			err: &Error{
				Line:    5,
				Column:  2,
				Message: "parse failed",
				Cause:   errors.New("unexpected EOF"),
			},
			want: "5:2: parse failed: unexpected EOF",
		},
		{
			name: "filename only",
			err:  &Error{Filename: "app.conf", Message: "empty file"},
			want: "app.conf: empty file",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.err.Error()
			if got != tc.want {
				t.Errorf("Error():\n  got  %q\n  want %q", got, tc.want)
			}
		})
	}
}

func TestErrorUnwrap(t *testing.T) {
	inner := errors.New("root cause")
	outer := &Error{Message: "wrapped", Cause: inner}
	if !errors.Is(outer, inner) {
		t.Error("errors.Is should find the inner cause")
	}
	var target *Error
	if !errors.As(outer, &target) {
		t.Error("errors.As should find the outer Error")
	}
}

func TestPositionErrorf(t *testing.T) {
	err := PositionErrorf("file.cfx", 7, 3, "key %q already defined", "host")
	s := err.Error()
	if !strings.Contains(s, "file.cfx:7:3:") {
		t.Errorf("expected position prefix, got %q", s)
	}
	if !strings.Contains(s, "\"host\"") {
		t.Errorf("expected formatted key name, got %q", s)
	}
}
