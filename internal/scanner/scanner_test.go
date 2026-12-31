package scanner

import (
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/divslingerx/dirpurge/internal/config"
)

func TestAnalyzeRisk(t *testing.T) {
	cfg := config.NewConfig()
	s := New(Options{
		Config:  cfg,
		Workers: 1,
	})

	tests := []struct {
		name       string
		path       string
		wantRisky  bool
		wantReason string
	}{
		{
			name:       "normal project path",
			path:       "/home/user/projects/myapp/node_modules",
			wantRisky:  false,
			wantReason: "",
		},
		{
			name:       "system applications directory",
			path:       "/Applications/VSCode.app/node_modules",
			wantRisky:  true,
			wantReason: "System application directory",
		},
		{
			name:       "program files windows",
			path:       "C:\\Program Files\\NodeJS\\node_modules",
			wantRisky:  true,
			wantReason: "System application directory",
		},
		{
			name:       "appdata directory",
			path:       "C:\\Users\\user\\AppData\\Local\\npm\\node_modules",
			wantRisky:  true,
			wantReason: "Application data directory",
		},
		{
			name:       "system library",
			path:       "/Library/Application Support/node_modules",
			wantRisky:  true,
			wantReason: "System library directory",
		},
		{
			name:       "usr local",
			path:       "/usr/local/lib/node_modules",
			wantRisky:  true,
			wantReason: "System directory",
		},
		{
			name:       "opt directory",
			path:       "/opt/node/node_modules",
			wantRisky:  true,
			wantReason: "System directory",
		},
		{
			name:       "vscode application",
			path:       "/home/user/.vscode/extensions/node_modules",
			wantRisky:  true,
			wantReason: "Application directory",
		},
		{
			name:       "discord app",
			path:       "/home/user/.config/discord/node_modules",
			wantRisky:  true,
			wantReason: "Configuration directory", // .config matched first
		},
		{
			name:       "docker application",
			path:       "/home/user/docker/volumes/node_modules",
			wantRisky:  true,
			wantReason: "Application directory",
		},
		{
			name:       "hidden directory",
			path:       "/home/user/.hidden/node_modules",
			wantRisky:  true,
			wantReason: "Hidden directory",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotRisky, gotReason := s.analyzeRisk(tt.path)
			if gotRisky != tt.wantRisky {
				t.Errorf("analyzeRisk(%q) risky = %v, want %v", tt.path, gotRisky, tt.wantRisky)
			}
			if tt.wantRisky && gotReason != tt.wantReason {
				t.Errorf("analyzeRisk(%q) reason = %q, want %q", tt.path, gotReason, tt.wantReason)
			}
		})
	}
}

func TestPackageJSONParsing(t *testing.T) {
	tempDir := t.TempDir()

	// Create a project with package.json
	projectDir := filepath.Join(tempDir, "project1")
	CreateTestDir(t, projectDir)

	packageJSON := `{
  "name": "test-project",
  "version": "1.2.3"
}`
	CreateTestFile(t, projectDir, "package.json", packageJSON)

	// Create node_modules
	nodeModulesPath := filepath.Join(projectDir, "node_modules")
	CreateTestDir(t, nodeModulesPath)

	// Create scanner
	cfg := &config.Config{
		Directory:     tempDir,
		TargetFolders: []string{"node_modules"},
		Workers:       1,
	}

	s := New(Options{
		Config:  cfg,
		Workers: 1,
	})

	results := s.Start()

	// Collect results with timeout
	collected := CollectResults(t, results, 5*time.Second)

	if len(collected) != 1 {
		t.Fatalf("Expected 1 result, got %d", len(collected))
	}

	result := collected[0]
	if result.ProjectName != "test-project" {
		t.Errorf("ProjectName = %q, want %q", result.ProjectName, "test-project")
	}
	if result.Version != "1.2.3" {
		t.Errorf("Version = %q, want %q", result.Version, "1.2.3")
	}
}

