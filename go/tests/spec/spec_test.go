package spec_test

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	cfx "github.com/nathansandev/cfx/go"
)

var fixtureCategories = []string{"valid", "invalid", "canonical", "lossless", "limits"}

type fixtureLanguage struct {
	name      string
	root      string
	extension string
	mode      cfx.Mode
}

type fixtureCase struct {
	id             string
	category       string
	stem           string
	sourcePath     string
	valuesPath     string
	errorPath      string
	outputPath     string
	limitsPath     string
	changesPath    string
	options        cfx.Options
	expectedValues *cfx.Config
	expectedError  *expectedError
}

type expectedError struct {
	category      cfx.ErrorCategory
	position      *cfx.Position
	firstPosition *cfx.Position
}

type fixtureFileKind string

const (
	fixtureSource         fixtureFileKind = "source"
	fixtureExpectedValues fixtureFileKind = "expected values"
	fixtureExpectedError  fixtureFileKind = "expected error"
	fixtureExpectedOutput fixtureFileKind = "expected output"
	fixtureLimits         fixtureFileKind = "limits"
	fixtureChanges        fixtureFileKind = "changes"
)

var fixtureArtifactSuffixes = []struct {
	suffix string
	kind   fixtureFileKind
}{
	{suffix: ".expected.values", kind: fixtureExpectedValues},
	{suffix: ".expected.error", kind: fixtureExpectedError},
	{suffix: ".expected.output", kind: fixtureExpectedOutput},
	{suffix: ".limits", kind: fixtureLimits},
	{suffix: ".changes", kind: fixtureChanges},
}

func TestSpecificationFixtures(t *testing.T) {
	repository := repositoryRoot(t)
	languages := []fixtureLanguage{
		{name: "conf", root: "conf", extension: ".conf", mode: cfx.ModeConf},
		{name: "ini", root: "ini", extension: ".ini", mode: cfx.ModeIni},
		{name: "cfx", root: "cfx", extension: ".cfx", mode: cfx.ModeCfx},
	}
	for _, language := range languages {
		language := language
		t.Run(language.name, func(t *testing.T) {
			root := filepath.Join(repository, "tests", "fixtures", "spec", language.root)
			cases, err := scanFixtureLanguage(root, language)
			if err != nil {
				t.Fatal(err)
			}
			for _, tc := range cases {
				tc := tc
				t.Run(tc.id, func(t *testing.T) {
					runSpecificationFixture(t, language, tc)
				})
			}
		})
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

func scanFixtureLanguage(root string, language fixtureLanguage) ([]fixtureCase, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, fmt.Errorf("read fixture language directory %s: %w", root, err)
	}

	wantedCategories := make(map[string]struct{}, len(fixtureCategories))
	for _, category := range fixtureCategories {
		wantedCategories[category] = struct{}{}
	}
	seenCategories := make(map[string]struct{}, len(entries))
	for _, entry := range entries {
		if _, ok := wantedCategories[entry.Name()]; !ok {
			return nil, fmt.Errorf("%s: unexpected language-root entry %q", root, entry.Name())
		}
		if !entry.IsDir() {
			return nil, fmt.Errorf("%s: category %q is not a directory", root, entry.Name())
		}
		seenCategories[entry.Name()] = struct{}{}
	}
	for _, category := range fixtureCategories {
		if _, ok := seenCategories[category]; !ok {
			return nil, fmt.Errorf("%s: missing category directory %q", root, category)
		}
	}

	var cases []fixtureCase
	for _, category := range fixtureCategories {
		categoryCases, err := scanFixtureCategory(filepath.Join(root, category), category, language)
		if err != nil {
			return nil, err
		}
		cases = append(cases, categoryCases...)
	}
	sort.Slice(cases, func(i, j int) bool { return cases[i].id < cases[j].id })
	return cases, nil
}

func scanFixtureCategory(root, category string, language fixtureLanguage) ([]fixtureCase, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, fmt.Errorf("read fixture category directory %s: %w", root, err)
	}

	byStem := make(map[string]*fixtureCase)
	for _, entry := range entries {
		if entry.IsDir() {
			return nil, fmt.Errorf("%s: unexpected nested directory %q; fixtures must be flat", root, entry.Name())
		}
		info, err := entry.Info()
		if err != nil {
			return nil, fmt.Errorf("inspect fixture file %s: %w", filepath.Join(root, entry.Name()), err)
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("%s: fixture entry %q is not a regular file", root, entry.Name())
		}

		kind, stem, ok := classifyFixtureFile(entry.Name(), language.extension)
		if !ok || stem == "" {
			return nil, fmt.Errorf("%s: unknown or invalid fixture file %q", root, entry.Name())
		}
		tc := byStem[stem]
		if tc == nil {
			tc = &fixtureCase{
				id:       filepath.ToSlash(filepath.Join(category, stem)),
				category: category,
				stem:     stem,
				options:  cfx.Options{Mode: language.mode},
			}
			byStem[stem] = tc
		}
		path := filepath.Join(root, entry.Name())
		switch kind {
		case fixtureSource:
			if tc.sourcePath != "" {
				return nil, fmt.Errorf("%s: duplicate source for case %q", root, stem)
			}
			tc.sourcePath = path
		case fixtureExpectedValues:
			if tc.valuesPath != "" {
				return nil, fmt.Errorf("%s: duplicate expected values for case %q", root, stem)
			}
			tc.valuesPath = path
		case fixtureExpectedError:
			if tc.errorPath != "" {
				return nil, fmt.Errorf("%s: duplicate expected error for case %q", root, stem)
			}
			tc.errorPath = path
		case fixtureExpectedOutput:
			if tc.outputPath != "" {
				return nil, fmt.Errorf("%s: duplicate expected output for case %q", root, stem)
			}
			tc.outputPath = path
		case fixtureLimits:
			if tc.limitsPath != "" {
				return nil, fmt.Errorf("%s: duplicate limits file for case %q", root, stem)
			}
			tc.limitsPath = path
		case fixtureChanges:
			if tc.changesPath != "" {
				return nil, fmt.Errorf("%s: duplicate changes file for case %q", root, stem)
			}
			tc.changesPath = path
		}
	}

	stems := make([]string, 0, len(byStem))
	for stem := range byStem {
		stems = append(stems, stem)
	}
	sort.Strings(stems)
	cases := make([]fixtureCase, 0, len(stems))
	for _, stem := range stems {
		tc := *byStem[stem]
		if err := validateFixtureCase(&tc, language); err != nil {
			return nil, err
		}
		cases = append(cases, tc)
	}
	return cases, nil
}

