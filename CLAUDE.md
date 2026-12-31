# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Project Overview

dirpurge is a high-performance directory cleanup tool for finding and removing target folders like node_modules, vendor, .cache, and more. Built in Go, it uses concurrent scanning with goroutines for fast performance.

**Important:** Target folders must be specified as the first positional argument (e.g., `dirpurge node_modules`). There is no default target.

## Build and Run Commands

```bash
# Build the application
go build -o dirpurge ./cmd/dirpurge                   # Linux/macOS
go build -o dirpurge.exe ./cmd/dirpurge               # Windows

# Run directly (must specify targets)
go run ./cmd/dirpurge node_modules                    # Find node_modules
go run ./cmd/dirpurge "node_modules,vendor" -d ~/dev  # Multiple targets

# Install globally
go install ./cmd/dirpurge

# Build with optimizations (for releases)
go build -ldflags="-s -w" -o dirpurge ./cmd/dirpurge

# Development commands
go fmt ./...                # Format code
go vet ./...                # Vet code for issues

# Testing
go test ./...               # Run all tests
go test ./internal/...      # Run all internal package tests
go test ./internal/scanner -v  # Run scanner tests with verbose output
go test ./internal/config -v   # Run config tests
go test ./internal/deleter -v  # Run deleter tests

# Race detection (important for concurrent code)
go test ./internal/... -race          # Run tests with race detector
go test ./internal/scanner -race -v   # Scanner race detection (verbose)
go run -race ./cmd/dirpurge node_modules       # Run application with race detector

# Run specific tests
go test ./internal/scanner -run TestScan_FindsTargets  # Run specific test
go test ./internal/... -short                        # Run short tests only

# Dependencies management
go mod tidy                # Clean up dependencies
go mod download            # Download dependencies
```

## Architecture

The codebase follows a clean architecture pattern with clear separation of concerns:

### Core Components

1. **Scanner** (`internal/scanner/scanner.go`)
   - Concurrent directory traversal using worker goroutines
   - Work-stealing queue pattern with buffered channels
   - Separate goroutines for size calculation to avoid blocking
   - Stream results through channels for memory efficiency
   - Two-phase processing: scanning completes first, size calculations continue in background

2. **TUI** (`internal/tui/`: `app.go` model, `update.go` input and messages, `view.go` rendering, `filter.go`)
   - Built with Bubble Tea framework (event-driven Model-View-Update pattern)
   - Non-blocking result consumption from scanner via channels
   - Real-time updates during scanning with tickCmd for continuous refresh
   - Supports filtering, multi-select, and interactive deletion
   - Delete operations trigger async deleter goroutines, updating item state through messages

3. **Deleter** (`internal/deleter/deleter.go`)
   - Same deletion strategy on all platforms
   - Uses `os.RemoveAll` with brief retries; never shells out, since `cmd.exe` would interpret characters in paths
   - Limits how many deletes run at once
   - Dry-run mode simulates deletion with artificial delays

4. **Config** (`internal/config/config.go`)
   - Centralized configuration management
   - Target folder patterns (user-specified, no defaults)
   - Exclusion patterns and hidden directory handling. Target folders are checked with `MatchesExclude`, not `ShouldExclude`, so `-x` never hides a target such as `.cache`. Both are methods of `Excluder` (`exclude.go`), created once per scan because resolving paths for every folder is slow. Patterns ignore case on every platform, since a Linux disk can too (`/mnt/c` in WSL)
   - Windows multi-drive support when scanning from root

### Key Design Patterns

- **Channel-based Communication**: Scanner sends results through channels to TUI, preventing memory buildup
- **Two-phase Processing**: Directory scanning completes first, size calculations continue in background
- **Work Distribution**: Uses a buffered work channel; when it is full, the worker processes the directory itself
- **Graceful Shutdown**: Proper cleanup with WaitGroups for scanner and size calculation workers

## Important Implementation Details

- Scanner uses `filepath.WalkDir` for efficient size calculation instead of recursive goroutines
- Risk analysis checks for system/application directories to prevent accidental deletion (marks with `IsRisky` flag). Rules live in `internal/scanner/risk.go` and match whole path segments, never substrings. Both the path as scanned and its symlink-resolved location are checked, and a path that cannot be resolved is risky. A target containing a folder that matches `-E`, or a Git repository, is also risky; `calculateSize` finds these while it walks the target
- Delete operations run asynchronously - TUI receives completion/error via Bubble Tea messages
- JSON output modes (`--json`, `--json-stream`) bypass TUI entirely for scripting/automation
- Three output modes: Interactive TUI (default), JSON array (buffered, sorted by `--sort`), JSON stream (line-by-line, unsorted)
- **Error reporting in JSON mode**: Scan errors, including files whose size could not be read, are written to stderr (not included in JSON stdout), and exit code is 1 if any errors occurred. `--hide-errors` silences the messages but keeps the exit code

## Module Structure

```
cmd/dirpurge/main.go   - CLI entry point, flag parsing, mode selection (TUI/JSON/JSON-stream/unattended delete)
internal/
  scanner/             - Directory scanning and size calculation
  tui/                 - Interactive terminal UI (Bubble Tea)
  config/              - Configuration and settings
  deleter/             - Safe deletion with status tracking
  format/              - Size formatting and escaping of untrusted names for the terminal
```

## Testing Strategy

The project has comprehensive tests for core functionality:

- **Config tests** (`internal/config/config_test.go`) - Test exclusion logic, target detection, path resolution
- **Scanner tests** (`internal/scanner/scanner_test.go`) - Test target detection, sizes, stopping early, slow consumers. Risk rules are in `risk_test.go`
- **Deleter tests** (`internal/deleter/deleter_test.go`) - Test deletion, dry-run mode, retries, the concurrency limit
- **Test utilities** (`internal/scanner/testutil_test.go`) - Helper functions for creating test files and collecting results

Tests use `t.TempDir()` for safe temporary directory creation and automatic cleanup. CLI tests run with an empty temporary folder as the home and current directory, so they cannot reach real files. Never scan or delete real system paths in a test: pass them to `analyzeRisk` as strings. Always run tests with `-race` flag to catch concurrency issues since the scanner heavily uses goroutines and channels.

CI (`.github/workflows/ci.yml`) checks formatting, vets and runs the tests with `-race` on Linux, macOS and Windows.

## Key Considerations

- Pass folder names and errors through `format.SafeText` before printing them: names can contain terminal escape codes
- The scanner must never block the TUI - results stream continuously via channels
- Size calculations are expensive and run in separate goroutines to avoid blocking discovery
- All file I/O errors are collected but don't stop the scan (fail-safe design)
- Platform-specific handling: Windows multi-drive scanning
- Flag parsing in `cmd/dirpurge/main.go`: First positional argument is target folders (required), followed by options
- Deletion confirmation flow: `-D` asks once, then the TUI deletes safe folders as they are found and leaves risky ones selected for confirmation. `-D -y` runs unattended without the TUI and skips risky folders. It cannot be combined with JSON output