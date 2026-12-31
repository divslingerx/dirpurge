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
	"spotify",
	"chrome", "google-chrome", "firefox", "microsoft-edge",
	"brave", "brave-browser", "opera", "vivaldi",
	"intellij", "intellij idea", "intellijidea", "idea-iu", "idea-ic",
	"webstorm", "pycharm", "goland", "rider", "datagrip",
	"android studio", "android-studio",
	"unity hub", "unreal", "unreal engine",
	"steam", "steamapps", "steamlibrary", "epic", "epic games",
	"battle.net", "uplay",
	"postman", "insomnia", "docker desktop", "vagrant", "virtualbox",
)

// ambiguousAppNames are applications too, but also common names for folders in a
// project, such as android in a mobile app. They only count at the top of a home
// directory or drive.
var ambiguousAppNames = toSet(
	"android", "discord", "docker", "edge", "godot", "origin", "slack", "unity",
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
		// The added slash makes the folder itself match too. A folder that
		// contains a system directory, such as /var, is just as risky.
		if strings.HasPrefix(rooted+"/", dir.prefix) || strings.HasPrefix(dir.prefix, rooted+"/") {
			return true, dir.reason
		}
	}
	below := segmentsBelowDrive(segments)
	if len(below) > 0 && driveDirs[below[0]] {
		return true, "System directory"
	}
	// Drives are mounted directly in /mnt, such as /mnt/c in WSL
	if segments[0] == "mnt" && len(segments) <= 2 {
		return true, "Contains a whole drive"
	}
	if containsHome(path, segments) {
		return true, "Contains a home directory"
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
		if isAppName(segment, appNames) {
			return true, "Application directory"
		}
	}
	for _, top := range [][]string{segments, below, home} {
		if len(top) > 0 && isAppName(top[0], ambiguousAppNames) {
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

// isAppName reports whether segment is one of names, ignoring a leading dot and a
// trailing version number.
func isAppName(segment string, names map[string]bool) bool {
	name := strings.TrimPrefix(segment, ".")
	return names[name] || names[versionSuffix.ReplaceAllString(name, "")]
}

// segmentsBelowDrive returns the segments after a drive, which is C:\ on Windows,
// /mnt/<name> on Linux and in WSL, or /Volumes/<name> on macOS. It returns nil if
// path is not on one.
func segmentsBelowDrive(segments []string) []string {
	if strings.HasSuffix(segments[0], ":") {
		return segments[1:]
	}
	if len(segments) > 1 && (segments[0] == "mnt" || segments[0] == "volumes") {
		return segments[2:]
	}
	return nil
}

// segmentsBelowHome returns the segments after a home directory, or nil if
// path is not inside one. Besides the current user's home it recognizes the
// usual locations, since a scan can cover other users.
func segmentsBelowHome(path string, segments []string) []string {
	for _, prefix := range currentHomes() {
		if strings.HasPrefix(path, prefix) {
			return strings.Split(strings.TrimPrefix(path, prefix), "/")
		}
	}

	if segments[0] == "root" {
		return segments[1:]
	}
	if parent := homesParent(segments); parent >= 0 && len(segments) > parent+2 {
		return segments[parent+2:]
	}
	return nil
}

// containsHome reports whether path is a home directory or contains one, in the
// same locations as segmentsBelowHome.
func containsHome(path string, segments []string) bool {
	for _, prefix := range currentHomes() {
		if strings.HasPrefix(prefix, path+"/") {
			return true
		}
	}
	if len(segments) == 1 && segments[0] == "root" {
		return true
	}
	parent := homesParent(segments)
	return parent >= 0 && len(segments) <= parent+2
}

// currentHomes returns the current user's home directory, normalized and ending
// with a slash, along with its real location if that differs.
func currentHomes() []string {
	dir, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	homes := []string{dir}
	if resolved, err := filepath.EvalSymlinks(dir); err == nil && resolved != dir {
		homes = append(homes, resolved) // A scan can start from the real path
	}
	var prefixes []string
	for _, home := range homes {
		if prefix := strings.TrimSuffix(normalizePath(home), "/") + "/"; prefix != "/" {
			prefixes = append(prefixes, prefix)
		}
	}
	return prefixes
}

// homesParent returns the index of the segment that usually holds every user's
// home directory, or -1 if path does not go through one.
func homesParent(segments []string) int {
	parent := 0 // /home/<user>, /Users/<user>
	if strings.HasSuffix(segments[0], ":") {
		parent = 1 // C:\Users\<user>
	} else if segments[0] == "mnt" {
		parent = 2 // /mnt/c/Users/<user> in WSL
	}
	if len(segments) > parent && (segments[parent] == "home" || segments[parent] == "users") {
		return parent
	}
	return -1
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