func classifyFixtureFile(name, extension string) (fixtureFileKind, string, bool) {
	if strings.HasSuffix(name, extension) {
		return fixtureSource, strings.TrimSuffix(name, extension), true
	}
	for _, artifact := range fixtureArtifactSuffixes {
		if strings.HasSuffix(name, artifact.suffix) {
			return artifact.kind, strings.TrimSuffix(name, artifact.suffix), true
		}
	}
	return "", "", false
}

func validateFixtureCase(tc *fixtureCase, language fixtureLanguage) error {
	if tc.sourcePath == "" {
		return fmt.Errorf("%s: case %q has no %s source", tc.category, tc.stem, language.extension)
	}
	switch tc.category {
	case "valid":
		if tc.valuesPath == "" {
			return fmt.Errorf("%s: case %q is missing %s.expected.values", tc.category, tc.stem, tc.stem)
		}
		if tc.errorPath != "" || tc.outputPath != "" || tc.limitsPath != "" || tc.changesPath != "" {
			return fmt.Errorf("%s: case %q has an artifact not allowed for a valid case", tc.category, tc.stem)
		}
	case "invalid":
		if tc.errorPath == "" {
			return fmt.Errorf("%s: case %q is missing %s.expected.error", tc.category, tc.stem, tc.stem)
		}
		if tc.valuesPath != "" || tc.outputPath != "" || tc.limitsPath != "" || tc.changesPath != "" {
			return fmt.Errorf("%s: case %q has an artifact not allowed for an invalid case", tc.category, tc.stem)
		}
	case "canonical":
		if tc.valuesPath == "" || tc.outputPath == "" {
			return fmt.Errorf("%s: case %q requires expected values and expected output", tc.category, tc.stem)
		}
		if tc.errorPath != "" || tc.limitsPath != "" || tc.changesPath != "" {
			return fmt.Errorf("%s: case %q has an artifact not allowed for a canonical case", tc.category, tc.stem)
		}
	case "lossless":
		if tc.outputPath == "" {
			return fmt.Errorf("%s: case %q is missing %s.expected.output", tc.category, tc.stem, tc.stem)
		}
		if tc.errorPath != "" || tc.limitsPath != "" {
			return fmt.Errorf("%s: case %q has an artifact not allowed for a lossless case", tc.category, tc.stem)
		}
		if tc.changesPath == "" && tc.valuesPath != "" {
			return fmt.Errorf("%s: case %q has expected values without configuration modification instructions", tc.category, tc.stem)
		}
		if tc.changesPath != "" && tc.valuesPath == "" {
			return fmt.Errorf("%s: modified lossless case %q is missing expected values", tc.category, tc.stem)
		}
	case "limits":
		if tc.limitsPath == "" {
			return fmt.Errorf("%s: case %q is missing %s.limits", tc.category, tc.stem, tc.stem)
		}
		if (tc.valuesPath == "") == (tc.errorPath == "") {
			return fmt.Errorf("%s: case %q requires exactly one of expected values or expected error", tc.category, tc.stem)
		}
		if tc.outputPath != "" || tc.changesPath != "" {
			return fmt.Errorf("%s: case %q has an artifact not allowed for a limits case", tc.category, tc.stem)
		}
	default:
		return fmt.Errorf("unknown fixture category %q", tc.category)
	}

	if tc.valuesPath != "" {
		data, err := os.ReadFile(tc.valuesPath)
		if err != nil {
			return fmt.Errorf("read expected values %s: %w", tc.valuesPath, err)
		}
		expectedValues, err := parseExpectedValues(data)
		if err != nil {
			return fmt.Errorf("parse expected values %s: %w", tc.valuesPath, err)
		}
		tc.expectedValues = expectedValues
	}
	if tc.errorPath != "" {
		data, err := os.ReadFile(tc.errorPath)
		if err != nil {
			return fmt.Errorf("read expected error %s: %w", tc.errorPath, err)
		}
		parsedExpectedError, err := parseExpectedError(data)
		if err != nil {
			return fmt.Errorf("parse expected error %s: %w", tc.errorPath, err)
		}
		tc.expectedError = parsedExpectedError
	}
	if tc.limitsPath != "" {
		data, err := os.ReadFile(tc.limitsPath)
		if err != nil {
			return fmt.Errorf("read limits %s: %w", tc.limitsPath, err)
		}
		options, err := parseLimitSettings(data, language.mode)
		if err != nil {
			return fmt.Errorf("parse limits %s: %w", tc.limitsPath, err)
		}
		tc.options = options
	}
	return nil
}

