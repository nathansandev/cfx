package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/nathansandev/cfx/cfxq/config"
	"github.com/nathansandev/cfx/cfxq/query"
)

type invocation struct {
	args   []string
	stdin  string
	stdout string
	stderr string
	status int
}

func TestCLIOutputAndDiagnostics(t *testing.T) {
	tests := []invocation{
		{args: []string{"--mode", "cfx", "{enabled: .enabled}"}, stdin: "enabled = true\n", stdout: "enabled = true\n", status: 0},
		{args: []string{"--mode", "conf", "."}, stdin: "port = 8080\n", stdout: "port = 8080\n", status: 0},
		{args: []string{"--mode", "ini", "."}, stdin: "host = localhost\n", stdout: "host = localhost\n", status: 0},
		{args: []string{"--mode", "conf", ".server.port"}, stdin: "[server]\nport = 8080\n", stderr: "cfxq: evaluation at byte 0 (line 1, column 1): nested path lookup is not allowed\n", status: 1},
		{args: []string{"--mode", "ini", "{server: .server}"}, stdin: "[server]\nport = 8080\n", stdout: "[server]\nport = 8080\n", status: 0},
		{args: []string{"--mode", "cfx", "{server: .server}"}, stdin: "[server]\nport = 8080\n", stdout: "[server]\nport = 8080\n", status: 0},
		{args: []string{"--mode", "conf", "--output", "conf", "."}, stdin: "host = localhost\n", stdout: "host = localhost\n", status: 0},
		{args: []string{"--mode", "cfx", `{port: .port}`}, stdin: "port = 8080\n", stdout: "port = 8080\n", status: 0},
		{args: []string{"--mode", "cfx", "--output", "auto", "."}, stdin: "name = \"demo\"\n", stdout: "name = \"demo\"\n", status: 0},
		{args: []string{"--mode", "cfx", "--null-input", "{}"}, stdout: "\n", status: 0},
		{args: []string{"--mode", "cfx", "--exit-status", "false"}, stdin: "", stderr: "cfxq: cfx: result 0: configuration output requires a single object/table result\n", status: 1},
		{args: []string{"--mode", "cfx", "--exit-status", "empty"}, stdin: "", status: 1},
		{args: []string{"--mode", "cfx", `("safe", 1)`}, stdin: "", stderr: "cfxq: cfx: result 0: configuration output requires a single object/table result\n", status: 1},
		{args: []string{"--mode", "cfx", ".items[]"}, stdin: "items = [1, 2]\n", stderr: "cfxq: cfx: result 0: configuration output requires a single object/table result\n", status: 1},
		{args: []string{"--mode", "auto", "."}, stdin: "host = x\n", stderr: "cfxq: mode auto requires a filename; specify --mode conf, --mode ini, or --mode cfx\n", status: 1},
		{args: []string{"--mode", "auto", "--null-input", "type"}, stderr: "cfxq: mode auto requires a filename; specify --mode conf, --mode ini, or --mode cfx\n", status: 1},
		{args: []string{"--mode", "cfx", "--compact"}, stderr: "cfxq: unknown option \"--compact\"\nTry 'cfxq --help' for usage.\n", status: 2},
		{args: []string{"--bogus"}, stderr: "cfxq: unknown option \"--bogus\"\nTry 'cfxq --help' for usage.\n", status: 2},
		{args: []string{"--mode", "cfx", "--mode", "ini"}, stderr: "cfxq: duplicate --mode option\nTry 'cfxq --help' for usage.\n", status: 2},
		{args: []string{"--limit", "unknown=1"}, stderr: "cfxq: unknown limit \"unknown\"\nTry 'cfxq --help' for usage.\n", status: 2},
	}
	for _, tc := range tests {
		name := strings.Join(tc.args, " ")
		t.Run(name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			status := run(tc.args, strings.NewReader(tc.stdin), &stdout, &stderr)
			if status != tc.status || stdout.String() != tc.stdout || stderr.String() != tc.stderr {
				t.Fatalf("got status=%d stdout=%q stderr=%q; want status=%d stdout=%q stderr=%q", status, stdout.String(), stderr.String(), tc.status, tc.stdout, tc.stderr)
			}
		})
	}
}

