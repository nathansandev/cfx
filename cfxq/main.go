package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/nathansandev/cfx/cfxq/config"
	"github.com/nathansandev/cfx/cfxq/query"
	cfx "github.com/nathansandev/cfx/go"
)

const usage = `Usage: cfxq [OPTIONS] [QUERY] [PATH]

Query a CONF, INI, or CFX document. PATH defaults to stdin and stdin requires
an explicit concrete mode. QUERY defaults to .

Options:
  -m, --mode MODE         auto | conf | ini | cfx (default auto)
  -o, --output FORMAT     auto | conf | ini | cfx (default auto)
  -n, --null-input        evaluate once with null instead of reading a document
  -f, --from-file FILE    read the query program from FILE
  -e, --exit-status       fail when the final result is false, null, or empty
      --limit NAME=VALUE  override one resource limit (repeatable)
      --version           print the embedded CFX version
  -h, --help              print this help

Modes: .conf selects CONF, .ini selects INI, and .cfx selects CFX in auto mode.
Auto mode uses filename extensions only and is invalid for stdin. CONF and INI
values remain strings; CFX supports typed values. Configuration output is
canonical semantic output, not lossless source rendering.

Output is always canonical CONF, INI, or CFX. The default output format matches
the resolved input language. Every query result must be representable in the
selected format.
Exit statuses: 0 success, 1 processing failure or --exit-status false/null/empty
result, 2 usage error.

The query language is a closed language inspired by tools such as jq. It
supports paths, array iteration and indexes, literals, arrays and objects,
pipes, commas, comparisons, addition, and the documented builtins. It does not
support variables, assignment, conditionals, update operators, or arbitrary
functions from other query languages.
`

type options struct {
	mode       config.Mode
	output     string
	version    bool
	nullInput  bool
	exitStatus bool
	fromFile   string
	fromSet    bool
	query      string
	path       string
	limits     query.Limits
}

func main() {
	code := run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr)
	os.Exit(code)
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	opts, help, err := parseArgs(args)
	if help && err == nil {
		if _, err := io.WriteString(stdout, usage); err != nil {
			fmt.Fprintf(stderr, "cfxq: output error: %v\n", err)
			return 1
		}
		return 0
	}
	if opts.version {
		if err := writeAll(stdout, []byte("cfxq "+cfx.Version()+"\n")); err != nil {
			fmt.Fprintf(stderr, "cfxq: output error: %v\n", err)
			return 1
		}
		return 0
	}
	if err != nil {
		fmt.Fprintf(stderr, "cfxq: %v\nTry 'cfxq --help' for usage.\n", err)
		return 2
	}
	if err := validateOptions(opts); err != nil {
		fmt.Fprintf(stderr, "cfxq: %v\nTry 'cfxq --help' for usage.\n", err)
		return 2
	}

	queryText, err := loadQuery(opts)
	if err != nil {
		fmt.Fprintf(stderr, "cfxq: %v\n", err)
		return 1
	}
	if !utf8.ValidString(queryText) {
		fmt.Fprintln(stderr, "cfxq: query file is not valid UTF-8")
		return 1
	}
	program, err := query.Parse(queryText, opts.limits)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}

	effectiveMode, err := config.ResolveInputMode(opts.mode, opts.path, opts.nullInput)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if err := program.CheckNestedPaths(effectiveMode.NestedPathAllowed()); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	format, err := config.ParseOutputName(opts.output, effectiveMode)
	if err != nil {
		fmt.Fprintf(stderr, "cfxq: %v\n", err)
		return 2
	}

	var input query.Value
	if opts.nullInput {
		input = query.Null()
	} else if config.IsStdinPath(opts.path) {
		data, readErr := readBounded(stdin, opts.limits.InputBytes)
		if readErr != nil {
			fmt.Fprintf(stderr, "cfxq: input error: %v\n", readErr)
			return 1
		}
		doc, parseErr := config.ParseBytes(data, effectiveMode, configLimits(opts.limits))
		if parseErr != nil {
			fmt.Fprintln(stderr, parseErr)
			return 1
		}
		input = doc.QueryRoot()
	} else {
		file, openErr := os.Open(opts.path)
		if openErr != nil {
			fmt.Fprintf(stderr, "cfxq: input error: %v\n", openErr)
			return 1
		}
		data, readErr := readBounded(file, opts.limits.InputBytes)
		closeErr := file.Close()
		if readErr != nil {
			fmt.Fprintf(stderr, "cfxq: input error: %v\n", readErr)
			return 1
		}
		if closeErr != nil {
			fmt.Fprintf(stderr, "cfxq: input error: %v\n", closeErr)
			return 1
		}
		doc, parseErr := config.ParseBytes(data, effectiveMode, configLimits(opts.limits))
		if parseErr != nil {
			fmt.Fprintln(stderr, parseErr)
			return 1
		}
		input = doc.QueryRoot()
	}

	results, err := program.Evaluate(input)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	var output bytes.Buffer
	maxOutput := opts.limits.OutputBytes
	for i, result := range results {
		encoded, err := config.EncodeCanonical(result, format, nil, configLimits(opts.limits), i)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		if len(encoded) == 0 || encoded[len(encoded)-1] != '\n' {
			encoded = append(encoded, '\n')
		}
		if int64(output.Len())+int64(len(encoded)) > maxOutput {
			fmt.Fprintln(stderr, "cfxq: output byte limit exceeded")
			return 1
		}
		output.Write(encoded)
	}
	if opts.exitStatus && (len(results) == 0 || !results[len(results)-1].Truthy()) {
		return 1
	}
	if err := writeAll(stdout, output.Bytes()); err != nil {
		fmt.Fprintf(stderr, "cfxq: output error: %v\n", err)
		return 1
	}
	return 0
}

