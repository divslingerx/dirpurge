package config

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Config holds all configuration options for dirpurge
type Config struct {
	// Search configuration
	Directory     string   // Starting directory (-d, --directory)
	FullScan      bool     // Scan from user home (-f, --full)
	TargetFolders []string // Target folder names (first argument)
	Exclude       []string // Exclude patterns (-E, --exclude)
	ExcludeHidden bool     // Exclude hidden directories (-x, --exclude-hidden)

	// Behavior options
	DeleteAll bool // Auto-delete all found folders (-D, --delete-all)
	YesDelete bool // Skip delete-all warning (-y)
	DryRun    bool // Simulate deletions (--dry-run)

	// Display options
	BgColor    string // Highlight color (-c, --bg-color)
	HideErrors bool   // Hide errors (-e, --hide-errors)
	SizeUnit   string // Size display unit (-gb, --size-unit)
	SortBy     string // Sort results by (-s, --sort)

	// Output format
	JSON       bool // JSON output (--json)
	JSONStream bool // JSON stream output (--json-stream)

	// Misc options
	Version bool // Show version (-v, --version)
	Help    bool // Show help (-h, --help)

	// Performance options
	Workers int // Number of concurrent workers
}

// NewConfig creates a config with default values
func NewConfig() *Config {
	return &Config{
		Directory:     ".",
		TargetFolders: []string{}, // No default - user must specify targets
		BgColor:       "blue",
		SizeUnit:      "auto",
		SortBy:        "size",
		Workers:       runtime.NumCPU() * 2,
		Exclude:       []string{},
	}
}

// GetStartPath returns the absolute starting search path, or "" if it is
// unknown. It never returns a relative path, since risk analysis would not see
// the folders above it.
func (c *Config) GetStartPath() string {
	if c.FullScan {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		return home
	}

	abs, err := filepath.Abs(c.Directory)
	if err != nil {
		return ""
	}
	return abs
}

// GetRootPaths returns all root paths to scan
func (c *Config) GetRootPaths() []string {
	startPath := c.GetStartPath()
	if startPath == "" {
		return nil // Never fall back to scanning the current directory
	}

	// On Windows, if scanning from root, scan all drives
	if c.scansAllDrives(runtime.GOOS) {
		return getAllWindowsDrives()
	}

	return []string{startPath}
}

// scansAllDrives reports whether the start directory means every drive. Only a
// bare root does; a full scan covers just the home directory.
func (c *Config) scansAllDrives(goos string) bool {
	return goos == "windows" && !c.FullScan && (c.Directory == "/" || c.Directory == `\`)
}

// getAllWindowsDrives returns all available drive letters on Windows
func getAllWindowsDrives() []string {
	var drives []string
	for _, drive := range "ABCDEFGHIJKLMNOPQRSTUVWXYZ" {
		path := string(drive) + ":\\"
		if _, err := os.Stat(path); err == nil {
			drives = append(drives, path)
		}
	}
	return drives
}

// ShouldExclude checks if a path should be excluded
func (c *Config) ShouldExclude(path string) bool {
	// Check if hidden directory should be excluded
	if c.ExcludeHidden {
		// Only look below the start directory: the user chose that path, so
		// hidden parents of it must not exclude everything
		hiddenPath := path
		if rel, err := filepath.Rel(c.GetStartPath(), path); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			hiddenPath = rel
		}
		parts := strings.Split(filepath.ToSlash(hiddenPath), "/")
		for _, part := range parts {
			if strings.HasPrefix(part, ".") && part != "." && part != ".." {
				return true
			}
		}
	}

	return c.MatchesExclude(path)
}

// MatchesExclude checks a path against the exclude patterns only. Unlike
// ShouldExclude it ignores ExcludeHidden, so it also suits target folders,
// which may be hidden themselves.
func (c *Config) MatchesExclude(path string) bool {
	if len(c.Exclude) == 0 {
		return false
	}
	start := c.GetStartPath()
	for _, pattern := range c.Exclude {
		pattern = strings.TrimSpace(pattern)
		if pattern == "" {
			continue
		}

		// Simple pattern matching (can be enhanced with glob patterns)
		if containsBelow(path, start, pattern, runtime.GOOS) {
			return true
		}
	}

	return false
}

// containsBelow reports whether path contains pattern. A match that lies
// entirely inside the start path does not count, since the user chose to scan
// there, unless the pattern is a full path to it or one of its parents.
func containsBelow(path, start, pattern, goos string) bool {
	normalize := func(s string) string {
		if goos == "windows" {
			return strings.ToLower(strings.ReplaceAll(s, `\`, "/"))
		}
		return s
	}
	// End folders with a slash, so that a pattern such as "work/" matches them
	path = strings.TrimSuffix(normalize(path), "/") + "/"
	start = strings.TrimSuffix(normalize(start), "/") + "/"
	pattern = normalize(pattern)

	if !strings.HasPrefix(path, start) {
		return strings.Contains(path, pattern)
	}
	if strings.HasPrefix(start, strings.TrimSuffix(pattern, "/")+"/") {
		return true
	}
	// Search from the first position where a match reaches below start
	from := max(0, len(start)-len(pattern)+1)
	return from < len(path) && strings.Contains(path[from:], pattern)
}

// IsTargetFolder checks if a folder name is a target
func (c *Config) IsTargetFolder(name string) bool {
	for _, target := range c.TargetFolders {
		if name == target {
			return true
		}
	}
	return false
}

// ValidateBgColor ensures the background color is valid
func (c *Config) ValidateBgColor() string {
	validColors := map[string]bool{
		"blue": true, "cyan": true, "magenta": true,
		"red": true, "white": true, "yellow": true, "green": true,
	}

	if !validColors[c.BgColor] {
		return "blue" // default
	}
	return c.BgColor
}
