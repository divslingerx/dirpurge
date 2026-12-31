package config

import (
	"os"
	"path/filepath"
	"runtime"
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

// IsTargetFolder checks if a folder name is a target
func (c *Config) IsTargetFolder(name string) bool {
	for _, target := range c.TargetFolders {
		if name == target {
			return true
		}
	}
	return false
}
