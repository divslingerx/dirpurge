# dirpurge

A high-performance directory cleanup tool for finding and removing target folders like node_modules, vendor, .cache, and more.

Built in Go for speed and efficiency, dirpurge is inspired by [npkill](https://github.com/voidcosmos/npkill) but designed as a general-purpose folder cleanup utility.

## Installation

### Using Go Install (Recommended)

```bash
go install github.com/divslingerx/dirpurge/cmd/dirpurge@latest
```

### From Source

```bash
# Clone the repository
git clone https://github.com/divslingerx/dirpurge
cd dirpurge

# Build the binary
go build -o dirpurge ./cmd/dirpurge       # Linux/macOS
go build -o dirpurge.exe ./cmd/dirpurge   # Windows

# Optional: Install globally
go install ./cmd/dirpurge
```

## Usage

### Basic Examples

```bash
# Find node_modules in current directory
dirpurge node_modules

# Find vendor folders in a specific directory
dirpurge vendor -d /path/to/projects

# Find .cache folders from home directory
dirpurge .cache -f

# Find target folders on entire C: drive (Windows)
dirpurge target -d C:\
```

### Common Workflows

```bash
# Find all node_modules in your projects folder
dirpurge node_modules -d ~/projects

# Find multiple folder types (node_modules, vendor, .cache)
dirpurge "node_modules,vendor,.cache"

# Exclude certain directories from scan
dirpurge node_modules -E "important,production,client-project"

# Exclude hidden directories
dirpurge .cache -x

# Scan and sort by size (largest first)
dirpurge node_modules -s size

# Test what would be deleted without actually deleting
dirpurge vendor --dry-run
```

### Automation and Scripting

```bash
# Delete found folders without interaction (use with caution!)
# Risky folders are skipped; the exit code is 1 if anything failed
dirpurge node_modules -D -y

# Export results to JSON
dirpurge vendor --json > results.json

# Streaming JSON for processing large scans
dirpurge "node_modules,vendor" --json-stream | jq '.path'

# Count total node_modules folders
dirpurge node_modules --json | jq 'length'
```

### Interactive Mode Controls

When running in interactive mode (default), use these keyboard shortcuts:

- `↑/↓` or `k/j` - Navigate up/down
- `Space` - Delete selected folder (asks first if risky)
- `x` - Toggle selection (multi-select mode)
- `a` - Select all visible items
- `A` - Deselect all items
- `d` - Delete all selected items (asks first)
- `/` - Filter/search results
- `Esc` - Clear the filter
- `s` - Cycle sort order (size, date, name, path)
- `o` - Open parent directory in file explorer
- `e` - Show errors
- `?` or `h` - Show help screen
- `q` - Quit, after running deletes finish
- `Ctrl+C` - Quit immediately

## Features

### Core Functionality

- Concurrent scanning
- Risk analysis with warnings for system/application directories
- Cross-platform support (Windows, macOS, Linux)
- Multiple output formats (Interactive TUI, JSON, JSON stream)
- Flexible targeting (node_modules, vendor, .cache, or custom folders)
- Filter and search results in real-time
- Multi-select and batch delete operations
- Sort by size, path, name, or modification date
- Open directories in system file explorer

### Safety Features

- Warning indicators for risky directories (system/application paths, home directories, whole drives, and folders containing a Git repository)
- Confirmation prompt for risky folders, batch deletes and delete-all mode
- Dry-run mode to preview deletions
- Detailed error reporting

## Command-Line Options

### Arguments

| Argument  | Description                                                        |
| --------- | ------------------------------------------------------------------ |
| `TARGETS` | Target folder names to search for (comma-separated). **Required.** |
|           | Examples: `node_modules`, `"vendor,.cache"`, `target`              |

### Exclude patterns

A folder is excluded if its path contains the pattern, for example `-E important` or `-E client/node_modules`. Matches entirely inside the starting directory's own path are ignored, so `-d ~/work -E work` still scans `~/work`. To exclude by location, use a full path, or one that starts with `./`, `../` (both relative to the current directory, not to `-d`) or `~/`. Those three must exist. Full paths also match through symlinks. A target that contains an excluded folder is marked as risky, so it is never deleted without confirmation. Only folders can be excluded, so a full or relative path to a file is an error. Case never matters, and on Windows neither does slash direction.

### Options

| Flag                     | Description                                               |
| ------------------------ | --------------------------------------------------------- |
| `-d, --directory PATH`   | Starting directory (default: current directory)           |
| `-f, --full`             | Scan from user home directory; cannot be used with `-d`   |
| `-E, --exclude PATTERNS` | Exclude patterns, comma-separated; can be repeated        |
| `-x, --exclude-hidden`   | Exclude hidden directories from scan                      |
| `-D, --delete-all`       | Auto-delete found folders; risky ones need confirmation   |
| `-y`                     | With `-D`, run unattended: no UI, risky folders skipped   |
| `--dry-run`              | Simulate deletions without actually deleting              |
| `-c, --bg-color COLOR`   | Highlight color (blue, cyan, green, magenta, red, white, yellow) |
| `-e, --hide-errors`      | Hide error messages (JSON modes still exit with 1)        |
| `-gb, --size-unit UNIT`  | Size display unit (auto, mb, gb)                          |
| `-s, --sort TYPE`        | Sort by size, path, name, date; not for `--json-stream`   |
| `--json`                 | Output results as JSON array                              |
| `--json-stream`          | Output results as streaming JSON (one per line)           |
| `--workers N`            | Number of concurrent workers (default: CPU cores × 2)     |
| `-v, --version`          | Show version information                                  |
| `-h, --help`             | Show help message                                         |

### Sizes and hard links

Sizes add up every file in a folder. Hard-linked files are counted once per link, so for pnpm projects, whose `node_modules` link into a shared store, deleting a folder can free much less space than shown.

## Architecture

dirpurge achieves high performance through efficient architecture:

1. **Concurrent scanning** - Worker pool with goroutines scanning directories in parallel
2. **Channel-based streaming** - Results stream to UI without buffering in memory
3. **Efficient file operations** - Uses optimized stdlib functions (ReadDir, WalkDir)
4. **Safe deletion** - Uses Go's stdlib with brief retries, never a shell command
5. **Asynchronous size calculation** - Size calculations don't block directory discovery

## Contributing

Contributions are welcome! This project aims to be a fast, reliable directory cleanup utility for any type of folder.

## License

MIT License

## Credits

Inspired by [npkill](https://github.com/voidcosmos/npkill), originally created by [Nya Garcia](https://github.com/NyaGarcia) and [Juan Torres](https://github.com/zaldih).

Created by [divslingerx](https://github.com/divslingerx)

---

**Note:** Not all node_modules directories should be deleted. Some applications require their dependencies to function. Exercise caution when deleting, especially in system directories (marked with warning indicators).
