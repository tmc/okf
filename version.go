package okf

import (
	"slices"
	"strconv"
	"strings"
)

var supportedVersions = []string{"0.1", "0.2", Version}

// Versions lists the OKF versions this package reads. A bundle that declares
// another version is read best-effort with the current rules (§12).
// Changing Versions does not change how the package reads or checks bundles.
var Versions = slices.Clone(supportedVersions)

// specProfile holds the behavioral flags that vary by declared okf_version
// (§12, §12.1, Appendix B.1).
type specProfile struct {
	known              bool // declared version is in supportedVersions
	excludeCitations   bool // ignore links under a Citations heading (Appendix B.1)
	rootPathFallback   bool // retry bare path fields from bundle root (§6.2, §12.1)
	allowRootIndexMeta bool // root index.md may carry bundle metadata frontmatter (§8.1)
}

// profileFor returns the specProfile for a bundle's declared okf_version.
//
// An undeclared version ("") gets the §12.1 compatibility fallbacks. An unknown
// version (not in supportedVersions, or not of the form <major>.<minor>) is read
// best-effort with the current (v0.3) rules (§12).
func profileFor(version string) specProfile {
	if version == "" {
		return specProfile{
			excludeCitations:   true,
			rootPathFallback:   true,
			allowRootIndexMeta: true,
		}
	}
	known := slices.Contains(supportedVersions, version)
	major, minor, ok := parseVersion(version)
	if !ok {
		return specProfile{
			known:              known,
			allowRootIndexMeta: true,
		}
	}
	legacy := major == 0 && minor <= 2
	return specProfile{
		known:              known,
		excludeCitations:   legacy,
		rootPathFallback:   legacy,
		allowRootIndexMeta: !(major == 0 && minor <= 1),
	}
}

// legacyVersion reports whether a declared okf_version is 0.2 or earlier, or
// absent, the bundles to which the §12.1 fallbacks apply.
func legacyVersion(v string) bool {
	return profileFor(v).rootPathFallback
}

// parseVersion parses an OKF version of the form <major>.<minor> (§12).
func parseVersion(v string) (major, minor int, ok bool) {
	a, b, found := strings.Cut(strings.TrimSpace(v), ".")
	if !found {
		return 0, 0, false
	}
	major, err1 := strconv.Atoi(a)
	minor, err2 := strconv.Atoi(b)
	if err1 != nil || err2 != nil || major < 0 || minor < 0 {
		return 0, 0, false
	}
	return major, minor, true
}
