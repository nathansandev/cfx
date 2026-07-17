package decode

import (
	"errors"
	"testing"

	"github.com/nathansandev/cfx/internal/cfxdata"
)

func TestDecodeString(t *testing.T) {
	tbl := cfxdata.Table{
		"name": cfxdata.String{S: "hello"},
	}

	type Config struct {
		Name string `cfx:"name"`
	}

	var cfg Config
	d := New(false)
	if err := d.Decode(tbl, &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Name != "hello" {
		t.Errorf("Name: got %q, want \"hello\"", cfg.Name)
	}
}

func TestDecodeInt(t *testing.T) {
	tbl := cfxdata.Table{
		"port": cfxdata.Int{I: 8080},
	}

	type Config struct {
		Port int `cfx:"port"`
	}

	var cfg Config
	d := New(false)
	if err := d.Decode(tbl, &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Port != 8080 {
		t.Errorf("Port: got %d, want 8080", cfg.Port)
	}
}

func TestDecodeFloat(t *testing.T) {
	tbl := cfxdata.Table{
		"ratio": cfxdata.Float{F: 3.14},
	}

	type Config struct {
		Ratio float64 `cfx:"ratio"`
	}

	var cfg Config
	d := New(false)
	if err := d.Decode(tbl, &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Ratio != 3.14 {
		t.Errorf("Ratio: got %f, want 3.14", cfg.Ratio)
	}
}

func TestDecodeBool(t *testing.T) {
	tbl := cfxdata.Table{
		"enabled": cfxdata.Bool{B: true},
	}

	type Config struct {
		Enabled bool `cfx:"enabled"`
	}

	var cfg Config
	d := New(false)
	if err := d.Decode(tbl, &cfg); err != nil {
		t.Fatal(err)
	}
	if !cfg.Enabled {
		t.Error("Enabled: got false, want true")
	}
}

func TestDecodeNull(t *testing.T) {
	tbl := cfxdata.Table{
		"nothing": cfxdata.Null{},
	}

	type Config struct {
		Nothing string `cfx:"nothing"`
	}

	var cfg Config
	d := New(false)
	if err := d.Decode(tbl, &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Nothing != "" {
		t.Errorf("Nothing: got %q, want empty", cfg.Nothing)
	}
}

func TestDecodeNestedTable(t *testing.T) {
	inner := cfxdata.Table{
		"host": cfxdata.String{S: "localhost"},
		"port": cfxdata.Int{I: 8080},
	}
	tbl := cfxdata.Table{
		"server": cfxdata.TableValue{T: inner},
	}

	type Server struct {
		Host string `cfx:"host"`
		Port int    `cfx:"port"`
	}
	type Config struct {
		Server Server `cfx:"server"`
	}

	var cfg Config
	d := New(false)
	if err := d.Decode(tbl, &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Server.Host != "localhost" {
		t.Errorf("Server.Host: got %q", cfg.Server.Host)
	}
	if cfg.Server.Port != 8080 {
		t.Errorf("Server.Port: got %d", cfg.Server.Port)
	}
}

func TestDecodeSlice(t *testing.T) {
	tbl := cfxdata.Table{
		"items": cfxdata.Array{V: []cfxdata.Value{
			cfxdata.Int{I: 1},
			cfxdata.Int{I: 2},
			cfxdata.Int{I: 3},
		}},
	}

	type Config struct {
		Items []int `cfx:"items"`
	}

	var cfg Config
	d := New(false)
	if err := d.Decode(tbl, &cfg); err != nil {
		t.Fatal(err)
	}
	if len(cfg.Items) != 3 {
		t.Fatalf("Items length: got %d, want 3", len(cfg.Items))
	}
	for i, want := range []int{1, 2, 3} {
		if cfg.Items[i] != want {
			t.Errorf("Items[%d]: got %d, want %d", i, cfg.Items[i], want)
		}
	}
}

func TestDecodeStringSlice(t *testing.T) {
	tbl := cfxdata.Table{
		"tags": cfxdata.Array{V: []cfxdata.Value{
			cfxdata.String{S: "web"},
			cfxdata.String{S: "api"},
		}},
	}

	type Config struct {
		Tags []string `cfx:"tags"`
	}

	var cfg Config
	d := New(false)
	if err := d.Decode(tbl, &cfg); err != nil {
		t.Fatal(err)
	}
	if len(cfg.Tags) != 2 || cfg.Tags[0] != "web" || cfg.Tags[1] != "api" {
		t.Errorf("Tags: got %v", cfg.Tags)
	}
}

func TestDecodeMap(t *testing.T) {
	tbl := cfxdata.Table{
		"env": cfxdata.TableValue{T: cfxdata.Table{
			"debug": cfxdata.Bool{B: true},
			"level": cfxdata.String{S: "info"},
		}},
	}

	type Config struct {
		Env map[string]cfxdata.Value `cfx:"env"`
	}

	var cfg Config
	d := New(false)
	if err := d.Decode(tbl, &cfg); err != nil {
		t.Fatal(err)
	}
	if len(cfg.Env) != 2 {
		t.Errorf("Env: expected 2 keys, got %d", len(cfg.Env))
	}
}

func TestDecodeIntOverflow(t *testing.T) {
	tbl := cfxdata.Table{
		"big": cfxdata.Int{I: 1 << 32},
	}

	type Config struct {
		Big int16 `cfx:"big"`
	}

	var cfg Config
	d := New(false)
	err := d.Decode(tbl, &cfg)
	if err == nil {
		t.Fatal("expected overflow error")
	}
}

func TestDecodeNegativeToUint(t *testing.T) {
	tbl := cfxdata.Table{
		"val": cfxdata.Int{I: -1},
	}

	type Config struct {
		Val uint `cfx:"val"`
	}

	var cfg Config
	d := New(false)
	err := d.Decode(tbl, &cfg)
	if err == nil {
		t.Fatal("expected error for negative to unsigned")
	}
}

func TestDecodeUntaggedFields(t *testing.T) {
	tbl := cfxdata.Table{
		"name": cfxdata.String{S: "test"},
	}

	type Config struct {
		Name string // no tag, should use lowercased name
	}

	var cfg Config
	d := New(false)
	if err := d.Decode(tbl, &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Name != "test" {
		t.Errorf("Name: got %q, want \"test\"", cfg.Name)
	}
}

func TestDecodeStrictMode(t *testing.T) {
	tbl := cfxdata.Table{
		"name":  cfxdata.String{S: "test"},
		"extra": cfxdata.String{S: "extra"},
	}

	type Config struct {
		Name string `cfx:"name"`
	}

	var cfg Config
	d := New(true)
	err := d.Decode(tbl, &cfg)
	if err == nil {
		t.Fatal("expected error for unknown key in strict mode")
	}
}

func TestDecodeStrictModeIgnoresGenericTargets(t *testing.T) {
	tbl := cfxdata.Table{
		"name":  cfxdata.String{S: "test"},
		"extra": cfxdata.String{S: "extra"},
	}

	// When decoding into a map, strict mode should not reject unknown keys.
	var m map[string]cfxdata.Value
	d := New(true)
	if err := d.Decode(tbl, &m); err != nil {
		t.Fatal(err)
	}
	if len(m) != 2 {
		t.Errorf("expected 2 keys, got %d", len(m))
	}
}

func TestDecodeIntoInterface(t *testing.T) {
	tbl := cfxdata.Table{
		"x": cfxdata.Int{I: 42},
	}

	var v any
	d := New(false)
	if err := d.Decode(tbl, &v); err != nil {
		t.Fatal(err)
	}
	tbl2, ok := v.(cfxdata.Table)
	if !ok {
		t.Fatalf("expected Table, got %T", v)
	}
	n, ok := tbl2.GetInt("x")
	if !ok || n != 42 {
		t.Errorf("expected x=42, got (%d, %v)", n, ok)
	}
}

func TestDecodeNilTarget(t *testing.T) {
	d := New(false)
	err := d.Decode(cfxdata.Table{}, nil)
	if err == nil {
		t.Fatal("expected error for nil target")
	}
}

func TestDecodeNonPointerTarget(t *testing.T) {
	d := New(false)
	var s string
	err := d.Decode(cfxdata.Table{}, s)
	if err == nil {
		t.Fatal("expected error for non-pointer target")
	}
}

func TestDecodeIntToFloat(t *testing.T) {
	tbl := cfxdata.Table{
		"val": cfxdata.Int{I: 42},
	}

	type Config struct {
		Val float64 `cfx:"val"`
	}

	var cfg Config
	d := New(false)
	if err := d.Decode(tbl, &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Val != 42.0 {
		t.Errorf("Val: got %f, want 42.0", cfg.Val)
	}
}

func TestDecodeUint(t *testing.T) {
	tbl := cfxdata.Table{
		"port": cfxdata.Int{I: 8080},
	}

	type Config struct {
		Port uint16 `cfx:"port"`
	}

	var cfg Config
	d := New(false)
	if err := d.Decode(tbl, &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Port != 8080 {
		t.Errorf("Port: got %d, want 8080", cfg.Port)
	}
}

func TestDecodePointerField(t *testing.T) {
	tbl := cfxdata.Table{
		"name": cfxdata.String{S: "hello"},
	}

	type Config struct {
		Name *string `cfx:"name"`
	}

	var cfg Config
	d := New(false)
	if err := d.Decode(tbl, &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Name == nil || *cfg.Name != "hello" {
		t.Errorf("Name: got %v, want pointer to \"hello\"", cfg.Name)
	}
}

func TestDecodeEmptyTable(t *testing.T) {
	tbl := cfxdata.Table{}

	type Config struct {
		Name string `cfx:"name"`
	}

	var cfg Config
	d := New(false)
	if err := d.Decode(tbl, &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Name != "" {
		t.Errorf("Name: got %q, want empty", cfg.Name)
	}
}

func TestDecodeRejectsStructFieldCollision(t *testing.T) {
	tbl := cfxdata.Table{"name": cfxdata.String{S: "value"}}
	type Config struct {
		First  string `cfx:"name"`
		Second string `cfx:"name"`
	}

	var cfg Config
	err := New(false).Decode(tbl, &cfg)
	if err == nil {
		t.Fatal("expected field-collision error")
	}
	var cfxErr *cfxdata.Error
	if !errors.As(err, &cfxErr) {
		t.Fatalf("expected *cfxdata.Error, got %T", err)
	}
}

func TestDecodeRejectsOversizedFixedArray(t *testing.T) {
	tbl := cfxdata.Table{
		"ports": cfxdata.Array{V: []cfxdata.Value{
			cfxdata.Int{I: 8080},
			cfxdata.Int{I: 8443},
			cfxdata.Int{I: 3000},
		}},
	}
	type Config struct {
		Ports [2]int `cfx:"ports"`
	}

	var cfg Config
	if err := New(false).Decode(tbl, &cfg); err == nil {
		t.Fatal("expected fixed-array overflow error")
	}
}

func TestDecodeTypedInterfaceReturnsErrorInsteadOfPanicking(t *testing.T) {
	tbl := cfxdata.Table{"name": cfxdata.String{S: "value"}}
	var value cfxdata.Value
	if err := New(false).Decode(tbl, &value); err == nil {
		t.Fatal("expected typed-interface assignment error")
	}
}

func TestDecodeNestingLimit(t *testing.T) {
	type Node struct {
		Child *Node `cfx:"child"`
	}

	root := make(cfxdata.Table)
	current := root
	for i := 0; i <= maxDecodeDepth; i++ {
		next := make(cfxdata.Table)
		current["child"] = cfxdata.TableValue{T: next}
		current = next
	}

	var node Node
	if err := New(false).Decode(root, &node); err == nil {
		t.Fatal("expected nesting-limit error")
	}
}
