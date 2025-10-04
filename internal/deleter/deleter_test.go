package deleter

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDelete_DryRun(t *testing.T) {
	tempDir := t.TempDir()

	// Create a test directory
	testDir := filepath.Join(tempDir, "test_folder")
	if err := os.MkdirAll(testDir, 0755); err != nil {
		t.Fatalf("Failed to create test directory: %v", err)
	}

	// Create a file inside
	testFile := filepath.Join(testDir, "test.txt")
	if err := os.WriteFile(testFile, []byte("test content"), 0644); err != nil {
		t.Fatalf("Failed to create test file: %v", err)
	}

	// Create deleter in dry-run mode
	d := New(true)

	// Delete should not actually delete
	err := d.Delete(testDir)
	if err != nil {
		t.Errorf("Delete() in dry-run mode returned error: %v", err)
	}

	// Verify directory still exists
	if _, err := os.Stat(testDir); os.IsNotExist(err) {
		t.Error("Directory was deleted in dry-run mode")
	}

	// Verify file still exists
	if _, err := os.Stat(testFile); os.IsNotExist(err) {
		t.Error("File was deleted in dry-run mode")
	}
}

func TestDelete_ActualDeletion(t *testing.T) {
	tempDir := t.TempDir()

	// Create a test directory structure
	testDir := filepath.Join(tempDir, "to_delete")
	subDir := filepath.Join(testDir, "subdir")
	if err := os.MkdirAll(subDir, 0755); err != nil {
		t.Fatalf("Failed to create test directory: %v", err)
	}

	// Create files
	file1 := filepath.Join(testDir, "file1.txt")
	file2 := filepath.Join(subDir, "file2.txt")
	if err := os.WriteFile(file1, []byte("content1"), 0644); err != nil {
		t.Fatalf("Failed to create test file: %v", err)
	}
	if err := os.WriteFile(file2, []byte("content2"), 0644); err != nil {
		t.Fatalf("Failed to create test file: %v", err)
	}

	// Create deleter (not dry-run)
	d := New(false)

	// Delete
	err := d.Delete(testDir)
	if err != nil {
		t.Errorf("Delete() returned error: %v", err)
	}

	// Verify directory was deleted
	if _, err := os.Stat(testDir); !os.IsNotExist(err) {
		t.Error("Directory still exists after deletion")
	}
}

func TestDelete_EmptyDirectory(t *testing.T) {
	tempDir := t.TempDir()

	// Create an empty directory
	testDir := filepath.Join(tempDir, "empty")
	if err := os.Mkdir(testDir, 0755); err != nil {
		t.Fatalf("Failed to create test directory: %v", err)
	}

	d := New(false)

	// Delete empty directory
	err := d.Delete(testDir)
	if err != nil {
		t.Errorf("Delete() returned error for empty directory: %v", err)
	}

	// Verify it's gone
	if _, err := os.Stat(testDir); !os.IsNotExist(err) {
		t.Error("Empty directory still exists after deletion")
	}
}

func TestDelete_NestedStructure(t *testing.T) {
	tempDir := t.TempDir()

	// Create nested structure
	testDir := filepath.Join(tempDir, "nested")
	deep := filepath.Join(testDir, "a", "b", "c", "d", "e")
	if err := os.MkdirAll(deep, 0755); err != nil {
		t.Fatalf("Failed to create nested directory: %v", err)
	}

	// Add files at various levels
	for _, dir := range []string{testDir, filepath.Join(testDir, "a"), filepath.Join(testDir, "a", "b"), deep} {
		file := filepath.Join(dir, "file.txt")
		if err := os.WriteFile(file, []byte("content"), 0644); err != nil {
			t.Fatalf("Failed to create file: %v", err)
		}
	}

	d := New(false)

	// Delete nested structure
	err := d.Delete(testDir)
	if err != nil {
		t.Errorf("Delete() returned error for nested structure: %v", err)
	}

	// Verify root is gone
	if _, err := os.Stat(testDir); !os.IsNotExist(err) {
		t.Error("Nested directory still exists after deletion")
	}
}

func TestDelete_NonExistentPath(t *testing.T) {
	tempDir := t.TempDir()

	nonExistent := filepath.Join(tempDir, "does_not_exist")

	d := New(false)

	// Deleting non-existent path should not error (already gone)
	err := d.Delete(nonExistent)
	// This might return an error or succeed depending on implementation
	// Either is acceptable for a non-existent path
	t.Logf("Delete() on non-existent path returned: %v", err)
}