func TestTargetDetection(t *testing.T) {
	tempDir := t.TempDir()

	// Create directory structure
	tree := TestFileTree{
		"project1": TestFileTree{
			"node_modules": TestFileTree{
				"package": TestFileTree{
					"index.js": "content",
				},
			},
			"src": TestFileTree{
				"index.js": "code",
			},
		},
		"project2": TestFileTree{
			"vendor": TestFileTree{
				"lib": TestFileTree{},
			},
		},
		"project3": TestFileTree{
			".cache": TestFileTree{
				"data": "cache",
			},
		},
	}

	CreateTestFileTree(t, tempDir, tree)

	tests := []struct {
		name          string
		targets       []string
		expectedCount int
		expectedPaths []string
	}{
		{
			name:          "find node_modules",
			targets:       []string{"node_modules"},
			expectedCount: 1,
			expectedPaths: []string{filepath.Join(tempDir, "project1", "node_modules")},
		},
		{
			name:          "find vendor",
			targets:       []string{"vendor"},
			expectedCount: 1,
			expectedPaths: []string{filepath.Join(tempDir, "project2", "vendor")},
		},
		{
			name:          "find cache",
			targets:       []string{".cache"},
			expectedCount: 1,
			expectedPaths: []string{filepath.Join(tempDir, "project3", ".cache")},
		},
		{
			name:          "find multiple targets",
			targets:       []string{"node_modules", "vendor", ".cache"},
			expectedCount: 3,
			expectedPaths: []string{
				filepath.Join(tempDir, "project1", "node_modules"),
				filepath.Join(tempDir, "project2", "vendor"),
				filepath.Join(tempDir, "project3", ".cache"),
			},
		},
		{
			name:          "find non-existent target",
			targets:       []string{"target"},
			expectedCount: 0,
			expectedPaths: []string{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := &config.Config{
				Directory:     tempDir,
				TargetFolders: tt.targets,
				Workers:       2,
			}

			s := New(Options{
				Config:  cfg,
				Workers: 2,
			})

			results := s.Start()
			collected := CollectResults(t, results, 5*time.Second)

			if len(collected) != tt.expectedCount {
				t.Errorf("Expected %d results, got %d", tt.expectedCount, len(collected))
			}

			// Verify all expected paths are found
			for _, expectedPath := range tt.expectedPaths {
				found := FindResult(collected, expectedPath)
				if found == nil {
					t.Errorf("Expected to find path %q, but it was not in results", expectedPath)
				}
			}
		})
	}
}

func TestExclusionFiltering(t *testing.T) {
	tempDir := t.TempDir()

	// Create directory structure
	tree := TestFileTree{
		"production": TestFileTree{
			"node_modules": TestFileTree{},
		},
		"development": TestFileTree{
			"node_modules": TestFileTree{},
		},
		"test": TestFileTree{
			"node_modules": TestFileTree{},
		},
	}

	CreateTestFileTree(t, tempDir, tree)

	cfg := &config.Config{
		Directory:     tempDir,
		TargetFolders: []string{"node_modules"},
		Exclude:       []string{"production"},
		Workers:       2,
	}

	s := New(Options{
		Config:  cfg,
		Workers: 2,
	})

	results := s.Start()
	collected := CollectResults(t, results, 5*time.Second)

	// Should find 2 node_modules (development and test), but not production
	if len(collected) != 2 {
		t.Errorf("Expected 2 results (excluded production), got %d", len(collected))
	}

	// Verify production is not in results
	for _, result := range collected {
		if filepath.Base(filepath.Dir(result.Path)) == "production" {
			t.Error("Found node_modules in excluded 'production' directory")
		}
	}
}

