package cfx

import (
	"errors"
	"testing"
)

func TestDecodeScalarFields(t *testing.T) {
	type Config struct {
		Name    string  `cfx:"name"`
		Port    int     `cfx:"port"`
		Ratio   float64 `cfx:"ratio"`
		Enabled bool    `cfx:"enabled"`
		Nothing string  `cfx:"nothing"`
	}
	table := Table{
		"name":    String{S: "hello"},
		"port":    Int{I: 8080},
		"ratio":   Float{F: 3.14},
		"enabled": Bool{B: true},
		"nothing": Null{},
	}
	var config Config
	if err := New(false).Decode(table, &config); err != nil {
		t.Fatal(err)
	}
	if config.Name != "hello" || config.Port != 8080 || config.Ratio != 3.14 || !config.Enabled || config.Nothing != "" {
		t.Fatalf("decoded config = %#v", config)
	}
}

func TestDecodeNestedTablesAndSlices(t *testing.T) {
	table := Table{
		"server": TableValue{T: Table{
			"host": String{S: "localhost"},
			"port": Int{I: 8080},
		}},
		"items": Array{V: []Value{Int{I: 1}, Int{I: 2}, Int{I: 3}}},
		"tags":  Array{V: []Value{String{S: "web"}, String{S: "api"}}},
	}
	type Server struct {
		Host string `cfx:"host"`
		Port int    `cfx:"port"`
	}
	type Config struct {
		Server Server   `cfx:"server"`
		Items  []int    `cfx:"items"`
		Tags   []string `cfx:"tags"`
	}
	var config Config
	if err := New(false).Decode(table, &config); err != nil {
		t.Fatal(err)
	}
	if config.Server.Host != "localhost" || config.Server.Port != 8080 || len(config.Items) != 3 || config.Items[2] != 3 || len(config.Tags) != 2 || config.Tags[1] != "api" {
		t.Fatalf("decoded config = %#v", config)
	}
}

func TestDecodeMapsInterfacesAndPointers(t *testing.T) {
	table := Table{
		"env": TableValue{T: Table{
			"debug": Bool{B: true},
			"level": String{S: "info"},
		}},
		"name": String{S: "hello"},
	}
	type Config struct {
		Env  map[string]Value `cfx:"env"`
		Name *string          `cfx:"name"`
	}
	var config Config
	if err := New(false).Decode(table, &config); err != nil {
		t.Fatal(err)
	}
	if len(config.Env) != 2 || config.Name == nil || *config.Name != "hello" {
		t.Fatalf("decoded config = %#v", config)
	}
	var generic any
	if err := New(false).Decode(table, &generic); err != nil {
		t.Fatal(err)
	}
	if _, ok := generic.(Table); !ok {
		t.Fatalf("generic root = %T, want Table", generic)
	}
}

func TestDecodeStrictModeOnlyRejectsUnknownStructKeys(t *testing.T) {
	table := Table{
		"name":  String{S: "test"},
		"extra": String{S: "extra"},
	}
	type Config struct {
		Name string `cfx:"name"`
	}
	var config Config
	if err := New(true).Decode(table, &config); err == nil {
		t.Fatal("expected unknown-key error")
	}
	var generic map[string]Value
	if err := New(true).Decode(table, &generic); err != nil {
		t.Fatalf("strict generic decode failed: %v", err)
	}
	if len(generic) != 2 {
		t.Fatalf("generic map length = %d, want 2", len(generic))
	}
}

func TestDecodeNumericConversionsAndOverflow(t *testing.T) {
	type Config struct {
		AsFloat float64 `cfx:"as-float"`
		AsUint  uint16  `cfx:"as-uint"`
	}
	var config Config
	if err := New(false).Decode(Table{"as-float": Int{I: 42}, "as-uint": Int{I: 8080}}, &config); err != nil {
		t.Fatal(err)
	}
	if config.AsFloat != 42 || config.AsUint != 8080 {
		t.Fatalf("numeric conversions = %#v", config)
	}
	type Small struct {
		Value int16 `cfx:"value"`
	}
	var small Small
	if err := New(false).Decode(Table{"value": Int{I: 1 << 32}}, &small); err == nil {
		t.Fatal("expected integer overflow")
	}
	if err := New(false).Decode(Table{"value": Int{I: -1}}, &struct {
		Value uint `cfx:"value"`
	}{}); err == nil {
		t.Fatal("expected negative-to-unsigned error")
	}
}

func TestDecodeFieldMatchingAndCollisions(t *testing.T) {
	type Config struct {
		Name string
	}
	var config Config
	if err := New(false).Decode(Table{"name": String{S: "test"}}, &config); err != nil {
		t.Fatal(err)
	}
	if config.Name != "test" {
		t.Fatalf("untagged Name = %q", config.Name)
	}
	type Collision struct {
		First  string `cfx:"name"`
		Second string `cfx:"name"`
	}
	var collision Collision
	err := New(false).Decode(Table{"name": String{S: "value"}}, &collision)
	if err == nil {
		t.Fatal("expected field-collision error")
	}
	var structured *Error
	if !errors.As(err, &structured) {
		t.Fatalf("collision error type = %T", err)
	}
}

func TestDecodeFixedArraysAndTargetValidation(t *testing.T) {
	var fixed [2]int
	if err := New(false).Decode(Table{"ports": Array{V: []Value{Int{I: 8080}, Int{I: 8443}}}}, &struct {
		Ports *[2]int `cfx:"ports"`
	}{Ports: &fixed}); err != nil {
		t.Fatal(err)
	}
	if fixed != [2]int{8080, 8443} {
		t.Fatalf("fixed array = %v", fixed)
	}
	type Small struct {
		Ports [1]int `cfx:"ports"`
	}
	var small Small
	if err := New(false).Decode(Table{"ports": Array{V: []Value{Int{I: 1}, Int{I: 2}}}}, &small); err == nil {
		t.Fatal("expected fixed-array overflow")
	}
	if err := New(false).Decode(Table{}, nil); err == nil {
		t.Fatal("expected nil-target error")
	}
	var text string
	if err := New(false).Decode(Table{}, text); err == nil {
		t.Fatal("expected non-pointer-target error")
	}
}

func TestDecodeTypedInterfaceAndNestingLimit(t *testing.T) {
	var value Value
	if err := New(false).Decode(Table{"name": String{S: "value"}}, &value); err == nil {
		t.Fatal("expected typed-interface root error")
	}
	type Node struct {
		Child *Node `cfx:"child"`
	}
	root := make(Table)
	current := root
	for i := 0; i <= maxDecodeDepth; i++ {
		next := make(Table)
		current["child"] = TableValue{T: next}
		current = next
	}
	var node Node
	if err := New(false).Decode(root, &node); err == nil {
		t.Fatal("expected nesting-limit error")
	}
}

func TestDecodeValue(t *testing.T) {
	var text string
	if err := DecodeValue(String{S: "hello"}, &text); err != nil || text != "hello" {
		t.Fatalf("DecodeValue string = %q, err=%v", text, err)
	}
	var numbers []int
	if err := DecodeValue(Array{V: []Value{Int{I: 1}, Int{I: 2}}}, &numbers); err != nil || len(numbers) != 2 || numbers[1] != 2 {
		t.Fatalf("DecodeValue array = %v, err=%v", numbers, err)
	}
}
