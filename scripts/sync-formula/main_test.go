package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"git.epurs.com/agentteams/lid-awake/internal/upgrade"
)

func TestSyncFormulaCLISuccessAndIdempotency(t *testing.T) {
	tmpDir := t.TempDir()
	templatePath := filepath.Join("..", "..", "Formula", "lid-awake.rb")
	sumsPath := filepath.Join(tmpDir, "SHA256SUMS")
	outputPath := filepath.Join(tmpDir, "tap", "Formula", "lid-awake.rb")

	const digest = "1111111111111111222222222222222233333333333333334444444444444444"
	if err := os.WriteFile(sumsPath, []byte(digest+"  lid-awake_v0.2.0_darwin_arm64.tar.gz\n"), 0o644); err != nil {
		t.Fatalf("write SHA256SUMS: %v", err)
	}

	var stdout bytes.Buffer
	args := []string{
		"-tag", "v0.2.0",
		"-checksums", sumsPath,
		"-template", templatePath,
		"-output", outputPath,
	}
	if err := run(args, &stdout); err != nil {
		t.Fatalf("first run failed: %v", err)
	}

	firstBytes, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatalf("read output formula: %v", err)
	}
	if err := upgrade.ValidateFormulaContract(firstBytes); err != nil {
		t.Fatalf("rendered formula contract failed: %v", err)
	}
	if !strings.Contains(stdout.String(), digest) {
		t.Fatalf("stdout %q missing digest %s", stdout.String(), digest)
	}

	// Second run with same inputs should be byte-for-byte idempotent.
	stdout.Reset()
	if err := run(args, &stdout); err != nil {
		t.Fatalf("second run failed: %v", err)
	}
	secondBytes, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatalf("read output formula on second run: %v", err)
	}
	if !bytes.Equal(firstBytes, secondBytes) {
		t.Fatalf("second run produced different bytes")
	}

	// Ensure no leftover temp files remain in destination directory.
	entries, err := os.ReadDir(filepath.Dir(outputPath))
	if err != nil {
		t.Fatalf("readdir: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != "lid-awake.rb" {
		t.Fatalf("unexpected files in output dir: %v", entries)
	}
}

func TestSyncFormulaCLIErrors(t *testing.T) {
	tmpDir := t.TempDir()
	templatePath := filepath.Join("..", "..", "Formula", "lid-awake.rb")
	sumsPath := filepath.Join(tmpDir, "SHA256SUMS")
	outputPath := filepath.Join(tmpDir, "Formula", "lid-awake.rb")

	if err := os.WriteFile(sumsPath, []byte("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa  other.tar.gz\n"), 0o644); err != nil {
		t.Fatalf("write SHA256SUMS: %v", err)
	}

	cases := []struct {
		name    string
		args    []string
		wantErr string
	}{
		{
			name:    "missing tag",
			args:    []string{"-checksums", sumsPath, "-template", templatePath, "-output", outputPath},
			wantErr: "missing required flag -tag",
		},
		{
			name:    "missing checksums",
			args:    []string{"-tag", "v0.2.0", "-template", templatePath, "-output", outputPath},
			wantErr: "missing required flag -checksums",
		},
		{
			name:    "missing output",
			args:    []string{"-tag", "v0.2.0", "-checksums", sumsPath, "-template", templatePath},
			wantErr: "missing required flag -output",
		},
		{
			name:    "extra positional argument",
			args:    []string{"-tag", "v0.2.0", "-checksums", sumsPath, "-template", templatePath, "-output", outputPath, "extra"},
			wantErr: "unexpected positional arguments",
		},
		{
			name:    "missing checksum file",
			args:    []string{"-tag", "v0.2.0", "-checksums", filepath.Join(tmpDir, "nope"), "-template", templatePath, "-output", outputPath},
			wantErr: "read checksums",
		},
		{
			name:    "missing target asset in SHA256SUMS",
			args:    []string{"-tag", "v0.2.0", "-checksums", sumsPath, "-template", templatePath, "-output", outputPath},
			wantErr: "not found in SHA256SUMS",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var stdout bytes.Buffer
			err := run(tc.args, &stdout)
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("error = %q, want substring %q", err.Error(), tc.wantErr)
			}
		})
	}

	if _, err := os.Stat(outputPath); !os.IsNotExist(err) {
		t.Fatalf("output file should not be created on error, stat err=%v", err)
	}
}
