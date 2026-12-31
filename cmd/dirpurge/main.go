package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/divslingerx/dirpurge/internal/config"
	"github.com/divslingerx/dirpurge/internal/deleter"
	"github.com/divslingerx/dirpurge/internal/format"
	"github.com/divslingerx/dirpurge/internal/scanner"
	"github.com/divslingerx/dirpurge/internal/tui"
)

const version = "v0.4.0"

var errNotDirectory = errors.New("not a directory")

func main() {
	cfg := parseFlags()

	if cfg.Version {
		fmt.Printf("dirpurge %s\n", version)
		os.Exit(0)
	}

	if cfg.Help {
		printHelp()
		os.Exit(0)
	}

	// Warn about delete-all mode
	if cfg.DeleteAll && !cfg.YesDelete {
		fmt.Println("⚠️  WARNING: --delete-all will delete folders as soon as they are found!")
		fmt.Println("Folders marked as risky are only selected, and still need confirmation.")
		fmt.Println("This may have undesirable effects. Some applications need their node_modules.")
		fmt.Print("Are you sure? (y/N): ")

		var response string
		fmt.Scanln(&response)
		if strings.ToLower(response) != "y" {
			fmt.Println("Cancelled.")
			os.Exit(0)
		}
	}

	// Create scanner with configuration
	s := scanner.New(cfg)
	results := s.Start()

	// Handle different output modes
	switch {
	case cfg.JSONStream:
		ok := handleJSONStream(results)
		if printErrors(s, cfg.HideErrors) || !ok {
			os.Exit(1)
		}
	case cfg.JSON:
		handleJSON(results, cfg.SortBy)
		if printErrors(s, cfg.HideErrors) {
			os.Exit(1)
		}
	case cfg.DeleteAll && cfg.YesDelete:
		ok := handleDeleteAll(results, cfg, deleter.New(false).Delete)
		if printErrors(s, cfg.HideErrors) || !ok {
			os.Exit(1)
		}
	default:
		// Interactive TUI mode
		if err := tui.Run(results, s, cfg); err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}
	}
}

