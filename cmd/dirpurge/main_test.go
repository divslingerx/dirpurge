package main

import (
	"context"
	"encoding/json"
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/divslingerx/dirpurge/internal/config"
)

// TestMain lets the test binary act as the real CLI when re-executed by runCLI.
func TestMain(m *testing.M) {
	if os.Getenv("DIRPURGE_TEST_RUN_MAIN") == "1" {
		main()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// runCLI runs the CLI in a subprocess, failing the test if it does not exit.
func runCLI(t *testing.T, args ...string) (stdout []byte, stderr string, exitCode int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.Env = append(os.Environ(), "DIRPURGE_TEST_RUN_MAIN=1")
	var errOut strings.Builder
	cmd.Stderr = &errOut
	out, err := cmd.Output()
	if ctx.Err() != nil {
		t.Fatalf("dirpurge %v did not exit", args)
	}
	if err != nil && cmd.ProcessState == nil {
		t.Fatalf("dirpurge %v failed to start: %v", args, err)
	}
	return out, errOut.String(), cmd.ProcessState.ExitCode()
}

func parse(t *testing.T, args ...string) *config.Config {
	t.Helper()
	oldArgs, oldFlags := os.Args, flag.CommandLine
	t.Cleanup(func() { os.Args, flag.CommandLine = oldArgs, oldFlags })
	os.Args = append([]string{"dirpurge"}, args...)
	flag.CommandLine = flag.NewFlagSet("dirpurge", flag.ExitOnError)
	return parseFlags()
}

func TestParseFlags_FlagsApplyOnEitherSideOfTarget(t *testing.T) {
	for _, args := range [][]string{
		{"vendor,target", "--dry-run", "-d", "/some/dir", "-E", "keep"},
		{"--dry-run", "-d", "/some/dir", "-E", "keep", "vendor,target"},
		{"--dry-run", "vendor,target", "-d", "/some/dir", "-E", "keep"},
	} {
		cfg := parse(t, args...)
		if !cfg.DryRun {
			t.Errorf("%v: DryRun = false, want true", args)
		}
		if cfg.Directory != "/some/dir" {
			t.Errorf("%v: Directory = %q, want /some/dir", args, cfg.Directory)
		}
		if !reflect.DeepEqual(cfg.Exclude, []string{"keep"}) {
			t.Errorf("%v: Exclude = %v, want [keep]", args, cfg.Exclude)
		}
		if !reflect.DeepEqual(cfg.TargetFolders, []string{"vendor", "target"}) {
			t.Errorf("%v: TargetFolders = %v, want [vendor target]", args, cfg.TargetFolders)
		}
	}
}

func TestCLI_RejectsInvalidArguments(t *testing.T) {
	dir := t.TempDir()
	for name, args := range map[string][]string{
		"extra positional":  {"--json", "-d", dir, "vendor", "target"},
		"zero workers":      {"--json", "-d", dir, "--workers", "0", "vendor"},
		"delete-all json":   {"--json", "-d", dir, "-D", "-y", "vendor"},
		"delete-all stream": {"--json-stream", "-d", dir, "-D", "-y", "vendor"},
		"unknown sort":      {"--json", "-d", dir, "--sort", "bogus", "vendor"},
		"unknown size unit": {"--json", "-d", dir, "--size-unit", "bogus", "vendor"},
		"empty target":      {"--json", "-d", dir, ""},
		"empty list entry":  {"--json", "-d", dir, "vendor,,target"},
		"path as target":    {"--json", "-d", dir, "app/vendor"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, _, code := runCLI(t, args...); code != 1 {
				t.Errorf("exit code = %d, want 1", code)
			}
		})
	}
}

func TestCLI_JSONModesPrintResultsAndExit(t *testing.T) {
	dir := t.TempDir()
	want := filepath.Join(dir, "project", "vendor")
	if err := os.MkdirAll(want, 0o755); err != nil {
		t.Fatal(err)
	}

	t.Run("json", func(t *testing.T) {
		out, _, code := runCLI(t, "--json", "-d", dir, "vendor")
		var got []struct{ Path string }
		if err := json.Unmarshal(out, &got); err != nil {
			t.Fatalf("invalid JSON %q: %v", out, err)
		}
		if code != 0 || len(got) != 1 || got[0].Path != want {
			t.Errorf("got %v (exit %d), want only %s (exit 0)", got, code, want)
		}
	})

	t.Run("json-stream", func(t *testing.T) {
		out, _, code := runCLI(t, "--json-stream", "-d", dir, "vendor")
		var got struct{ Path string }
		if err := json.Unmarshal(out, &got); err != nil {
			t.Fatalf("invalid JSON %q: %v", out, err)
		}
		if code != 0 || got.Path != want {
			t.Errorf("got %v (exit %d), want %s (exit 0)", got, code, want)
		}
	})
}

func TestCLI_JSONPrintsEmptyArrayWhenNothingFound(t *testing.T) {
	out, _, code := runCLI(t, "--json", "-d", t.TempDir(), "vendor")
	if got := strings.TrimSpace(string(out)); got != "[]" || code != 0 {
		t.Errorf("got %q (exit %d), want [] (exit 0)", got, code)
	}
}

func TestCLI_HideErrorsSilencesOutputButKeepsExitCode(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing")
	for _, mode := range []string{"--json", "--json-stream"} {
		if _, stderr, code := runCLI(t, mode, "-d", missing, "vendor"); code != 1 || stderr == "" {
			t.Errorf("%s: exit %d, stderr %q; want exit 1 with an error", mode, code, stderr)
		}
		if _, stderr, code := runCLI(t, mode, "-e", "-d", missing, "vendor"); code != 1 || stderr != "" {
			t.Errorf("%s -e: exit %d, stderr %q; want exit 1 and no output", mode, code, stderr)
		}
	}
}

func TestCLI_AcceptsDocumentedExcludeHiddenFlag(t *testing.T) {
	if _, stderr, code := runCLI(t, "--json", "--exclude-hidden", "-d", t.TempDir(), "vendor"); code != 0 {
		t.Errorf("exit code = %d, want 0: %s", code, stderr)
	}
}

func mkdirs(t *testing.T, root string, names ...string) {
	t.Helper()
	for _, name := range names {
		if err := os.MkdirAll(filepath.Join(root, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

func exists(parts ...string) bool {
	_, err := os.Stat(filepath.Join(parts...))
	return err == nil
}

func TestCLI_UnattendedDeleteAll(t *testing.T) {
	dir := t.TempDir()
	mkdirs(t, dir, "safe/vendor", "safe/src", ".hidden/vendor")

	out, stderr, code := runCLI(t, "vendor", "-D", "-y", "-d", dir)
	if code != 0 {
		t.Errorf("exit code = %d, want 0: %s", code, stderr)
	}
	if exists(dir, "safe/vendor") {
		t.Error("safe folder was not deleted")
	}
	if !exists(dir, ".hidden/vendor") || !exists(dir, "safe/src") {
		t.Error("deleted a risky or unrelated folder")
	}
	for _, want := range []string{
		"Deleted " + filepath.Join(dir, "safe/vendor"),
		"Skipped " + filepath.Join(dir, ".hidden/vendor"),
		"Deleted 1 folder(s)",
	} {
		if !strings.Contains(string(out), want) {
			t.Errorf("output is missing %q:\n%s", want, out)
		}
	}
}

func TestCLI_UnattendedDeleteAllDryRun(t *testing.T) {
	dir := t.TempDir()
	mkdirs(t, dir, "safe/vendor")
	out, _, code := runCLI(t, "vendor", "-D", "-y", "--dry-run", "-d", dir)
	if code != 0 || !exists(dir, "safe/vendor") {
		t.Errorf("exit %d, folder exists %v; want 0 and true", code, exists(dir, "safe/vendor"))
	}
	if !strings.Contains(string(out), "Would delete "+filepath.Join(dir, "safe/vendor")) {
		t.Errorf("output does not preview the delete:\n%s", out)
	}
}

func TestCLI_UnattendedDeleteAllReportsFailure(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs enforced directory permissions")
	}
	dir := t.TempDir()
	mkdirs(t, dir, "locked/vendor", "ok/vendor")
	locked := filepath.Join(dir, "locked")
	if err := os.Chmod(locked, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(locked, 0o755) })

	out, stderr, code := runCLI(t, "vendor", "-D", "-y", "-d", dir)
	if code != 1 || !strings.Contains(stderr, filepath.Join(locked, "vendor")) {
		t.Errorf("exit %d, stderr %q; want exit 1 naming the failed folder", code, stderr)
	}
	if exists(dir, "ok/vendor") || !strings.Contains(string(out), "1 failed") {
		t.Errorf("did not continue past the failure:\n%s", out)
	}
}

func TestParseFlags_CombinesEveryExclude(t *testing.T) {
	cfg := parse(t, "vendor", "-E", "a, b", "--exclude", "c", "-E", "d")
	if want := []string{"a", "b", "c", "d"}; !reflect.DeepEqual(cfg.Exclude, want) {
		t.Errorf("Exclude = %v, want %v", cfg.Exclude, want)
	}
}

func TestCLI_UnattendedDeleteAllKeepsExcludedTarget(t *testing.T) {
	dir := t.TempDir()
	mkdirs(t, dir, "keep/vendor", "purge/vendor")
	runCLI(t, "vendor", "-D", "-y", "-d", dir, "-E", "keep/vendor")
	if !exists(dir, "keep/vendor") {
		t.Error("deleted an excluded folder")
	}
	if exists(dir, "purge/vendor") {
		t.Error("did not delete the folder that was not excluded")
	}
}

func TestCLI_FullScanWithoutHomeFails(t *testing.T) {
	dir := t.TempDir()
	mkdirs(t, dir, "app/vendor")
	t.Chdir(dir)
	t.Setenv("HOME", "")
	t.Setenv("USERPROFILE", "")
	_, stderr, code := runCLI(t, "vendor", "-f", "-D", "-y")
	if !exists(dir, "app/vendor") {
		t.Error("deleted a folder in the current directory")
	}
	if code != 1 || stderr == "" {
		t.Errorf("exit %d, stderr %q; want exit 1 with an error", code, stderr)
	}
}

func TestCLI_SymlinkedStartKeepsRiskyFolder(t *testing.T) {
	dir := t.TempDir()
	mkdirs(t, dir, "steam/app/vendor")
	link := filepath.Join(dir, "link")
	if err := os.Symlink(filepath.Join(dir, "steam"), link); err != nil {
		t.Skipf("cannot create symlinks: %v", err)
	}
	runCLI(t, "vendor", "-D", "-y", "-d", link)
	if !exists(dir, "steam/app/vendor") {
		t.Error("deleted a risky folder reached through a symlink")
	}
}

func TestCLI_ReportsUnreadableFilesInSize(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs enforced directory permissions")
	}
	dir := t.TempDir()
	mkdirs(t, dir, "app/vendor/locked")
	locked := filepath.Join(dir, "app/vendor/locked")
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(locked, 0o755) })
	if _, stderr, code := runCLI(t, "vendor", "--json", "-d", dir); code != 1 || !strings.Contains(stderr, locked) {
		t.Errorf("exit %d, stderr %q; want exit 1 naming the unreadable folder", code, stderr)
	}
}

func TestCLI_EscapesControlCharactersInNames(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("names cannot contain control characters")
	}
	dir := t.TempDir()
	mkdirs(t, dir, "a\x1b[31m\nb/vendor")
	out, _, _ := runCLI(t, "vendor", "-D", "-y", "--dry-run", "-d", dir)
	if strings.Contains(string(out), "\x1b") || !strings.Contains(string(out), `a\x1b[31m\nb`) {
		t.Errorf("control characters are not escaped: %q", out)
	}
}