func TestDelete_File(t *testing.T) {
	tempDir := t.TempDir()

	// Create a single file (not a directory)
	testFile := filepath.Join(tempDir, "file.txt")
	if err := os.WriteFile(testFile, []byte("content"), 0644); err != nil {
		t.Fatalf("Failed to create test file: %v", err)
	}

	d := New(false)

	// Delete the file
	err := d.Delete(testFile)
	if err != nil {
		t.Errorf("Delete() returned error for file: %v", err)
	}

	// Verify file is gone
	if _, err := os.Stat(testFile); !os.IsNotExist(err) {
		t.Error("File still exists after deletion")
	}
}

func TestDelete_ReadOnlyFile(t *testing.T) {
	tempDir := t.TempDir()

	testDir := filepath.Join(tempDir, "readonly_test")
	if err := os.Mkdir(testDir, 0755); err != nil {
		t.Fatalf("Failed to create test directory: %v", err)
	}

	// Create a read-only file
	roFile := filepath.Join(testDir, "readonly.txt")
	if err := os.WriteFile(roFile, []byte("readonly"), 0444); err != nil {
		t.Fatalf("Failed to create readonly file: %v", err)
	}

	d := New(false)

	// Delete should still work (removing parent directory)
	err := d.Delete(testDir)
	if err != nil {
		t.Errorf("Delete() returned error for directory with readonly file: %v", err)
	}

	// Verify deletion
	if _, err := os.Stat(testDir); !os.IsNotExist(err) {
		t.Error("Directory with readonly file still exists after deletion")
	}
}

func TestDelete_MultipleFiles(t *testing.T) {
	tempDir := t.TempDir()

	testDir := filepath.Join(tempDir, "many_files")
	if err := os.Mkdir(testDir, 0755); err != nil {
		t.Fatalf("Failed to create test directory: %v", err)
	}

	// Create many files
	for i := 0; i < 100; i++ {
		filename := filepath.Join(testDir, "file"+string(rune('0'+(i%10)))+".txt")
		if err := os.WriteFile(filename, []byte("content"), 0644); err != nil {
			t.Fatalf("Failed to create file %d: %v", i, err)
		}
	}

	d := New(false)

	// Delete directory with many files
	err := d.Delete(testDir)
	if err != nil {
		t.Errorf("Delete() returned error for directory with many files: %v", err)
	}

	// Verify deletion
	if _, err := os.Stat(testDir); !os.IsNotExist(err) {
		t.Error("Directory with many files still exists after deletion")
	}
}

func TestNew(t *testing.T) {
	// Test creating deleter in different modes
	d1 := New(true)
	if !d1.dryRun {
		t.Error("New(true) should create dry-run deleter")
	}

	d2 := New(false)
	if d2.dryRun {
		t.Error("New(false) should create non-dry-run deleter")
	}
}

func TestDelete_SymlinkDirectory(t *testing.T) {
	tempDir := t.TempDir()

	// Create actual directory
	actualDir := filepath.Join(tempDir, "actual")
	if err := os.Mkdir(actualDir, 0755); err != nil {
		t.Fatalf("Failed to create actual directory: %v", err)
	}

	// Create file in actual directory
	actualFile := filepath.Join(actualDir, "file.txt")
	if err := os.WriteFile(actualFile, []byte("content"), 0644); err != nil {
		t.Fatalf("Failed to create file: %v", err)
	}

	// Create symlink to directory
	symlinkDir := filepath.Join(tempDir, "link")
	if err := os.Symlink(actualDir, symlinkDir); err != nil {
		t.Skipf("Failed to create symlink (may not be supported): %v", err)
	}

	d := New(false)

	// Delete the symlink
	err := d.Delete(symlinkDir)
	if err != nil {
		t.Errorf("Delete() returned error for symlink: %v", err)
	}

	// Verify symlink is gone
	if _, err := os.Lstat(symlinkDir); !os.IsNotExist(err) {
		t.Error("Symlink still exists after deletion")
	}

	// Verify actual directory and its contents still exist
	if _, err := os.Stat(actualDir); os.IsNotExist(err) {
		t.Error("Actual directory was deleted when symlink was deleted")
	}
	if _, err := os.Stat(actualFile); os.IsNotExist(err) {
		t.Error("File in actual directory was deleted when symlink was deleted")
	}
}