func TestQueryFromFileAndInputLimits(t *testing.T) {
	dir := t.TempDir()
	queryPath := filepath.Join(dir, "query.txt")
	if err := os.WriteFile(queryPath, []byte(".value\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	status := run([]string{"--mode", "cfx", "--from-file", queryPath}, strings.NewReader("value = 7\n"), &stdout, &stderr)
	if status != 1 || stdout.String() != "" || !strings.Contains(stderr.String(), "configuration output requires a single object/table result") {
		t.Fatalf("from-file: status=%d stdout=%q stderr=%q", status, stdout.String(), stderr.String())
	}
	inputPath := filepath.Join(dir, "input.cfx")
	if err := os.WriteFile(inputPath, []byte("value = 8\n"), 0600); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	status = run([]string{"--mode", "auto", "--from-file", queryPath, inputPath}, strings.NewReader(""), &stdout, &stderr)
	if status != 1 || stdout.String() != "" || !strings.Contains(stderr.String(), "configuration output requires a single object/table result") {
		t.Fatalf("from-file with path: status=%d stdout=%q stderr=%q", status, stdout.String(), stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	status = run([]string{"--mode", "cfx", "--limit", "input-bytes=2"}, strings.NewReader("abc"), &stdout, &stderr)
	if status != 1 || stdout.Len() != 0 || stderr.String() != "cfxq: input error: input byte limit exceeded\n" {
		t.Fatalf("bounded input: status=%d stdout=%q stderr=%q", status, stdout.String(), stderr.String())
	}
}

func TestConfigurationOutputRequiresRepresentableObject(t *testing.T) {
	var stdout, stderr bytes.Buffer
	status := run([]string{"--mode", "cfx", "--output", "ini", "."}, strings.NewReader("count = 4\n"), &stdout, &stderr)
	if status != 1 || stdout.Len() != 0 || stderr.String() != "cfxq: ini: result 0: count: ini cannot represent number at count; convert with tostring when a string is intended\n" {
		t.Fatalf("conversion: status=%d stdout=%q stderr=%q", status, stdout.String(), stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	status = run([]string{"--mode", "cfx", "--output", "cfx", ".value"}, strings.NewReader("value = 4\n"), &stdout, &stderr)
	if status != 1 || stdout.Len() != 0 || stderr.String() != "cfxq: cfx: result 0: configuration output requires a single object/table result\n" {
		t.Fatalf("scalar conversion: status=%d stdout=%q stderr=%q", status, stdout.String(), stderr.String())
	}
}

func TestDefaultOutputFollowsResolvedInputMode(t *testing.T) {
	var stdout, stderr bytes.Buffer
	status := run([]string{"--mode", "auto", ".", filepath.Join(t.TempDir(), "app.cfx")}, strings.NewReader(""), &stdout, &stderr)
	if status != 1 || stdout.Len() != 0 || !strings.Contains(stderr.String(), "input error") {
		t.Fatalf("missing auto-mode input: status=%d stdout=%q stderr=%q", status, stdout.String(), stderr.String())
	}

	path := filepath.Join(t.TempDir(), "app.cfx")
	if err := os.WriteFile(path, []byte("name = \"demo\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	status = run([]string{"--mode", "auto", ".", path}, strings.NewReader(""), &stdout, &stderr)
	if status != 0 || stdout.String() != "name = \"demo\"\n" || stderr.Len() != 0 {
		t.Fatalf("default cfx output: status=%d stdout=%q stderr=%q", status, stdout.String(), stderr.String())
	}
}

func TestInvocationBuffersBeforeOutputAndReportsWriterFailure(t *testing.T) {
	var stdout, stderr bytes.Buffer
	status := run([]string{"--mode", "cfx", `("safe", 1)`}, strings.NewReader(""), &stdout, &stderr)
	if status != 1 || stdout.Len() != 0 {
		t.Fatalf("failed later result leaked output: status=%d stdout=%q", status, stdout.String())
	}
	failed := &failingWriter{}
	stderr.Reset()
	status = run([]string{"--mode", "cfx", "true"}, strings.NewReader(""), failed, &stderr)
	if status != 1 || !strings.Contains(stderr.String(), "configuration output requires a single object/table result") {
		t.Fatalf("writer failure: status=%d stderr=%q", status, stderr.String())
	}
	partial := &prefixWriter{}
	stderr.Reset()
	status = run([]string{"--mode", "cfx", "."}, strings.NewReader("key = \"value\"\n"), partial, &stderr)
	if status != 1 || string(partial.data) != "ke" || !strings.Contains(stderr.String(), "cfxq: output error: writer failed") {
		t.Fatalf("partial writer failure: status=%d output=%q stderr=%q", status, partial.data, stderr.String())
	}
}

type failingWriter struct{}

func (*failingWriter) Write([]byte) (int, error) { return 0, errWriter }

var errWriter = errors.New("writer failed")

type prefixWriter struct {
	data []byte
}

func (w *prefixWriter) Write(data []byte) (int, error) {
	if len(w.data) > 0 {
		return 0, errWriter
	}
	w.data = append(w.data, data[:2]...)
	return 2, nil
}

func TestHelpAndREADMEExamples(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if status := run([]string{"--help"}, strings.NewReader(""), &stdout, &stderr); status != 0 || stderr.Len() != 0 || stdout.String() != usage {
		t.Fatalf("help: status=%d stdout matches=%t stderr=%q", status, stdout.String() == usage, stderr.String())
	}
	readme, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatal(err)
	}
	text := strings.ReplaceAll(string(readme), "\r\n", "\n")
	checks := []struct {
		command string
		input   string
		output  string
	}{
		{"printf '%s\\n' 'enabled = true' | cfxq --mode cfx '{enabled: .enabled}'", "enabled = true\n", "enabled = true\n"},
		{"printf '%s\\n' 'host = localhost' | cfxq --mode ini '.'", "host = localhost\n", "host = localhost\n"},
		{"printf '%s\\n' 'host = localhost' | cfxq --mode conf --output ini '.'", "host = localhost\n", "host = localhost\n"},
		{"printf '%s\\n' 'port = 8080' | cfxq --mode cfx '{port: .port}'", "port = 8080\n", "port = 8080\n"},
		{"printf '%s\\n' 'message = \"ready\"' | cfxq --mode cfx '{message: .message}'", "message = \"ready\"\n", "message = \"ready\"\n"},
	}
	args := [][]string{
		{"--mode", "cfx", "{enabled: .enabled}"},
		{"--mode", "ini", "."},
		{"--mode", "conf", "--output", "ini", "."},
		{"--mode", "cfx", "{port: .port}"},
		{"--mode", "cfx", "{message: .message}"},
	}
	for i, check := range checks {
		if !strings.Contains(text, check.command) || !strings.Contains(text, "# stdout:\n# "+strings.TrimSuffix(check.output, "\n")) {
			t.Errorf("README is missing runnable command/output pair: %s", check.command)
			continue
		}
		stdout.Reset()
		stderr.Reset()
		if status := run(args[i], strings.NewReader(check.input), &stdout, &stderr); status != 0 || stdout.String() != check.output || stderr.Len() != 0 {
			t.Errorf("documented command %q: status=%d stdout=%q stderr=%q", check.command, status, stdout.String(), stderr.String())
		}
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "app.cfx")
	if err := os.WriteFile(path, []byte("port = 8080\n"), 0600); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	command := "cfxq --mode auto '{port: .port}' \"$tmpdir/app.cfx\""
	if !strings.Contains(text, command) || !strings.Contains(text, "# stdout:\n# port = 8080") {
		t.Fatal("README is missing file auto-mode command/output pair")
	}
	if status := run([]string{"--mode", "auto", "{port: .port}", path}, strings.NewReader(""), &stdout, &stderr); status != 0 || stdout.String() != "port = 8080\n" || stderr.Len() != 0 {
		t.Fatalf("documented file command: status=%d stdout=%q stderr=%q", status, stdout.String(), stderr.String())
	}
}

func TestStdinAutoRejectsBeforeParsingInput(t *testing.T) {
	var stdout, stderr bytes.Buffer
	status := run([]string{"--mode", "auto", "."}, strings.NewReader("this is not valid configuration syntax !!!\n"), &stdout, &stderr)
	if status != 1 || stdout.Len() != 0 || stderr.String() != "cfxq: mode auto requires a filename; specify --mode conf, --mode ini, or --mode cfx\n" {
		t.Fatalf("auto stdin: status=%d stdout=%q stderr=%q", status, stdout.String(), stderr.String())
	}
}

func TestQueryFileRejectsInvalidUTF8(t *testing.T) {
	queryPath := filepath.Join(t.TempDir(), "query.txt")
	if err := os.WriteFile(queryPath, []byte{'.', 0xff}, 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	status := run([]string{"--mode", "cfx", "--from-file", queryPath}, strings.NewReader(""), &stdout, &stderr)
	if status != 1 || stdout.Len() != 0 || stderr.String() != "cfxq: query file is not valid UTF-8\n" {
		t.Fatalf("invalid query encoding: status=%d stdout=%q stderr=%q", status, stdout.String(), stderr.String())
	}
}

func TestConfigurationSecurityLikeValuesRemainData(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "marker")
	if err := os.WriteFile(marker, []byte("unchanged"), 0o600); err != nil {
		t.Fatal(err)
	}
	src := "include = " + strconv.Quote(marker) + "\ncommand = " + strconv.Quote("$(touch "+marker+")") + "\nsecret = \"$CFXQ_TEST_SECRET\"\n"
	var stdout, stderr bytes.Buffer
	status := run([]string{"--mode", "cfx", "."}, strings.NewReader(src), &stdout, &stderr)
	if status != 0 || stderr.Len() != 0 {
		t.Fatalf("security-like values: status=%d stdout=%q stderr=%q", status, stdout.String(), stderr.String())
	}
	doc, err := config.ParseString(stdout.String(), config.ModeCfx, config.Limits{})
	if err != nil {
		t.Fatalf("parse query output: %v", err)
	}
	values := doc.Root.Object
	if got := values["include"]; got.Kind != query.StringKind || got.String != marker {
		t.Errorf("include output = %#v, want original path %q", got, marker)
	}
	if got := values["command"]; got.Kind != query.StringKind || got.String != "$(touch "+marker+")" {
		t.Errorf("command output = %#v, want command-like text unchanged", got)
	}
	if got := values["secret"]; got.Kind != query.StringKind || got.String != "$CFXQ_TEST_SECRET" {
		t.Errorf("secret output = %#v, want literal environment-like text", got)
	}
	data, err := os.ReadFile(marker)
	if err != nil || string(data) != "unchanged" {
		t.Fatalf("marker after query = %q, %v", data, err)
	}
}

func FuzzCLIFlagCombinations(f *testing.F) {
	for _, seed := range [][]byte{
		[]byte("--mode cfx . enabled = true"),
		[]byte("--mode auto . malformed !!!"),
		[]byte("--mode ini --output conf . host = localhost"),
		{0xff, 0x00, '-', '-', 'r'},
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 1024 {
			return
		}
		cut := len(data) / 2
		queryText, inputText := string(data[:cut]), string(data[cut:])
		modes := []string{"auto", "conf", "ini", "cfx"}
		outputs := []string{"auto", "conf", "ini", "cfx", "unsupported"}
		mode := modes[0]
		output := outputs[0]
		if len(data) > 0 {
			mode = modes[int(data[0])%len(modes)]
			output = outputs[int(data[len(data)-1])%len(outputs)]
		}
		args := []string{"--mode", mode, "--output", output, "--limit", "input-bytes=512", "--limit", "query-bytes=512", queryText}
		var stdout, stderr bytes.Buffer
		_ = run(args, strings.NewReader(inputText), &stdout, &stderr)
	})
}
