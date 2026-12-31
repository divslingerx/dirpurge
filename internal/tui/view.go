package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/divslingerx/dirpurge/internal/format"
)

const logo = `

██████  ██ ██████  ██████  ██    ██ ██████   ██████  ███████
██   ██ ██ ██   ██ ██   ██ ██    ██ ██   ██ ██       ██     
██   ██ ██ ██████  ██████  ██    ██ ██████  ██   ███ █████  
██   ██ ██ ██   ██ ██      ██    ██ ██   ██ ██    ██ ██     
██████  ██ ██   ██ ██       ██████  ██   ██  ██████  ███████                                                       
`

func (m Model) View() string {
	if m.width == 0 || m.height == 0 {
		return "Initializing..."
	}

	if m.showHelp {
		return m.renderHelp()
	}
	if m.showErrors {
		return m.renderErrors()
	}

	var b strings.Builder
	selectedCount := len(m.selectedItems())

	// Logo with inline stats
	var logoLines []string
	for i, line := range strings.Split(logo, "\n") {
		if line == "" {
			continue
		}
		// Add stats on specific lines
		switch i {
		case 5:
			// Add error count if any
			if count := len(m.visibleErrors()); count > 0 {
				errorInfo := lipgloss.NewStyle().
					Foreground(lipgloss.Color("196")).
					Render(fmt.Sprintf("%d errors. 'e' to see", count))
				logoLines = append(logoLines, fmt.Sprintf("%s   %s",
					lipgloss.NewStyle().Foreground(lipgloss.Color("69")).Render(line),
					errorInfo))
			} else {
				logoLines = append(logoLines, lipgloss.NewStyle().Foreground(lipgloss.Color("69")).Render(line))
			}
		case 2:
			// Add releaseable space
			releaseable := format.Bytes(m.totalSize, m.config.SizeUnit, 2)
			stats := fmt.Sprintf("Releaseable space: %s",
				lipgloss.NewStyle().Foreground(lipgloss.Color("226")).Render(releaseable))
			logoLines = append(logoLines, fmt.Sprintf("%s   %s",
				lipgloss.NewStyle().Foreground(lipgloss.Color("69")).Render(line),
				stats))
		case 3:
			// Add space saved
			saved := format.Bytes(m.freedSpace, m.config.SizeUnit, 2)
			stats := fmt.Sprintf("Space saved: %s",
				lipgloss.NewStyle().Foreground(lipgloss.Color("46")).Render(saved))
			logoLines = append(logoLines, fmt.Sprintf("%s   %s",
				lipgloss.NewStyle().Foreground(lipgloss.Color("69")).Render(line),
				stats))
		case 4:
			// Add search status
			var searchStatus string
			if m.scanning {
				searchStatus = lipgloss.NewStyle().
					Foreground(lipgloss.Color("226")).
					Render(fmt.Sprintf("Searching... %.1fs", time.Since(m.scanStartTime).Seconds()))
			} else {
				searchStatus = lipgloss.NewStyle().
					Foreground(lipgloss.Color("46")).
					Render(fmt.Sprintf("Search completed %.2fs", m.scanDuration.Seconds()))
			}
			logoLines = append(logoLines, fmt.Sprintf("%s   %s",
				lipgloss.NewStyle().Foreground(lipgloss.Color("69")).Render(line),
				searchStatus))
		default:
			logoLines = append(logoLines, lipgloss.NewStyle().Foreground(lipgloss.Color("69")).Render(line))
		}
	}
	b.WriteString(strings.Join(logoLines, "\n"))
	b.WriteString("\n\n")

	// Progress bar only when scanning
	if m.scanning {
		b.WriteString(m.renderProgressBar())
		b.WriteString("\n")
	}
	b.WriteString("\n")

	// Optional status line for filter/selection
	if m.filterInput != "" || selectedCount > 0 {
		var statusParts []string

		if m.filterInput != "" {
			filterInfo := fmt.Sprintf("Filter: \"%s\" (%d/%d matches)",
				m.filterInput, len(m.filteredItems), len(m.items))
			statusParts = append(statusParts, lipgloss.NewStyle().
				Foreground(lipgloss.Color("226")).
				Render(filterInfo))
		}

		if selectedCount > 0 {
			selInfo := fmt.Sprintf("Selected: %d", selectedCount)
			statusParts = append(statusParts, lipgloss.NewStyle().
				Foreground(lipgloss.Color("46")).
				Bold(true).
				Render(selInfo))
		}

		b.WriteString(strings.Join(statusParts, " | "))
		b.WriteString("\n")
	}

	// Controls bar
	var controlsText string
	if m.quitting {
		controlsText = fmt.Sprintf(" Finishing %d delete(s) before quitting - Ctrl+C to quit now ", m.deletingCount())
	} else if len(m.pendingDelete) > 0 {
		controlsText = m.confirmPrompt()
	} else if selectedCount > 0 {
		controlsText = " d delete selected - A clear selection - x toggle - a select all "
	} else {
		controlsText = " CURSORS for select - SPACE to delete "
	}

	// Pad controls text to full width
	if len(controlsText) < m.width {
		controlsText = controlsText + strings.Repeat(" ", m.width-len(controlsText))
	}

	controls := lipgloss.NewStyle().
		Background(lipgloss.Color("226")).
		Foreground(lipgloss.Color("0")).
		Render(controlsText)
	b.WriteString(controls)
	b.WriteString("\n\n")

	// Results table
	b.WriteString(m.renderTable())

	// Filter input at bottom if in filter mode
	if m.filterMode {
		b.WriteString("\n\n")
		b.WriteString(m.renderFilterInput())
	}

	return b.String()
}

