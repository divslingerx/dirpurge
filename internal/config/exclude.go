package config

import (
	"path/filepath"
	"runtime"
	"strings"
)

// Excluder checks paths against the exclusion settings. It resolves the start
// path and patterns once, since doing so for every folder is slow.
type Excluder struct {
	hidden    bool
	patterns  []string
	start     string
	realStart string // start with symlinks resolved
}

// NewExcluder creates an Excluder from the current settings.
func (c *Config) NewExcluder() *Excluder {
	e := &Excluder{hidden: c.ExcludeHidden, start: c.GetStartPath()}
	e.realStart = e.start
	if resolved, err := filepath.EvalSymlinks(e.start); err == nil {
		e.realStart = resolved
	}

	for _, pattern := range c.Exclude {
		e.patterns = append(e.patterns, pattern)

		// A full path can lead through a symlink to the scanned folders
		if !filepath.IsAbs(pattern) {
			continue
		}
		if resolved, err := filepath.EvalSymlinks(pattern); err == nil {
			e.patterns = append(e.patterns, KeepTrailingSlash(pattern, resolved))
		}
	}
	return e
}

// KeepTrailingSlash ends cleaned with a slash if original does. Cleaning a path
// removes it, but in a pattern it means that only whole names match.
func KeepTrailingSlash(original, cleaned string) string {
	separator := string(filepath.Separator)
	if last := len(original) - 1; last >= 0 && (original[last] == '/' || original[last] == filepath.Separator) {
		return strings.TrimSuffix(cleaned, separator) + separator
	}
	return cleaned
}

// ShouldExclude checks if a path should be excluded
func (e *Excluder) ShouldExclude(path string) bool {
	// Check if hidden directory should be excluded
	if e.hidden {
		// Only look below the start directory: the user chose that path, so
		// hidden parents of it must not exclude everything
		hiddenPath := path
		if rel, ok := e.belowStart(path); ok {
			hiddenPath = rel
		}
		parts := strings.Split(filepath.ToSlash(hiddenPath), "/")
		for _, part := range parts {
			if strings.HasPrefix(part, ".") && part != "." {
				return true
			}
		}
	}

	return e.MatchesExclude(path)
}

// MatchesExclude checks a path against the exclude patterns only. Unlike
// ShouldExclude it ignores hidden folders, so it also suits target folders,
// which may be hidden themselves.
func (e *Excluder) MatchesExclude(path string) bool {
	if e.matches(path, e.start) {
		return true
	}
	if e.realStart == e.start || len(e.patterns) == 0 {
		return false
	}
	// The scan follows no symlinks below the start path, so only that part of
	// the path can differ from its real location
	rel, ok := e.belowStart(path)
	return ok && e.matches(filepath.Join(e.realStart, rel), e.realStart)
}

func (e *Excluder) matches(path, start string) bool {
	for _, pattern := range e.patterns {
		// Simple pattern matching (can be enhanced with glob patterns)
		if containsBelow(path, start, pattern, runtime.GOOS) {
			return true
		}
	}
	return false
}

// belowStart returns path relative to the start path, if it is inside it.
func (e *Excluder) belowStart(path string) (string, bool) {
	rel, err := filepath.Rel(e.start, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return rel, true
}

// containsBelow reports whether path contains pattern. A match that lies
// entirely inside the start path does not count, since the user chose to scan
// there, unless the pattern is a full path to it or one of its parents. Case is
// ignored even on Linux: a disk there can ignore it too, such as /mnt/c in WSL,
// and excluding too much is safer than too little.
func containsBelow(path, start, pattern, goos string) bool {
	normalize := func(s string) string {
		if goos == "windows" {
			s = strings.ReplaceAll(s, `\`, "/")
		}
		return strings.ToLower(s)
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
