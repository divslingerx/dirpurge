package scanner

import (
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/divslingerx/dirpurge/internal/config"
)

func TestScan_FindsTargets(t *testing.T) {
	root := t.TempDir()
	for _, dir := range []string{
		"a/node_modules/pkg/node_modules", // The nested one is part of the outer one
		"a/src",
		"b/vendor",
		"c/.cache",
		"production/vendor",
		".hidden/vendor",
	} {
		CreateTestDir(t, filepath.Join(root, dir))
	}

	tests := []struct {
		name   string
		config config.Config
		want   []string
	}{
		{"nested target", config.Config{TargetFolders: []string{"node_modules"}}, []string{"a/node_modules"}},
		{"several targets", config.Config{TargetFolders: []string{"node_modules", ".cache"}}, []string{"a/node_modules", "c/.cache"}},
		{"no match", config.Config{TargetFolders: []string{"target"}}, nil},
		{"excluded", config.Config{TargetFolders: []string{"vendor"}, Exclude: []string{"production"}}, []string{".hidden/vendor", "b/vendor"}},
		{"hidden excluded", config.Config{TargetFolders: []string{"vendor", ".cache"}, ExcludeHidden: true}, []string{"b/vendor", "c/.cache", "production/vendor"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.config.Directory, tt.config.Workers = root, 2
			var got []string
			for _, result := range CollectResults(t, New(&tt.config).Start(), 5*time.Second) {
				rel, err := filepath.Rel(root, result.Path)
				if err != nil {
					t.Fatal(err)
				}
				got = append(got, filepath.ToSlash(rel))
			}
			slices.Sort(got)
			if !slices.Equal(got, tt.want) {
				t.Errorf("found %v, want %v", got, tt.want)
			}
		})
	}
}

func TestScan_ReportsProjectAndSize(t *testing.T) {
	root := t.TempDir()
	modules := filepath.Join(root, "node_modules")
	CreateTestDir(t, filepath.Join(modules, "pkg"))
	CreateTestFile(t, root, "package.json", `{"name": "test-project", "version": "1.2.3"}`)
	CreateTestFile(t, modules, "a", "12345")
	CreateTestFile(t, filepath.Join(modules, "pkg"), "b", "123")

	s := New(&config.Config{Directory: root, TargetFolders: []string{"node_modules"}, Workers: 1})
	results := CollectResults(t, s.Start(), 5*time.Second)
	if len(results) != 1 {
		t.Fatalf("got %d results, want 1", len(results))
	}
	if got := results[0]; got.ProjectName != "test-project" || got.Version != "1.2.3" || got.Size != 8 {
		t.Errorf("got %q version %q with size %d, want test-project version 1.2.3 with size 8", got.ProjectName, got.Version, got.Size)
	}
}

func TestScan_TargetContainingGitRepositoryIsRisky(t *testing.T) {
	root := t.TempDir()
	CreateTestDir(t, filepath.Join(root, "repo/vendor/lib/.git"))
	CreateTestDir(t, filepath.Join(root, "worktree/vendor/lib"))
	CreateTestFile(t, filepath.Join(root, "worktree/vendor/lib"), ".git", "gitdir: elsewhere") // As in a worktree or submodule
	CreateTestDir(t, filepath.Join(root, "plain/vendor/lib/.github"))
	CreateTestDir(t, filepath.Join(root, "plain/.git")) // Beside the target, not in it

	s := New(&config.Config{Directory: root, TargetFolders: []string{"vendor"}, Workers: 2})
	results := CollectResults(t, s.Start(), 5*time.Second)
	if len(results) != 3 {
		t.Fatalf("got %d results, want 3", len(results))
	}
	for _, result := range results {
		want := ""
		if result.ParentName != "plain" {
			want = "contains a Git repository"
		}
		// Only this reason counts, since the temp folder itself could be risky
		if got := result.RiskReason; (got == "contains a Git repository") != (want != "") {
			t.Errorf("%s: got reason %q, want %q", result.ParentName, got, want)
		}
	}
}

// Looking up the current directory for every folder made scans very slow, so
// the start path must be resolved only once.
func TestScan_ResolvesStartPathOnce(t *testing.T) {
	root := filepath.Join(t.TempDir(), "work")
	app := filepath.Join(root, "app")
	CreateTestDir(t, filepath.Join(app, "vendor"))

	t.Chdir(root)
	s := New(&config.Config{
		Directory:     ".",
		TargetFolders: []string{"vendor"},
		Exclude:       []string{"work"}, // Ignored, since it is in the start path
		Workers:       1,
	})
	t.Chdir(t.TempDir())
	s.processDirectory(app)
	s.sizeWg.Wait()

	if found := s.Found(); found != 1 {
		t.Errorf("found %d folders, want 1: the start path was looked up again", found)
	}
}
