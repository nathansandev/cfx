package config

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/nathansandev/cfx/cfxq/query"
)

func TestParseStringConfPlanExample(t *testing.T) {
	doc, err := ParseString("host = localhost\n", ModeConf, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	got := doc.Root.Object["host"]
	if got.Kind != query.StringKind || got.String != "localhost" {
		t.Fatalf("host = %#v, want string localhost", got)
	}
}

func TestParseStringCfxTypedPort(t *testing.T) {
	doc, err := ParseString("port = 8080\n", ModeCfx, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	got := doc.Root.Object["port"]
	if !got.Number.Integer || got.Number.Int != 8080 {
		t.Fatalf("port = %#v, want integer 8080", got)
	}
}

func TestParseStringIniSection(t *testing.T) {
	src := "name = demo\n[server]\nhost = localhost\n"
	doc, err := ParseString(src, ModeIni, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if doc.Root.Object["name"].String != "demo" {
		t.Fatalf("name = %#v", doc.Root.Object["name"])
	}
	server := doc.Root.Object["server"]
	if server.Kind != query.ObjectKind || server.Object["host"].String != "localhost" {
		t.Fatalf("server = %#v", server)
	}
}

func TestParseReaderRejectsAuto(t *testing.T) {
	_, err := ParseString("a = b\n", ModeAuto, Limits{})
	e, ok := AsError(err)
	if !ok || e.Kind != KindStdinAuto {
		t.Fatalf("err = %v", err)
	}
}

func TestParseFileAutoByExtension(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.cfx")
	if err := os.WriteFile(path, []byte("port = 8080\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	doc, err := ParseFile(path, ModeAuto, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if doc.Mode != ModeCfx {
		t.Fatalf("mode = %s", doc.Mode)
	}
	if doc.Root.Object["port"].Number.Int != 8080 {
		t.Fatalf("port = %#v", doc.Root.Object["port"])
	}
}

func TestParseFileExtensionCaseInsensitive(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.CONF")
	if err := os.WriteFile(path, []byte("host = localhost\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	doc, err := ParseFile(path, ModeAuto, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if doc.Mode != ModeConf {
		t.Fatalf("mode = %s", doc.Mode)
	}
	if doc.Root.Object["host"].String != "localhost" {
		t.Fatalf("host = %#v", doc.Root.Object["host"])
	}
}

func TestParseFileUnsupportedExtensionBeforeOpen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.toml")
	// File does not exist; extension error must win over open error.
	_, err := ParseFile(path, ModeAuto, Limits{})
	e, ok := AsError(err)
	if !ok || e.Kind != KindUnsupportedExtension {
		t.Fatalf("err = %v, want unsupported extension", err)
	}
}

func TestParseFileExplicitModeOverridesExtension(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "legacy.txt")
	if err := os.WriteFile(path, []byte("host = localhost\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	doc, err := ParseFile(path, ModeConf, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if doc.Mode != ModeConf || doc.Root.Object["host"].String != "localhost" {
		t.Fatalf("doc = %#v", doc)
	}
}

func TestParseCfxAssertionsNotInRoot(t *testing.T) {
	src := "count: INT = 3\n"
	doc, err := ParseString(src, ModeCfx, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if doc.Root.Object["count"].Number.Int != 3 {
		t.Fatalf("count = %#v", doc.Root.Object["count"])
	}
	for k := range doc.Root.Object {
		if strings.Contains(k, ":") {
			t.Fatalf("assertion key leaked into root: %q", k)
		}
	}
	if got := doc.Assertions["count"]; got != "int" {
		t.Fatalf("assertions = %#v", doc.Assertions)
	}
}

func TestParseBoundedInputLimit(t *testing.T) {
	_, err := ParseString("host = localhost\n", ModeConf, Limits{MaxInputBytes: 4})
	if err == nil {
		t.Fatal("expected input limit error")
	}
}

func TestParseConcreteModeMatrix(t *testing.T) {
	cases := []struct {
		mode    Mode
		source  string
		section string
	}{
		{ModeConf, "host = localhost\nport = 8080", "[server]\nname = app\n"},
		{ModeIni, "host = localhost\nport = 8080", "[server]\nname = app\n"},
		{ModeCfx, "host = \"localhost\"\nport = 8080", "[server]\nname = \"app\"\n"},
	}
	for _, tc := range cases {
		t.Run(tc.mode.String(), func(t *testing.T) {
			doc, err := ParseString(tc.source, tc.mode, Limits{})
			if err != nil {
				t.Fatal(err)
			}
			if doc.Mode != tc.mode || doc.Root.Kind != query.ObjectKind {
				t.Fatalf("document mode/root = %s/%s", doc.Mode, doc.Root.TypeName())
			}
			for _, key := range []string{"host", "port"} {
				if got := doc.Root.Object[key]; got.Kind != query.StringKind {
					if tc.mode != ModeCfx || key != "port" || got.Kind != query.NumberKind {
						t.Errorf("%s.%s kind = %s", tc.mode, key, got.TypeName())
					}
				}
			}
			sectionDoc, err := ParseString(tc.section, tc.mode, Limits{})
			if err != nil {
				t.Fatal(err)
			}
			if got := sectionDoc.Root.Object["server"].Object["name"]; got.Kind != query.StringKind || got.String != "app" {
				t.Errorf("section member = %#v", got)
			}
		})
	}
}

func TestParseReaderRejectsInvalidUTF8InEveryMode(t *testing.T) {
	for _, mode := range []Mode{ModeConf, ModeIni, ModeCfx} {
		t.Run(mode.String(), func(t *testing.T) {
			_, err := ParseBytes([]byte{'x', '=', ' ', 0xff, '\n'}, mode, Limits{})
			if err == nil {
				t.Fatal("invalid UTF-8 input was accepted")
			}
			if _, ok := AsError(err); !ok {
				t.Fatalf("parse error type = %T, want backend diagnostic", err)
			}
		})
	}
}

func TestParseReaderRejectsHostileAndConflictingDocuments(t *testing.T) {
	cases := []struct {
		mode Mode
		src  string
	}{
		{ModeConf, "key = first\nkey = second\n"},
		{ModeIni, "key = first\nkey = second\n"},
		{ModeCfx, "key = first\nkey = second\n"},
		{ModeCfx, "key = 01\n"},
		{ModeCfx, "section = 2\n[section]\nvalue = 1\n"},
	}
	for _, tc := range cases {
		t.Run(tc.mode.String()+"/"+strings.ReplaceAll(tc.src, "\n", "_"), func(t *testing.T) {
			if _, err := ParseString(tc.src, tc.mode, Limits{}); err == nil {
				t.Fatalf("ParseString(%q, %s) unexpectedly succeeded", tc.src, tc.mode)
			}
		})
	}
}

func TestParseLimitsAreEnforcedAtAndBeyondBoundary(t *testing.T) {
	src := "key = \"x\"\n"
	if _, err := ParseString(src, ModeCfx, Limits{MaxInputBytes: int64(len(src))}); err != nil {
		t.Fatalf("input exactly at byte budget rejected: %v", err)
	}
	if _, err := ParseReader(bytes.NewReader([]byte(src+" ")), ModeCfx, Limits{MaxInputBytes: int64(len(src))}); err == nil {
		t.Fatal("input beyond byte budget was accepted")
	}
	if _, err := ParseString("value = \"long\"\n", ModeCfx, Limits{MaxStringBytes: 3}); err == nil {
		t.Fatal("string exceeding byte budget was accepted")
	}
}

func TestParseDoesNotResolveIncludeOrExecuteValues(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "marker")
	if err := os.WriteFile(marker, []byte("unchanged"), 0o600); err != nil {
		t.Fatal(err)
	}
	command := "$(touch " + marker + ")"
	src := "include = " + strconv.Quote(marker) + "\ncommand = " + strconv.Quote(command) + "\n"
	doc, err := ParseString(src, ModeCfx, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if got := doc.Root.Object["include"]; got.Kind != query.StringKind || got.String != marker {
		t.Fatalf("include-like value = %#v", got)
	}
	if got := doc.Root.Object["command"]; got.Kind != query.StringKind || got.String != command {
		t.Fatalf("command-like value = %#v", got)
	}
	data, err := os.ReadFile(marker)
	if err != nil || string(data) != "unchanged" {
		t.Fatalf("marker after parse = %q, %v", data, err)
	}
}
