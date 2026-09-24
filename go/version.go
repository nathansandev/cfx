//go:build !cfx_version_generated

package cfx

import (
	"runtime/debug"
	"strings"
)

const cfxModulePath = "github.com/nathansandev/cfx"

// Version reports the release version embedded in this build.
func Version() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "v0.0.0-dev"
	}
	return versionFromBuildInfo(info)
}

func versionFromBuildInfo(info *debug.BuildInfo) string {
	version := moduleVersion(info)
	if version != "" {
		return version
	}
	return "v0.0.0-dev"
}

func moduleVersion(info *debug.BuildInfo) string {
	if info.Main.Path == cfxModulePath && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return normalizeModuleVersion(info.Main.Version)
	}
	for _, dependency := range info.Deps {
		if dependency.Path == cfxModulePath {
			if dependency.Replace != nil {
				if dependency.Replace.Version != "" {
					return normalizeModuleVersion(dependency.Replace.Version)
				}
				return ""
			}
			if dependency.Version != "" {
				return normalizeModuleVersion(dependency.Version)
			}
		}
	}
	return ""
}

func normalizeModuleVersion(version string) string {
	if version == "" || version == "(devel)" {
		return ""
	}
	return strings.TrimPrefix(version, "v")
}
