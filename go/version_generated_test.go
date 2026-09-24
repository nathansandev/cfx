//go:build cfx_version_generated

package cfx

import (
	"os"
	"testing"
)

func TestVersionMatchesGeneratedMetadata(t *testing.T) {
	want := os.Getenv("CFX_EXPECT_VERSION")
	if want != "" && Version() != want {
		t.Fatalf("Version() = %q, want %q", Version(), want)
	}
}
