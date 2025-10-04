package scanner

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/divslingerx/dirpurge/internal/config"
)

// NodeModule represents a found node_modules directory
type NodeModule struct {
	Path         string    `json:"path"`
	Size         int64     `json:"size"`
	LastModified time.Time `json:"lastModified"`
	IsRisky      bool      `json:"isRisky"`
	RiskReason   string    `json:"riskReason,omitempty"`
	ParentName   string    `json:"parentName"`
	ProjectName  string    `json:"projectName,omitempty"`  // From package.json
	Version      string    `json:"version,omitempty"`      // From package.json
}

// Options configures the scanner behavior
type Options struct {
	Config         *config.Config
	Workers        int
	FollowSymlinks bool
}

// Scanner handles concurrent directory scanning
type Scanner struct {
	opts     Options
	results  chan *NodeModule
	workChan chan string
	wg       sync.WaitGroup
	sizeWg   sync.WaitGroup  // Separate WaitGroup for size calculations
	stopped  atomic.Bool
	errors   []error
	errorMu  sync.Mutex
	scanComplete chan bool  // Signal when directory scanning is done

	// Statistics
	dirsScanned   atomic.Uint64
	modulesFound  atomic.Uint64
	totalSize     atomic.Int64
	startTime     time.Time
}

// New creates a new scanner instance
func New(opts Options) *Scanner {
	s := &Scanner{
		opts:         opts,
		results:      make(chan *NodeModule, 100),
		workChan:     make(chan string, 1000),
		errors:       make([]error, 0),
		startTime:    time.Now(),
		scanComplete: make(chan bool, 1),
	}

	return s
}

// Start begins scanning all configured paths
func (s *Scanner) Start() <-chan *NodeModule {
	// Start directory scanning workers
	for i := 0; i < s.opts.Workers; i++ {
		s.wg.Add(1)
		go s.worker()
	}

	// Get all root paths based on configuration
	rootPaths := s.opts.Config.GetRootPaths()

	// Start scanning each root path concurrently
	for _, root := range rootPaths {
		s.wg.Add(1)
		go func(path string) {
			defer s.wg.Done()
			s.scanRoot(path)
		}(root)
	}

	// Signal when directory scanning is complete (not size calculation)
	go func() {
		s.wg.Wait()
		close(s.workChan)

		// Always send the complete signal (no default case)
		s.scanComplete <- true
		close(s.scanComplete)
	}()

	// Close results channel when ALL size calculations are done
	go func() {
		s.wg.Wait()
		s.sizeWg.Wait()  // Wait for size calculations too
		close(s.results)
	}()

	return s.results
}

// Stop halts the scanning process
func (s *Scanner) Stop() {
	s.stopped.Store(true)
}

// GetStats returns current scanning statistics
func (s *Scanner) GetStats() (dirsScanned, modulesFound uint64, totalSize int64, duration time.Duration) {
	return s.dirsScanned.Load(), 
		   s.modulesFound.Load(), 
		   s.totalSize.Load(),
		   time.Since(s.startTime)
}

// GetScanComplete returns a channel that signals when directory scanning is done
func (s *Scanner) GetScanComplete() <-chan bool {
	return s.scanComplete
}

// GetErrors returns any errors encountered during scanning
func (s *Scanner) GetErrors() []error {
	s.errorMu.Lock()
	defer s.errorMu.Unlock()
	return append([]error{}, s.errors...)
}

func (s *Scanner) addError(err error) {
	if s.opts.Config.HideErrors {
		return
	}
	s.errorMu.Lock()
	s.errors = append(s.errors, err)
	s.errorMu.Unlock()
}

func (s *Scanner) scanRoot(root string) {
	// Normalize path
	root = filepath.Clean(root)
	
	// Check if path exists and is readable
	info, err := os.Stat(root)
	if err != nil {
		s.addError(err)
		return
	}
	if !info.IsDir() {
		return
	}

	// Add to work queue
	select {
	case s.workChan <- root:
	default:
		// Queue full, process directly
		s.processDirectory(root)
	}
}

func (s *Scanner) worker() {
	defer s.wg.Done()

	for path := range s.workChan {
		if s.stopped.Load() {
			return
		}
		s.processDirectory(path)
	}
}

func (s *Scanner) processDirectory(dirPath string) {
	s.dirsScanned.Add(1)

	// Check if this path should be excluded
	if s.opts.Config.ShouldExclude(dirPath) {
		return
	}

	// Read directory entries
	entries, err := os.ReadDir(dirPath)
	if err != nil {
		s.addError(err)
		return
	}

	for _, entry := range entries {
		if s.stopped.Load() {
			return
		}

		name := entry.Name()
		fullPath := filepath.Join(dirPath, name)

		// Check if this is a target folder
		if s.opts.Config.IsTargetFolder(name) && entry.IsDir() {
			s.handleTargetFolder(fullPath, dirPath)
			continue // Don't descend into target folders
		}

		// Skip hidden directories if configured
		if s.opts.Config.ExcludeHidden && strings.HasPrefix(name, ".") {
			continue
		}

		// Check if path should be excluded
		if s.opts.Config.ShouldExclude(fullPath) {
			continue
		}

		// Skip symlinks unless configured to follow
		if entry.Type()&fs.ModeSymlink != 0 && !s.opts.FollowSymlinks {
			continue
		}

		// Add subdirectory to work queue
		if entry.IsDir() {
			select {
			case s.workChan <- fullPath:
				// Successfully queued
			default:
				// Queue is full, spawn goroutine
				s.wg.Add(1)
				go func(p string) {
					defer s.wg.Done()
					s.processDirectory(p)
				}(fullPath)
			}
		}
	}
}