func parseArgs(args []string) (options, bool, error) {
	opts := options{mode: config.ModeAuto, output: "auto", query: ".", path: "-", limits: query.DefaultLimits}
	seen := make(map[string]bool)
	limitArgs := []string{}
	positionals := []string{}
	parseOptions := true
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if parseOptions && arg == "--" {
			parseOptions = false
			continue
		}
		if parseOptions && (arg == "-h" || arg == "--help") {
			return opts, true, nil
		}
		if parseOptions && arg == "--version" {
			opts.version = true
			return opts, false, nil
		}
		if parseOptions && strings.HasPrefix(arg, "-") && arg != "-" {
			name, value, hasValue := strings.Cut(arg, "=")
			switch name {
			case "-m", "--mode", "-o", "--output", "-f", "--from-file":
				key := map[string]string{"-m": "mode", "--mode": "mode", "-o": "output", "--output": "output", "-f": "from-file", "--from-file": "from-file"}[name]
				if seen[key] {
					return opts, false, fmt.Errorf("duplicate --%s option", key)
				}
				seen[key] = true
				if !hasValue {
					i++
					if i >= len(args) {
						return opts, false, fmt.Errorf("%s requires a value", name)
					}
					value = args[i]
				}
				switch key {
				case "mode":
					var modeErr error
					opts.mode, modeErr = config.ParseModeName(value)
					if modeErr != nil {
						return opts, false, modeErr
					}
				case "output":
					opts.output = value
				case "from-file":
					if value == "" {
						return opts, false, fmt.Errorf("--from-file requires a file path")
					}
					opts.fromFile, opts.fromSet = value, true
				}
			case "-n", "--null-input", "-e", "--exit-status":
				key := map[string]string{"-n": "null-input", "--null-input": "null-input", "-e": "exit-status", "--exit-status": "exit-status"}[name]
				if hasValue {
					return opts, false, fmt.Errorf("%s does not take a value", name)
				}
				if seen[key] {
					return opts, false, fmt.Errorf("duplicate --%s option", key)
				}
				seen[key] = true
				switch key {
				case "null-input":
					opts.nullInput = true
				case "exit-status":
					opts.exitStatus = true
				}
			case "--limit":
				if !hasValue {
					i++
					if i >= len(args) {
						return opts, false, fmt.Errorf("--limit requires a value")
					}
					value = args[i]
				}
				limitArgs = append(limitArgs, value)
			default:
				return opts, false, fmt.Errorf("unknown option %q", name)
			}
			continue
		}
		positionals = append(positionals, arg)
	}
	if opts.fromSet {
		if len(positionals) > 1 {
			return opts, false, fmt.Errorf("--from-file accepts at most one input path")
		}
		if len(positionals) == 1 {
			opts.path = positionals[0]
		}
	} else {
		if len(positionals) > 2 {
			return opts, false, fmt.Errorf("too many positional arguments")
		}
		if len(positionals) > 0 {
			opts.query = positionals[0]
		}
		if len(positionals) > 1 {
			opts.path = positionals[1]
		}
	}
	if len(limitArgs) > 0 {
		var err error
		opts.limits, err = query.ParseLimitOverrides(limitArgs)
		if err != nil {
			return opts, false, err
		}
	}
	return opts, false, nil
}

func validateOptions(opts options) error {
	if _, err := config.ParseOutputName(opts.output, opts.mode); err != nil && opts.output != "auto" {
		return err
	}
	if opts.output != "auto" {
		if _, err := config.ParseOutputName(opts.output, config.ModeCfx); err != nil {
			return err
		}
	}
	return nil
}

func loadQuery(opts options) (string, error) {
	if !opts.fromSet {
		return opts.query, nil
	}
	file, err := os.Open(opts.fromFile)
	if err != nil {
		return "", fmt.Errorf("query file: %w", err)
	}
	defer file.Close()
	data, err := readBounded(file, opts.limits.QueryBytes)
	if err != nil {
		return "", fmt.Errorf("query file: %w", err)
	}
	return string(data), nil
}

func readBounded(r io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, errors.New("input byte limit exceeded")
	}
	return data, nil
}

func configLimits(limits query.Limits) config.Limits {
	return config.Limits{MaxInputBytes: limits.InputBytes, MaxOutputBytes: limits.OutputBytes}
}

func writeAll(w io.Writer, data []byte) error {
	for len(data) > 0 {
		n, err := w.Write(data)
		if n > 0 {
			data = data[n:]
		}
		if err != nil {
			return err
		}
		if n == 0 {
			return io.ErrShortWrite
		}
	}
	return nil
}
