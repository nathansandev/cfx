package cfx

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestParseAutoRejectedReader(t *testing.T) {
	r := bytes.NewReader([]byte("key = val"))
	_, err := Parse(r, Options{Mode: ModeAuto})
	if err == nil {
		t.Fatal("expected error for ModeAuto with reader")
	}
}

func TestParseInvalidMode(t *testing.T) {
	_, err := Parse(bytes.NewReader([]byte("key = value")), Options{Mode: Mode(99)})
	if err == nil {
		t.Fatal("expected error for invalid mode")
	}
}

func TestParseClassicMode(t *testing.T) {
	input := []byte("[server]\nhost = localhost\nport = 8080")
	r := bytes.NewReader(input)
	doc, err := Parse(r, Options{Mode: ModeClassic})
	if err != nil {
		t.Fatal(err)
	}
	sub, ok := doc.Root.GetTable("server")
	if !ok {
		t.Fatal("server section missing")
	}
	if s, ok := sub.GetString("host"); !ok || s != "localhost" {
		t.Errorf("host: got %q", s)
	}
}

func TestParseExtendedMode(t *testing.T) {
	input := []byte("[server]\nhost = \"localhost\"\nport = 8080")
	r := bytes.NewReader(input)
	doc, err := Parse(r, Options{Mode: ModeExtended})
	if err != nil {
		t.Fatal(err)
	}
	sub, ok := doc.Root.GetTable("server")
	if !ok {
		t.Fatal("server section missing")
	}
	if s, ok := sub.GetString("host"); !ok || s != "localhost" {
		t.Errorf("host: got %q", s)
	}
	if n, ok := sub.GetInt("port"); !ok || n != 8080 {
		t.Errorf("port: got %d", n)
	}
}

func TestParseFileAutoMode(t *testing.T) {
	dir := t.TempDir()

	// Write a .conf file.
	confPath := filepath.Join(dir, "app.conf")
	if err := os.WriteFile(confPath, []byte("[server]\nhost = localhost"), 0644); err != nil {
		t.Fatal(err)
	}
	doc, err := ParseFile(confPath, Options{Mode: ModeAuto})
	if err != nil {
		t.Fatal(err)
	}
	sub, ok := doc.Root.GetTable("server")
	if !ok {
		t.Fatal("server section missing")
	}
	if s, _ := sub.GetString("host"); s != "localhost" {
		t.Errorf("host: got %q", s)
	}

	// Write a .cfx file.
	cfxPath := filepath.Join(dir, "app.cfx")
	if err := os.WriteFile(cfxPath, []byte("[server]\nhost = \"localhost\"\nport = 8080"), 0644); err != nil {
		t.Fatal(err)
	}
	doc, err = ParseFile(cfxPath, Options{Mode: ModeAuto})
	if err != nil {
		t.Fatal(err)
	}
	sub, ok = doc.Root.GetTable("server")
	if !ok {
		t.Fatal("server section missing")
	}
	if n, _ := sub.GetInt("port"); n != 8080 {
		t.Errorf("port: got %d", n)
	}
}

func TestParseFileAutoUnknownExtension(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "app.txt")
	if err := os.WriteFile(p, []byte("key = val"), 0644); err != nil {
		t.Fatal(err)
	}
	_, err := ParseFile(p, Options{Mode: ModeAuto})
	if err == nil {
		t.Fatal("expected error for unknown extension with ModeAuto")
	}
}

func TestParseFileNotFound(t *testing.T) {
	_, err := ParseFile("/nonexistent/file.conf", Options{Mode: ModeClassic})
	if err == nil {
		t.Fatal("expected error for nonexistent file")
	}
}

func TestUnmarshalClassic(t *testing.T) {
	type Config struct {
		Host string `cfx:"host"`
		Port string `cfx:"port"`
	}

	input := []byte("host = localhost\nport = 8080")
	var cfg Config
	if err := Unmarshal(input, &cfg, Options{Mode: ModeClassic}); err != nil {
		t.Fatal(err)
	}
	if cfg.Host != "localhost" {
		t.Errorf("Host: got %q", cfg.Host)
	}
	if cfg.Port != "8080" {
		t.Errorf("Port: got %q", cfg.Port)
	}
}

