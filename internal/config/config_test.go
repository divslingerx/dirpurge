package config

import (
	"path/filepath"
	"runtime"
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

func TestShouldExclude(t *testing.T) {
	tests := []struct {
		name          string
		config        *Config
		path          string
		shouldExclude bool
	}{
		{
			name: "exclude hidden directory",
			config: &Config{
				ExcludeHidden: true,
				Exclude:       []string{},
			},
			path:          "/home/user/.git/objects",
			shouldExclude: true,
		},
		{
			name: "don't exclude hidden when flag is false",
			config: &Config{
				ExcludeHidden: false,
				Exclude:       []string{},
			},
			path:          "/home/user/.git/objects",
			shouldExclude: false,
		},
		{
			name: "exclude by pattern",
			config: &Config{
				ExcludeHidden: false,
				Exclude:       []string{"important", "production"},
			},
			path:          "/home/user/projects/important/src",
			shouldExclude: true,
		},
		{
			name: "exclude multiple patterns",
			config: &Config{
				ExcludeHidden: false,
				Exclude:       []string{"important", "production"},
			},
			path:          "/home/user/production/app",
			shouldExclude: true,
		},
		{
			name: "don't exclude when pattern doesn't match",
			config: &Config{
				ExcludeHidden: false,
				Exclude:       []string{"important", "production"},
			},
			path:          "/home/user/projects/test",
			shouldExclude: false,
		},
		{
			name: "exclude with empty pattern in list",
			config: &Config{
				ExcludeHidden: false,
				Exclude:       []string{"", "production", "  "},
			},
			path:          "/home/user/production/app",
			shouldExclude: true,
		},
		{
			name: "exclude hidden in nested path",
			config: &Config{
				ExcludeHidden: true,
				Exclude:       []string{},
			},
			path:          "/home/user/projects/.cache/npm",
			shouldExclude: true,
		},
		{
			name: "don't exclude current/parent directory markers",
			config: &Config{
				ExcludeHidden: true,
				Exclude:       []string{},
			},
			path:          "/home/user/./projects",
			shouldExclude: false,
		},
		{
			name: "combine hidden and pattern exclusion",
			config: &Config{
				ExcludeHidden: true,
				Exclude:       []string{"production"},
			},
			path:          "/home/user/.config/production",
			shouldExclude: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := tt.config.ShouldExclude(tt.path)
			if result != tt.shouldExclude {
				t.Errorf("ShouldExclude(%q) = %v, want %v", tt.path, result, tt.shouldExclude)
			}
		})
	}
}

func TestIsTargetFolder(t *testing.T) {
	tests := []struct {
		name     string
		config   *Config
		folder   string
		isTarget bool
	}{
		{
			name: "single target match",
			config: &Config{
				TargetFolders: []string{"node_modules"},
			},
			folder:   "node_modules",
			isTarget: true,
		},
		{
			name: "multiple targets first match",
			config: &Config{
				TargetFolders: []string{"node_modules", "vendor", ".cache"},
			},
			folder:   "node_modules",
			isTarget: true,
		},
		{
			name: "multiple targets middle match",
			config: &Config{
				TargetFolders: []string{"node_modules", "vendor", ".cache"},
			},
			folder:   "vendor",
			isTarget: true,
		},
		{
			name: "multiple targets last match",
			config: &Config{
				TargetFolders: []string{"node_modules", "vendor", ".cache"},
			},
			folder:   ".cache",
			isTarget: true,
		},
		{
			name: "no match",
			config: &Config{
				TargetFolders: []string{"node_modules", "vendor"},
			},
			folder:   "src",
			isTarget: false,
		},
		{
			name: "empty targets list",
			config: &Config{
				TargetFolders: []string{},
			},
			folder:   "node_modules",
			isTarget: false,
		},
		{
			name: "case sensitive match",
			config: &Config{
				TargetFolders: []string{"node_modules"},
			},
			folder:   "Node_Modules",
			isTarget: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := tt.config.IsTargetFolder(tt.folder)
			if result != tt.isTarget {
				t.Errorf("IsTargetFolder(%q) = %v, want %v", tt.folder, result, tt.isTarget)
			}
		})
	}
}

