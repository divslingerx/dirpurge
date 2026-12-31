package tui

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/divslingerx/dirpurge/internal/config"
	"github.com/divslingerx/dirpurge/internal/deleter"
	"github.com/divslingerx/dirpurge/internal/scanner"
)

const logo = `

██████  ██ ██████  ██████  ██    ██ ██████   ██████  ███████
██   ██ ██ ██   ██ ██   ██ ██    ██ ██   ██ ██       ██     
██   ██ ██ ██████  ██████  ██    ██ ██████  ██   ███ █████  
██   ██ ██ ██   ██ ██      ██    ██ ██   ██ ██    ██ ██     
██████  ██ ██   ██ ██       ██████  ██   ██  ██████  ███████                                                       
`

// Run starts the interactive TUI
func Run(results <-chan *scanner.NodeModule, s *scanner.Scanner, cfg *config.Config) error {
	m := newModel(results, s, cfg)
	p := tea.NewProgram(m, tea.WithAltScreen())
	_, err := p.Run()
	return err
}

// ItemState represents the state of a list item
type ItemState int

const (
	StateNormal ItemState = iota
	StateDeleting
	StateDeleted
	StateError
)

// ListItem wraps a NodeModule with UI state
type ListItem struct {
	Module   *scanner.NodeModule
	State    ItemState
	Error    string
	Selected bool
}

// deletable reports whether the item can be selected or deleted
func (i *ListItem) deletable() bool {
	return i.State == StateNormal || i.State == StateError
}

// Model represents the TUI state
type Model struct {
	scanner      *scanner.Scanner
	config       *config.Config
	deleter      *deleter.Deleter
	results      <-chan *scanner.NodeModule
	items        []*ListItem
	filteredItems []*ListItem  // Items after filtering
	cursor       int
	scrollOffset int
	totalSize    int64
	freedSpace   int64
	scanning     bool
	scanStartTime time.Time
	scanDuration  time.Duration
	errors       []string
	width        int
	height       int
	showHelp     bool
	showErrors   bool
	quitting     bool // Waiting for running deletes before exiting
	// Filter state
	filterMode   bool
	filterInput  string
	// Items awaiting delete confirmation; nil when no prompt is open
	pendingDelete []*ListItem
}

func newModel(results <-chan *scanner.NodeModule, s *scanner.Scanner, cfg *config.Config) *Model {
	return &Model{
		scanner:       s,
		config:        cfg,
		deleter:       deleter.New(cfg.DryRun),
		results:       results,
		items:         make([]*ListItem, 0),
		filteredItems: make([]*ListItem, 0),
		scanning:      true,
		scanStartTime: time.Now(),
	}
}