func runSpecificationFixture(t *testing.T, language fixtureLanguage, tc fixtureCase) {
	t.Helper()
	source, err := os.ReadFile(tc.sourcePath)
	if err != nil {
		t.Fatal(err)
	}
	doc, parseErr := cfx.ParseSyntaxBytes(source, tc.options)
	if tc.category == "invalid" || (tc.category == "limits" && tc.expectedError != nil) {
		assertExpectedError(t, parseErr, tc.expectedError, tc.id)
		if doc != nil {
			t.Fatalf("%s returned a document for an expected error", tc.id)
		}
		return
	}
	if parseErr != nil {
		t.Fatalf("ParseSyntaxBytes(%s): %v", tc.sourcePath, parseErr)
	}
	if doc == nil || doc.Root() == nil || doc.Root().Kind != cfx.SyntaxNodeDocument {
		t.Fatalf("ParseSyntaxBytes(%s) returned an invalid SyntaxDocument", tc.sourcePath)
	}
	if tc.expectedValues != nil && tc.changesPath == "" {
		assertExpectedValues(t, doc.Values(), tc.expectedValues, tc.id)
	}

	switch tc.category {
	case "canonical":
		got, err := cfx.Encode(doc.Values(), cfx.Options{Mode: language.mode})
		if err != nil {
			t.Fatalf("Marshal(%s): %v", tc.sourcePath, err)
		}
		assertExpectedOutput(t, tc.outputPath, got, "canonical output")
	case "lossless":
		if tc.changesPath != "" {
			ops, err := parseChangesFile(tc.changesPath)
			if err != nil {
				t.Fatalf("parse changes %s: %v", tc.changesPath, err)
			}
			if err := applyChanges(doc, ops); err != nil {
				t.Fatalf("apply changes %s: %v", tc.changesPath, err)
			}
			if tc.expectedValues != nil {
				assertExpectedValues(t, doc.Values(), tc.expectedValues, tc.id)
			}
		}
		got, err := doc.Render()
		if err != nil {
			t.Fatalf("Render(%s): %v", tc.sourcePath, err)
		}
		assertExpectedOutput(t, tc.outputPath, got, "lossless output")
	}
}

func assertExpectedOutput(t *testing.T, outputPath string, actualOutput []byte, label string) {
	t.Helper()
	expectedOutput, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(actualOutput, expectedOutput) {
		t.Fatalf("%s = %q, want %q", label, actualOutput, expectedOutput)
	}
}

func assertExpectedValues(t *testing.T, actualValues, expectedValues *cfx.Config, id string) {
	t.Helper()
	if !cfx.ConfigEqual(actualValues, expectedValues) {
		t.Fatalf("%s parsed values differ from expected values", id)
	}
}