func parseFlags() *config.Config {
	cfg := config.NewConfig()

	// Search configuration
	flag.StringVar(&cfg.Directory, "d", cfg.Directory, "")
	flag.StringVar(&cfg.Directory, "directory", cfg.Directory, "Set directory from which to start searching")

	flag.BoolVar(&cfg.FullScan, "f", false, "")
	flag.BoolVar(&cfg.FullScan, "full", false, "Start searching from user home directory")

	// Both forms add to one list, so no exclusion is ever dropped
	addExcludes := func(value string) error {
		for _, pattern := range strings.Split(value, ",") {
			if pattern = strings.TrimSpace(pattern); pattern != "" {
				cfg.Exclude = append(cfg.Exclude, pattern)
			}
		}
		return nil
	}
	flag.Func("E", "", addExcludes)
	flag.Func("exclude", "Exclude directories from search (comma-separated, repeatable)", addExcludes)

	flag.BoolVar(&cfg.ExcludeHidden, "x", false, "")
	flag.BoolVar(&cfg.ExcludeHidden, "exclude-hidden", false, "Exclude hidden directories from search")
	flag.BoolVar(&cfg.ExcludeHidden, "exclude-hidden-directories", false, "Same as --exclude-hidden")

	// Behavior options
	flag.BoolVar(&cfg.DeleteAll, "D", false, "")
	flag.BoolVar(&cfg.DeleteAll, "delete-all", false, "Auto-delete found folders (risky ones need confirmation)")

	flag.BoolVar(&cfg.YesDelete, "y", false, "With --delete-all, run unattended: no warning, no UI, risky folders skipped")

	flag.BoolVar(&cfg.DryRun, "dry-run", false, "Simulate deletions without actually deleting")

	// Display options
	flag.StringVar(&cfg.BgColor, "c", cfg.BgColor, "")
	flag.StringVar(&cfg.BgColor, "bg-color", cfg.BgColor, "Row highlight color (blue, cyan, green, magenta, red, white, yellow)")

	flag.BoolVar(&cfg.HideErrors, "e", false, "")
	flag.BoolVar(&cfg.HideErrors, "hide-errors", false, "Hide errors if any")

	flag.StringVar(&cfg.SizeUnit, "gb", cfg.SizeUnit, "")
	flag.StringVar(&cfg.SizeUnit, "size-unit", cfg.SizeUnit, "Size unit (auto, mb, gb)")

	flag.StringVar(&cfg.SortBy, "s", cfg.SortBy, "")
	flag.StringVar(&cfg.SortBy, "sort", cfg.SortBy, "Sort by (size, path, name, date)")

	// Output format
	flag.BoolVar(&cfg.JSON, "json", false, "Output results in JSON format")
	flag.BoolVar(&cfg.JSONStream, "json-stream", false, "Output results in streaming JSON format")

	// Misc options
	flag.BoolVar(&cfg.Version, "v", false, "")
	flag.BoolVar(&cfg.Version, "version", false, "Show version")

	flag.BoolVar(&cfg.Help, "h", false, "")
	flag.BoolVar(&cfg.Help, "help", false, "Show help")

	// Performance options
	flag.IntVar(&cfg.Workers, "workers", cfg.Workers, "Number of concurrent workers")

	// First positional argument is target folders (required)
	args := parseInterspersed(os.Args[1:])
	if len(args) > 1 {
		fmt.Fprintf(os.Stderr, "Error: unexpected arguments: %s\n", strings.Join(args[1:], " "))
		fmt.Fprintln(os.Stderr, "Separate multiple targets with commas, e.g. \"node_modules,vendor\"")
		os.Exit(1)
	}
	if cfg.DeleteAll && (cfg.JSON || cfg.JSONStream) {
		fmt.Fprintln(os.Stderr, "Error: --delete-all cannot be combined with --json or --json-stream")
		os.Exit(1)
	}
	requireOneOf("--sort", cfg.SortBy, "size", "path", "name", "date")
	requireOneOf("--size-unit", cfg.SizeUnit, "auto", "mb", "gb")
	requireOneOf("--bg-color", cfg.BgColor, "blue", "cyan", "green", "magenta", "red", "white", "yellow")
	if cfg.Directory == "" {
		fmt.Fprintln(os.Stderr, "Error: --directory must not be empty")
		os.Exit(1)
	}
	if cfg.FullScan && (isFlagSet("d") || isFlagSet("directory")) {
		fmt.Fprintln(os.Stderr, "Error: --full cannot be combined with --directory")
		os.Exit(1)
	}
	for i, pattern := range cfg.Exclude {
		resolved, err := resolveExclude(pattern)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: invalid exclude %q: %v\n", pattern, err)
			os.Exit(1)
		}
		cfg.Exclude[i] = resolved
	}
	if cfg.Workers < 1 {
		fmt.Fprintln(os.Stderr, "Error: --workers must be at least 1")
		os.Exit(1)
	}
	if len(args) > 0 {
		// First arg is targets (comma-separated)
		targets := args[0]
		cfg.TargetFolders = strings.Split(targets, ",")
		for i := range cfg.TargetFolders {
			target := strings.TrimSpace(cfg.TargetFolders[i])
			if target == "" || strings.ContainsRune(target, '/') || strings.ContainsRune(target, filepath.Separator) {
				fmt.Fprintf(os.Stderr, "Error: invalid target %q: targets must be folder names, not empty or paths\n", target)
				os.Exit(1)
			}
			cfg.TargetFolders[i] = target
		}
	}

	// Validate that targets are provided
	if len(cfg.TargetFolders) == 0 && !cfg.Help && !cfg.Version {
		fmt.Fprintln(os.Stderr, "Error: No target folders specified")
		fmt.Fprintln(os.Stderr, "")
		fmt.Fprintln(os.Stderr, "Usage: dirpurge TARGETS [OPTIONS]")
		fmt.Fprintln(os.Stderr, "")
		fmt.Fprintln(os.Stderr, "Examples:")
		fmt.Fprintln(os.Stderr, "  dirpurge node_modules              # Find node_modules folders")
		fmt.Fprintln(os.Stderr, "  dirpurge \"node_modules,vendor\"     # Find multiple folder types")
		fmt.Fprintln(os.Stderr, "  dirpurge .cache -d ~/projects      # Find .cache in ~/projects")
		fmt.Fprintln(os.Stderr, "")
		fmt.Fprintln(os.Stderr, "Run 'dirpurge --help' for more information")
		os.Exit(1)
	}

	if !cfg.Help && !cfg.Version && cfg.GetStartPath() == "" {
		if cfg.FullScan {
			fmt.Fprintln(os.Stderr, "Error: --full needs a home directory, but none is set")
		} else {
			fmt.Fprintln(os.Stderr, "Error: cannot determine the current directory")
		}
		os.Exit(1)
	}

	return cfg
}

