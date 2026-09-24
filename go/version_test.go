//go:build !cfx_version_generated

package cfx

import (
	"os"
	"runtime/debug"
	"testing"
)

func TestVersionMatchesBuildMetadata(t *testing.T) {
	version := Version()
	if version == "" {
		t.Fatal("Version returned an empty string")
	}
	if expected := os.Getenv("CFX_EXPECT_VERSION"); expected != "" && version != expected {
		t.Fatalf("Version() = %q, want %q", version, expected)
	}
}

func TestVersionDoesNotUseConsumerVCSForLocalReplacement(t *testing.T) {
	info := &debug.BuildInfo{
		Main: debug.Module{Path: "example.com/consumer", Version: "v1.2.3"},
		Deps: []*debug.Module{{
			Path:    cfxModulePath,
			Replace: &debug.Module{Path: "../cfx"},
		}},
		Settings: []debug.BuildSetting{
			{Key: "vcs.revision", Value: "deadbeefcafebabefeed"},
			{Key: "vcs.modified", Value: "true"},
		},
	}

	if got, want := versionFromBuildInfo(info), "v0.0.0-dev"; got != want {
		t.Fatalf("versionFromBuildInfo() = %q, want %q", got, want)
	}
}
