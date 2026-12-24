package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"git.epurs.com/agentteams/lid-awake/internal/upgrade"
)

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintf(os.Stderr, "sync-formula error: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("sync-formula", flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	tag := fs.String("tag", "", "release tag starting with v (e.g. v0.1.5)")
	checksumsPath := fs.String("checksums", "", "path to release SHA256SUMS file")
	templatePath := fs.String("template", "Formula/lid-awake.rb", "path to template Formula/lid-awake.rb")
	outputPath := fs.String("output", "", "destination path for rendered Formula/lid-awake.rb")

	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("unexpected positional arguments: %v", fs.Args())
	}
	if *tag == "" {
		return fmt.Errorf("missing required flag -tag")
	}
	if *checksumsPath == "" {
		return fmt.Errorf("missing required flag -checksums")
	}
	if *outputPath == "" {
		return fmt.Errorf("missing required flag -output")
	}

	templateBytes, err := os.ReadFile(*templatePath)
	if err != nil {
		return fmt.Errorf("read template %s: %w", *templatePath, err)
	}
	sumsBytes, err := os.ReadFile(*checksumsPath)
	if err != nil {
		return fmt.Errorf("read checksums %s: %w", *checksumsPath, err)
	}

	rendered, err := upgrade.UpdateFormula(templateBytes, *tag, sumsBytes)
	if err != nil {
		return err
	}

	if err := writeFileAtomic(*outputPath, rendered, 0o644); err != nil {
		return fmt.Errorf("write formula %s: %w", *outputPath, err)
	}

	asset := upgrade.ArchiveAssetName(*tag, upgrade.SupportedOS, upgrade.SupportedArch)
	sha, err := upgrade.ExtractReleaseSHA256(sumsBytes, asset)
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Rendered %s for %s (asset=%s sha256=%s)\n", *outputPath, *tag, asset, sha)
	return nil
}

func writeFileAtomic(dst string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(dst)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".lid-awake-formula-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, dst); err != nil {
		return err
	}
	cleanup = false
	return nil
}
