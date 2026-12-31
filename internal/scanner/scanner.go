package scanner

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/divslingerx/dirpurge/internal/config"
	"github.com/divslingerx/dirpurge/internal/format"
)

// maxPackageJSON is far larger than any real package.json
const maxPackageJSON = 1 << 20

// NodeModule represents a found node_modules directory
type NodeModule struct {
	Path         string    `json:"path"`
	Size         int64     `json:"size"`
	LastModified time.Time `json:"lastModified"`
	IsRisky      bool      `json:"isRisky"`
	RiskReason   string    `json:"riskReason,omitempty"`
	ParentName   string    `json:"parentName"`
	ProjectName  string    `json:"projectName,omitempty"` // From package.json
	Version      string    `json:"version,omitempty"`     // From package.json
}

// Options configures the scanner behavior
type Options struct {
	Config  *config.Config
	Workers int
}

// Scanner handles concurrent directory scanning
type Scanner struct {
	opts         Options
	results      chan *NodeModule
	workChan     chan string
	pending      sync.WaitGroup // Directories queued or being processed
	sizeWg       sync.WaitGroup // Separate WaitGroup for size calculations
	sizeSem      chan struct{}  // Limits concurrent size calculations
	stopped      atomic.Bool
	done         chan struct{} // Closed by Stop
	stopOnce     sync.Once
	errors       []error
	errorMu      sync.Mutex
	scanComplete chan bool // Signal when directory scanning is done

	// Statistics
	dirsScanned  atomic.Uint64
	modulesFound atomic.Uint64
	totalSize    atomic.Int64
	startTime    time.Time
}

// New creates a new scanner instance
func New(opts Options) *Scanner {
	s := &Scanner{
		opts:         opts,
		results:      make(chan *NodeModule, 100),
		workChan:     make(chan string, 1000),
		sizeSem:      make(chan struct{}, max(opts.Workers, 1)),
		done:         make(chan struct{}),
		errors:       make([]error, 0),
		startTime:    time.Now(),
		scanComplete: make(chan bool, 1),
	}

	return s
}

// Start begins scanning all configured paths
func (s *Scanner) Start() <-chan *NodeModule {
	// Start directory scanning workers
	for i := 0; i < max(s.opts.Workers, 1); i++ {
		go s.worker()
	}

	// Get all root paths based on configuration
	rootPaths := s.opts.Config.GetRootPaths()

	// Start scanning each root path concurrently
	for _, root := range rootPaths {
		s.pending.Add(1)
		go func(path string) {
			defer s.pending.Done()
			s.scanRoot(path)
		}(root)
	}

	go func() {
		// Directory scanning is complete once no directories are pending.
		// Workers are not counted: they only exit after workChan is closed.
		s.pending.Wait()
		close(s.workChan)

		// Always send the complete signal (no default case)
		s.scanComplete <- true
		close(s.scanComplete)

		// Close results channel when ALL size calculations are done
		s.sizeWg.Wait()
		close(s.results)
	}()

	return s.results
}

// Stop halts the scanning process
func (s *Scanner) Stop() {
	s.stopOnce.Do(func() {
		s.stopped.Store(true)
		close(s.done)
	})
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
		s.addError(fmt.Errorf("%s is not a directory", root))
		return
	}

	// Add to work queue
	s.pending.Add(1)
	select {
	case s.workChan <- root:
	default:
		// Queue full, process directly
		s.processDirectory(root)
		s.pending.Done()
	}
}

func (s *Scanner) worker() {
	for path := range s.workChan {
		// After Stop, keep draining so pending reaches zero
		if !s.stopped.Load() {
			s.processDirectory(path)
		}
		s.pending.Done()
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
			if !s.opts.Config.MatchesExclude(fullPath) {
				s.handleTargetFolder(fullPath, dirPath)
			}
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

		// Add subdirectory to work queue. Symlinks are never followed: IsDir is
		// false for them.
		if entry.IsDir() {
			s.pending.Add(1)
			select {
			case s.workChan <- fullPath:
				// Successfully queued
			default:
				// Queue is full, process it here rather than adding goroutines
				s.processDirectory(fullPath)
				s.pending.Done()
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
		if data, err := readPackageJSON(packageJSONPath); err == nil {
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
	nm.IsRisky, nm.RiskReason = s.analyzeRiskResolved(path)

	// Calculate size in background
	s.sizeWg.Add(1)
	go func() {
		defer s.sizeWg.Done()

		s.sizeSem <- struct{}{}
		size, hasExcluded := s.calculateSize(path)
		<-s.sizeSem

		nm.Size = size
		if hasExcluded && !nm.IsRisky {
			nm.IsRisky, nm.RiskReason = true, "contains an excluded folder"
		}

		s.totalSize.Add(nm.Size)

		// Wait for the consumer however slow it is, unless the scan is stopped
		select {
		case s.results <- nm:
		case <-s.done:
		}
	}()
}

// readPackageJSON reads a package.json, but only if it is a regular file of a
// sensible size: opening a named pipe would block forever.
func readPackageJSON(path string) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxPackageJSON {
		return nil, fmt.Errorf("%s is not a readable package.json", path)
	}
	return os.ReadFile(path)
}

// calculateSize returns the total size of the files in path, and whether path
// contains a folder that matches an exclude pattern.
func (s *Scanner) calculateSize(path string) (size int64, hasExcluded bool) {

	// Use efficient WalkDir - much faster than recursive goroutines
	// The callback never returns an error, so neither does WalkDir
	_ = filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			s.addSizeError(err)
			return nil // Continue walking
		}

		if s.stopped.Load() {
			return fs.SkipAll // Stop if scanner stopped
		}

		if d.IsDir() {
			hasExcluded = hasExcluded || p != path && s.opts.Config.MatchesExclude(p)
		} else {
			info, err := d.Info()
			if err != nil {
				s.addSizeError(err)
				return nil
			}
			size += info.Size()
		}

		return nil
	})

	return size, hasExcluded
}

// addSizeError records a file whose size is missing from the total. Files that
// were removed during the scan take up no space, so they are not errors.
func (s *Scanner) addSizeError(err error) {
	if !errors.Is(err, fs.ErrNotExist) {
		s.addError(err)
	}
}

// MarshalJSON implements custom JSON marshaling
func (nm *NodeModule) MarshalJSON() ([]byte, error) {
	type Alias NodeModule
	return json.Marshal(&struct {
		SizeHuman string `json:"sizeHuman"`
		*Alias
	}{
		SizeHuman: format.Bytes(nm.Size, "auto", 1),
		Alias:     (*Alias)(nm),
	})
}
