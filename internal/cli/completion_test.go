package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

type failingWriter struct {
	err error
}

func (w failingWriter) Write(_ []byte) (int, error) {
	return 0, w.err
}

func TestCompletionScriptGenerationAndDeterminism(t *testing.T) {
	app := &App{} // Nil daemon/socket/probes: strictly offline & non-root.

	for _, shell := range []string{"bash", "zsh", "fish"} {
		t.Run(shell, func(t *testing.T) {
			t.Setenv("LID_AWAKE_LANG", "en")
			baseCode, baseOut, baseErr := runCLI(app, "completion", shell)
			if baseCode != ExitOK {
				t.Fatalf("completion %s exit code = %d, want 0 (stderr=%q)", shell, baseCode, baseErr)
			}
			if strings.TrimSpace(baseOut) == "" {
				t.Fatalf("completion %s produced empty output", shell)
			}
			if baseErr != "" {
				t.Fatalf("completion %s stderr = %q, want empty", shell, baseErr)
			}

			// Byte-for-byte identical output across all 5 supported locales and unrelated env vars.
			t.Setenv("HOME", "/tmp/fake-home-should-not-leak")
			t.Setenv("USER", "fakeuser-should-not-leak")
			for _, lang := range SupportedLanguages {
				t.Setenv("LID_AWAKE_LANG", string(lang))
				code, out, errOut := runCLI(app, "completion", shell)
				if code != ExitOK || errOut != "" {
					t.Fatalf("[%s] completion %s failed: code=%d stderr=%q", lang, shell, code, errOut)
				}
				if out != baseOut {
					t.Fatalf("[%s] completion %s output differs from en baseline (must be locale-independent)", lang, shell)
				}
			}
		})
	}
}

func TestCompletionScriptsCoverageAndSecurity(t *testing.T) {
	publicCommands := []string{
		"enable", "disable", "run", "lease", "status", "config",
		"install", "uninstall", "completion", "version", "upgrade", "help",
	}
	commonRequiredTokens := []string{
		"lid-awake",
		"ac", "battery", "on", "off",
		"list", "stop", "get", "set",
		"min-battery", "display-sleep", "lock-on-lid-close", "thermal-guardrail",
		"bash", "zsh", "fish",
		"update",
	}
	flagNames := []string{
		"on", "for", "detach", "display-sleep", "lock-on-lid-close", "json", "help",
	}
	forbiddenTokens := []string{
		// Hidden/internal/unreleased commands & flags
		"daemon",
		"__lock-screen",
		"__detach-stage1",
		"__detach-wrapper",
		"--from-brew",
		"--idempotent",
		"reset",
		// Runtime probes, UDS, state files, network commands
		"pmset",
		"ioreg",
		"notifyutil",
		"sysadminctl",
		"system_profiler",
		"launchctl",
		"lid-awake.sock",
		"state.json",
		"daemon.json",
		"curl",
		"wget",
		"lid-awake status",
		"lid-awake lease",
		// Backticks and leaked test env markers
		"`",
		"fake-home-should-not-leak",
		"fakeuser-should-not-leak",
	}

	evalWordRe := regexp.MustCompile(`\beval\b`)
	cmdSubstRe := regexp.MustCompile(`\$\([^)]*\)`)

	for _, shell := range []string{"bash", "zsh", "fish"} {
		t.Run(shell, func(t *testing.T) {
			script, ok := CompletionScript(shell)
			if !ok {
				t.Fatalf("CompletionScript(%q) returned ok=false", shell)
			}
			for _, cmd := range publicCommands {
				if !strings.Contains(script, cmd) {
					t.Errorf("%s script missing public command %q", shell, cmd)
				}
			}
			for _, tok := range commonRequiredTokens {
				if !strings.Contains(script, tok) {
					t.Errorf("%s script missing required token %q", shell, tok)
				}
			}
			for _, flag := range flagNames {
				wantFlag := "--" + flag
				if shell == "fish" {
					wantFlag = "-l " + flag
				}
				if !strings.Contains(script, wantFlag) {
					t.Errorf("%s script missing required flag token %q", shell, wantFlag)
				}
			}
			for _, bad := range forbiddenTokens {
				if strings.Contains(script, bad) {
					t.Errorf("%s script must not contain forbidden token %q", shell, bad)
				}
			}
			if evalWordRe.MatchString(script) {
				t.Errorf("%s script must not invoke eval", shell)
			}

			substs := cmdSubstRe.FindAllString(script, -1)
			switch shell {
			case "bash":
				for _, s := range substs {
					if !strings.HasPrefix(s, "$(compgen ") {
						t.Errorf("bash script contains non-compgen command substitution: %q", s)
					}
				}
			case "zsh", "fish":
				if len(substs) > 0 {
					t.Errorf("%s script must not contain $(...) command substitutions, found: %v", shell, substs)
				}
			}
		})
	}

	// Extra static rules verification for fish (spec §9.2 when fish binary is unavailable).
	fishScript, _ := CompletionScript("fish")
	for _, wantRule := range []string{
		"complete -c lid-awake",
		"__lid_awake_run_before_dd",
		"__lid_awake_run_after_dd",
		"-l on -x -a 'ac battery'",
		"-l for -x -a '30m 1h 2h 4h'",
		"-l detach",
		"-l display-sleep -x -a '0 1 2 5 10'",
		"-l lock-on-lid-close -x -a 'on off'",
		"-a 'bash zsh fish'",
	} {
		if !strings.Contains(fishScript, wantRule) {
			t.Errorf("fish script missing expected static rule %q", wantRule)
		}
	}
}