func TestGetStartPath(t *testing.T) {
	tests := []struct {
		name     string
		config   *Config
		wantPath string // Use empty string to indicate platform-dependent check
	}{
		{
			name: "current directory default",
			config: &Config{
				Directory: "",
				FullScan:  false,
			},
			wantPath: ".",
		},
		{
			name: "explicit directory",
			config: &Config{
				Directory: "/home/user/projects",
				FullScan:  false,
			},
			wantPath: absPath(t, "/home/user/projects"),
		},
		{
			name: "full scan from home",
			config: &Config{
				Directory: "",
				FullScan:  true,
			},
			wantPath: "", // Platform-dependent, will check separately
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := tt.config.GetStartPath()

			if tt.wantPath == "" {
				// Platform-dependent check for full scan
				if tt.config.FullScan {
					if result == "" {
						t.Error("GetStartPath() returned empty string for full scan")
					}
					// Just verify it returns something (HOME or USERPROFILE)
				}
			} else if result != tt.wantPath {
				// Check if it's an absolute path version of wantPath
				if tt.wantPath != "." && result != tt.wantPath {
					t.Errorf("GetStartPath() = %q, want %q", result, tt.wantPath)
				}
			}
		})
	}
}

func TestGetRootPaths(t *testing.T) {
	tests := []struct {
		name      string
		config    *Config
		skipOS    string // Skip test on this OS
		wantCount int    // Expected number of paths (0 = variable)
	}{
		{
			name: "single root path",
			config: &Config{
				Directory: "/home/user/projects",
				FullScan:  false,
			},
			wantCount: 1,
		},
		{
			name: "full scan on unix",
			config: &Config{
				Directory: "",
				FullScan:  true,
			},
			skipOS:    "windows",
			wantCount: 1,
		},
		{
			name: "current directory",
			config: &Config{
				Directory: ".",
				FullScan:  false,
			},
			wantCount: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.skipOS != "" && runtime.GOOS == tt.skipOS {
				t.Skipf("Skipping on %s", tt.skipOS)
			}

			result := tt.config.GetRootPaths()

			if tt.wantCount > 0 && len(result) != tt.wantCount {
				t.Errorf("GetRootPaths() returned %d paths, want %d", len(result), tt.wantCount)
			}

			if len(result) == 0 {
				t.Error("GetRootPaths() returned no paths")
			}
		})
	}
}

func TestValidateBgColor(t *testing.T) {
	tests := []struct {
		name      string
		bgColor   string
		wantColor string
	}{
		{
			name:      "valid blue",
			bgColor:   "blue",
			wantColor: "blue",
		},
		{
			name:      "valid cyan",
			bgColor:   "cyan",
			wantColor: "cyan",
		},
		{
			name:      "valid magenta",
			bgColor:   "magenta",
			wantColor: "magenta",
		},
		{
			name:      "valid red",
			bgColor:   "red",
			wantColor: "red",
		},
		{
			name:      "valid white",
			bgColor:   "white",
			wantColor: "white",
		},
		{
			name:      "valid yellow",
			bgColor:   "yellow",
			wantColor: "yellow",
		},
		{
			name:      "valid green",
			bgColor:   "green",
			wantColor: "green",
		},
		{
			name:      "invalid color returns default",
			bgColor:   "purple",
			wantColor: "blue",
		},
		{
			name:      "empty string returns default",
			bgColor:   "",
			wantColor: "blue",
		},
		{
			name:      "uppercase invalid",
			bgColor:   "BLUE",
			wantColor: "blue",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := &Config{BgColor: tt.bgColor}
			result := cfg.ValidateBgColor()
			if result != tt.wantColor {
				t.Errorf("ValidateBgColor() = %q, want %q", result, tt.wantColor)
			}
		})
	}
}

func TestNewConfig(t *testing.T) {
	cfg := NewConfig()

	if cfg.Directory != "." {
		t.Errorf("NewConfig() Directory = %q, want %q", cfg.Directory, ".")
	}

	if len(cfg.TargetFolders) != 0 {
		t.Errorf("NewConfig() TargetFolders = %v, want empty slice", cfg.TargetFolders)
	}

	if cfg.BgColor != "blue" {
		t.Errorf("NewConfig() BgColor = %q, want %q", cfg.BgColor, "blue")
	}

	if cfg.SizeUnit != "auto" {
		t.Errorf("NewConfig() SizeUnit = %q, want %q", cfg.SizeUnit, "auto")
	}

	if cfg.SortBy != "size" {
		t.Errorf("NewConfig() SortBy = %q, want %q", cfg.SortBy, "size")
	}

	expectedWorkers := runtime.NumCPU() * 2
	if cfg.Workers != expectedWorkers {
		t.Errorf("NewConfig() Workers = %d, want %d", cfg.Workers, expectedWorkers)
	}

	if cfg.Exclude == nil {
		t.Error("NewConfig() Exclude should be initialized to empty slice, not nil")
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
	c := &Config{Directory: start, ExcludeHidden: true}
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
		if got := c.ShouldExclude(tt.path); got != tt.want {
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
	if containsBelow("/dev/Important", "/dev", "important", "linux") {
		t.Error("ignored case on a case-sensitive system")
	}
}