func TestHiddenDirectoryExclusion(t *testing.T) {
	tempDir := t.TempDir()

	// Create directory structure with hidden directories
	tree := TestFileTree{
		"visible": TestFileTree{
			"node_modules": TestFileTree{},
		},
		".hidden": TestFileTree{
			"node_modules": TestFileTree{},
		},
	}

	CreateTestFileTree(t, tempDir, tree)

	cfg := &config.Config{
		Directory:     tempDir,
		TargetFolders: []string{"node_modules"},
		ExcludeHidden: true,
		Workers:       2,
	}

	s := New(Options{
		Config:  cfg,
		Workers: 2,
	})

	results := s.Start()
	collected := CollectResults(t, results, 5*time.Second)

	// Should only find node_modules in visible directory
	if len(collected) != 1 {
		t.Errorf("Expected 1 result (excluded hidden), got %d", len(collected))
	}

	if len(collected) > 0 {
		expectedPath := filepath.Join(tempDir, "visible", "node_modules")
		if collected[0].Path != expectedPath {
			t.Errorf("Expected path %q, got %q", expectedPath, collected[0].Path)
		}
	}
}

func TestStatistics(t *testing.T) {
	tempDir := t.TempDir()

	// Create multiple target directories
	tree := TestFileTree{
		"project1": TestFileTree{
			"node_modules": TestFileTree{},
		},
		"project2": TestFileTree{
			"node_modules": TestFileTree{},
		},
		"project3": TestFileTree{
			"node_modules": TestFileTree{},
		},
	}

	CreateTestFileTree(t, tempDir, tree)

	cfg := &config.Config{
		Directory:     tempDir,
		TargetFolders: []string{"node_modules"},
		Workers:       2,
	}

	s := New(Options{
		Config:  cfg,
		Workers: 2,
	})

	results := s.Start()
	collected := CollectResults(t, results, 5*time.Second)

	// Get statistics
	dirsScanned, modulesFound, totalSize, duration := s.GetStats()

	if modulesFound != 3 {
		t.Errorf("Expected 3 modules found, got %d", modulesFound)
	}

	if dirsScanned == 0 {
		t.Error("Expected directories to be scanned, got 0")
	}

	if duration == 0 {
		t.Error("Expected non-zero duration")
	}

	// totalSize might be 0 for empty directories, so just check it's not negative
	if totalSize < 0 {
		t.Errorf("Expected non-negative total size, got %d", totalSize)
	}

	if len(collected) != int(modulesFound) {
		t.Errorf("Collected %d results but stats show %d modules found", len(collected), modulesFound)
	}
}

func TestStop(t *testing.T) {
	tempDir := t.TempDir()

	// Create a large directory structure
	for i := 0; i < 100; i++ {
		projectDir := filepath.Join(tempDir, "project"+string(rune('A'+i%26))+string(rune('0'+i/26)))
		CreateTestDir(t, projectDir)
		CreateTestDir(t, filepath.Join(projectDir, "node_modules"))
	}

	cfg := &config.Config{
		Directory:     tempDir,
		TargetFolders: []string{"node_modules"},
		Workers:       2,
	}

	s := New(Options{
		Config:  cfg,
		Workers: 2,
	})

	results := s.Start()

	// Let it scan for a moment
	time.Sleep(10 * time.Millisecond)

	// Stop the scanner
	s.Stop()

	// Drain results
	count := 0
	timeout := time.After(5 * time.Second)
	done := make(chan int)

	go func() {
		localCount := 0
		for range results {
			localCount++
		}
		done <- localCount
	}()

	select {
	case count = <-done:
		// Scanner stopped and closed channel
		t.Logf("Found %d modules before stopping", count)
	case <-timeout:
		t.Fatal("Scanner did not close results channel after Stop")
	}
}