func TestCompletionHelpErrorsAndWriteFailure(t *testing.T) {
	app := &App{}

	for _, lang := range SupportedLanguages {
		t.Run(string(lang), func(t *testing.T) {
			t.Setenv("LID_AWAKE_LANG", string(lang))

			// Help variants must match and exit 0 with empty stderr.
			c0, out0, err0 := runCLI(app, "completion")
			c1, out1, err1 := runCLI(app, "completion", "--help")
			c2, out2, err2 := runCLI(app, "completion", "-h")
			c3, out3, err3 := runCLI(app, "help", "completion")
			if c0 != ExitOK || c1 != ExitOK || c2 != ExitOK || c3 != ExitOK {
				t.Fatalf("[%s] completion help exit codes = %d %d %d %d", lang, c0, c1, c2, c3)
			}
			if err0 != "" || err1 != "" || err2 != "" || err3 != "" {
				t.Fatalf("[%s] completion help stderr not empty: %q %q %q %q", lang, err0, err1, err2, err3)
			}
			if out0 != out1 || out1 != out2 || out2 != out3 {
				t.Fatalf("[%s] completion help variants differ", lang)
			}
			if !utf8.ValidString(out0) || strings.Contains(out0, `\n`) {
				t.Fatalf("[%s] malformed completion help:\n%s", lang, out0)
			}
			for _, must := range []string{"bash", "zsh", "fish", "lid-awake completion zsh"} {
				if !strings.Contains(out0, must) {
					t.Errorf("[%s] completion help missing %q", lang, must)
				}
			}

			// Invalid shells, extra arguments, and unsupported flags must exit 2 and list bash/zsh/fish.
			badCases := [][]string{
				{"completion", "csh"},
				{"completion", "tcsh"},
				{"completion", "powershell"},
				{"completion", "sh"},
				{"completion", "BASH"},
				{"completion", "Zsh"},
				{"completion", ""},
				{"completion", "bash", "zsh"},
				{"completion", "bash", "extra"},
				{"completion", "--json"},
				{"completion", "--install"},
				{"completion", "-x"},
				{"completion", "bash", "--json"},
			}
			for _, args := range badCases {
				code, stdout, stderr := runCLI(app, args...)
				if code != ExitInvalidArg {
					t.Errorf("[%s] args=%q exit code = %d, want %d (stderr=%q)", lang, args, code, ExitInvalidArg, stderr)
				}
				if stdout != "" {
					t.Errorf("[%s] args=%q stdout = %q, want empty", lang, args, stdout)
				}
				if !utf8.ValidString(stderr) || strings.Contains(stderr, `\n`) {
					t.Errorf("[%s] args=%q malformed stderr=%q", lang, args, stderr)
				}
				for _, want := range []string{"bash", "zsh", "fish", "lid-awake completion"} {
					if !strings.Contains(stderr, want) {
						t.Errorf("[%s] args=%q stderr missing %q: %q", lang, args, want, stderr)
					}
				}
			}
		})
	}

	// Underlying stdout write error must exit 1 (spec §12.4).
	t.Run("stdout_write_failure", func(t *testing.T) {
		t.Setenv("LID_AWAKE_LANG", "en")
		var stderr bytes.Buffer
		failApp := &App{
			Stdout: failingWriter{err: errors.New("broken pipe")},
			Stderr: &stderr,
		}
		if code := failApp.Run(context.Background(), []string{"completion", "bash"}); code != ExitRuntime {
			t.Fatalf("stdout failure exit code = %d, want %d", code, ExitRuntime)
		}
		if !strings.Contains(stderr.String(), "broken pipe") {
			t.Fatalf("stdout failure stderr = %q, want broken pipe detail", stderr.String())
		}
	})
}