// parseInterspersed parses flags that appear before or after positional
// arguments and returns the positionals. flag.Parse alone stops at the first
// positional, which would silently ignore flags such as a trailing --dry-run.
func parseInterspersed(args []string) []string {
	var positional []string
	for {
		flag.CommandLine.Parse(args) // exits on error
		args = flag.Args()
		if len(args) == 0 {
			return positional
		}
		positional = append(positional, args[0])
		args = args[1:]
	}
}

// resolveExclude turns a pattern that starts with ./, ../ or ~/ into a full
// path, since as plain text it would never match. The path must exist, so that a
// mistake cannot leave a folder unprotected. Other patterns are kept as is, but a
// full path to a file is an error too, since only folders can be excluded.
func resolveExclude(pattern string) (string, error) {
	first, rest, isPath := strings.Cut(filepath.ToSlash(pattern), "/")
	if !isPath || first != "." && first != ".." && first != "~" {
		if filepath.IsAbs(pattern) {
			if info, err := os.Stat(pattern); err == nil && !info.IsDir() {
				return "", errNotDirectory
			}
		}
		return pattern, nil
	}

	path := pattern
	if first == "~" { // The shell only expands this at the start of an argument
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		path = filepath.Join(home, rest)
	}
	path, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", errNotDirectory
	}
	return config.KeepTrailingSlash(pattern, path), nil
}

// isFlagSet reports whether the flag was given on the command line.
func isFlagSet(name string) bool {
	set := false
	flag.Visit(func(f *flag.Flag) { set = set || f.Name == name })
	return set
}

// requireOneOf exits with an error if value is not one of the allowed values.
func requireOneOf(name, value string, allowed ...string) {
	if !slices.Contains(allowed, value) {
		fmt.Fprintf(os.Stderr, "Error: %s must be one of: %s\n", name, strings.Join(allowed, ", "))
		os.Exit(1)
	}
}

// printErrors writes scan errors to stderr unless they are hidden, and reports
// whether there were any.
func printErrors(s *scanner.Scanner, hide bool) bool {
	errs := s.GetErrors()
	if !hide {
		for _, err := range errs {
			fmt.Fprintf(os.Stderr, "Error: %s\n", format.SafeText(err.Error()))
		}
	}
	return len(errs) > 0
}

