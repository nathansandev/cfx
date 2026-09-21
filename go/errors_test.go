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

func TestNewPositionError(t *testing.T) {
	err := NewPositionError(ErrorCategoryInvalidKey, "test.conf", 5, 1, 6, "bad key")
	if err.Category != ErrorCategoryInvalidKey {
		t.Errorf("Category = %q, want %q", err.Category, ErrorCategoryInvalidKey)
	}
	if err.Filename != "test.conf" {
		t.Errorf("Filename = %q, want %q", err.Filename, "test.conf")
	}
	if !err.OffsetValid || err.Offset != 5 {
		t.Errorf("OffsetValid/Offset = %v/%d, want true/5", err.OffsetValid, err.Offset)
	}
	if err.Line != 1 || err.Column != 6 {
		t.Errorf("Line/Column = %d/%d, want 1/6", err.Line, err.Column)
	}
	if err.Position == nil || *err.Position != (Position{Offset: 5, Line: 1, Column: 6}) {
		t.Errorf("Position = %#v, want &{Offset:5 Line:1 Column:6}", err.Position)
	}
	if err.Message != "bad key" {
		t.Errorf("Message = %q, want %q", err.Message, "bad key")
	}
	if got := err.Error(); got != "test.conf:1:6: bad key" {
		t.Errorf("Error() = %q, want %q", got, "test.conf:1:6: bad key")
	}
}

func TestNewPositionErrorOffsetOnly(t *testing.T) {
	err := NewPositionError(ErrorCategoryInvalidUTF8, "test.conf", 3, 0, 0, "invalid utf-8")
	if err.Category != ErrorCategoryInvalidUTF8 {
		t.Errorf("Category = %q, want %q", err.Category, ErrorCategoryInvalidUTF8)
	}
	if !err.OffsetValid || err.Offset != 3 {
		t.Errorf("OffsetValid/Offset = %v/%d, want true/3", err.OffsetValid, err.Offset)
	}
	if err.Line != 0 || err.Column != 0 {
		t.Errorf("Line/Column = %d/%d, want 0/0", err.Line, err.Column)
	}
	if err.Position != nil {
		t.Errorf("Position = %#v, want nil", err.Position)
	}
	if got := err.Error(); got != "test.conf: invalid utf-8" {
		t.Errorf("Error() = %q, want %q", got, "test.conf: invalid utf-8")
	}
}

func TestNewPositionErrorf(t *testing.T) {
	err := NewPositionErrorf(ErrorCategoryDuplicateKey, "file.cfx", 12, 2, 3, "key %q already defined", "host")
	if err.Category != ErrorCategoryDuplicateKey {
		t.Errorf("Category = %q, want %q", err.Category, ErrorCategoryDuplicateKey)
	}
	if !err.OffsetValid || err.Offset != 12 {
		t.Errorf("OffsetValid/Offset = %v/%d, want true/12", err.OffsetValid, err.Offset)
	}
	if err.Line != 2 || err.Column != 3 {
		t.Errorf("Line/Column = %d/%d, want 2/3", err.Line, err.Column)
	}
	if err.Position == nil || *err.Position != (Position{Offset: 12, Line: 2, Column: 3}) {
		t.Errorf("Position = %#v, want &{Offset:12 Line:2 Column:3}", err.Position)
	}
	if err.Message != `key "host" already defined` {
		t.Errorf("Message = %q, want %q", err.Message, `key "host" already defined`)
	}
	if got := err.Error(); got != `file.cfx:2:3: key "host" already defined` {
		t.Errorf("Error() = %q, want %q", got, `file.cfx:2:3: key "host" already defined`)
	}
}

func TestPositionErrorLegacyFields(t *testing.T) {
	err := PositionError("test.conf", 10, 5, "unexpected character")
	if err.Category != "" {
		t.Errorf("Category = %q, want empty", err.Category)
	}
	if err.OffsetValid {
		t.Error("OffsetValid = true, want false (legacy API has no offset)")
	}
	if err.Offset != 0 {
		t.Errorf("Offset = %d, want 0", err.Offset)
	}
	if err.Position != nil {
		t.Errorf("Position = %#v, want nil", err.Position)
	}
	if err.Line != 10 || err.Column != 5 {
		t.Errorf("Line/Column = %d/%d, want 10/5", err.Line, err.Column)
	}
	if got := err.Error(); got != "test.conf:10:5: unexpected character" {
		t.Errorf("Error() = %q, want %q", got, "test.conf:10:5: unexpected character")
	}
}

func TestPositionErrorfLegacyFields(t *testing.T) {
	err := PositionErrorf("file.cfx", 7, 3, "key %q already defined", "host")
	if err.Category != "" {
		t.Errorf("Category = %q, want empty", err.Category)
	}
	if err.OffsetValid || err.Position != nil {
		t.Errorf("OffsetValid/Position = %v/%#v, want false/nil", err.OffsetValid, err.Position)
	}
	if err.Message != `key "host" already defined` {
		t.Errorf("Message = %q, want %q", err.Message, `key "host" already defined`)
	}
	if got := err.Error(); got != `file.cfx:7:3: key "host" already defined` {
		t.Errorf("Error() = %q, want %q", got, `file.cfx:7:3: key "host" already defined`)
	}
}