func (m *Model) renderTable() string {
	if len(m.items) == 0 {
		if m.scanning {
			return lipgloss.NewStyle().Foreground(lipgloss.Color("240")).Render("  Searching...")
		}
		// Found items only appear once their size is known
		if _, found, _, _ := m.scanner.GetStats(); found > 0 {
			return lipgloss.NewStyle().Foreground(lipgloss.Color("240")).Render("  Calculating sizes...")
		}
		// Show helpful message when nothing found
		return lipgloss.NewStyle().Foreground(lipgloss.Color("240")).Render(fmt.Sprintf("  No %s found in the scanned directories\n\n", strings.Join(m.config.TargetFolders, ", "))) +
			lipgloss.NewStyle().Foreground(lipgloss.Color("241")).Render("  Try:\n") +
			lipgloss.NewStyle().Foreground(lipgloss.Color("241")).Render("  • Running from a different directory\n") +
			lipgloss.NewStyle().Foreground(lipgloss.Color("241")).Render("  • Using -f flag to scan from home directory\n") +
			lipgloss.NewStyle().Foreground(lipgloss.Color("241")).Render("  • Searching for other folders, e.g. dirpurge \"vendor,.cache\"")
	}

	if len(m.filteredItems) == 0 && m.filterInput != "" {
		return lipgloss.NewStyle().Foreground(lipgloss.Color("240")).Render("  No matches found")
	}

	var b strings.Builder

	// Calculate visible items
	visibleHeight := m.height - 11 // Account for header and controls
	if m.scanning {
		visibleHeight -= 2 // Account for progress bar
	}
	if visibleHeight < 1 {
		visibleHeight = 1
	}

	start := m.scrollOffset
	end := start + visibleHeight
	if end > len(m.filteredItems) {
		end = len(m.filteredItems)
	}

	// Render each item
	for i := start; i < end; i++ {
		item := m.filteredItems[i]

		// Format the path
		displayPath := format.SafeText(item.Module.Path)

		// Truncate if too long
		maxPathWidth := m.width - 40 // Reserve space for checkbox, status, time, and size
		if maxPathWidth < 20 {
			maxPathWidth = 20
		}
		if runes := []rune(displayPath); len(runes) > maxPathWidth {
			displayPath = "..." + string(runes[len(runes)-(maxPathWidth-3):])
		}

		// Format last modified
		lastMod := "?"
		if !item.Module.LastModified.IsZero() {
			days := int(time.Since(item.Module.LastModified).Hours() / 24)
			switch days {
			case 0:
				lastMod = "today"
			case 1:
				lastMod = "1d"
			default:
				lastMod = fmt.Sprintf("%dd", days)
			}
		}

		// Format size
		size := format.Bytes(item.Module.Size, m.config.SizeUnit, 2)

		// Build the row with selection checkbox and status
		var prefix string
		if item.Selected {
			prefix = lipgloss.NewStyle().
				Foreground(lipgloss.Color("46")).
				Render("[✓] ")
		} else {
			prefix = "[ ] "
		}

		var statusText string
		var row string

		switch item.State {
		case StateDeleting:
			statusText = lipgloss.NewStyle().
				Foreground(lipgloss.Color("226")).
				Render("[Deleting...]")
			row = fmt.Sprintf("%s%s %-*s %6s %10s", prefix, statusText, maxPathWidth-4, displayPath, lastMod, size)
		case StateDeleted:
			statusText = lipgloss.NewStyle().
				Foreground(lipgloss.Color("46")).
				Render("[DELETED]")
			// Format the deleted row with strikethrough
			pathSection := fmt.Sprintf("%-*s %6s %10s", maxPathWidth-4, displayPath, lastMod, size)
			row = fmt.Sprintf("%s%s    %s", prefix, statusText,
				lipgloss.NewStyle().
					Foreground(lipgloss.Color("240")).
					Strikethrough(true).
					Render(pathSection))
		case StateError:
			statusText = lipgloss.NewStyle().
				Foreground(lipgloss.Color("196")).
				Render("[ERROR]")
			row = fmt.Sprintf("%s%s      %-*s %6s %10s", prefix, statusText, maxPathWidth-4, displayPath, lastMod, size)
		default:
			if item.Module.IsRisky {
				statusText = "⚠ RISKY"
			}
			row = fmt.Sprintf("%s%-13s%-*s %6s %10s", prefix, statusText, maxPathWidth-4, displayPath, lastMod, size)
		}

		// Apply cursor highlighting (blue background) only for non-deleted items
		if i == m.cursor && item.State != StateDeleted {
			row = m.highlightStyle().Render(row)
		} else if item.State == StateNormal {
			// Normal text color for non-deleted items
			row = lipgloss.NewStyle().
				Foreground(lipgloss.Color("252")).
				Render(row)
		}
		// StateError and StateDeleting are already styled above

		b.WriteString(row)
		if i < end-1 {
			b.WriteString("\n")
		}
	}

	return b.String()
}

