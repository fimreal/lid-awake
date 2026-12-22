package version

import (
	"strconv"
	"strings"
)

// Semver represents a parsed semantic version (MAJOR.MINOR.PATCH[-prerelease]).
type Semver struct {
	Major      int
	Minor      int
	Patch      int
	PreRelease string
}

// ParseSemver parses a version string like "v0.2.0", "0.2.0", or "v0.2.0-rc.1+meta".
func ParseSemver(s string) (Semver, bool) {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "v")
	if s == "" {
		return Semver{}, false
	}

	// Strip optional build metadata (+...).
	if idx := strings.IndexByte(s, '+'); idx >= 0 {
		s = s[:idx]
	}

	var pre string
	if idx := strings.IndexByte(s, '-'); idx >= 0 {
		pre = s[idx+1:]
		if pre == "" {
			return Semver{}, false
		}
		s = s[:idx]
	}

	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return Semver{}, false
	}

	nums := make([]int, 3)
	for i, p := range parts {
		if p == "" {
			return Semver{}, false
		}
		// Disallow signs or whitespace.
		for j := 0; j < len(p); j++ {
			if p[j] < '0' || p[j] > '9' {
				return Semver{}, false
			}
		}
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return Semver{}, false
		}
		nums[i] = n
	}

	return Semver{
		Major:      nums[0],
		Minor:      nums[1],
		Patch:      nums[2],
		PreRelease: pre,
	}, true
}

// Compare returns -1 if s < other, 0 if equal, 1 if s > other (SemVer 2.0.0 rules).
func (s Semver) Compare(other Semver) int {
	if s.Major != other.Major {
		if s.Major < other.Major {
			return -1
		}
		return 1
	}
	if s.Minor != other.Minor {
		if s.Minor < other.Minor {
			return -1
		}
		return 1
	}
	if s.Patch != other.Patch {
		if s.Patch < other.Patch {
			return -1
		}
		return 1
	}
	return comparePreRelease(s.PreRelease, other.PreRelease)
}

func comparePreRelease(a, b string) int {
	if a == b {
		return 0
	}
	// A version without a pre-release has higher precedence than one with a pre-release.
	if a == "" {
		return 1
	}
	if b == "" {
		return -1
	}

	pa := strings.Split(a, ".")
	pb := strings.Split(b, ".")
	n := len(pa)
	if len(pb) < n {
		n = len(pb)
	}
	for i := 0; i < n; i++ {
		if pa[i] == pb[i] {
			continue
		}
		aNum, aErr := parseAllDigits(pa[i])
		bNum, bErr := parseAllDigits(pb[i])
		switch {
		case aErr == nil && bErr == nil:
			if aNum < bNum {
				return -1
			}
			return 1
		case aErr == nil && bErr != nil:
			// Numeric identifiers always have lower precedence than non-numeric identifiers.
			return -1
		case aErr != nil && bErr == nil:
			return 1
		default:
			if pa[i] < pb[i] {
				return -1
			}
			return 1
		}
	}
	if len(pa) < len(pb) {
		return -1
	}
	return 1
}

func parseAllDigits(s string) (int, error) {
	if s == "" {
		return 0, strconv.ErrSyntax
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, strconv.ErrSyntax
		}
	}
	return strconv.Atoi(s)
}

// CompareSemver compares two version strings if both are valid SemVer.
func CompareSemver(a, b string) (int, bool) {
	sa, okA := ParseSemver(a)
	sb, okB := ParseSemver(b)
	if !okA || !okB {
		return 0, false
	}
	return sa.Compare(sb), true
}

// IsDevBuild reports whether v represents a dirty, development, or non-release version.
func IsDevBuild(v string) bool {
	v = strings.TrimSpace(v)
	if v == "" || v == "unknown" {
		return true
	}
	if strings.Contains(v, "-dirty") || strings.HasSuffix(v, "-dev") || strings.Contains(v, "-dev.") {
		return true
	}
	sv, ok := ParseSemver(v)
	if !ok {
		return true
	}
	// git describe format like v0.2.0-3-gabcdef0 has a "-<N>-g<hex>" pre-release.
	if sv.PreRelease != "" {
		parts := strings.Split(sv.PreRelease, "-")
		if len(parts) >= 2 {
			if _, err := parseAllDigits(parts[0]); err == nil && strings.HasPrefix(parts[1], "g") && IsHexCommit(parts[1][1:]) {
				return true
			}
		}
	}
	return false
}

// IsHexCommit reports whether s looks like a Git commit SHA (7..40 hex chars).
func IsHexCommit(s string) bool {
	s = strings.TrimSpace(s)
	if len(s) < 7 || len(s) > 40 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		isHex := (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
		if !isHex {
			return false
		}
	}
	return true
}

// CommitsMatch reports whether two valid Git commit SHAs match (exact or prefix match).
func CommitsMatch(a, b string) bool {
	a = strings.ToLower(strings.TrimSpace(a))
	b = strings.ToLower(strings.TrimSpace(b))
	if !IsHexCommit(a) || !IsHexCommit(b) {
		return false
	}
	if len(a) <= len(b) {
		return strings.HasPrefix(b, a)
	}
	return strings.HasPrefix(a, b)
}

// UpgradeDecision describes what `lid-awake upgrade` should do after comparing versions.
type UpgradeDecision string

const (
	DecisionUpToDate      UpgradeDecision = "up-to-date"
	DecisionAheadOfLatest UpgradeDecision = "ahead-of-latest"
	DecisionUpgrade       UpgradeDecision = "upgrade"
	DecisionDowngrade     UpgradeDecision = "downgrade"
)

// CompareForUpgrade decides whether upgrading from (currentVersion, currentCommit)
// to (targetTag, targetCommit) should proceed, downgrade, or skip downloading.
func CompareForUpgrade(currentVersion, currentCommit, targetTag, targetCommit string, explicitTag bool) UpgradeDecision {
	curTrim := strings.TrimSpace(currentVersion)
	tgtTrim := strings.TrimSpace(targetTag)
	dirty := strings.Contains(curTrim, "-dirty")

	// Exact normalized version string match on non-dirty builds.
	if !dirty && !IsDevBuild(curTrim) &&
		strings.TrimPrefix(curTrim, "v") == strings.TrimPrefix(tgtTrim, "v") &&
		strings.TrimPrefix(tgtTrim, "v") != "" {
		return DecisionUpToDate
	}

	// SemVer comparison when both current and target parse cleanly.
	if curSem, okCur := ParseSemver(curTrim); okCur {
		if tgtSem, okTgt := ParseSemver(tgtTrim); okTgt {
			cmp := curSem.Compare(tgtSem)
			switch {
			case cmp == 0:
				if dirty {
					return DecisionUpgrade
				}
				return DecisionUpToDate
			case cmp < 0:
				return DecisionUpgrade
			default: // cmp > 0
				if explicitTag {
					return DecisionDowngrade
				}
				return DecisionAheadOfLatest
			}
		}
	}

	// Non-semver fallback: if targetCommit is an actual hex SHA and matches currentCommit on a clean build.
	if !dirty && CommitsMatch(currentCommit, targetCommit) {
		return DecisionUpToDate
	}

	return DecisionUpgrade
}