func assertExpectedError(t *testing.T, actualErr error, expectedError *expectedError, id string) {
	t.Helper()
	if actualErr == nil {
		t.Fatalf("%s returned no error", id)
	}
	if expectedError == nil {
		t.Fatalf("%s has no parsed expected error", id)
	}
	var actualError *cfx.Error
	if !errors.As(actualErr, &actualError) {
		t.Fatalf("%s error type = %T, want *cfx.Error", id, actualErr)
	}
	if actualError.Category != expectedError.category {
		t.Fatalf("%s error category = %q, want %q", id, actualError.Category, expectedError.category)
	}
	actualPosition := structuredPosition(actualError)
	if !positionsEqual(actualPosition, expectedError.position) {
		t.Fatalf("%s error position = %#v, want %#v", id, actualPosition, expectedError.position)
	}
	if expectedError.firstPosition != nil && !positionsEqual(actualError.FirstPosition, expectedError.firstPosition) {
		t.Fatalf("%s first declaration position = %#v, want %#v", id, actualError.FirstPosition, expectedError.firstPosition)
	}
}

func structuredPosition(err *cfx.Error) *cfx.Position {
	if err == nil {
		return nil
	}
	if err.Position != nil {
		return err.Position
	}
	if err.OffsetValid || err.Line != 0 || err.Column != 0 {
		return &cfx.Position{Offset: err.Offset, Line: err.Line, Column: err.Column}
	}
	return nil
}

func positionsEqual(a, b *cfx.Position) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func parseExpectedValues(data []byte) (*cfx.Config, error) {
	if !utf8.Valid(data) {
		return nil, fmt.Errorf("expected values are not UTF-8")
	}
	document := &cfx.Config{Root: make(cfx.Table), Assertions: make(map[string]string)}
	declared := make(map[string]struct{})
	var assertionPaths []struct {
		parts []string
		name  string
	}
	text := string(data)
	for lineNumber, line := range strings.Split(text, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if line == "" {
			continue
		}
		record := strings.SplitN(line, "\t", 3)
		if len(record) != 3 {
			return nil, fmt.Errorf("line %d is not a kind, path, literal record", lineNumber+1)
		}
		parts, err := decodeExpectedPath(record[1])
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", lineNumber+1, err)
		}
		id := expectedPathID(parts)
		if record[0] == "assertion" {
			if len(parts) == 0 || record[2] == "" {
				return nil, fmt.Errorf("line %d: assertion requires a value path and name", lineNumber+1)
			}
			assertionPaths = append(assertionPaths, struct {
				parts []string
				name  string
			}{parts: parts, name: record[2]})
			continue
		}
		if _, exists := declared[id]; exists {
			return nil, fmt.Errorf("line %d: duplicate value path", lineNumber+1)
		}
		value, err := parseExpectedLiteral(record[0], record[2])
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", lineNumber+1, err)
		}
		if err := installExpectedValue(document, parts, value, declared); err != nil {
			return nil, fmt.Errorf("line %d: %w", lineNumber+1, err)
		}
	}
	for _, assertion := range assertionPaths {
		path, ok := expectedAssertionPath(document.Root, assertion.parts)
		if !ok {
			return nil, fmt.Errorf("assertion path %q has no expected value", strings.Join(assertion.parts, "."))
		}
		if _, exists := document.Assertions[path]; exists {
			return nil, fmt.Errorf("duplicate assertion path %q", path)
		}
		document.Assertions[path] = assertion.name
	}
	return document, nil
}

func decodeExpectedPath(raw string) ([]string, error) {
	if raw == "" || raw == "/" {
		return nil, nil
	}
	if !strings.HasPrefix(raw, "/") {
		return nil, fmt.Errorf("path %q is not a JSON Pointer", raw)
	}
	encodedParts := strings.Split(raw[1:], "/")
	parts := make([]string, len(encodedParts))
	for i, encoded := range encodedParts {
		var decoded strings.Builder
		for j := 0; j < len(encoded); j++ {
			if encoded[j] != '~' {
				decoded.WriteByte(encoded[j])
				continue
			}
			if j+1 >= len(encoded) {
				return nil, fmt.Errorf("path %q has an incomplete JSON Pointer escape", raw)
			}
			switch encoded[j+1] {
			case '0':
				decoded.WriteByte('~')
			case '1':
				decoded.WriteByte('/')
			default:
				return nil, fmt.Errorf("path %q has an invalid JSON Pointer escape", raw)
			}
			j++
		}
		parts[i] = decoded.String()
		if parts[i] == "" {
			return nil, fmt.Errorf("path %q contains an empty component", raw)
		}
	}
	return parts, nil
}

