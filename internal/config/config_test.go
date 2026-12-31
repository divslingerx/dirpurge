package config

import (
	"path/filepath"
	"slices"
	"testing"
)

// absPath makes a Unix-style path absolute on every platform, which adds a
// drive on Windows.
func absPath(t *testing.T, path string) string {
	t.Helper()
	abs, err := filepath.Abs(path)
	if err != nil {
		t.Fatal(err)
	}
	return abs
}

func TestShouldExclude_Hidden(t *testing.T) {
	start := absPath(t, "/home/u")
	for _, tt := range []struct {
		excludeHidden bool
		path          string
		want          bool
	}{
		{true, ".git/objects", true},
		{true, "projects/.cache/npm", true},
		{true, "projects/app", false},
		{false, ".git/objects", false},
	} {
		c := &Config{Directory: start, ExcludeHidden: tt.excludeHidden}
		if got := c.NewExcluder().ShouldExclude(filepath.Join(start, tt.path)); got != tt.want {
			t.Errorf("ExcludeHidden %v: ShouldExclude(%s) = %v, want %v", tt.excludeHidden, tt.path, got, tt.want)
		}
	}
}

func TestIsTargetFolder(t *testing.T) {
	c := &Config{TargetFolders: []string{"node_modules", ".cache"}}
	for name, want := range map[string]bool{
		"node_modules": true,
		".cache":       true,
		"src":          false,
		"Node_Modules": false, // Case matters
		"cache":        false, // Only whole names match
	} {
		if got := c.IsTargetFolder(name); got != want {
			t.Errorf("IsTargetFolder(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestGetRootPaths(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	for _, tt := range []struct {
		config Config
		want   string
	}{
		{Config{Directory: "."}, absPath(t, ".")},
		{Config{Directory: "/some/dir"}, absPath(t, "/some/dir")},
		{Config{Directory: ".", FullScan: true}, home},
	} {
		if got := tt.config.GetRootPaths(); !slices.Equal(got, []string{tt.want}) {
			t.Errorf("%+v: GetRootPaths() = %v, want only %s", tt.config, got, tt.want)
		}
	}
}

func TestScansAllDrives_OnlyForWindowsRoot(t *testing.T) {
	tests := []struct {
		goos   string
		config Config
		want   bool
	}{
		{"windows", Config{Directory: "/"}, true},
		{"windows", Config{Directory: "\\"}, true},
		{"windows", Config{Directory: "C:\\"}, false},
		{"windows", Config{Directory: ".", FullScan: true}, false}, // Home directory only
		{"linux", Config{Directory: "/"}, false},
	}
	for _, tt := range tests {
		if got := tt.config.scansAllDrives(tt.goos); got != tt.want {
			t.Errorf("%s %+v: got %v, want %v", tt.goos, tt.config, got, tt.want)
		}
	}
}

func TestShouldExclude_IgnoresHiddenParentsOfStartDirectory(t *testing.T) {
	start := absPath(t, "/home/u/.work/app")
	c := (&Config{Directory: start, ExcludeHidden: true}).NewExcluder()
	if c.ShouldExclude(start) || c.ShouldExclude(filepath.Join(start, "src")) {
		t.Error("excluded a visible directory because the start path is hidden")
	}
	if !c.ShouldExclude(filepath.Join(start, ".git", "x")) {
		t.Error("did not exclude a hidden directory below the start path")
	}
}

func TestShouldExclude_MatchesBelowStartDirectory(t *testing.T) {
	start := absPath(t, "/home/u/work")
	tests := []struct {
		pattern, path string
		want          bool
	}{
		// A match entirely inside the start path is not a match
		{"work", start, false},
		{"work", start + "/app", false},
		{"work/", start + "/app", false},
		{"home", start + "/app", false},
		{"work", start + "/work", true},
		{"app", start + "/app", true},
		{"/app", start + "/app", true},
		{"app/", start + "/app", true},
		// Patterns that begin in the start path but reach below it
		{"work/app", start + "/app", true},
		{start + "/app", start + "/app/src", true},
		// A full path to the start directory or a parent is unambiguous
		{start, start + "/app", true},
		{absPath(t, "/home/u"), start + "/app", true},
	}
	for _, tt := range tests {
		c := &Config{Directory: start, Exclude: []string{tt.pattern}}
		if got := c.NewExcluder().ShouldExclude(tt.path); got != tt.want {
			t.Errorf("-E %s: ShouldExclude(%s) = %v, want %v", tt.pattern, tt.path, got, tt.want)
		}
	}
}

func TestContainsBelow_WindowsPaths(t *testing.T) {
	const start = `C:\Users\Work`
	tests := []struct {
		pattern, path string
		want          bool
	}{
		{"important/app", start + `\Important\App`, true},
		{`Important\App`, start + `\important\app`, true},
		{`c:\users\work\app`, start + `\App\src`, true},
		{"work", start + `\app`, false},
		{"app", `D:\App`, true}, // Another drive in an all-drives scan
	}
	for _, tt := range tests {
		if got := containsBelow(tt.path, start, tt.pattern, "windows"); got != tt.want {
			t.Errorf("containsBelow(%s, %s) = %v, want %v", tt.path, tt.pattern, got, tt.want)
		}
	}
}

// Any system can have a disk that ignores case, such as macOS or /mnt/c in WSL,
// so a pattern in the wrong case must still protect the folder.
func TestShouldExclude_IgnoresCase(t *testing.T) {
	start := absPath(t, "/work")
	c := &Config{Directory: start, Exclude: []string{"Important"}}
	if !c.NewExcluder().ShouldExclude(filepath.Join(start, "important")) {
		t.Error("a pattern in another case did not match")
	}
}
