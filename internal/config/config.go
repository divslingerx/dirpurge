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
	Directory   string   // Starting directory (-d, --directory)
	FullScan    bool     // Scan from user home (-f, --full)
	TargetFolders []string // Target folder names (first argument)
	Exclude     []string // Exclude patterns (-E, --exclude)
	ExcludeHidden bool   // Exclude hidden directories (-x, --exclude-hidden)
	
	// Behavior options
	DeleteAll   bool   // Auto-delete all found folders (-D, --delete-all)
	YesDelete   bool   // Skip delete-all warning (-y)
	DryRun      bool   // Simulate deletions (--dry-run)
	
	// Display options
	BgColor     string // Highlight color (-c, --bg-color)
	HideErrors  bool   // Hide errors (-e, --hide-errors)
	SizeUnit    string // Size display unit (-gb, --size-unit)
	SortBy      string // Sort results by (-s, --sort)
	
	// Output format
	JSON        bool   // JSON output (--json)
	JSONStream  bool   // JSON stream output (--json-stream)
	
	// Misc options
	Version     bool   // Show version (-v, --version)
	Help        bool   // Show help (-h, --help)

	// Performance options
	Workers     int    // Number of concurrent workers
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

// GetStartPath returns the starting search path
func (c *Config) GetStartPath() string {
	if c.FullScan {
		if runtime.GOOS == "windows" {
			return os.Getenv("USERPROFILE")
		}
		return os.Getenv("HOME")
	}
	
	if c.Directory != "" {
		abs, err := filepath.Abs(c.Directory)
		if err == nil {
			return abs
		}
		return c.Directory
	}
	
	return "."
}

// GetRootPaths returns all root paths to scan
func (c *Config) GetRootPaths() []string {
	startPath := c.GetStartPath()
	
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
	
	// Check exclude patterns
	for _, pattern := range c.Exclude {
		pattern = strings.TrimSpace(pattern)
		if pattern == "" {
			continue
		}
		
		// Simple pattern matching (can be enhanced with glob patterns)
		if strings.Contains(path, pattern) {
			return true
		}
	}
	
	return false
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