func parseExpectedLiteral(kind, literal string) (cfx.Value, error) {
	switch kind {
	case "string":
		value, err := strconv.Unquote(literal)
		if err != nil {
			return nil, fmt.Errorf("invalid string literal %q: %w", literal, err)
		}
		if !utf8.ValidString(value) {
			return nil, fmt.Errorf("string literal is not UTF-8")
		}
		return cfx.String{S: value}, nil
	case "integer":
		value, err := strconv.ParseInt(literal, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("invalid integer literal %q: %w", literal, err)
		}
		return cfx.Int{I: value}, nil
	case "float":
		if !strings.HasPrefix(literal, "0x") || len(literal) != len("0x")+16 {
			return nil, fmt.Errorf("float literal %q is not 16 hexadecimal binary64 bits", literal)
		}
		bits, err := strconv.ParseUint(literal[2:], 16, 64)
		if err != nil {
			return nil, fmt.Errorf("invalid float literal %q: %w", literal, err)
		}
		return cfx.Float{F: math.Float64frombits(bits)}, nil
	case "boolean":
		switch literal {
		case "true":
			return cfx.Bool{B: true}, nil
		case "false":
			return cfx.Bool{B: false}, nil
		default:
			return nil, fmt.Errorf("invalid Boolean literal %q", literal)
		}
	case "null":
		if literal != "" {
			return nil, fmt.Errorf("null literal must be empty")
		}
		return cfx.Null{}, nil
	case "array":
		if literal != "" {
			return nil, fmt.Errorf("array literal must be empty")
		}
		return cfx.Array{V: []cfx.Value{}}, nil
	case "table":
		if literal != "" {
			return nil, fmt.Errorf("table literal must be empty")
		}
		return cfx.TableValue{T: make(cfx.Table)}, nil
	default:
		return nil, fmt.Errorf("unknown expected value kind %q", kind)
	}
}

// changeOperation is one parsed line of a lossless modification `.changes`
// fixture file. It drives the configuration-modification API on a SyntaxDocument.
type changeOperation struct {
	op    string
	parts []string
	value cfx.Value
	index int
	name  string
}

func parseChangesFile(path string) ([]changeOperation, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if !utf8.Valid(data) {
		return nil, fmt.Errorf("changes are not UTF-8")
	}
	var ops []changeOperation
	for lineNumber, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSuffix(line, "\r")
		if line == "" {
			continue
		}
		fields := strings.Split(line, "\t")
		op, err := parseChangeLine(lineNumber+1, fields)
		if err != nil {
			return nil, err
		}
		ops = append(ops, op)
	}
	return ops, nil
}

func parseChangeLine(lineNumber int, fields []string) (changeOperation, error) {
	if len(fields) == 0 || fields[0] == "" {
		return changeOperation{}, fmt.Errorf("line %d: missing operation", lineNumber)
	}
	operation := fields[0]
	switch operation {
	case "replace-scalar", "insert-assignment", "append-array", "append-array-entry":
		if len(fields) != 4 {
			return changeOperation{}, fmt.Errorf("line %d: %s requires path, kind, and literal", lineNumber, operation)
		}
		parts, err := decodeExpectedPath(fields[1])
		if err != nil {
			return changeOperation{}, fmt.Errorf("line %d: %w", lineNumber, err)
		}
		value, err := parseExpectedLiteral(fields[2], fields[3])
		if err != nil {
			return changeOperation{}, fmt.Errorf("line %d: %w", lineNumber, err)
		}
		return changeOperation{op: operation, parts: parts, value: value}, nil
	case "remove-assignment", "create-table", "remove-table", "remove-assertion":
		if len(fields) != 2 {
			return changeOperation{}, fmt.Errorf("line %d: %s requires a path", lineNumber, operation)
		}
		parts, err := decodeExpectedPath(fields[1])
		if err != nil {
			return changeOperation{}, fmt.Errorf("line %d: %w", lineNumber, err)
		}
		return changeOperation{op: operation, parts: parts}, nil
	case "remove-array-element", "remove-array-entry":
		if len(fields) != 3 {
			return changeOperation{}, fmt.Errorf("line %d: %s requires path and index", lineNumber, operation)
		}
		parts, err := decodeExpectedPath(fields[1])
		if err != nil {
			return changeOperation{}, fmt.Errorf("line %d: %w", lineNumber, err)
		}
		index, err := strconv.Atoi(fields[2])
		if err != nil || index < 0 {
			return changeOperation{}, fmt.Errorf("line %d: invalid array index %q", lineNumber, fields[2])
		}
		return changeOperation{op: operation, parts: parts, index: index}, nil
	case "set-assertion":
		if len(fields) != 3 {
			return changeOperation{}, fmt.Errorf("line %d: set-assertion requires path and name", lineNumber)
		}
		parts, err := decodeExpectedPath(fields[1])
		if err != nil {
			return changeOperation{}, fmt.Errorf("line %d: %w", lineNumber, err)
		}
		if fields[2] == "" {
			return changeOperation{}, fmt.Errorf("line %d: set-assertion requires a name", lineNumber)
		}
		return changeOperation{op: operation, parts: parts, name: fields[2]}, nil
	default:
		return changeOperation{}, fmt.Errorf("line %d: unknown operation %q", lineNumber, operation)
	}
}

