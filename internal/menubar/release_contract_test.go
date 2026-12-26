package menubar

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot resolve caller path")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
}

func TestReleaseWorkflowAndPackagingContract(t *testing.T) {
	root := repoRoot(t)

	workflowBytes, err := os.ReadFile(filepath.Join(root, ".github", "workflows", "release.yml"))
	if err != nil {
		t.Fatalf("read release.yml: %v", err)
	}
	wf := string(workflowBytes)

	requiredSnippets := []string{
		"make build-menubar",
		"scripts/package-menubar-app.sh",
		"LidAwake_${TAG}_darwin_arm64.zip",
		"lid-awake_${TAG}_darwin_arm64.tar.gz",
		"本次为 Ubuntu fallback 构建，不含菜单栏 GUI 产物",
		"awk -v f=\"${ASSET}\"",
		"xattr -dr com.apple.quarantine",
	}
	for _, s := range requiredSnippets {
		if !strings.Contains(wf, s) {
			t.Fatalf("release.yml missing required snippet %q", s)
		}
	}

	// Verify Ubuntu fallback section does NOT build or upload the menu bar GUI bundle.
	ubuntuIdx := strings.Index(wf, "build-ubuntu:")
	releaseIdx := strings.Index(wf, "\n  release:")
	if ubuntuIdx < 0 || releaseIdx <= ubuntuIdx {
		t.Fatalf("unexpected release.yml job layout")
	}
	ubuntuJob := wf[ubuntuIdx:releaseIdx]
	if strings.Contains(ubuntuJob, "LidAwake_") || strings.Contains(ubuntuJob, "build-menubar") {
		t.Fatalf("build-ubuntu fallback must skip menu bar GUI bundle")
	}

	scriptBytes, err := os.ReadFile(filepath.Join(root, "scripts", "package-menubar-app.sh"))
	if err != nil {
		t.Fatalf("read package-menubar-app.sh: %v", err)
	}
	script := string(scriptBytes)
	for _, s := range []string{
		"com.lid-awake.menubar",
		"<key>LSUIElement</key>",
		"<true/>",
		"<key>LSMinimumSystemVersion</key>",
		"<string>12.0</string>",
		"codesign --force --sign -",
	} {
		if !strings.Contains(script, s) {
			t.Fatalf("package-menubar-app.sh missing required metadata %q", s)
		}
	}
}
