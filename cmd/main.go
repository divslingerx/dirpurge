package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/divslingerx/dirpurge/internal/config"
	"github.com/divslingerx/dirpurge/internal/scanner"
	"github.com/divslingerx/dirpurge/internal/tui"
)

const version = "v0.1.0"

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
	if cfg.DeleteAll && !cfg.YesDelete && !cfg.JSON && !cfg.JSONStream {
		fmt.Println("⚠️  WARNING: --delete-all will automatically delete ALL found folders!")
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
	scannerOpts := scanner.Options{
		Config:        cfg,
		Workers:       cfg.Workers,
		FollowSymlinks: false,
	}

	s := scanner.New(scannerOpts)
	results := s.Start()

	// Handle different output modes
	switch {
	case cfg.JSONStream:
		handleJSONStream(results, s)
		// Exit with error code if there were scan errors
		if len(s.GetErrors()) > 0 {
			os.Exit(1)
		}
	case cfg.JSON:
		handleJSON(results, s)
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

	excludeStr := flag.String("E", "", "")
	excludeStrLong := flag.String("exclude", "", "Exclude directories from search (comma-separated)")

	flag.BoolVar(&cfg.ExcludeHidden, "x", false, "")
	flag.BoolVar(&cfg.ExcludeHidden, "exclude-hidden-directories", false, "Exclude hidden directories from search")

	// Behavior options
	flag.BoolVar(&cfg.DeleteAll, "D", false, "")
	flag.BoolVar(&cfg.DeleteAll, "delete-all", false, "Auto-delete all found folders")

	flag.BoolVar(&cfg.YesDelete, "y", false, "Skip delete-all warning")

	flag.BoolVar(&cfg.DryRun, "dry-run", false, "Simulate deletions without actually deleting")

	// Display options
	flag.StringVar(&cfg.BgColor, "c", cfg.BgColor, "")
	flag.StringVar(&cfg.BgColor, "bg-color", cfg.BgColor, "Row highlight color (blue, cyan, magenta, red, white, yellow)")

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

	flag.Parse()

	// First positional argument is target folders (required)
	args := flag.Args()
	if len(args) > 0 {
		// First arg is targets (comma-separated)
		targets := args[0]
		cfg.TargetFolders = strings.Split(targets, ",")
		for i := range cfg.TargetFolders {
			cfg.TargetFolders[i] = strings.TrimSpace(cfg.TargetFolders[i])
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

	// Process exclude patterns
	excludes := *excludeStr
	if excludes == "" {
		excludes = *excludeStrLong
	}
	if excludes != "" {
		cfg.Exclude = strings.Split(excludes, ",")
		for i := range cfg.Exclude {
			cfg.Exclude[i] = strings.TrimSpace(cfg.Exclude[i])
		}
	}

	return cfg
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
  SPACE, DEL        Delete selected folder
  ↑/↓, k/j         Move up/down
  PgUp/PgDn        Move page up/down
  Home/End         Jump to first/last
  /                Filter results
  o                Open parent directory
  e                Show errors
  q, Ctrl+C        Quit

OPTIONS:
  -d, --directory PATH         Starting directory (default: current)
  -f, --full                   Scan from user home directory
  -E, --exclude PATTERNS       Exclude patterns (comma-separated)
  -x, --exclude-hidden         Exclude hidden directories

  -D, --delete-all             Auto-delete all found folders
  -y                           Skip delete-all warning
  --dry-run                    Simulate deletions

  -c, --bg-color COLOR         Highlight color (blue, cyan, magenta, red, white, yellow)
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
  dirpurge node_modules --delete-all -y    # Auto-delete all found folders
  dirpurge vendor --json > output.json     # Export results to JSON

WARNING:
  Not all dependency folders should be deleted! Some applications need them to function.
  Deleting them may break the application until dependencies are reinstalled.
  Risky directories are marked with ⚠️`)
}

func handleJSONStream(results <-chan *scanner.NodeModule, s *scanner.Scanner) {
	encoder := json.NewEncoder(os.Stdout)
	for result := range results {
		if err := encoder.Encode(result); err != nil {
			fmt.Fprintf(os.Stderr, "JSON encoding error: %v\n", err)
		}
	}

	// Output any scan errors to stderr
	errors := s.GetErrors()
	for _, err := range errors {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
	}
}

func handleJSON(results <-chan *scanner.NodeModule, s *scanner.Scanner) {
	var allResults []*scanner.NodeModule
	for result := range results {
		allResults = append(allResults, result)
	}

	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(allResults); err != nil {
		fmt.Fprintf(os.Stderr, "JSON encoding error: %v\n", err)
		os.Exit(1)
	}

	// Output any scan errors to stderr
	errors := s.GetErrors()
	for _, err := range errors {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
	}

	// Exit with error code if there were scan errors
	if len(errors) > 0 {
		os.Exit(1)
	}
}