func TestNestedTargets(t *testing.T) {
	tempDir := t.TempDir()

	// Create nested structure - scanner should not descend into target folders
	tree := TestFileTree{
		"project": TestFileTree{
			"node_modules": TestFileTree{
				"package1": TestFileTree{
					"node_modules": TestFileTree{
						// This nested node_modules should NOT be found
					},
				},
			},
		},
	}

	CreateTestFileTree(t, tempDir, tree)

	cfg := &config.Config{
		Directory:     tempDir,
		TargetFolders: []string{"node_modules"},
		Workers:       1,
	}

	s := New(Options{
		Config:  cfg,
		Workers: 1,
	})

	results := s.Start()
	collected := CollectResults(t, results, 5*time.Second)

	// Should only find the top-level node_modules, not the nested one
	if len(collected) != 1 {
		t.Errorf("Expected 1 result (top-level only), got %d", len(collected))
	}

	if len(collected) > 0 {
		expectedPath := filepath.Join(tempDir, "project", "node_modules")
		if collected[0].Path != expectedPath {
			t.Errorf("Expected path %q, got %q", expectedPath, collected[0].Path)
		}
	}
}

func TestDryRunMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Skipping dry-run test on Windows (path separators)")
	}

	tempDir := t.TempDir()

	tree := TestFileTree{
		"project": TestFileTree{
			"node_modules": TestFileTree{
				"file.txt": "12345",
			},
		},
	}

	CreateTestFileTree(t, tempDir, tree)

	cfg := &config.Config{
		Directory:     tempDir,
		TargetFolders: []string{"node_modules"},
		Workers:       1,
		DryRun:        true,
	}

	s := New(Options{
		Config:  cfg,
		Workers: 1,
	})

	results := s.Start()
	collected := CollectResults(t, results, 5*time.Second)

	if len(collected) != 1 {
		t.Fatalf("Expected 1 result, got %d", len(collected))
	}

	// Dry-run previews must report the real size
	if collected[0].Size != 5 {
		t.Errorf("Expected real size 5 in dry-run mode, got %d", collected[0].Size)
	}
}

func TestScanComplete(t *testing.T) {
	// This test verifies that scanner works correctly with nil logger (JSON mode)
	tempDir := t.TempDir()

	tree := TestFileTree{
		"project": TestFileTree{
			"node_modules": TestFileTree{
				"file.txt": "test content",
			},
		},
	}

	CreateTestFileTree(t, tempDir, tree)

	cfg := &config.Config{
		Directory:     tempDir,
		TargetFolders: []string{"node_modules"},
		Workers:       1,    // Use single worker for deterministic behavior
		JSON:          true, // Use JSON mode - logger will be nil
	}

	s := New(Options{
		Config:  cfg,
		Workers: 1,
	})

	// Start scanning - this will use nil logger
	results := s.Start()

	// Collect all results
	collected := CollectResults(t, results, 3*time.Second)

	// Verify we found the expected directory
	if len(collected) != 1 {
		t.Fatalf("Expected 1 result with nil logger, got %d", len(collected))
	}

	expectedPath := filepath.Join(tempDir, "project", "node_modules")
	if collected[0].Path != expectedPath {
		t.Errorf("Expected path %q, got %q", expectedPath, collected[0].Path)
	}

	t.Log("Scanner completed successfully with nil logger (JSON mode)")
}

// Looking up the current directory for every folder made scans very slow, so
// the start path must be resolved only once.
func TestScan_ResolvesStartPathOnce(t *testing.T) {
	root := filepath.Join(t.TempDir(), "work")
	app := filepath.Join(root, "app")
	CreateTestDir(t, filepath.Join(app, "vendor"))

	t.Chdir(root)
	s := New(Options{Workers: 1, Config: &config.Config{
		Directory:     ".",
		TargetFolders: []string{"vendor"},
		Exclude:       []string{"work"}, // Ignored, since it is in the start path
	}})
	t.Chdir(t.TempDir())
	s.processDirectory(app)
	s.sizeWg.Wait()

	if _, found, _, _ := s.GetStats(); found != 1 {
		t.Errorf("found %d folders, want 1: the start path was looked up again", found)
	}
}
