package spec_test

import (
	"encoding/csv"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	cfx "github.com/nathansandev/cfx/go"
)

type manifestCase struct {
	id            string
	language      string
	category      string
	inputPath     string
	semanticPath  string
	outputPath    string
	errorCategory cfx.ErrorCategory
	errorOffset   int
	errorLine     int
	errorColumn   int
	limits        string
}

type specLanguage struct {
	name string
	mode cfx.Mode
}

func TestSpecificationFixtures(t *testing.T) {
	repository := repositoryRoot(t)
	languages := []specLanguage{
		{name: "conf", mode: cfx.ModeConf},
		{name: "ini", mode: cfx.ModeIni},
		{name: "cfx", mode: cfx.ModeCfx},
	}
	for _, language := range languages {
		language := language
		manifest := filepath.Join(repository, "tests", "fixtures", "spec", language.name, "manifest.tsv")
		cases := readManifest(t, manifest)
		for _, tc := range cases {
			tc := tc
			t.Run(tc.id, func(t *testing.T) {
				source, err := os.ReadFile(fixturePath(repository, tc.inputPath))
				if err != nil {
					t.Fatal(err)
				}
				opts := fixtureOptions(language.mode, tc.limits)
				doc, parseErr := cfx.ParseCST(source, opts)
				if tc.category == "invalid" {
					assertInvalidCase(t, doc, parseErr, tc)
					return
				}
				if parseErr != nil {
					t.Fatalf("ParseCST(%s): %v", tc.inputPath, parseErr)
				}
				if doc == nil || doc.Root() == nil || doc.Root().Kind != cfx.CSTNodeDocument {
					t.Fatalf("ParseCST(%s) returned an invalid CST", tc.inputPath)
				}
				if tc.semanticPath != "" {
					assertSemanticFixture(t, repository, doc, tc.semanticPath)
				}
				switch tc.category {
				case "canonical":
					got, err := cfx.Marshal(doc.Values(), cfx.Options{Mode: language.mode})
					if err != nil {
						t.Fatalf("Marshal(%s): %v", tc.inputPath, err)
					}
					want, err := os.ReadFile(fixturePath(repository, tc.outputPath))
					if err != nil {
						t.Fatal(err)
					}
					if string(got) != string(want) {
						t.Fatalf("canonical output = %q, want %q", got, want)
					}
				case "lossless":
					got, err := doc.Render()
					if err != nil {
						t.Fatalf("Render(%s): %v", tc.inputPath, err)
					}
					want, err := os.ReadFile(fixturePath(repository, tc.outputPath))
					if err != nil {
						t.Fatal(err)
					}
					if string(got) != string(want) {
						t.Fatalf("lossless output = %q, want %q", got, want)
					}
				}
			})
		}
	}
}

func repositoryRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", "..", ".."))
}

func fixturePath(repository, path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(repository, filepath.FromSlash(path))
}

func readManifest(t *testing.T, path string) []manifestCase {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	reader := csv.NewReader(file)
	reader.Comma = '\t'
	reader.FieldsPerRecord = -1
	if _, err := reader.Read(); err != nil {
		t.Fatalf("read manifest header: %v", err)
	}
	var cases []manifestCase
	for {
		record, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("read manifest %s: %v", path, err)
		}
		if len(record) < 5 {
			t.Fatalf("manifest record has %d fields: %v", len(record), record)
		}
		// The CSV reader omits trailing empty fields, so a well-formed record
		// may have fewer than 12 fields. Pad the record back to the full
		// 12-column width so the fixed column meanings hold.
		if len(record) < 12 {
			record = append(record, make([]string, 12-len(record))...)
		}
		cases = append(cases, manifestCase{
			id:            record[0],
			language:      record[1],
			category:      record[3],
			inputPath:     record[4],
			semanticPath:  record[5],
			outputPath:    record[6],
			errorCategory: cfx.ErrorCategory(record[7]),
			errorOffset:   parseManifestInt(record[8]),
			errorLine:     parseManifestInt(record[9]),
			errorColumn:   parseManifestInt(record[10]),
			limits:        record[11],
		})
	}
	return cases
}

func parseManifestInt(value string) int {
	if value == "" {
		return 0
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return 0
	}
	return parsed
}

func fixtureOptions(mode cfx.Mode, profile string) cfx.Options {
	opts := cfx.Options{Mode: mode}
	switch profile {
	case "small-input":
		opts.MaxInputBytes = 64
	case "one-byte-input":
		opts.MaxInputBytes = 1
	case "shallow-array", "deep-array":
		opts.MaxNestingDepth = 1
	}
	return opts
}

func assertInvalidCase(t *testing.T, doc *cfx.CST, err error, tc manifestCase) {
	t.Helper()
	if doc != nil || err == nil {
		t.Fatalf("invalid case returned doc=%#v, err=%v", doc, err)
	}
	var structured *cfx.Error
	if !errors.As(err, &structured) {
		t.Fatalf("error type = %T, want *cfx.Error", err)
	}
	if structured.Category != tc.errorCategory || structured.Offset != tc.errorOffset || structured.Line != tc.errorLine || structured.Column != tc.errorColumn {
		t.Fatalf("error = category=%q position=%d:%d:%d, want %q:%d:%d:%d", structured.Category, structured.Offset, structured.Line, structured.Column, tc.errorCategory, tc.errorOffset, tc.errorLine, tc.errorColumn)
	}
}