func assertContainsAll(t *testing.T, label string, got []string, want []string) {
	t.Helper()
	for _, w := range want {
		if !slices.Contains(got, w) {
			t.Errorf("%s: missing candidate %q in %v", label, w, got)
		}
	}
}

func assertContainsNone(t *testing.T, label string, got []string, forbidden []string) {
	t.Helper()
	for _, f := range forbidden {
		if slices.Contains(got, f) {
			t.Errorf("%s: unexpected candidate %q in %v", label, f, got)
		}
	}
}

func TestBashCompletionSyntaxAndCandidates(t *testing.T) {
	var bashBins []string
	if p, err := exec.LookPath("bash"); err == nil {
		bashBins = append(bashBins, p)
	}
	if _, err := os.Stat("/bin/bash"); err == nil {
		realPath, _ := filepath.EvalSymlinks("/bin/bash")
		dup := false
		for _, b := range bashBins {
			rb, _ := filepath.EvalSymlinks(b)
			if rb == realPath {
				dup = true
				break
			}
		}
		if !dup {
			bashBins = append(bashBins, "/bin/bash")
		}
	}
	if len(bashBins) == 0 {
		t.Fatal("bash binary not found; bash completion verification is required")
	}

	script, _ := CompletionScript("bash")
	tmpDir := t.TempDir()
	scriptPath := filepath.Join(tmpDir, "lid-awake.bash")
	if err := os.WriteFile(scriptPath, []byte(script), 0o600); err != nil {
		t.Fatalf("write bash script: %v", err)
	}
	fakeBin := filepath.Join(tmpDir, "fakebin")
	if err := os.MkdirAll(fakeBin, 0o700); err != nil {
		t.Fatalf("mkdir fakebin: %v", err)
	}
	for _, exe := range []string{"mycmd-alpha", "mycmd-beta"} {
		if err := os.WriteFile(filepath.Join(fakeBin, exe), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatalf("write fake executable %s: %v", exe, err)
		}
	}

	type bashCase struct {
		name      string
		words     []string
		cword     int
		wantAll   []string
		wantNone  []string
		wantExact bool
	}

	publicCmds := []string{
		"enable", "disable", "run", "lease", "status", "config",
		"install", "uninstall", "completion", "version", "upgrade", "help",
	}
	hiddenTokens := []string{
		"daemon", "__lock-screen", "__detach-stage1", "__detach-wrapper",
		"--from-brew", "--idempotent", "reset",
	}
	runFlags := []string{"--detach", "--on", "--display-sleep", "--lock-on-lid-close"}

	cases := []bashCase{
		{
			name:      "top_level_commands",
			words:     []string{"lid-awake", ""},
			cword:     1,
			wantAll:   publicCmds,
			wantNone:  hiddenTokens,
			wantExact: true,
		},
		{
			name:      "top_level_help_flags",
			words:     []string{"lid-awake", "-"},
			cword:     1,
			wantAll:   []string{"-h", "--help"},
			wantExact: true,
		},
		{
			name:      "enable_on_space",
			words:     []string{"lid-awake", "enable", "--on", ""},
			cword:     3,
			wantAll:   []string{"ac", "battery"},
			wantExact: true,
		},
		{
			name:      "enable_on_equals_single_token",
			words:     []string{"lid-awake", "enable", "--on="},
			cword:     2,
			wantAll:   []string{"--on=ac", "--on=battery"},
			wantExact: true,
		},
		{
			name:      "enable_on_equals_prefix",
			words:     []string{"lid-awake", "enable", "--on=ba"},
			cword:     2,
			wantAll:   []string{"--on=battery"},
			wantExact: true,
		},
		{
			name:      "enable_on_equals_split_wordbreaks",
			words:     []string{"lid-awake", "enable", "--on", "=", ""},
			cword:     4,
			wantAll:   []string{"ac", "battery"},
			wantExact: true,
		},
		{
			name:      "enable_on_equals_split_prefix",
			words:     []string{"lid-awake", "enable", "--on", "=", "ba"},
			cword:     4,
			wantAll:   []string{"battery"},
			wantExact: true,
		},
		{
			name:      "enable_for_equals",
			words:     []string{"lid-awake", "enable", "--for="},
			cword:     2,
			wantAll:   []string{"--for=30m", "--for=1h", "--for=2h", "--for=4h"},
			wantExact: true,
		},
		{
			name:      "config_subcommands",
			words:     []string{"lid-awake", "config", ""},
			cword:     2,
			wantAll:   []string{"get", "set"},
			wantExact: true,
		},
		{
			name:      "config_set_keys",
			words:     []string{"lid-awake", "config", "set", ""},
			cword:     3,
			wantAll:   []string{"min-battery", "display-sleep", "lock-on-lid-close", "thermal-guardrail"},
			wantExact: true,
		},
		{
			name:      "config_set_lock_values",
			words:     []string{"lid-awake", "config", "set", "lock-on-lid-close", ""},
			cword:     4,
			wantAll:   []string{"on", "off"},
			wantExact: true,
		},
		{
			name:      "config_set_thermal_values",
			words:     []string{"lid-awake", "config", "set", "thermal-guardrail", ""},
			cword:     4,
			wantAll:   []string{"on", "off"},
			wantExact: true,
		},
		{
			name:      "config_set_min_battery_hints",
			words:     []string{"lid-awake", "config", "set", "min-battery", ""},
			cword:     4,
			wantAll:   []string{"10", "15", "20", "25", "30"},
			wantExact: true,
		},
		{
			name:      "config_set_display_sleep_hints",
			words:     []string{"lid-awake", "config", "set", "display-sleep", ""},
			cword:     4,
			wantAll:   []string{"0", "1", "2", "5", "10"},
			wantExact: true,
		},
		{
			name:      "lease_subcommands",
			words:     []string{"lid-awake", "lease", ""},
			cword:     2,
			wantAll:   []string{"list", "stop"},
			wantExact: true,
		},
		{
			name:      "lease_list_flags",
			words:     []string{"lid-awake", "lease", "list", ""},
			cword:     3,
			wantAll:   []string{"--json", "-h", "--help"},
			wantExact: true,
		},
		{
			name:      "lease_stop_static_only",
			words:     []string{"lid-awake", "lease", "stop", ""},
			cword:     3,
			wantAll:   []string{"-h", "--help"},
			wantExact: true,
		},
		{
			name:      "run_flags_before_dashdash",
			words:     []string{"lid-awake", "run", ""},
			cword:     2,
			wantAll:   []string{"--detach", "--on", "--display-sleep", "--lock-on-lid-close", "-h", "--help"},
			wantNone:  []string{"--for", "--min-battery", "--thermal-guardrail"},
			wantExact: true,
		},
		{
			name:      "run_on_equals",
			words:     []string{"lid-awake", "run", "--on="},
			cword:     2,
			wantAll:   []string{"--on=ac", "--on=battery"},
			wantExact: true,
		},
		{
			name:      "run_lock_equals",
			words:     []string{"lid-awake", "run", "--lock-on-lid-close="},
			cword:     2,
			wantAll:   []string{"--lock-on-lid-close=on", "--lock-on-lid-close=off"},
			wantExact: true,
		},
		{
			name:     "run_after_dashdash_no_lid_awake_flags",
			words:    []string{"lid-awake", "run", "--", ""},
			cword:    3,
			wantAll:  []string{"mycmd-alpha", "mycmd-beta"},
			wantNone: append(slices.Clone(runFlags), "-h", "--help"),
		},
		{
			name:     "run_after_dashdash_dash_prefix_no_lid_awake_flags",
			words:    []string{"lid-awake", "run", "--", "-"},
			cword:    3,
			wantNone: append(slices.Clone(runFlags), "-h", "--help"),
		},
		{
			name:     "run_detach_after_dashdash_args_no_lid_awake_flags",
			words:    []string{"lid-awake", "run", "--detach", "--", "echo", ""},
			cword:    5,
			wantNone: append(slices.Clone(runFlags), "-h", "--help"),
		},
		{
			name:      "install_no_idempotent_yet",
			words:     []string{"lid-awake", "install", ""},
			cword:     2,
			wantAll:   []string{"-h", "--help"},
			wantNone:  []string{"--idempotent", "--from-brew"},
			wantExact: true,
		},
		{
			name:      "completion_shells",
			words:     []string{"lid-awake", "completion", ""},
			cword:     2,
			wantAll:   []string{"bash", "zsh", "fish"},
			wantNone:  []string{"--json"},
			wantExact: true,
		},
		{
			name:      "completion_no_second_positional",
			words:     []string{"lid-awake", "completion", "bash", ""},
			cword:     3,
			wantAll:   nil,
			wantExact: true,
		},
		{
			name:      "help_subcommands",
			words:     []string{"lid-awake", "help", ""},
			cword:     2,
			wantAll:   publicCmds,
			wantNone:  hiddenTokens,
			wantExact: true,
		},
		{
			name:      "update_alias_help_flags",
			words:     []string{"lid-awake", "update", ""},
			cword:     2,
			wantAll:   []string{"-h", "--help"},
			wantExact: true,
		},
	}

	for _, bashBin := range bashBins {
		t.Run(filepath.Base(bashBin)+"_"+bashBin, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()

			// 1. Syntax check: bash -n
			if out, err := exec.CommandContext(ctx, bashBin, "-n", scriptPath).CombinedOutput(); err != nil {
				t.Fatalf("%s -n failed: %v\n%s", bashBin, err, string(out))
			}

			// 2. Build a single bash invocation that sources the script, verifies registration,
			// and runs every completion case in order.
			var sb strings.Builder
			fmt.Fprintf(&sb, "PATH=%q\n", fakeBin)
			fmt.Fprintf(&sb, "source %q || exit 1\n", scriptPath)
			sb.WriteString("complete -p lid-awake >/dev/null || exit 1\n")
			for i, tc := range cases {
				fmt.Fprintf(&sb, "COMP_WORDS=(")
				for _, w := range tc.words {
					fmt.Fprintf(&sb, " %q", w)
				}
				sb.WriteString(" )\n")
				fmt.Fprintf(&sb, "COMP_CWORD=%d\n", tc.cword)
				sb.WriteString("COMPREPLY=()\n_lid_awake\n")
				fmt.Fprintf(&sb, "printf '===CASE:%d===\\n'\n", i)
				sb.WriteString("if (( ${#COMPREPLY[@]} > 0 )); then printf '%s\\n' \"${COMPREPLY[@]}\"; fi\n")
			}

			out, err := exec.CommandContext(ctx, bashBin, "--noprofile", "--norc", "-c", sb.String()).CombinedOutput()
			if err != nil {
				t.Fatalf("%s completion harness failed: %v\n%s", bashBin, err, string(out))
			}

			parsed := parseCaseOutput(string(out))
			for i, tc := range cases {
				got := parsed[i]
				if tc.wantExact {
					wantSorted := slices.Clone(tc.wantAll)
					gotSorted := slices.Clone(got)
					slices.Sort(wantSorted)
					slices.Sort(gotSorted)
					if !slices.Equal(gotSorted, wantSorted) {
						t.Errorf("case %s: got %v, want exact %v", tc.name, gotSorted, wantSorted)
					}
				} else {
					assertContainsAll(t, tc.name, got, tc.wantAll)
				}
				assertContainsNone(t, tc.name, got, tc.wantNone)
			}
		})
	}
}