func applyChanges(doc *cfx.SyntaxDocument, ops []changeOperation) error {
	for _, op := range ops {
		var err error
		switch op.op {
		case "replace-scalar":
			err = doc.ReplaceScalarPath(op.parts, op.value)
		case "insert-assignment":
			err = doc.InsertAssignmentPath(op.parts, op.value)
		case "remove-assignment":
			err = doc.RemoveAssignmentPath(op.parts)
		case "create-table":
			err = doc.CreateSectionPath(op.parts)
		case "remove-table":
			err = doc.RemoveSectionPath(op.parts)
		case "append-array":
			err = doc.AppendArrayElementPath(op.parts, op.value)
		case "append-array-entry":
			err = doc.AppendArrayTableEntryPath(op.parts, op.value)
		case "remove-array-element":
			err = doc.RemoveArrayElementPath(op.parts, op.index)
		case "remove-array-entry":
			err = doc.RemoveArrayTableEntryPath(op.parts, op.index)
		case "set-assertion":
			err = doc.SetAssertionPath(op.parts, op.name)
		case "remove-assertion":
			err = doc.RemoveAssertionPath(op.parts)
		default:
			err = fmt.Errorf("unknown operation %q", op.op)
		}
		if err != nil {
			return fmt.Errorf("%s: %w", op.op, err)
		}
	}
	return nil
}

func installExpectedValue(document *cfx.Config, parts []string, value cfx.Value, declared map[string]struct{}) error {
	id := expectedPathID(parts)
	if len(parts) == 0 {
		if _, ok := value.(cfx.TableValue); !ok {
			return fmt.Errorf("root expected value must be a table")
		}
		if _, exists := declared[id]; exists {
			return fmt.Errorf("duplicate root expected value")
		}
		if len(document.Root) != 0 {
			return fmt.Errorf("root expected value must precede other values")
		}
		document.Root = value.(cfx.TableValue).T
		declared[id] = struct{}{}
		return nil
	}

	updated, err := installExpectedValueAt(cfx.TableValue{T: document.Root}, parts, value, declared, id)
	if err != nil {
		return err
	}
	document.Root = updated.(cfx.TableValue).T
	declared[id] = struct{}{}
	return nil
}

func installExpectedValueAt(current cfx.Value, parts []string, value cfx.Value, declared map[string]struct{}, id string) (cfx.Value, error) {
	if len(parts) == 0 {
		return current, fmt.Errorf("expected value path is empty")
	}
	switch container := current.(type) {
	case cfx.TableValue:
		part := parts[0]
		if len(parts) == 1 {
			existing, exists := container.T[part]
			if exists {
				// Structural section tables are not represented by their own
				// record in the existing encoding. An explicit table record may
				// therefore confirm an implicitly created table without replacing
				// its children.
				if _, explicit := declared[id]; explicit {
					return nil, fmt.Errorf("duplicate value path %q", strings.Join(parts, "."))
				}
				if _, existingTable := existing.(cfx.TableValue); !existingTable {
					return nil, fmt.Errorf("value path %q is already a non-table value", strings.Join(parts, "."))
				}
				if _, expectedTable := value.(cfx.TableValue); !expectedTable {
					return nil, fmt.Errorf("value path %q was implicitly made a table", strings.Join(parts, "."))
				}
			} else {
				container.T[part] = value
			}
			return container, nil
		}
		child, ok := container.T[part]
		if !ok {
			if isArrayIndex(parts[1]) {
				return nil, fmt.Errorf("array path %q is missing its array declaration", strings.Join(parts[:1], "."))
			}
			child = cfx.TableValue{T: make(cfx.Table)}
		}
		updated, err := installExpectedValueAt(child, parts[1:], value, declared, id)
		if err != nil {
			return nil, err
		}
		container.T[part] = updated
		return container, nil
	case cfx.Array:
		index, err := parseArrayIndex(parts[0])
		if err != nil {
			return nil, fmt.Errorf("array component %q is not a valid index", parts[0])
		}
		if len(parts) == 1 {
			if index != len(container.V) {
				return nil, fmt.Errorf("array index %d is out of order or duplicated", index)
			}
			container.V = append(container.V, value)
			return container, nil
		}
		if index >= len(container.V) {
			return nil, fmt.Errorf("array index %d is not present", index)
		}
		updated, err := installExpectedValueAt(container.V[index], parts[1:], value, declared, id)
		if err != nil {
			return nil, err
		}
		container.V[index] = updated
		return container, nil
	default:
		return nil, fmt.Errorf("path %q traverses a scalar", strings.Join(parts, "."))
	}
}

func expectedValue(root cfx.Table, parts []string) (cfx.Value, bool) {
	var current cfx.Value = cfx.TableValue{T: root}
	for _, part := range parts {
		switch container := current.(type) {
		case cfx.TableValue:
			value, ok := container.T[part]
			if !ok {
				return nil, false
			}
			current = value
		case cfx.Array:
			index, err := parseArrayIndex(part)
			if err != nil || index >= len(container.V) {
				return nil, false
			}
			current = container.V[index]
		default:
			return nil, false
		}
	}
	return current, true
}