func (m Model) Init() tea.Cmd {
	return tea.Batch(
		m.waitForResults(),
		m.waitForScanComplete(),
		tickCmd(),
	)
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		return m, nil

	case tea.KeyMsg:
		if msg.String() == "ctrl+c" {
			m.scanner.Stop()
			return m, tea.Quit
		}

		if m.quitting {
			return m, nil // Only ctrl+c works from here
		}

		if m.showHelp || m.showErrors {
			m.showHelp, m.showErrors = false, false
			return m, nil
		}

		if len(m.pendingDelete) > 0 {
			return m.handleConfirmInput(msg)
		}

		// Handle filter mode input
		if m.filterMode {
			return m.handleFilterInput(msg)
		}

		switch msg.String() {
		case "q":
			m.scanner.Stop()
			if m.deletingCount() > 0 {
				m.quitting = true
				return m, nil
			}
			return m, tea.Quit

		case " ", "delete":
			if len(m.filteredItems) > 0 && m.cursor < len(m.filteredItems) {
				item := m.filteredItems[m.cursor]
				if item.deletable() {
					if item.Module.IsRisky {
						m.pendingDelete = []*ListItem{item}
						return m, nil
					}
					return m, m.deleteItems([]*ListItem{item})
				}
			}

		case "up", "k":
			if m.cursor > 0 {
				m.cursor--
				m.adjustScroll()
			}

		case "down", "j":
			if m.cursor < len(m.filteredItems)-1 {
				m.cursor++
				m.adjustScroll()
			}

		case "home", "g":
			m.cursor = 0
			m.scrollOffset = 0

		case "end", "G":
			if len(m.filteredItems) > 0 {
				m.cursor = len(m.filteredItems) - 1
				m.adjustScroll()
			}

		case "pgup", "ctrl+u":
			m.cursor -= 10
			if m.cursor < 0 {
				m.cursor = 0
			}
			m.adjustScroll()

		case "pgdown", "ctrl+d":
			m.cursor += 10
			if m.cursor >= len(m.filteredItems) {
				m.cursor = len(m.filteredItems) - 1
				if m.cursor < 0 {
					m.cursor = 0
				}
			}
			m.adjustScroll()

		case "o":
			if len(m.filteredItems) > 0 && m.cursor < len(m.filteredItems) {
				m.openInExplorer(m.filteredItems[m.cursor].Module.Path)
			}

		case "?", "h":
			m.showHelp = true

		case "e":
			m.showErrors = true

		case "/":
			// Enter filter mode
			m.filterMode = true
			m.filterInput = ""
			return m, nil

		case "s":
			// Cycle through sort options
			sortOptions := []string{"size", "date", "name", "path"}
			currentIndex := 0
			for i, opt := range sortOptions {
				if m.config.SortBy == opt {
					currentIndex = i
					break
				}
			}
			nextIndex := (currentIndex + 1) % len(sortOptions)
			m.config.SortBy = sortOptions[nextIndex]
			m.keepCursorOnItem(m.sortItems)
			return m, nil

		case "x":
			// Toggle selection for current item
			if len(m.filteredItems) > 0 && m.cursor < len(m.filteredItems) {
				item := m.filteredItems[m.cursor]
				if item.deletable() {
					item.Selected = !item.Selected
					// Move to next item
					if m.cursor < len(m.filteredItems)-1 {
						m.cursor++
						m.adjustScroll()
					}
				}
			}
			return m, nil

		case "a":
			// Select all visible items
			for _, item := range m.filteredItems {
				if item.deletable() {
					item.Selected = true
				}
			}
			return m, nil

		case "A":
			// Deselect all items, including any hidden by the filter
			for _, item := range m.items {
				item.Selected = false
			}
			return m, nil

		case "d":
			// Delete all selected items, once confirmed
			m.pendingDelete = m.selectedItems()
			return m, nil
		}

	case *scanner.NodeModule:
		// Add new item
		item := &ListItem{
			Module: msg,
			State:  StateNormal,
		}
		m.items = append(m.items, item)
		m.totalSize += msg.Size
		m.keepCursorOnItem(func() {
			m.sortItems()
			m.applyFilter()
		})
		if m.config.DeleteAll && !m.quitting {
			if !msg.IsRisky {
				return m, tea.Batch(m.waitForResults(), m.deleteItems([]*ListItem{item}))
			}
			// Leave risky folders selected for the user to confirm
			item.Selected = true
		}
		return m, m.waitForResults()

	case deletedMsg:
		if msg.err != nil {
			msg.item.State = StateError
			msg.item.Error = msg.err.Error()
			// Add error to errors list for display
			m.errors = append(m.errors, fmt.Sprintf("%s: %v", filepath.Base(msg.item.Module.Path), msg.err))
			// Keep only last 10 errors
			if len(m.errors) > 10 {
				m.errors = m.errors[len(m.errors)-10:]
			}
		} else {
			msg.item.State = StateDeleted
			m.freedSpace += msg.item.Module.Size
			m.totalSize -= msg.item.Module.Size
		}
		if m.quitting && m.deletingCount() == 0 {
			return m, tea.Quit
		}
		return m, nil

	case scanCompleteMsg:
		m.scanning = false
		if m.scanDuration == 0 {
			m.scanDuration = time.Since(m.scanStartTime)
		}
		return m, nil

	case tickMsg:
		// Update progress bar animation and force redraw
		if m.scanning {
			return m, tickCmd()
		}
		// Stop ticking when scan is complete
		return m, nil
	}

	return m, nil
}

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
			releaseable := FormatBytes(m.totalSize, m.config.SizeUnit)
			stats := fmt.Sprintf("Releaseable space: %s",
				lipgloss.NewStyle().Foreground(lipgloss.Color("226")).Render(releaseable))
			logoLines = append(logoLines, fmt.Sprintf("%s   %s",
				lipgloss.NewStyle().Foreground(lipgloss.Color("69")).Render(line),
				stats))
		case 3:
			// Add space saved
			saved := FormatBytes(m.freedSpace, m.config.SizeUnit)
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
		displayPath := item.Module.Path
		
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
		size := FormatBytes(item.Module.Size, m.config.SizeUnit)
		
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
			if runes := []rune(err); len(runes) > max(m.width-4, 20) {
				err = string(runes[:max(m.width-7, 17)]) + "..."
			}
			b.WriteString("  " + err + "\n")
		}
	}
	b.WriteString("\nPress any key to return")
	return b.String()
}

