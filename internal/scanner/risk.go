package scanner

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Risk rules compare whole path segments, never substrings, so that a project
// in "knowledge" is not mistaken for the "edge" browser.

// rootDirs are only risky at the top of a filesystem, along with everything in
// them.
var rootDirs = []struct{ prefix, reason string }{
	{"/applications/", "System application directory"},
	{"/library/", "System library directory"},
	{"/system/", "System directory"},
	{"/usr/", "System directory"},
	{"/opt/", "System directory"},
	{"/etc/", "System directory"},
	{"/private/etc/", "System directory"}, // Where /etc points on macOS
	{"/var/lib/", "System directory"},     // Not all of /var: /var/www holds projects
	{"/bin/", "System directory"},
	{"/sbin/", "System directory"},
	{"/lib/", "System directory"},
	{"/lib64/", "System directory"},
	{"/boot/", "System directory"},
	{"/snap/", "Snap package directory"},
}

// driveDirs are only risky at the top of a Windows drive.
var driveDirs = toSet("windows", "programdata")

// homeDirs are only risky directly inside a home directory.
var homeDirs = map[string]string{
	"applications": "System application directory",
	"library":      "System library directory",
	"snap":         "Snap package directory",
}

// appNames are folder names used by applications, without any leading dot or
// trailing version number.
var appNames = toSet(
	"vscode", "vscode-server", "vs code", "microsoft vs code", "visual studio code",
	"discord", "slack", "spotify",
	"chrome", "google-chrome", "firefox", "edge", "microsoft-edge",
	"brave", "brave-browser", "opera", "vivaldi",
	"intellij", "intellij idea", "intellijidea", "idea-iu", "idea-ic",
	"webstorm", "pycharm", "goland", "rider", "datagrip",
	"android", "android studio", "android-studio",
	"unity", "unity hub", "unreal", "unreal engine", "godot",
	"steam", "steamapps", "steamlibrary", "epic", "epic games", "origin",
	"battle.net", "uplay",
	"postman", "insomnia", "docker", "docker desktop", "vagrant", "virtualbox",
)

// projectCaches are hidden folders that build tools recreate on demand.
var projectCaches = toSet(
	".cache", ".parcel-cache", ".next", ".nuxt", ".svelte-kit", ".turbo",
	".pytest_cache", ".mypy_cache", ".ruff_cache", ".tox",
)

var versionSuffix = regexp.MustCompile(`[ _-]*v?[0-9][0-9.]*$`)

// analyzeRiskResolved also analyzes the real location of path, since a scan can
// start from a symlink that hides it.
func (s *Scanner) analyzeRiskResolved(path string) (bool, string) {
	if risky, reason := s.analyzeRisk(path); risky {
		return true, reason
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return true, "Location could not be checked"
	}
	return s.analyzeRisk(resolved)
}

// analyzeRisk reports whether deleting path could break an application or the
// system, and why.
func (s *Scanner) analyzeRisk(path string) (bool, string) {
	path = normalizePath(path)
	segments := strings.Split(strings.Trim(path, "/"), "/")
	home := segmentsBelowHome(path, segments)

	// macOS mounts other disks, with their own system folders, in /Volumes
	rooted := path
	if len(segments) > 2 && strings.HasPrefix(path, "/volumes/") {
		rooted = "/" + strings.Join(segments[2:], "/")
	}
	for _, dir := range rootDirs {
		// The added slash makes the folder itself match too
		if strings.HasPrefix(rooted+"/", dir.prefix) {
			return true, dir.reason
		}
	}
	if below := segmentsBelowDrive(segments); len(below) > 0 && driveDirs[below[0]] {
		return true, "System directory"
	}
	if len(home) > 0 {
		if reason, ok := homeDirs[home[0]]; ok {
			return true, reason
		}
	}

	for i, segment := range segments {
		switch {
		case strings.HasPrefix(segment, "program files"): // Also "(x86)"
			return true, "System application directory"
		case segment == "appdata":
			return true, "Application data directory"
		case segment == ".config":
			return true, "Configuration directory"
		case segment == "share" && i > 0 && segments[i-1] == ".local":
			return true, "Local application data"
		}
	}

	for _, segment := range segments {
		name := strings.TrimPrefix(segment, ".")
		if appNames[name] || appNames[versionSuffix.ReplaceAllString(name, "")] {
			return true, "Application directory"
		}
	}

	for i, segment := range segments {
		if !strings.HasPrefix(segment, ".") {
			continue
		}
		// A cache is safe as the target itself, unless it is a whole user's
		// cache such as ~/.cache, which many applications share.
		isTarget := i == len(segments)-1
		if isTarget && projectCaches[segment] && len(home) != 1 {
			continue
		}
		return true, "Hidden directory"
	}

	return false, ""
}

// segmentsBelowDrive returns the segments after a Windows drive, either C:\ or
// /mnt/c in WSL, or nil if path is not on one.
func segmentsBelowDrive(segments []string) []string {
	if strings.HasSuffix(segments[0], ":") {
		return segments[1:]
	}
	if len(segments) > 1 && segments[0] == "mnt" && len(segments[1]) == 1 {
		return segments[2:]
	}
	return nil
}

// segmentsBelowHome returns the segments after a home directory, or nil if
// path is not inside one. Besides the current user's home it recognizes the
// usual locations, since a scan can cover other users.
func segmentsBelowHome(path string, segments []string) []string {
	if dir, err := os.UserHomeDir(); err == nil {
		homes := []string{dir}
		if resolved, err := filepath.EvalSymlinks(dir); err == nil {
			homes = append(homes, resolved) // A scan can start from the real path
		}
		for _, home := range homes {
			prefix := strings.TrimSuffix(normalizePath(home), "/") + "/"
			if prefix != "/" && strings.HasPrefix(path, prefix) {
				return strings.Split(strings.TrimPrefix(path, prefix), "/")
			}
		}
	}

	if segments[0] == "root" {
		return segments[1:]
	}
	parent := 0 // /home/<user>, /Users/<user>
	if strings.HasSuffix(segments[0], ":") {
		parent = 1 // C:\Users\<user>
	} else if segments[0] == "mnt" {
		parent = 2 // /mnt/c/Users/<user> in WSL
	}
	if len(segments) > parent+2 && (segments[parent] == "home" || segments[parent] == "users") {
		return segments[parent+2:]
	}
	return nil
}

// normalizePath lowercases path and uses forward slashes on every platform.
func normalizePath(path string) string {
	return strings.ToLower(strings.ReplaceAll(path, `\`, "/"))
}

func toSet(names ...string) map[string]bool {
	set := make(map[string]bool, len(names))
	for _, name := range names {
		set[name] = true
	}
	return set
}