func TestZshCompletionSyntaxAndCandidates(t *testing.T) {
	zshBin, err := exec.LookPath("zsh")
	if err != nil {
		if _, statErr := os.Stat("/bin/zsh"); statErr == nil {
			zshBin = "/bin/zsh"
		} else {
			t.Fatal("zsh binary not found; zsh completion verification is required")
		}
	}

	script, _ := CompletionScript("zsh")
	tmpDir := t.TempDir()
	fpathDir := filepath.Join(tmpDir, "fpath")
	if err := os.MkdirAll(fpathDir, 0o700); err != nil {
		t.Fatalf("mkdir fpath: %v", err)
	}
	compFile := filepath.Join(fpathDir, "_lid-awake")
	if err := os.WriteFile(compFile, []byte(script), 0o600); err != nil {
		t.Fatalf("write _lid-awake: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	// 1. Syntax check: zsh -n
	if out, err := exec.CommandContext(ctx, zshBin, "-n", compFile).CombinedOutput(); err != nil {
		t.Fatalf("zsh -n failed: %v\n%s", err, string(out))
	}

	// 2. Verify `eval "$(lid-awake completion zsh)"` registration mode (spec §12.2 mode B).
	evalCheck := fmt.Sprintf(`
set -euo pipefail
autoload -Uz compinit
compinit -u -d %q
eval "$(cat %q)"
if [[ "${_comps[lid-awake]:-}" != "_lid-awake" ]]; then
  echo "eval mode compdef mismatch: ${_comps[lid-awake]:-}" >&2
  exit 1
fi
`, filepath.Join(tmpDir, "zcompdump.eval"), compFile)
	if out, err := exec.CommandContext(ctx, zshBin, "-f", "-c", evalCheck).CombinedOutput(); err != nil {
		t.Fatalf("zsh eval mode registration failed: %v\n%s", err, string(out))
	}

	// 3. Isolated fpath + compinit + zpty real completion triggering (spec §9.2 & §12.6).
	type zshCase struct {
		name      string
		input     string
		wantAll   []string
		wantNone  []string
		wantExact bool
		nonEmpty  bool
	}

	publicCmds := []string{
		"enable", "disable", "run", "lease", "status", "config",
		"install", "uninstall", "completion", "version", "upgrade", "help",
	}
	hiddenTokens := []string{
		"daemon", "__lock-screen", "__detach-stage1", "__detach-wrapper",
		"--from-brew", "--idempotent", "reset",
	}
	runFlags := []string{"--detach", "--on", "--display-sleep", "--lock-on-lid-close"}

	cases := []zshCase{
		{
			name:      "top_level_commands",
			input:     "lid-awake ",
			wantAll:   publicCmds,
			wantNone:  hiddenTokens,
			wantExact: true,
		},
		{
			name:      "enable_on_equals",
			input:     "lid-awake enable --on=",
			wantAll:   []string{"ac", "battery"},
			wantExact: true,
		},
		{
			name:      "enable_on_space",
			input:     "lid-awake enable --on ",
			wantAll:   []string{"ac", "battery"},
			wantExact: true,
		},
		{
			name:      "enable_for_equals",
			input:     "lid-awake enable --for=",
			wantAll:   []string{"30m", "1h", "2h", "4h"},
			wantExact: true,
		},
		{
			name:      "config_subcommands",
			input:     "lid-awake config ",
			wantAll:   []string{"get", "set"},
			wantExact: true,
		},
		{
			name:      "config_set_keys",
			input:     "lid-awake config set ",
			wantAll:   []string{"min-battery", "display-sleep", "lock-on-lid-close", "thermal-guardrail"},
			wantExact: true,
		},
		{
			name:      "config_set_lock_values",
			input:     "lid-awake config set lock-on-lid-close ",
			wantAll:   []string{"on", "off"},
			wantExact: true,
		},
		{
			name:      "config_set_thermal_values",
			input:     "lid-awake config set thermal-guardrail ",
			wantAll:   []string{"on", "off"},
			wantExact: true,
		},
		{
			name:      "config_set_min_battery_hints",
			input:     "lid-awake config set min-battery ",
			wantAll:   []string{"10", "15", "20", "25", "30"},
			wantExact: true,
		},
		{
			name:      "config_set_display_sleep_hints",
			input:     "lid-awake config set display-sleep ",
			wantAll:   []string{"0", "1", "2", "5", "10"},
			wantExact: true,
		},
		{
			name:      "lease_subcommands",
			input:     "lid-awake lease ",
			wantAll:   []string{"list", "stop"},
			wantExact: true,
		},
		{
			name:      "lease_list_flags",
			input:     "lid-awake lease list ",
			wantAll:   []string{"--json", "-h", "--help"},
			wantExact: true,
		},
		{
			name:      "status_flags",
			input:     "lid-awake status ",
			wantAll:   []string{"--json", "-h", "--help"},
			wantExact: true,
		},
		{
			name:      "run_flags_before_dashdash",
			input:     "lid-awake run ",
			wantAll:   []string{"--detach", "--on", "--display-sleep", "--lock-on-lid-close", "-h", "--help"},
			wantNone:  []string{"--for", "--min-battery", "--thermal-guardrail"},
			wantExact: true,
		},
		{
			name:      "run_on_equals",
			input:     "lid-awake run --on=",
			wantAll:   []string{"ac", "battery"},
			wantExact: true,
		},
		{
			name:      "run_lock_equals",
			input:     "lid-awake run --lock-on-lid-close=",
			wantAll:   []string{"on", "off"},
			wantExact: true,
		},
		{
			name:     "run_after_dashdash_hands_back_to_default",
			input:    "lid-awake run -- ",
			wantAll:  []string{"mycmd-alpha", "mycmd-beta"},
			wantNone: append(slices.Clone(runFlags), "-h", "--help"),
			nonEmpty: true,
		},
		{
			name:     "run_after_dashdash_dash_prefix_no_lid_awake_flags",
			input:    "lid-awake run -- -",
			wantNone: append(slices.Clone(runFlags), "-h", "--help"),
		},
		{
			name:     "run_detach_after_dashdash_no_lid_awake_flags",
			input:    "lid-awake run --detach -- ",
			wantAll:  []string{"mycmd-alpha", "mycmd-beta"},
			wantNone: append(slices.Clone(runFlags), "-h", "--help"),
			nonEmpty: true,
		},
		{
			name:      "install_no_idempotent_yet",
			input:     "lid-awake install -",
			wantAll:   []string{"-h", "--help"},
			wantNone:  []string{"--idempotent", "--from-brew"},
			wantExact: true,
		},
		{
			name:      "completion_shells",
			input:     "lid-awake completion ",
			wantAll:   []string{"bash", "zsh", "fish"},
			wantNone:  []string{"--json"},
			wantExact: true,
		},
		{
			name:      "help_subcommands",
			input:     "lid-awake help ",
			wantAll:   publicCmds,
			wantNone:  hiddenTokens,
			wantExact: true,
		},
	}

	zdotDir := filepath.Join(tmpDir, "zdot")
	if err := os.MkdirAll(zdotDir, 0o700); err != nil {
		t.Fatalf("mkdir zdot: %v", err)
	}
	fakeBin := filepath.Join(tmpDir, "fakebin")
	if err := os.MkdirAll(fakeBin, 0o700); err != nil {
		t.Fatalf("mkdir fakebin: %v", err)
	}
	for _, exe := range []string{"mycmd-alpha", "mycmd-beta"} {
		if err := os.WriteFile(filepath.Join(fakeBin, exe), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatalf("write fake executable %s: %v", exe, err)
		}
	}
	outFile := filepath.Join(tmpDir, "out.txt")
	zcompdump := filepath.Join(tmpDir, "zcompdump")
	metaFile := filepath.Join(tmpDir, "meta.txt")

	zshrc := fmt.Sprintf(`PS1="PROMPT> "
RPS1=""
PROMPT2=""
HISTFILE=/dev/null
LISTMAX=999999
unsetopt beep list_beep auto_list auto_menu
fpath=(%q $fpath)
autoload -Uz compinit
compinit -u -d %q
PATH=%q
rehash
OUTFILE=%q
print -r -- "${_comps[lid-awake]:-}" > %q

compadd() {
  local arg skip=0
  for arg in "$@"; do
    case "$arg" in
      -O|-A|-D) skip=1; break ;;
      --) break ;;
    esac
  done
  if (( ! skip )); then
    local -a _captured
    builtin compadd -O _captured "$@" 2>/dev/null
    local c
    for c in "${_captured[@]}"; do
      print -r -- "$c" >> "$OUTFILE"
    done
  fi
  builtin compadd "$@"
}

_test_complete() {
  : > "$OUTFILE"
  zle complete-word
  print -r -- "__DONE__" >> "$OUTFILE"
  BUFFER=""
}
zle -N _test_complete
bindkey -e
bindkey "^I" _test_complete
`, fpathDir, zcompdump, fakeBin, outFile, metaFile)

	if err := os.WriteFile(filepath.Join(zdotDir, ".zshrc"), []byte(zshrc), 0o600); err != nil {
		t.Fatalf("write .zshrc: %v", err)
	}

	var driver strings.Builder
	driver.WriteString("set -euo pipefail\nzmodload zsh/zpty\n")
	fmt.Fprintf(&driver, "zpty comp /usr/bin/env TERM=xterm ZDOTDIR=%q %q -i\n", zdotDir, zshBin)
	driver.WriteString("trap 'zpty -d comp 2>/dev/null || true' EXIT\n")
	driver.WriteString("zpty -r comp _prompt '*PROMPT> *'\n")
	for i, tc := range cases {
		fmt.Fprintf(&driver, "rm -f %q\n", outFile)
		fmt.Fprintf(&driver, "zpty -w -n comp %q$'\\t'\n", tc.input)
		fmt.Fprintf(&driver, "ok=0\nfor (( _n=0; _n<200; _n++ )); do\n  if grep -q '^__DONE__$' %q 2>/dev/null; then ok=1; break; fi\n  sleep 0.01\ndone\n", outFile)
		fmt.Fprintf(&driver, "if (( ! ok )); then echo 'TIMEOUT on case %d (%s)' >&2; exit 1; fi\n", i, tc.name)
		driver.WriteString("zpty -r -t comp _drain 2>/dev/null || true\n")
		fmt.Fprintf(&driver, "printf '===CASE:%d===\\n'\n", i)
		fmt.Fprintf(&driver, "grep -v '^__DONE__$' %q | sort -u || true\n", outFile)
	}

	out, err := exec.CommandContext(ctx, zshBin, "-f", "-c", driver.String()).CombinedOutput()
	if err != nil {
		t.Fatalf("zsh zpty completion harness failed: %v\n%s", err, string(out))
	}

	metaRaw, err := os.ReadFile(metaFile)
	if err != nil {
		t.Fatalf("read compdef meta: %v", err)
	}
	if got := strings.TrimSpace(string(metaRaw)); got != "_lid-awake" {
		t.Fatalf("fpath compinit registered _comps[lid-awake] = %q, want _lid-awake", got)
	}

	parsed := parseCaseOutput(string(out))
	for i, tc := range cases {
		got := parsed[i]
		if tc.nonEmpty && len(got) == 0 {
			t.Errorf("case %s (%q): expected non-empty default candidates, got none", tc.name, tc.input)
		}
		if tc.wantExact {
			wantSorted := slices.Clone(tc.wantAll)
			gotSorted := slices.Clone(got)
			slices.Sort(wantSorted)
			slices.Sort(gotSorted)
			if !slices.Equal(gotSorted, wantSorted) {
				t.Errorf("case %s (%q): got %v, want exact %v", tc.name, tc.input, gotSorted, wantSorted)
			}
		} else {
			assertContainsAll(t, tc.name, got, tc.wantAll)
		}
		assertContainsNone(t, tc.name, got, tc.wantNone)
	}
}

func TestFishCompletionSyntaxWhenAvailable(t *testing.T) {
	fishBin, err := exec.LookPath("fish")
	if err != nil {
		t.Logf("fish binary not found in PATH; static rules verified in TestCompletionScriptsCoverageAndSecurity")
		return
	}
	script, _ := CompletionScript("fish")
	scriptPath := filepath.Join(t.TempDir(), "lid-awake.fish")
	if err := os.WriteFile(scriptPath, []byte(script), 0o600); err != nil {
		t.Fatalf("write fish script: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if out, err := exec.CommandContext(ctx, fishBin, "-n", scriptPath).CombinedOutput(); err != nil {
		t.Fatalf("fish -n failed: %v\n%s", err, string(out))
	}
}

func parseCaseOutput(raw string) map[int][]string {
	res := make(map[int][]string)
	current := -1
	for _, line := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		if strings.HasPrefix(line, "===CASE:") && strings.HasSuffix(line, "===") {
			numStr := strings.TrimSuffix(strings.TrimPrefix(line, "===CASE:"), "===")
			var idx int
			if _, err := fmt.Sscanf(numStr, "%d", &idx); err == nil {
				current = idx
				res[current] = nil
				continue
			}
		}
		if current >= 0 && line != "" {
			res[current] = append(res[current], line)
		}
	}
	return res
}
