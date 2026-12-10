package config

import (
	"strings"
	"testing"
)

func TestParseModeName(t *testing.T) {
	cases := []struct {
		in   string
		want Mode
	}{
		{"auto", ModeAuto},
		{"CONF", ModeConf},
		{"Ini", ModeIni},
		{"cfx", ModeCfx},
		{"  conf ", ModeConf},
	}
	for _, tc := range cases {
		got, err := ParseModeName(tc.in)
		if err != nil || got != tc.want {
			t.Fatalf("ParseModeName(%q) = %v, %v; want %v", tc.in, got, err, tc.want)
		}
	}
	for _, bad := range []string{"classic", "extended", "toml", "yaml"} {
		if _, err := ParseModeName(bad); err == nil {
			t.Fatalf("ParseModeName(%q) succeeded, want error", bad)
		}
	}
}

func TestResolveInputModeFileAuto(t *testing.T) {
	cases := []struct {
		path string
		want Mode
	}{
		{"app.conf", ModeConf},
		{"/tmp/App.CONF", ModeConf},
		{"settings.ini", ModeIni},
		{"x.Ini", ModeIni},
		{"data.cfx", ModeCfx},
		{"nested/path/Value.CFX", ModeCfx},
	}
	for _, tc := range cases {
		got, err := ResolveInputMode(ModeAuto, tc.path, false)
		if err != nil || got != tc.want {
			t.Fatalf("ResolveInputMode(auto, %q) = %v, %v; want %v", tc.path, got, err, tc.want)
		}
	}
}

func TestResolveInputModeUnsupportedExtension(t *testing.T) {
	_, err := ResolveInputMode(ModeAuto, "config.toml", false)
	e, ok := AsError(err)
	if !ok || e.Kind != KindUnsupportedExtension {
		t.Fatalf("err = %v (%T), want unsupported-extension", err, err)
	}
	if !strings.Contains(e.Message, ".conf") || !strings.Contains(e.Message, ".ini") {
		t.Fatalf("message = %q, want extension list", e.Message)
	}
}

func TestResolveInputModeExplicitOverridesExtension(t *testing.T) {
	got, err := ResolveInputMode(ModeCfx, "legacy.conf", false)
	if err != nil || got != ModeCfx {
		t.Fatalf("explicit override = %v, %v; want cfx", got, err)
	}
	got, err = ResolveInputMode(ModeIni, "notes.txt", false)
	if err != nil || got != ModeIni {
		t.Fatalf("explicit nonstandard name = %v, %v; want ini", got, err)
	}
}

func TestResolveInputModeStdinAndNullRejectAuto(t *testing.T) {
	for _, tc := range []struct {
		path      string
		nullInput bool
	}{
		{"", false},
		{"-", false},
		{"ignored.conf", true},
		{"", true},
	} {
		_, err := ResolveInputMode(ModeAuto, tc.path, tc.nullInput)
		e, ok := AsError(err)
		if !ok || e.Kind != KindStdinAuto {
			t.Fatalf("path=%q null=%v err=%v, want stdin-auto", tc.path, tc.nullInput, err)
		}
		if !strings.Contains(e.Message, "conf") || !strings.Contains(e.Message, "ini") || !strings.Contains(e.Message, "cfx") {
			t.Fatalf("message = %q, want concrete mode list", e.Message)
		}
	}
	for _, mode := range []Mode{ModeConf, ModeIni, ModeCfx} {
		got, err := ResolveInputMode(mode, "-", false)
		if err != nil || got != mode {
			t.Fatalf("stdin concrete %s = %v, %v", mode, got, err)
		}
	}
}

func TestResolveOutput(t *testing.T) {
	if _, err := ParseOutputName("", ModeCfx); err != nil {
		t.Fatalf("default output = %v", err)
	}
	got, err := ParseOutputName("auto", ModeIni)
	if err != nil || got != OutputIni {
		t.Fatalf("auto+ini = %v, %v", got, err)
	}
	got, err = ParseOutputName("auto", ModeConf)
	if err != nil || got != OutputConf {
		t.Fatalf("auto+conf = %v, %v", got, err)
	}
	got, err = ParseOutputName("auto", ModeCfx)
	if err != nil || got != OutputCfx {
		t.Fatalf("auto+cfx = %v, %v", got, err)
	}
	// Explicit input override drives auto output even when the path extension differs.
	input, err := ResolveInputMode(ModeCfx, "app.conf", false)
	if err != nil {
		t.Fatal(err)
	}
	got, err = ParseOutputName("auto", input)
	if err != nil || got != OutputCfx {
		t.Fatalf("auto after override = %v, %v; want cfx", got, err)
	}
	if _, err := ParseOutputName("auto", ModeAuto); err == nil {
		t.Fatal("output auto with unresolved input should fail")
	}
}

func TestNestedPathAllowed(t *testing.T) {
	if ModeConf.NestedPathAllowed() {
		t.Fatal("CONF must reject nested path lookup")
	}
	if !ModeIni.NestedPathAllowed() || !ModeCfx.NestedPathAllowed() {
		t.Fatal("INI and CFX must allow nested path lookup")
	}
}

func TestModeToCFXRejectsAuto(t *testing.T) {
	if _, err := ModeAuto.ToCFX(); err == nil {
		t.Fatal("ModeAuto.ToCFX must fail")
	}
}
