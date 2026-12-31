package scanner

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/divslingerx/dirpurge/internal/config"
)

func TestAnalyzeRisk_MatchesWholePathSegments(t *testing.T) {
	t.Setenv("HOME", "/data/me")
	t.Setenv("USERPROFILE", "/data/me")
	s := New(config.NewConfig())

	safe := []string{
		// App names inside longer words
		"/home/u/knowledge/node_modules",
		"/home/u/original/node_modules",
		"/home/u/community/node_modules",
		"/home/u/my-chrome-extension/node_modules",
		// App names that are common for folders in a project
		"/home/u/projects/app/android/app/build",
		"/home/u/projects/docker/node_modules",
		`C:\Users\u\projects\discord\node_modules`,
		"/mnt/c/projects/unity/build",
		"/mnt/data/projects/godot/build",
		// System directory names inside a project
		"/home/u/projects/applications/web/node_modules",
		"/home/u/projects/library/node_modules",
		"/home/u/projects/opt/node_modules",
		"/home/u/projects/snap/node_modules",
		// Regenerable caches in a project
		"/home/u/projects/web/.cache",
		"/home/u/projects/web/.next",
		`C:\Users\u\projects\web\.turbo`,
		// Places that often hold deployed projects
		"/var/www/site/vendor",
		"/srv/app/node_modules",
		// Windows system names inside a project
		`C:\Users\u\projects\windows\node_modules`,
		"/home/u/projects/usr/lib/node_modules",
		"/home/u/projects/web/bin",
		"/home/u/projects/web/lib",
		"/var/www",
		"/library-app/vendor",
		// Folders on or beside a WSL drive
		"/mnt/c/projects",
		"/mnt/data/projects/node_modules",
		"/home/u/projects/mnt",
		// Names that only look like a home directory
		"/data/me2",
		"/srv/home/vendor",
		"/home/u/projects/home",
		"/home/u/projects/users",
	}
	for _, path := range safe {
		if risky, reason := s.analyzeRisk(path); risky {
			t.Errorf("%s: flagged as %q, want safe", path, reason)
		}
	}

	risky := map[string]string{
		// Application folders, including versioned and multi-word names
		"/home/u/pycharm-2024.1/node_modules":       "Application directory",
		"/home/u/google-chrome/node_modules":        "Application directory",
		`D:\Games\Steam\node_modules`:               "Application directory",
		`D:\SteamLibrary\node_modules`:              "Application directory",
		`D:\Apps\Microsoft VS Code\node_modules`:    "Application directory",
		`D:\Apps\Android Studio\node_modules`:       "Application directory",
		"/home/u/.vscode-server/bin/node_modules":   "Application directory",
		"/mnt/c/Program Files (x86)/x/node_modules": "System application directory",
		"/mnt/c/Users/u/AppData/npm/node_modules":   "Application data directory",
		"/home/u/docker/volumes/node_modules":       "Application directory",
		// Ambiguous names count at the top of a home directory or drive
		"/home/u/android/sdk/build":              "Application directory",
		"/mnt/c/Users/u/Unity-2022.3/x/build":    "Application directory",
		`D:\Unity\Hub\node_modules`:              "Application directory",
		"/mnt/d/Discord/node_modules":            "Application directory",
		"/mnt/data/docker/volumes/x/vendor":      "Application directory",
		"/Volumes/Ext/Docker/vendor":             "Application directory",
		"/docker/volumes/x/vendor":               "Application directory",
		"/home/u/projects/android-studio/vendor": "Application directory",
		// System directories, at the root or in a home directory
		"/usr/lib/node_modules":            "System directory",
		"/usr/share/nodejs/x/node_modules": "System directory",
		"/lib/x/vendor":                    "System directory",
		"/etc/x/vendor":                    "System directory",
		"/var/lib/app/node_modules":        "System directory",
		"/private/etc/x/vendor":            "System directory",
		"/System/Library/x/vendor":         "System directory",
		`C:\Windows\System32\vendor`:       "System directory",
		`C:\ProgramData\x\node_modules`:    "System directory",
		"/mnt/c/Windows/x/vendor":          "System directory",
		"/mnt/d/ProgramData/x/vendor":      "System directory",
		"/opt/vendor":                      "System directory",
		// System directories that are the target themselves
		"/bin":                               "System directory",
		"/lib":                               "System directory",
		"/etc":                               "System directory",
		"/opt":                               "System directory",
		"/usr":                               "System directory",
		"/boot":                              "System directory",
		"/var/lib":                           "System directory",
		"/snap":                              "Snap package directory",
		"/Applications/X.app/vendor":         "System application directory",
		"/Library":                           "System library directory",
		"/Volumes/Ext/Library":               "System library directory",
		"/snap/tool/node_modules":            "Snap package directory",
		"/home/u/snap/tool/node_modules":     "Snap package directory",
		"/Users/u/Library/tool/node_modules": "System library directory",
		"/data/me/Library/tool/node_modules": "System library directory",
		"/Users/u/Applications/X.app/node_modules": "System application directory",
		"/Volumes/Ext/Applications/X/node_modules": "System application directory",
		"/home/u/.local/share/tool/node_modules":   "Local application data",
		// Hidden targets that are not project caches
		"/home/u/projects/web/.git":    "Hidden directory",
		"/home/u/projects/web/.config": "Configuration directory",
		"/home/u/.hidden/node_modules": "Hidden directory",
		"/home/u/.tool/web/.cache":     "Hidden directory",
		"/home/u/.cache":               "Hidden directory",
		"/Users/u/.cache":              "Hidden directory",
		"/root/.cache":                 "Hidden directory",
		"/data/me/.cache":              "Hidden directory",
		`C:\Users\u\.cache`:            "Hidden directory",
		"/mnt/c/Users/u/.cache":        "Hidden directory",
		// Home directories themselves, and folders that contain them
		"/home":          "Contains a home directory",
		"/home/u":        "Contains a home directory",
		"/root":          "Contains a home directory",
		"/Users":         "Contains a home directory",
		"/Users/u":       "Contains a home directory",
		`C:\Users`:       "Contains a home directory",
		`C:\Users\u`:     "Contains a home directory",
		"/mnt/c/Users":   "Contains a home directory",
		"/mnt/c/Users/u": "Contains a home directory",
		"/data":          "Contains a home directory",
		"/data/me":       "Contains a home directory",
		// Whole mounted drives, and the folder that holds them
		"/mnt/data": "Contains a whole drive",
		"/mnt":      "Contains a whole drive",
		"/mnt/c":    "Contains a whole drive",
		"/mnt/D":    "Contains a whole drive",
		// Folders that contain a system directory
		"/var":     "System directory",
		"/private": "System directory",
	}
	for path, want := range risky {
		if got, reason := s.analyzeRisk(path); !got || reason != want {
			t.Errorf("%s: got (%v, %q), want (true, %q)", path, got, reason, want)
		}
	}
}

func TestAnalyzeRiskResolved_UnresolvablePathIsRisky(t *testing.T) {
	s := New(config.NewConfig())
	missing := filepath.Join(t.TempDir(), "missing", "vendor")
	if risky, _ := s.analyzeRiskResolved(missing); !risky {
		t.Error("a path whose real location is unknown is reported as safe")
	}
}

func TestAnalyzeRisk_RecognizesHomeBehindSymlink(t *testing.T) {
	home, link := t.TempDir(), filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(home, link); err != nil {
		t.Skipf("cannot create symlinks: %v", err)
	}
	t.Setenv("HOME", link)
	t.Setenv("USERPROFILE", link)
	home, err := filepath.EvalSymlinks(home) // The temp folder can be a symlink too
	if err != nil {
		t.Fatal(err)
	}
	s := New(config.NewConfig())
	if risky, _ := s.analyzeRisk(filepath.Join(home, ".cache")); !risky {
		t.Error("the user's shared cache is reported as safe")
	}
}