func assertSemanticFixture(t *testing.T, repository string, doc *cfx.CST, path string) {
	t.Helper()
	data, err := os.ReadFile(fixturePath(repository, path))
	if err != nil {
		t.Fatal(err)
	}
	values := doc.Values()
	for _, line := range strings.Split(strings.TrimSuffix(string(data), "\n"), "\n") {
		if line == "" {
			continue
		}
		record := strings.SplitN(line, "\t", 3)
		if len(record) < 3 {
			t.Fatalf("malformed semantic record %q", line)
		}
		pathText := strings.TrimPrefix(record[1], "/")
		parts := decodeSemanticPath(record[1])
		if record[0] == "assertion" {
			got, ok := values.Assertion(pathText)
			if !ok || got != record[2] {
				t.Errorf("%s assertion = (%q, %v), want %q", record[1], got, ok, record[2])
			}
			continue
		}
		value, ok := semanticValue(values.Root, parts)
		if !ok || value.Type().String() != record[0] {
			t.Errorf("%s value = %v (ok=%v), want kind %s", record[1], value, ok, record[0])
			continue
		}
		switch record[0] {
		case "string":
			want, err := strconv.Unquote(record[2])
			got := value.(cfx.String).S
			if err != nil || got != want {
				t.Errorf("%s string = %q, want %q", record[1], got, want)
			}
		case "integer":
			want, err := strconv.ParseInt(record[2], 10, 64)
			if err != nil || value.(cfx.Int).I != want {
				t.Errorf("%s integer = %d, want %d", record[1], value.(cfx.Int).I, want)
			}
		case "float":
			want, err := strconv.ParseUint(strings.TrimPrefix(record[2], "0x"), 16, 64)
			if err != nil || math.Float64bits(value.(cfx.Float).F) != want {
				t.Errorf("%s float bits = %#x, want %#x", record[1], mathFloatBits(value.(cfx.Float).F), want)
			}
		case "boolean":
			want, err := strconv.ParseBool(record[2])
			if err != nil || value.(cfx.Bool).B != want {
				t.Errorf("%s boolean = %v, want %v", record[1], value.(cfx.Bool).B, want)
			}
		}
	}
}

func decodeSemanticPath(path string) []string {
	path = strings.TrimPrefix(path, "/")
	if path == "" {
		return []string{""}
	}
	parts := strings.Split(path, "/")
	for i := range parts {
		parts[i] = strings.ReplaceAll(strings.ReplaceAll(parts[i], "~1", "/"), "~0", "~")
	}
	return parts
}

func semanticValue(root cfx.Table, parts []string) (cfx.Value, bool) {
	if len(parts) == 1 && parts[0] == "" {
		return cfx.TableValue{T: root}, true
	}
	var current cfx.Value = cfx.TableValue{T: root}
	for _, part := range parts {
		switch value := current.(type) {
		case cfx.TableValue:
			next, ok := value.T[part]
			if !ok {
				return nil, false
			}
			current = next
		case cfx.Array:
			index, err := strconv.Atoi(part)
			if err != nil || index < 0 || index >= len(value.V) {
				return nil, false
			}
			current = value.V[index]
		default:
			return nil, false
		}
	}
	return current, true
}

func mathFloatBits(value float64) uint64 { return math.Float64bits(value) }

func TestReadManifestTrailingEmptyFields(t *testing.T) {
	manifest := filepath.Join(t.TempDir(), "manifest.tsv")
	content := strings.Join([]string{
		"case_id\tlanguage\tspec_version\tcategory\tinput_path\tsemantic_expected_path\toutput_expected_path\terror_category\terror_offset\terror_line\terror_column\tlimits",
		"TRAILING-VALID-001\tcfx\tv0.1.0\tvalid\tinput.cfx\tsemantic.semantic\t\t\t\t\t",
		"TRAILING-SHORT-001\tcfx\tv0.1.0\tvalid\tinput.cfx\tsemantic.semantic",
		"TRAILING-INVALID-001\tcfx\tv0.1.0\tinvalid\tinput.cfx\terror.error\t\tinvalid-key\t0\t1\t1\t",
		"TRAILING-LIMIT-001\tcfx\tv0.1.0\tlimits\tinput.cfx\tsemantic.semantic\t\t\t\t\t\tsmall-input",
	}, "\n")
	if err := os.WriteFile(manifest, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	cases := readManifest(t, manifest)
	if len(cases) != 4 {
		t.Fatalf("readManifest returned %d cases, want 4", len(cases))
	}

	valid := cases[0]
	if valid.id != "TRAILING-VALID-001" || valid.language != "cfx" || valid.category != "valid" ||
		valid.inputPath != "input.cfx" || valid.semanticPath != "semantic.semantic" ||
		valid.outputPath != "" || valid.errorCategory != "" || valid.errorOffset != 0 ||
		valid.errorLine != 0 || valid.errorColumn != 0 || valid.limits != "" {
		t.Fatalf("valid case = %#v", valid)
	}

	short := cases[1]
	if short.id != "TRAILING-SHORT-001" || short.category != "valid" ||
		short.semanticPath != "semantic.semantic" || short.outputPath != "" ||
		short.errorCategory != "" || short.errorOffset != 0 || short.errorLine != 0 ||
		short.errorColumn != 0 || short.limits != "" {
		t.Fatalf("short case = %#v", short)
	}

	invalid := cases[2]
	if invalid.id != "TRAILING-INVALID-001" || invalid.category != "invalid" ||
		invalid.errorCategory != cfx.ErrorCategory("invalid-key") || invalid.errorOffset != 0 ||
		invalid.errorLine != 1 || invalid.errorColumn != 1 || invalid.limits != "" {
		t.Fatalf("invalid case = %#v", invalid)
	}

	limits := cases[3]
	if limits.id != "TRAILING-LIMIT-001" || limits.category != "limits" ||
		limits.limits != "small-input" {
		t.Fatalf("limits case = %#v", limits)
	}
}