func TestUnmarshalExtended(t *testing.T) {
	type ServerConfig struct {
		Host string `cfx:"host"`
		Port int    `cfx:"port"`
	}
	type Config struct {
		Server ServerConfig `cfx:"server"`
	}

	input := []byte("[server]\nhost = \"localhost\"\nport = 8080")
	var cfg Config
	if err := Unmarshal(input, &cfg, Options{Mode: ModeExtended}); err != nil {
		t.Fatal(err)
	}
	if cfg.Server.Host != "localhost" {
		t.Errorf("Server.Host: got %q", cfg.Server.Host)
	}
	if cfg.Server.Port != 8080 {
		t.Errorf("Server.Port: got %d", cfg.Server.Port)
	}
}

func TestUnmarshalAutoRejectedReader(t *testing.T) {
	var cfg map[string]any
	err := Unmarshal([]byte("key = val"), &cfg, Options{Mode: ModeAuto})
	if err == nil {
		t.Fatal("expected error for ModeAuto")
	}
}

func TestUnmarshalInvalidMode(t *testing.T) {
	var cfg map[string]any
	err := Unmarshal([]byte("key = value"), &cfg, Options{Mode: Mode(99)})
	if err == nil {
		t.Fatal("expected error for invalid mode")
	}
}

func TestUnmarshalFile(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "app.cfx")
	data := []byte("[server]\nhost = \"localhost\"\nport = 8080")
	if err := os.WriteFile(p, data, 0644); err != nil {
		t.Fatal(err)
	}

	type Config struct {
		Host string `cfx:"host"`
		Port int    `cfx:"port"`
	}
	type Top struct {
		Server Config `cfx:"server"`
	}

	var cfg Top
	if err := UnmarshalFile(p, &cfg, Options{Mode: ModeAuto}); err != nil {
		t.Fatal(err)
	}
	if cfg.Server.Host != "localhost" {
		t.Errorf("Host: got %q", cfg.Server.Host)
	}
	if cfg.Server.Port != 8080 {
		t.Errorf("Port: got %d", cfg.Server.Port)
	}
}

func TestUnmarshalFileNotFound(t *testing.T) {
	var cfg map[string]any
	err := UnmarshalFile("/nonexistent/file.cfx", &cfg, Options{Mode: ModeExtended})
	if err == nil {
		t.Fatal("expected error for nonexistent file")
	}
}

func TestUnmarshalStrictMode(t *testing.T) {
	type Config struct {
		Name string `cfx:"name"`
	}

	input := []byte("name = \"test\"\nextra = \"value\"")
	var cfg Config
	err := Unmarshal(input, &cfg, Options{Mode: ModeExtended, Strict: true})
	if err == nil {
		t.Fatal("expected error for unknown key in strict mode")
	}
}

func TestDocumentPathTraversal(t *testing.T) {
	input := []byte("[server.tls]\ncert = \"/etc/cert.pem\"")
	r := bytes.NewReader(input)
	doc, err := Parse(r, Options{Mode: ModeExtended})
	if err != nil {
		t.Fatal(err)
	}
	v, ok := doc.Root.Path("server.tls.cert")
	if !ok {
		t.Fatal("Path should find server.tls.cert")
	}
	s, ok := v.(String)
	if !ok || s.S != "/etc/cert.pem" {
		t.Errorf("Path: got %v", v)
	}
}

func TestReadAtMostBoundsReaderConsumption(t *testing.T) {
	data, err := readAtMost(bytes.NewBufferString("123456"), 4)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(data), "12345"; got != want {
		t.Errorf("readAtMost data = %q, want %q", got, want)
	}
}

func TestParseReaderErrorPreservesCause(t *testing.T) {
	want := errors.New("reader failed")
	_, err := Parse(errorReader{err: want}, Options{Mode: ModeExtended})
	if !errors.Is(err, want) {
		t.Fatalf("Parse error = %v, does not wrap %v", err, want)
	}
}

type errorReader struct{ err error }

func (r errorReader) Read([]byte) (int, error) {
	return 0, r.err
}

var _ io.Reader = errorReader{}