func (m *Model) renderFilterInput() string {
	prompt := lipgloss.NewStyle().
		Foreground(lipgloss.Color("226")).
		Bold(true).
		Render("Filter: ")
	
	input := lipgloss.NewStyle().
		Foreground(lipgloss.Color("255")).
		Render(m.filterInput)
	
	cursor := lipgloss.NewStyle().
		Background(lipgloss.Color("226")).
		Foreground(lipgloss.Color("0")).
		Render(" ")
	
	hint := lipgloss.NewStyle().
		Foreground(lipgloss.Color("240")).
		Render("  (ESC to cancel, ENTER to apply)")
	
	return prompt + input + cursor + hint
}

func (m *Model) adjustScroll() {
	visibleHeight := m.height - 11
	if m.scanning {
		visibleHeight -= 2
	}
	if visibleHeight < 1 {
		visibleHeight = 1
	}
	
	if m.cursor < m.scrollOffset {
		m.scrollOffset = m.cursor
	} else if m.cursor >= m.scrollOffset+visibleHeight {
		m.scrollOffset = m.cursor - visibleHeight + 1
	}
}

func (m *Model) sortItems() {
	sortBy(m.items, m.config.SortBy)
	sortBy(m.filteredItems, m.config.SortBy)
}

func sortBy(items []*ListItem, key string) {
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i].Module, items[j].Module
		switch key {
		case "size":
			return a.Size > b.Size
		case "name":
			return a.ParentName < b.ParentName
		case "path":
			return a.Path < b.Path
		case "date":
			return a.LastModified.After(b.LastModified)
		}
		return false
	})
}

// deleteItem captures the item itself, because sorting changes list indexes
// while the delete is running.
func (m *Model) deleteItem(item *ListItem) tea.Cmd {
	del, path := m.deleter, item.Module.Path
	return func() tea.Msg {
		return deletedMsg{item: item, err: del.Delete(path)}
	}
}

// keepCursorOnItem runs a change that reorders the list, then moves the cursor
// back to the item it was on so a keypress cannot act on a different one.
func (m *Model) keepCursorOnItem(change func()) {
	var current *ListItem
	if m.cursor < len(m.filteredItems) {
		current = m.filteredItems[m.cursor]
	}
	change()
	for i, item := range m.filteredItems {
		if item == current {
			m.cursor = i
			break
		}
	}
	m.adjustScroll()
}

func (m *Model) openInExplorer(path string) {
	parentDir := filepath.Dir(path)
	
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("explorer", parentDir)
	case "darwin":
		cmd = exec.Command("open", parentDir)
	default:
		cmd = exec.Command("xdg-open", parentDir)
	}
	
	go cmd.Run()
}

// Helper functions

// FormatBytes formats a size in the given unit: auto, mb or gb
func FormatBytes(bytes int64, sizeUnit string) string {
	switch sizeUnit {
	case "mb":
		return fmt.Sprintf("%.2f MB", float64(bytes)/(1<<20))
	case "gb":
		return fmt.Sprintf("%.2f GB", float64(bytes)/(1<<30))
	}

	const unit = 1024
	if bytes < unit {
		return fmt.Sprintf("%d B", bytes)
	}
	
	div, exp := int64(unit), 0
	for n := bytes / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	
	return fmt.Sprintf("%.2f %cB", float64(bytes)/float64(div), "KMGTPE"[exp])
}

