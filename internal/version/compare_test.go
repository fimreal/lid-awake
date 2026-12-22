package version

import "testing"

func TestParseAndCompareSemver(t *testing.T) {
	valid := []struct {
		in   string
		want Semver
	}{
		{"v0.2.0", Semver{0, 2, 0, ""}},
		{"0.2.0", Semver{0, 2, 0, ""}},
		{"v1.10.3-rc.1", Semver{1, 10, 3, "rc.1"}},
		{"v1.0.0-dev+build.42", Semver{1, 0, 0, "dev"}},
		{"2.0.0+meta", Semver{2, 0, 0, ""}},
	}
	for _, tc := range valid {
		got, ok := ParseSemver(tc.in)
		if !ok || got != tc.want {
			t.Fatalf("ParseSemver(%q) = (%+v, %v), want (%+v, true)", tc.in, got, ok, tc.want)
		}
	}

	for _, bad := range []string{"", "v", "v1.0", "1.2.3.4", "v1.-2.3", "v1.0.0-", "883a4aa", "unknown"} {
		if _, ok := ParseSemver(bad); ok {
			t.Fatalf("ParseSemver(%q) succeeded, want false", bad)
		}
	}

	comparisons := []struct {
		a, b string
		want int
	}{
		{"v0.1.0", "v0.2.0", -1},
		{"v0.2.0", "0.2.0", 0},
		{"v0.2.1", "v0.2.0", 1},
		{"v1.0.0-dev", "v1.0.0", -1},
		{"v1.0.0-alpha.1", "v1.0.0-alpha.2", -1},
		{"v1.0.0-alpha.2", "v1.0.0-alpha.10", -1},
		{"v1.0.0-1", "v1.0.0-alpha", -1},
		{"v1.0.0-beta", "v1.0.0-alpha", 1},
		{"v1.0.0", "v1.0.0-rc.1", 1},
	}
	for _, tc := range comparisons {
		got, ok := CompareSemver(tc.a, tc.b)
		if !ok || got != tc.want {
			t.Fatalf("CompareSemver(%q, %q) = (%d, %v), want (%d, true)", tc.a, tc.b, got, ok, tc.want)
		}
	}
}

func TestIsDevBuildAndCommitsMatch(t *testing.T) {
	devCases := []string{"", "unknown", "v0.1.0-dev", "v0.2.0-dirty", "v0.2.0-3-g883a4aa", "883a4aa"}
	for _, v := range devCases {
		if !IsDevBuild(v) {
			t.Fatalf("IsDevBuild(%q) = false, want true", v)
		}
	}
	releaseCases := []string{"v0.2.0", "0.2.0", "v1.0.0-rc.1"}
	for _, v := range releaseCases {
		if IsDevBuild(v) {
			t.Fatalf("IsDevBuild(%q) = true, want false", v)
		}
	}

	if !CommitsMatch("883a4aa", "883a4aa564c856662691f4b6934ac6310cf72b2e") {
		t.Fatalf("expected short/full commit SHAs to match")
	}
	if !CommitsMatch("883A4AA", "883a4aa") {
		t.Fatalf("expected case-insensitive commit match")
	}
	if CommitsMatch("883a4aa", "main") {
		t.Fatalf("branch name 'main' must not match commit SHA")
	}
	if CommitsMatch("unknown", "883a4aa") {
		t.Fatalf("'unknown' must not match commit SHA")
	}
}

func TestCompareForUpgrade(t *testing.T) {
	tests := []struct {
		name        string
		curVer      string
		curCommit   string
		targetTag   string
		targetSHA   string
		explicitTag bool
		want        UpgradeDecision
	}{
		{
			name:        "latest_upgrade_older_to_newer",
			curVer:      "v0.2.0",
			curCommit:   "1111111",
			targetTag:   "v0.3.0",
			targetSHA:   "main",
			explicitTag: false,
			want:        DecisionUpgrade,
		},
		{
			name:        "latest_up_to_date_exact_tag",
			curVer:      "v0.3.0",
			curCommit:   "2222222",
			targetTag:   "v0.3.0",
			targetSHA:   "main",
			explicitTag: false,
			want:        DecisionUpToDate,
		},
		{
			name:        "latest_up_to_date_without_v_prefix",
			curVer:      "0.3.0",
			curCommit:   "2222222",
			targetTag:   "v0.3.0",
			targetSHA:   "main",
			explicitTag: false,
			want:        DecisionUpToDate,
		},
		{
			name:        "latest_ahead_does_not_downgrade",
			curVer:      "v0.4.0",
			curCommit:   "3333333",
			targetTag:   "v0.3.0",
			targetSHA:   "main",
			explicitTag: false,
			want:        DecisionAheadOfLatest,
		},
		{
			name:        "latest_dev_build_upgrades",
			curVer:      "v0.1.0-dev",
			curCommit:   "unknown",
			targetTag:   "v0.1.0",
			targetSHA:   "main",
			explicitTag: false,
			want:        DecisionUpgrade,
		},
		{
			name:        "latest_dirty_same_tag_upgrades",
			curVer:      "v0.3.0-dirty",
			curCommit:   "2222222",
			targetTag:   "v0.3.0",
			targetSHA:   "2222222",
			explicitTag: false,
			want:        DecisionUpgrade,
		},
		{
			name:        "latest_non_semver_same_commit_up_to_date",
			curVer:      "883a4aa",
			curCommit:   "883a4aa",
			targetTag:   "v0.3.0",
			targetSHA:   "883a4aa564c856662691f4b6934ac6310cf72b2e",
			explicitTag: false,
			want:        DecisionUpToDate,
		},
		{
			name:        "latest_non_semver_different_commit_upgrades",
			curVer:      "883a4aa",
			curCommit:   "883a4aa",
			targetTag:   "v0.3.0",
			targetSHA:   "main",
			explicitTag: false,
			want:        DecisionUpgrade,
		},
		{
			name:        "explicit_tag_allows_downgrade",
			curVer:      "v0.4.0",
			curCommit:   "3333333",
			targetTag:   "v0.3.0",
			targetSHA:   "main",
			explicitTag: true,
			want:        DecisionDowngrade,
		},
		{
			name:        "explicit_tag_same_version_up_to_date",
			curVer:      "v0.3.0",
			curCommit:   "2222222",
			targetTag:   "v0.3.0",
			targetSHA:   "main",
			explicitTag: true,
			want:        DecisionUpToDate,
		},
		{
			name:        "explicit_tag_git_describe_dev_switches",
			curVer:      "v0.3.0-2-gabcdef0",
			curCommit:   "abcdef0",
			targetTag:   "v0.3.0",
			targetSHA:   "main",
			explicitTag: true,
			want:        DecisionUpgrade,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := CompareForUpgrade(tc.curVer, tc.curCommit, tc.targetTag, tc.targetSHA, tc.explicitTag)
			if got != tc.want {
				t.Fatalf("CompareForUpgrade = %q, want %q", got, tc.want)
			}
		})
	}
}