func expectedAssertionPath(root cfx.Table, parts []string) (string, bool) {
	if len(parts) == 0 {
		return "", false
	}
	var current cfx.Value = cfx.TableValue{T: root}
	var path strings.Builder
	for _, part := range parts {
		switch container := current.(type) {
		case cfx.TableValue:
			value, ok := container.T[part]
			if !ok {
				return "", false
			}
			if path.Len() > 0 {
				path.WriteByte('.')
			}
			path.WriteString(part)
			current = value
		case cfx.Array:
			index, err := parseArrayIndex(part)
			if err != nil || index >= len(container.V) {
				return "", false
			}
			path.WriteString(fmt.Sprintf("[%d]", index))
			current = container.V[index]
		default:
			return "", false
		}
	}
	return path.String(), true
}

func expectedPathID(parts []string) string {
	if len(parts) == 0 {
		return "<root>"
	}
	return strings.Join(parts, "\x00")
}

func isArrayIndex(value string) bool {
	_, err := parseArrayIndex(value)
	return err == nil
}

func parseArrayIndex(value string) (int, error) {
	if value == "" {
		return 0, errors.New("empty array index")
	}
	parsed, err := strconv.ParseUint(value, 10, 64)
	if err != nil || uint64(int(parsed)) != parsed {
		return 0, fmt.Errorf("invalid array index %q", value)
	}
	return int(parsed), nil
}

func parseExpectedError(data []byte) (*expectedError, error) {
	if !utf8.Valid(data) {
		return nil, fmt.Errorf("expected error is not UTF-8")
	}
	fields := make(map[string]string)
	for lineNumber, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSuffix(line, "\r")
		if line == "" {
			continue
		}
		separator := strings.IndexByte(line, '=')
		if separator <= 0 {
			return nil, fmt.Errorf("line %d is not a key=value field", lineNumber+1)
		}
		key, value := line[:separator], line[separator+1:]
		switch key {
		case "category", "offset", "line", "column", "first_offset", "first_line", "first_column":
		default:
			return nil, fmt.Errorf("line %d has unknown field %q", lineNumber+1, key)
		}
		if _, exists := fields[key]; exists {
			return nil, fmt.Errorf("line %d repeats field %q", lineNumber+1, key)
		}
		fields[key] = value
	}
	categoryText, ok := fields["category"]
	if !ok || categoryText == "" {
		return nil, fmt.Errorf("category is required")
	}
	category := cfx.ErrorCategory(categoryText)
	if !knownErrorCategory(category) {
		return nil, fmt.Errorf("unknown error category %q", categoryText)
	}
	position, err := parseExpectedPosition(fields, "offset", "line", "column")
	if err != nil {
		return nil, err
	}
	firstPosition, err := parseExpectedPosition(fields, "first_offset", "first_line", "first_column")
	if err != nil {
		return nil, err
	}
	if position == nil && expectedErrorNeedsPosition(category) {
		return nil, fmt.Errorf("category %q requires offset, line, and column", category)
	}
	return &expectedError{category: category, position: position, firstPosition: firstPosition}, nil
}

func parseExpectedPosition(fields map[string]string, offsetKey, lineKey, columnKey string) (*cfx.Position, error) {
	count := 0
	for _, key := range []string{offsetKey, lineKey, columnKey} {
		if _, ok := fields[key]; ok {
			count++
		}
	}
	if count == 0 {
		return nil, nil
	}
	if count != 3 {
		return nil, fmt.Errorf("fields %q, %q, and %q must appear together", offsetKey, lineKey, columnKey)
	}
	offset, err := strconv.Atoi(fields[offsetKey])
	if err != nil || offset < 0 {
		return nil, fmt.Errorf("invalid %s %q", offsetKey, fields[offsetKey])
	}
	line, err := strconv.Atoi(fields[lineKey])
	if err != nil || line < 1 {
		return nil, fmt.Errorf("invalid %s %q", lineKey, fields[lineKey])
	}
	column, err := strconv.Atoi(fields[columnKey])
	if err != nil || column < 1 {
		return nil, fmt.Errorf("invalid %s %q", columnKey, fields[columnKey])
	}
	return &cfx.Position{Offset: offset, Line: line, Column: column}, nil
}