func (m *Model) renderProgressBar() string {
	if m.width < 20 || !m.scanning {
		return ""
	}

	barWidth := m.width - 10
	if barWidth > 60 {
		barWidth = 60
	}

	// Animated scanning effect
	var progress strings.Builder
	position := int(time.Now().UnixMilli()/100) % barWidth
	for i := 0; i < barWidth; i++ {
		if i >= position-3 && i <= position+3 {
			progress.WriteString(lipgloss.NewStyle().Foreground(lipgloss.Color("226")).Render("█"))
		} else {
			progress.WriteString(lipgloss.NewStyle().Foreground(lipgloss.Color("240")).Render("░"))
		}
	}

	return progress.String()
}

func (m *Model) renderHelp() string {
	help := `
dirpurge - Directory Cleaner

KEYBOARD SHORTCUTS:
  ↑/↓, k/j     Move up/down
  Space, Del   Delete selected folder (asks first if risky)
  PgUp/PgDn    Page up/down
  Home/End     Jump to first/last
  /            Filter results
  ESC          Clear filter
  s            Cycle sort (size/date/name/path)
  x            Toggle selection
  a/A          Select all / none
  d            Delete selected items (asks first)
  o            Open in file explorer
  e            Show errors
  q            Quit, after running deletes finish
  Ctrl+C       Quit immediately
  ?            Toggle this help

Press ? to return`

	return lipgloss.NewStyle().
		Padding(2).
		Foreground(lipgloss.Color("252")).
		Render(help)
}

// highlightStyle returns the cursor row style for the configured color
func (m *Model) highlightStyle() lipgloss.Style {
	background, foreground := "33", "255"
	switch m.config.ValidateBgColor() {
	case "cyan":
		background = "30"
	case "magenta":
		background = "127"
	case "red":
		background = "160"
	case "green":
		background = "28"
	case "white":
		background, foreground = "255", "0"
	case "yellow":
		background, foreground = "226", "0"
	}
	return lipgloss.NewStyle().
		Background(lipgloss.Color(background)).
		Foreground(lipgloss.Color(foreground))
}

// visibleErrors returns scan and delete errors, or nil if they are hidden
func (m *Model) visibleErrors() []string {
	if m.config.HideErrors {
		return nil
	}
	var errs []string
	for _, err := range m.scanner.GetErrors() {
		errs = append(errs, err.Error())
	}
	return append(errs, m.errors...)
}

func (m *Model) renderErrors() string {
	errs := m.visibleErrors()
	var b strings.Builder
	switch {
	case m.config.HideErrors:
		b.WriteString("Errors are hidden by --hide-errors\n")
	case len(errs) == 0:
		b.WriteString("No errors\n")
	default:
		// Show the most recent errors that fit
		shown := errs[max(0, len(errs)-max(m.height-6, 1)):]
		fmt.Fprintf(&b, "Errors (%d of %d):\n", len(shown), len(errs))
		for _, err := range shown {
			err = format.SafeText(err)
			if runes := []rune(err); len(runes) > max(m.width-4, 20) {
				err = string(runes[:max(m.width-7, 17)]) + "..."
			}
			b.WriteString("  " + err + "\n")
		}
	}
	b.WriteString("\nPress any key to return")
	return b.String()
}

func (m *Model) confirmPrompt() string {
	const keys = "y = yes, any other key = cancel"
	if len(m.pendingDelete) == 1 {
		module := m.pendingDelete[0].Module
		if module.IsRisky {
			return fmt.Sprintf(" Delete RISKY folder (%s)? %s: %s ", module.RiskReason, keys, format.SafeText(module.Path))
		}
		return fmt.Sprintf(" Delete folder? %s: %s ", keys, format.SafeText(module.Path))
	}

	risky := 0
	for _, item := range m.pendingDelete {
		if item.Module.IsRisky {
			risky++
		}
	}
	return fmt.Sprintf(" Delete %d folders (%d risky)? %s ", len(m.pendingDelete), risky, keys)
}