func printHelp() {
	fmt.Println(`dirpurge - Fast directory cleanup tool

This tool allows you to find and delete target directories (node_modules, vendor, .cache, etc.)
in your system, as well as see the space they take up. You can then select which ones
you want to erase to free up space.

USAGE:
  dirpurge TARGETS [OPTIONS]

ARGUMENTS:
  TARGETS                      Folder names to search for (comma-separated)
                               Examples: node_modules, "vendor,.cache", target

CONTROLS (Interactive Mode):
  SPACE, DEL        Delete selected folder (asks first if risky)
  ↑/↓, k/j         Move up/down
  PgUp/PgDn        Move page up/down
  Home/End         Jump to first/last
  /                Filter results
  o                Open parent directory
  e                Show errors
  q                Quit, after running deletes finish
  Ctrl+C           Quit immediately

OPTIONS:
  -d, --directory PATH         Starting directory (default: current)
  -f, --full                   Scan from user home directory
  -E, --exclude PATTERNS       Exclude patterns (comma-separated, repeatable)
  -x, --exclude-hidden         Exclude hidden directories

  -D, --delete-all             Auto-delete found folders (risky ones need confirmation)
  -y                           With -D, run unattended: no UI, risky folders are skipped
  --dry-run                    Simulate deletions

  -c, --bg-color COLOR         Highlight color (blue, cyan, green, magenta, red, white, yellow)
  -e, --hide-errors            Hide errors
  -gb, --size-unit UNIT        Size unit (auto, mb, gb)
  -s, --sort TYPE              Sort by (size, path, name, date)

  --json                       Output as JSON
  --json-stream                Output as streaming JSON

  -v, --version                Show version
  -h, --help                   Show this help

  --workers N                  Number of concurrent workers (default: CPU*2)

EXAMPLES:
  dirpurge node_modules                    # Find node_modules in current directory
  dirpurge "node_modules,vendor" -d ~/dev  # Find multiple targets in ~/dev
  dirpurge .cache -f                       # Find .cache folders from home directory
  dirpurge target -E "important,work"      # Find 'target' folders, exclude patterns
  dirpurge node_modules --delete-all -y    # Delete without interaction
  dirpurge vendor --json > output.json     # Export results to JSON

WARNING:
  Not all dependency folders should be deleted! Some applications need them to function.
  Deleting them may break the application until dependencies are reinstalled.
  Risky directories are marked with ⚠️`)
}

// handleDeleteAll deletes folders without any interaction, for use in scripts.
// Risky folders are skipped, since nobody is there to confirm them. Calls to
// remove overlap. It reports whether every attempted delete succeeded.
func handleDeleteAll(results <-chan *scanner.NodeModule, cfg *config.Config, remove func(path string) error) bool {
	verb := "Deleted"
	if cfg.DryRun {
		verb = "Would delete"
	}

	var mu sync.Mutex // Guards the counters and keeps output lines whole
	var deleted, skipped, failed int
	var freed int64
	handle := func(result *scanner.NodeModule) {
		var err error
		if !result.IsRisky && !cfg.DryRun {
			err = remove(result.Path)
		}

		mu.Lock()
		defer mu.Unlock()
		switch {
		case result.IsRisky:
			skipped++
			fmt.Printf("Skipped %s (risky: %s)\n", format.SafeText(result.Path), result.RiskReason)
		case err != nil:
			failed++
			if !cfg.HideErrors {
				fmt.Fprintf(os.Stderr, "Error: %s\n", format.SafeText(err.Error()))
			}
		default:
			deleted++
			freed += result.Size
			fmt.Printf("%s %s (%s)\n", verb, format.SafeText(result.Path), format.Bytes(result.Size, cfg.SizeUnit, 2))
		}
	}

	var wg sync.WaitGroup
	for range deleter.MaxConcurrentDeletes {
		wg.Go(func() {
			for result := range results {
				handle(result)
			}
		})
	}
	wg.Wait()

	fmt.Printf("%s %d folder(s), %s. %d risky skipped, %d failed.\n",
		verb, deleted, format.Bytes(freed, cfg.SizeUnit, 2), skipped, failed)
	return failed == 0
}

// handleJSONStream reports whether every result was written. It stops at the
// first failure, since later writes would most likely fail too.
func handleJSONStream(results <-chan *scanner.NodeModule) bool {
	encoder := json.NewEncoder(os.Stdout)
	for result := range results {
		if err := encoder.Encode(result); err != nil {
			fmt.Fprintf(os.Stderr, "JSON encoding error: %v\n", err)
			return false
		}
	}
	return true
}

func handleJSON(results <-chan *scanner.NodeModule, sortBy string) {
	allResults := []*scanner.NodeModule{} // Not nil, so no results encode as []
	for result := range results {
		allResults = append(allResults, result)
	}
	sort.SliceStable(allResults, func(i, j int) bool {
		return allResults[i].SortsBefore(allResults[j], sortBy)
	})

	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(allResults); err != nil {
		fmt.Fprintf(os.Stderr, "JSON encoding error: %v\n", err)
		os.Exit(1)
	}
}