func knownErrorCategory(category cfx.ErrorCategory) bool {
	switch category {
	case cfx.ErrorCategoryInvalidMode,
		cfx.ErrorCategoryInvalidUTF8,
		cfx.ErrorCategoryUnexpectedToken,
		cfx.ErrorCategoryInvalidKey,
		cfx.ErrorCategoryInvalidString,
		cfx.ErrorCategoryInvalidEscape,
		cfx.ErrorCategoryInvalidNumber,
		cfx.ErrorCategoryIntegerOverflow,
		cfx.ErrorCategoryFloatUnderflow,
		cfx.ErrorCategoryNonFiniteFloat,
		cfx.ErrorCategoryDuplicateKey,
		cfx.ErrorCategoryDuplicateOrConflictingSection,
		cfx.ErrorCategoryScalarTableConflict,
		cfx.ErrorCategoryTypeAssertionMismatch,
		cfx.ErrorCategoryUnknownTypeAssertion,
		cfx.ErrorCategoryResourceLimit,
		cfx.ErrorCategoryUnsupportedRepresentation,
		cfx.ErrorCategoryIOFailure,
		cfx.ErrorCategoryInvalidEditOperation,
		cfx.ErrorCategoryABIMisuse:
		return true
	default:
		return false
	}
}

func expectedErrorNeedsPosition(category cfx.ErrorCategory) bool {
	switch category {
	case cfx.ErrorCategoryInvalidMode,
		cfx.ErrorCategoryUnsupportedRepresentation,
		cfx.ErrorCategoryIOFailure,
		cfx.ErrorCategoryInvalidEditOperation,
		cfx.ErrorCategoryABIMisuse:
		return false
	default:
		return true
	}
}

func parseLimitSettings(data []byte, mode cfx.Mode) (cfx.Options, error) {
	if !utf8.Valid(data) {
		return cfx.Options{}, fmt.Errorf("limits are not UTF-8")
	}
	options := cfx.Options{Mode: mode}
	seen := make(map[string]struct{})
	settingCount := 0
	profileSeen := false
	for lineNumber, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if line == "" {
			continue
		}
		if !strings.Contains(line, "=") {
			if profileSeen || settingCount != 0 {
				return cfx.Options{}, fmt.Errorf("line %d: a named profile cannot be combined with other settings", lineNumber+1)
			}
			if err := applyLimitProfile(&options, line); err != nil {
				return cfx.Options{}, fmt.Errorf("line %d: %w", lineNumber+1, err)
			}
			profileSeen = true
			settingCount++
			continue
		}
		key, valueText, ok := strings.Cut(line, "=")
		if !ok || strings.TrimSpace(key) == "" {
			return cfx.Options{}, fmt.Errorf("line %d: malformed limit setting", lineNumber+1)
		}
		key = strings.TrimSpace(key)
		valueText = strings.TrimSpace(valueText)
		if key == "profile" {
			if profileSeen || settingCount != 0 {
				return cfx.Options{}, fmt.Errorf("line %d: a named profile cannot be combined with other settings", lineNumber+1)
			}
			if err := applyLimitProfile(&options, valueText); err != nil {
				return cfx.Options{}, fmt.Errorf("line %d: %w", lineNumber+1, err)
			}
			profileSeen = true
			settingCount++
			continue
		}
		if _, exists := seen[key]; exists {
			return cfx.Options{}, fmt.Errorf("line %d: duplicate limit dimension %q", lineNumber+1, key)
		}
		seen[key] = struct{}{}
		value, err := strconv.ParseInt(valueText, 10, 64)
		if err != nil || value < 0 {
			return cfx.Options{}, fmt.Errorf("line %d: limit %q is not a non-negative integer", lineNumber+1, valueText)
		}
		if err := setLimitDimension(&options, key, value); err != nil {
			return cfx.Options{}, fmt.Errorf("line %d: %w", lineNumber+1, err)
		}
		settingCount++
	}
	if settingCount == 0 {
		return cfx.Options{}, fmt.Errorf("at least one limit setting is required")
	}
	return options, nil
}

func applyLimitProfile(options *cfx.Options, profile string) error {
	switch profile {
	case "small-input":
		options.MaxInputBytes = 64
	case "one-byte-input":
		options.MaxInputBytes = 1
	case "shallow-array", "deep-array":
		options.MaxNestingDepth = 1
	default:
		return fmt.Errorf("unknown limit profile %q", profile)
	}
	return nil
}

func setLimitDimension(options *cfx.Options, dimension string, value int64) error {
	switch dimension {
	case "input-bytes":
		options.MaxInputBytes = value
	case "nesting-depth":
		options.MaxNestingDepth = value
	case "total-values":
		options.MaxTotalValues = value
	case "table-entries":
		options.MaxTableEntries = value
	case "array-elements":
		options.MaxArrayElements = value
	case "string-bytes":
		options.MaxStringBytes = value
	case "key-bytes":
		options.MaxKeyBytes = value
	case "retained-comment-bytes":
		options.MaxRetainedCommentBytes = value
	case "output-bytes":
		options.MaxOutputBytes = value
	default:
		return fmt.Errorf("unknown limit dimension %q", dimension)
	}
	return nil
}