func (s *Scanner) handleTargetFolder(path string, parentPath string) {
	s.modulesFound.Add(1)

	// Get parent directory name for display
	parentName := filepath.Base(parentPath)
	if parentName == "." || parentName == "/" || parentName == "\\" {
		parentName = filepath.Base(filepath.Dir(path))
	}

	nm := &NodeModule{
		Path:       path,
		ParentName: parentName,
	}

	// Try to read package.json for project name
	if filepath.Base(path) == "node_modules" {
		packageJSONPath := filepath.Join(parentPath, "package.json")
		if data, err := os.ReadFile(packageJSONPath); err == nil {
			var pkg struct {
				Name    string `json:"name"`
				Version string `json:"version"`
			}
			if err := json.Unmarshal(data, &pkg); err == nil {
				if pkg.Name != "" {
					nm.ProjectName = pkg.Name
					nm.Version = pkg.Version
				}
			}
		}
	}

	// Get last modified time
	if info, err := os.Stat(path); err == nil {
		nm.LastModified = info.ModTime()
	}

	// Analyze risk
	nm.IsRisky, nm.RiskReason = s.analyzeRisk(path)
	
	// Calculate size in background
	s.sizeWg.Add(1)
	go func() {
		defer s.sizeWg.Done()
		
		if s.opts.Config.DryRun {
			// In dry-run mode, use a fake size
			nm.Size = int64(1024 * 1024 * (10 + len(path)%100))
		} else {
			nm.Size = s.calculateSize(path)
		}
		
		s.totalSize.Add(nm.Size)
		
		// Send result
		select {
		case s.results <- nm:
		case <-time.After(5 * time.Second):
			// Timeout if channel is blocked
		}
	}()
}

func (s *Scanner) calculateSize(path string) int64 {
	var size int64

	// Use efficient WalkDir - much faster than recursive goroutines
	err := filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // Skip errors, continue walking
		}

		if s.stopped.Load() {
			return fs.SkipAll // Stop if scanner stopped
		}

		if !d.IsDir() {
			if info, err := d.Info(); err == nil {
				size += info.Size()
			}
		}

		return nil
	})

	// Silently ignore errors during size calculation
	_ = err

	return size
}

// Removed sizeWorker - using simpler goroutine-per-item with efficient calculateSize

func (s *Scanner) analyzeRisk(path string) (bool, string) {
	lowerPath := strings.ToLower(path)
	
	// System application directories
	systemPaths := []struct {
		pattern string
		reason  string
	}{
		{"/applications/", "System application directory"},
		{"\\program files", "System application directory"},
		{"\\appdata\\", "Application data directory"},
		{"/library/", "System library directory"},
		{"/usr/local/", "System directory"},
		{"/opt/", "System directory"},
		{"/.config/", "Configuration directory"},
		{"\\.config\\", "Configuration directory"},
		{"/snap/", "Snap package directory"},
		{"/.local/share/", "Local application data"},
		{"\\.local\\share\\", "Local application data"},
	}
	
	for _, sp := range systemPaths {
		if strings.Contains(lowerPath, sp.pattern) {
			return true, sp.reason
		}
	}
	
	// Check for common application directories
	appPatterns := []string{
		"vscode", "discord", "slack", "spotify", "chrome",
		"firefox", "edge", "brave", "opera", "vivaldi",
		"intellij", "webstorm", "pycharm", "goland", "rider",
		"datagrip", "android", "unity", "unreal", "godot",
		"steam", "epic", "origin", "battle.net", "uplay",
		"postman", "insomnia", "docker", "vagrant", "virtualbox",
	}
	
	for _, app := range appPatterns {
		if strings.Contains(lowerPath, app) {
			return true, "Application directory"
		}
	}
	
	// Hidden directories (except .config which is already checked)
	parts := strings.Split(filepath.ToSlash(path), "/")
	for _, part := range parts {
		if strings.HasPrefix(part, ".") && part != "." && part != ".." && !strings.Contains(part, ".config") {
			return true, "Hidden directory"
		}
	}
	
	return false, ""
}

// MarshalJSON implements custom JSON marshaling
func (nm *NodeModule) MarshalJSON() ([]byte, error) {
	type Alias NodeModule
	return json.Marshal(&struct {
		SizeHuman string `json:"sizeHuman"`
		*Alias
	}{
		SizeHuman: formatSize(nm.Size),
		Alias:     (*Alias)(nm),
	})
}

func formatSize(size int64) string {
	const unit = 1024
	if size < unit {
		return fmt.Sprintf("%d B", size)
	}
	div, exp := int64(unit), 0
	for n := size / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(size)/float64(div), "KMGTPE"[exp])
}