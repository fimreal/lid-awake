package menubar

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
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

func extractShellBlocks(markdown string) []string {
	lines := strings.Split(markdown, "\n")
	var blocks []string
	var cur []string
	inShell := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if !inShell && trimmed == "```sh" {
			inShell = true
			cur = cur[:0]
			continue
		}
		if inShell && trimmed == "```" {
			inShell = false
			blocks = append(blocks, strings.Join(cur, "\n"))
			continue
		}
		if inShell {
			cur = append(cur, line)
		}
	}
	return blocks
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func writeStubBin(t *testing.T, dir, name, body string) {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte("#!/usr/bin/env bash\nset -euo pipefail\n"+body+"\n"), 0o755); err != nil {
		t.Fatalf("write stub %s: %v", name, err)
	}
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
		"scripts/generate-release-notes.sh",
		"LidAwake_${TAG}_darwin_arm64.zip",
		"lid-awake_${TAG}_darwin_arm64.tar.gz",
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

func TestGeneratedReleaseNotesFailFastVerificationChains(t *testing.T) {
	root := repoRoot(t)
	genScript := filepath.Join(root, "scripts", "generate-release-notes.sh")
	tag := "v0.1.7"

	// 1. Generate macos-native release notes and verify separate CLI & GUI fail-fast && chains.
	notesDir := t.TempDir()
	macNotesPath := filepath.Join(notesDir, "RELEASE_NOTES_MAC.md")
	cmd := exec.Command("bash", genScript, "--tag", tag, "--build-mode", "macos-native", "--out", macNotesPath)
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generate macos-native release notes failed: %v\n%s", err, string(out))
	}
	macNotesBytes, err := os.ReadFile(macNotesPath)
	if err != nil {
		t.Fatalf("read mac notes: %v", err)
	}
	macNotes := string(macNotesBytes)
	macBlocks := extractShellBlocks(macNotes)
	if len(macBlocks) != 2 {
		t.Fatalf("macos-native release notes expected exactly 2 independent sh blocks (CLI + GUI), got %d:\n%s", len(macBlocks), macNotes)
	}
	cliBlock, guiBlock := macBlocks[0], macBlocks[1]
	if !strings.Contains(cliBlock, "lid-awake_v0.1.7_darwin_arm64.tar.gz") || strings.Contains(cliBlock, "ditto") {
		t.Fatalf("CLI block malformed or coupled to GUI:\n%s", cliBlock)
	}
	if !strings.Contains(guiBlock, "LidAwake_v0.1.7_darwin_arm64.zip") || strings.Contains(guiBlock, "tar -xzf") || strings.Contains(guiBlock, "./lid-awake/lid-awake") {
		t.Fatalf("GUI block malformed or coupled to CLI:\n%s", guiBlock)
	}

	// Execute generated CLI & GUI blocks against single-asset valid, missing entry, duplicate entry, and hash mismatch.
	cliAsset := "lid-awake_v0.1.7_darwin_arm64.tar.gz"
	guiAsset := "LidAwake_v0.1.7_darwin_arm64.zip"
	cliData := []byte("fake-cli-tarball-payload")
	guiData := []byte("fake-gui-zip-payload")
	cliSum := sha256Hex(cliData)
	guiSum := sha256Hex(guiData)
	wrongSum := strings.Repeat("0", 64)

	runGeneratedBlock := func(t *testing.T, block, presentAsset string, assetData []byte, sumsContent string) (exitOK bool, trace string) {
		t.Helper()
		work := t.TempDir()
		stubDir := filepath.Join(work, "stubs")
		if err := os.MkdirAll(stubDir, 0o755); err != nil {
			t.Fatalf("mkdir stubs: %v", err)
		}
		traceFile := filepath.Join(work, "trace.log")

		// Portable shasum -a 256 -c - shim backed by python3 hashlib (uses -c so stdin stays bound to the pipe).
		writeStubBin(t, stubDir, "shasum", `
python3 -c '
import hashlib, sys
line = sys.stdin.read().strip()
parts = line.split()
if len(parts) < 2:
    sys.exit(1)
expected = parts[0].lower()
fname = parts[1].lstrip("*")
with open(fname, "rb") as f:
    actual = hashlib.sha256(f.read()).hexdigest()
sys.exit(0 if actual == expected else 1)
'
`)
		writeStubBin(t, stubDir, "tar", fmt.Sprintf(`
echo "TAR_CALLED" >> %q
mkdir -p ./lid-awake
cat > ./lid-awake/lid-awake <<'BIN'
#!/usr/bin/env bash
echo "CLI_EXEC_CALLED" >> %q
echo "lid-awake v0.1.7"
BIN
chmod +x ./lid-awake/lid-awake
`, traceFile, traceFile))
		writeStubBin(t, stubDir, "ditto", fmt.Sprintf(`
echo "DITTO_CALLED" >> %q
mkdir -p "./lid-awake-gui/Lid Awake.app"
`, traceFile))
		writeStubBin(t, stubDir, "xattr", fmt.Sprintf(`
echo "XATTR_CALLED" >> %q
`, traceFile))

		if presentAsset != "" {
			if err := os.WriteFile(filepath.Join(work, presentAsset), assetData, 0o644); err != nil {
				t.Fatalf("write asset: %v", err)
			}
		}
		if err := os.WriteFile(filepath.Join(work, "SHA256SUMS"), []byte(sumsContent), 0o644); err != nil {
			t.Fatalf("write SHA256SUMS: %v", err)
		}

		c := exec.Command("bash", "-c", block)
		c.Dir = work
		c.Env = append(os.Environ(), "PATH="+stubDir+":"+os.Getenv("PATH"))
		err := c.Run()
		b, _ := os.ReadFile(traceFile)
		return err == nil, string(b)
	}

	bothSums := fmt.Sprintf("%s  %s\n%s  %s\n", cliSum, cliAsset, guiSum, guiAsset)

	// Single-asset valid (CLI downloaded alone while SHA256SUMS lists both CLI & GUI).
	t.Run("CLI single-asset valid succeeds", func(t *testing.T) {
		ok, trace := runGeneratedBlock(t, cliBlock, cliAsset, cliData, bothSums)
		if !ok {
			t.Fatalf("expected valid CLI chain to succeed; trace=%q", trace)
		}
		if !strings.Contains(trace, "TAR_CALLED") || !strings.Contains(trace, "XATTR_CALLED") || !strings.Contains(trace, "CLI_EXEC_CALLED") {
			t.Fatalf("expected tar, xattr, cli exec in trace, got %q", trace)
		}
		if strings.Contains(trace, "DITTO_CALLED") {
			t.Fatalf("CLI block must not invoke ditto: %q", trace)
		}
	})

	// Single-asset valid (GUI downloaded alone while SHA256SUMS lists both CLI & GUI).
	t.Run("GUI single-asset valid succeeds", func(t *testing.T) {
		ok, trace := runGeneratedBlock(t, guiBlock, guiAsset, guiData, bothSums)
		if !ok {
			t.Fatalf("expected valid GUI chain to succeed; trace=%q", trace)
		}
		if !strings.Contains(trace, "DITTO_CALLED") || !strings.Contains(trace, "XATTR_CALLED") {
			t.Fatalf("expected ditto and xattr in trace, got %q", trace)
		}
		if strings.Contains(trace, "TAR_CALLED") || strings.Contains(trace, "CLI_EXEC_CALLED") {
			t.Fatalf("GUI block must not invoke tar or CLI binary: %q", trace)
		}
	})

	// Failure cases: missing entry, duplicate entry, hash mismatch -> MUST stop before unpack/xattr/exec!
	failureCases := []struct {
		name      string
		block     string
		asset     string
		data      []byte
		sums      string
	}{
		{
			name:  "CLI missing entry stops before unpack/xattr/exec",
			block: cliBlock,
			asset: cliAsset,
			data:  cliData,
			sums:  fmt.Sprintf("%s  %s\n", guiSum, guiAsset),
		},
		{
			name:  "CLI duplicate entries stops before unpack/xattr/exec",
			block: cliBlock,
			asset: cliAsset,
			data:  cliData,
			sums:  fmt.Sprintf("%s  %s\n%s  *%s\n", cliSum, cliAsset, cliSum, cliAsset),
		},
		{
			name:  "CLI hash mismatch stops before unpack/xattr/exec",
			block: cliBlock,
			asset: cliAsset,
			data:  cliData,
			sums:  fmt.Sprintf("%s  %s\n%s  %s\n", wrongSum, cliAsset, guiSum, guiAsset),
		},
		{
			name:  "GUI missing entry stops before ditto/xattr",
			block: guiBlock,
			asset: guiAsset,
			data:  guiData,
			sums:  fmt.Sprintf("%s  %s\n", cliSum, cliAsset),
		},
		{
			name:  "GUI duplicate entries stops before ditto/xattr",
			block: guiBlock,
			asset: guiAsset,
			data:  guiData,
			sums:  fmt.Sprintf("%s  %s\n%s  %s\n", guiSum, guiAsset, guiSum, guiAsset),
		},
		{
			name:  "GUI hash mismatch stops before ditto/xattr",
			block: guiBlock,
			asset: guiAsset,
			data:  guiData,
			sums:  fmt.Sprintf("%s  %s\n%s  %s\n", cliSum, cliAsset, wrongSum, guiAsset),
		},
	}

	for _, fc := range failureCases {
		t.Run(fc.name, func(t *testing.T) {
			ok, trace := runGeneratedBlock(t, fc.block, fc.asset, fc.data, fc.sums)
			if ok {
				t.Fatalf("expected %s to fail, but exited 0 (trace=%q)", fc.name, trace)
			}
			if strings.TrimSpace(trace) != "" {
				t.Fatalf("verification failure MUST NOT unpack, strip quarantine, or execute; trace=%q", trace)
			}
		})
	}

	// 2. Generate ubuntu-fallback release notes -> omits GUI block and keeps CLI fail-fast chain.
	ubuntuNotesPath := filepath.Join(notesDir, "RELEASE_NOTES_UBUNTU.md")
	cmd = exec.Command("bash", genScript, "--tag", tag, "--build-mode", "ubuntu-fallback", "--out", ubuntuNotesPath)
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generate ubuntu-fallback release notes failed: %v\n%s", err, string(out))
	}
	ubuntuBytes, err := os.ReadFile(ubuntuNotesPath)
	if err != nil {
		t.Fatalf("read ubuntu notes: %v", err)
	}
	ubuntuNotes := string(ubuntuBytes)
	if !strings.Contains(ubuntuNotes, "本次为 Ubuntu fallback 构建，不含菜单栏 GUI 产物") {
		t.Fatalf("ubuntu-fallback notes missing omission notice:\n%s", ubuntuNotes)
	}
	if strings.Contains(ubuntuNotes, "LidAwake_") {
		t.Fatalf("ubuntu-fallback notes must not list GUI zip commands:\n%s", ubuntuNotes)
	}
	ubuntuBlocks := extractShellBlocks(ubuntuNotes)
	if len(ubuntuBlocks) != 1 {
		t.Fatalf("ubuntu-fallback expected 1 CLI sh block, got %d", len(ubuntuBlocks))
	}
	if ok, trace := runGeneratedBlock(t, ubuntuBlocks[0], cliAsset, cliData, fmt.Sprintf("%s  %s\n", cliSum, cliAsset)); !ok || !strings.Contains(trace, "CLI_EXEC_CALLED") {
		t.Fatalf("ubuntu-fallback CLI block failed: ok=%v trace=%q", ok, trace)
	}
}