// Messages
type scanCompleteMsg struct{}

type deletedMsg struct {
	item *ListItem
	err  error
}

type tickMsg time.Time

// Commands
func (m Model) waitForResults() tea.Cmd {
	return func() tea.Msg {
		nm, ok := <-m.results
		if !ok {
			return nil  // Channel closed, sizes all calculated
		}
		return nm
	}
}

func tickCmd() tea.Cmd {
	return tea.Tick(100*time.Millisecond, func(t time.Time) tea.Msg {
		return tickMsg(t)
	})
}

func (m Model) waitForScanComplete() tea.Cmd {
	return func() tea.Msg {
		// Wait for scan complete signal
		_, ok := <-m.scanner.GetScanComplete()
		if ok {
			return scanCompleteMsg{}
		}
		return nil
	}
}

// selectedItems returns every selected item, including any hidden by the filter
func (m *Model) selectedItems() []*ListItem {
	var selected []*ListItem
	for _, item := range m.items {
		if item.Selected && item.deletable() {
			selected = append(selected, item)
		}
	}
	return selected
}

func (m *Model) deletingCount() int {
	count := 0
	for _, item := range m.items {
		if item.State == StateDeleting {
			count++
		}
	}
	return count
}

func (m *Model) deleteItems(items []*ListItem) tea.Cmd {
	var cmds []tea.Cmd
	for _, item := range items {
		item.State = StateDeleting
		item.Selected = false
		cmds = append(cmds, m.deleteItem(item))
	}
	return tea.Batch(cmds...)
}

func (m Model) handleConfirmInput(key tea.KeyMsg) (tea.Model, tea.Cmd) {
	items := m.pendingDelete
	m.pendingDelete = nil

	if key.String() == "y" || key.String() == "Y" {
		return m, m.deleteItems(items)
	}
	return m, nil // Any other key cancels
}

func (m *Model) confirmPrompt() string {
	const keys = "y = yes, any other key = cancel"
	if len(m.pendingDelete) == 1 {
		module := m.pendingDelete[0].Module
		if module.IsRisky {
			return fmt.Sprintf(" Delete RISKY folder (%s)? %s: %s ", module.RiskReason, keys, module.Path)
		}
		return fmt.Sprintf(" Delete folder? %s: %s ", keys, module.Path)
	}

	risky := 0
	for _, item := range m.pendingDelete {
		if item.Module.IsRisky {
			risky++
		}
	}
	return fmt.Sprintf(" Delete %d folders (%d risky)? %s ", len(m.pendingDelete), risky, keys)
}

func (m Model) handleFilterInput(key tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch key.String() {
	case "esc":
		// Exit filter mode
		m.filterMode = false
		m.filterInput = ""
		m.applyFilter()
		return m, nil
		
	case "enter":
		// Apply filter and exit filter mode
		m.filterMode = false
		m.applyFilter()
		return m, nil
		
	case "backspace":
		if runes := []rune(m.filterInput); len(runes) > 0 {
			m.filterInput = string(runes[:len(runes)-1])
			m.applyFilter()
		}
		return m, nil
		
	default:
		// Add character to filter
		if (key.Type == tea.KeyRunes || key.Type == tea.KeySpace) && !key.Alt {
			m.filterInput += string(key.Runes)
			m.applyFilter()
		}
		return m, nil
	}
}

func (m *Model) applyFilter() {
	if m.filterInput == "" {
		// No filter, show all items
		m.filteredItems = m.items
	} else {
		// Apply filter
		m.filteredItems = make([]*ListItem, 0)
		filterLower := strings.ToLower(m.filterInput)
		
		for _, item := range m.items {
			pathLower := strings.ToLower(item.Module.Path)
			if strings.Contains(pathLower, filterLower) {
				m.filteredItems = append(m.filteredItems, item)
			}
		}
	}
	
	// Reset cursor if it's out of bounds
	if m.cursor >= len(m.filteredItems) {
		if len(m.filteredItems) > 0 {
			m.cursor = len(m.filteredItems) - 1
		} else {
			m.cursor = 0
		}
	}
	
	// Reset scroll
	m.scrollOffset = 0
}