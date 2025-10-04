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
	// Filter state
	filterMode   bool
	filterInput  string
	filterCursor int
	// Selection state
	selectedCount int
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
		if m.showHelp {
			m.showHelp = false
			return m, nil
		}

		// Handle filter mode input
		if m.filterMode {
			return m.handleFilterInput(msg)
		}

		switch msg.String() {
		case "ctrl+c", "q":
			m.scanner.Stop()
			return m, tea.Quit

		case " ", "delete":
			if len(m.filteredItems) > 0 && m.cursor < len(m.filteredItems) {
				if m.filteredItems[m.cursor].State == StateNormal || m.filteredItems[m.cursor].State == StateError {
					m.filteredItems[m.cursor].State = StateDeleting
					// Find the actual index in the original items list
					for i, item := range m.items {
						if item == m.filteredItems[m.cursor] {
							return m, m.deleteItem(i)
						}
					}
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
			m.showHelp = !m.showHelp

		case "/":
			// Enter filter mode
			m.filterMode = true
			m.filterInput = ""
			m.filterCursor = 0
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
			m.sortItems()
			return m, nil

		case "x":
			// Toggle selection for current item
			if len(m.filteredItems) > 0 && m.cursor < len(m.filteredItems) {
				item := m.filteredItems[m.cursor]
				if item.State == StateNormal || item.State == StateError {
					item.Selected = !item.Selected
					if item.Selected {
						m.selectedCount++
					} else {
						m.selectedCount--
					}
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
			m.selectedCount = 0
			for _, item := range m.filteredItems {
				if item.State == StateNormal || item.State == StateError {
					item.Selected = true
					m.selectedCount++
				}
			}
			return m, nil

		case "A":
			// Deselect all items
			for _, item := range m.filteredItems {
				item.Selected = false
			}
			m.selectedCount = 0
			return m, nil

		case "d":
			// Delete all selected items
			if m.selectedCount > 0 {
				return m, m.deleteSelected()
			}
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
		m.sortItems()
		m.applyFilter()
		return m, m.waitForResults()

	case deletedMsg:
		if msg.index < len(m.items) {
			if msg.err != nil {
				m.items[msg.index].State = StateError
				m.items[msg.index].Error = msg.err.Error()
				// Add error to errors list for display
				m.errors = append(m.errors, fmt.Sprintf("%s: %v", filepath.Base(m.items[msg.index].Module.Path), msg.err))
				// Keep only last 10 errors
				if len(m.errors) > 10 {
					m.errors = m.errors[len(m.errors)-10:]
				}
			} else {
				m.items[msg.index].State = StateDeleted
				m.items[msg.index].Selected = false // Clear selection on delete
				m.freedSpace += m.items[msg.index].Module.Size
				m.totalSize -= m.items[msg.index].Module.Size
			}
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

	var b strings.Builder

	// Logo with inline stats
	var logoLines []string
	for i, line := range strings.Split(logo, "\n") {
		if line == "" {
			continue
		}
		// Add stats on specific lines
		switch i {
case 1:
			// Add error count if any
			if len(m.errors) > 0 {
				errorInfo := lipgloss.NewStyle().
					Foreground(lipgloss.Color("196")).
					Render(fmt.Sprintf("%d errors. 'e' to see", len(m.errors)))
				logoLines = append(logoLines, fmt.Sprintf("%s   %s",
					lipgloss.NewStyle().Foreground(lipgloss.Color("69")).Render(line),
					errorInfo))
			} else {
				logoLines = append(logoLines, lipgloss.NewStyle().Foreground(lipgloss.Color("69")).Render(line))
			}
		case 2:
			// Add releaseable space
			releaseable := formatBytes(m.totalSize)
			stats := fmt.Sprintf("Releaseable space: %s",
				lipgloss.NewStyle().Foreground(lipgloss.Color("226")).Render(releaseable))
			logoLines = append(logoLines, fmt.Sprintf("%s   %s",
				lipgloss.NewStyle().Foreground(lipgloss.Color("69")).Render(line),
				stats))
		case 3:
			// Add space saved
			saved := formatBytes(m.freedSpace)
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
	if m.filterInput != "" || m.selectedCount > 0 {
		var statusParts []string
		
		if m.filterInput != "" {
			filterInfo := fmt.Sprintf("Filter: \"%s\" (%d/%d matches)", 
				m.filterInput, len(m.filteredItems), len(m.items))
			statusParts = append(statusParts, lipgloss.NewStyle().
				Foreground(lipgloss.Color("226")).
				Render(filterInfo))
		}
		
		if m.selectedCount > 0 {
			selInfo := fmt.Sprintf("Selected: %d", m.selectedCount)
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
	if m.selectedCount > 0 {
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
		// Show helpful message when nothing found
		return lipgloss.NewStyle().Foreground(lipgloss.Color("240")).Render("  No node_modules found in the scanned directories\n\n") +
			lipgloss.NewStyle().Foreground(lipgloss.Color("241")).Render("  Try:\n") +
			lipgloss.NewStyle().Foreground(lipgloss.Color("241")).Render("  • Running from a different directory\n") +
			lipgloss.NewStyle().Foreground(lipgloss.Color("241")).Render("  • Using -f flag to scan from home directory\n") +
			lipgloss.NewStyle().Foreground(lipgloss.Color("241")).Render("  • Using -t flag to search for other folders (vendor, .cache, etc.)")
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
		if len(displayPath) > maxPathWidth {
			displayPath = "..." + displayPath[len(displayPath)-(maxPathWidth-3):]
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
		size := formatBytes(item.Module.Size)
		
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
			row = fmt.Sprintf("%s%s %-*s %6s %8s", prefix, statusText, maxPathWidth-4, displayPath, lastMod, size)
		case StateDeleted:
			statusText = lipgloss.NewStyle().
				Foreground(lipgloss.Color("46")).
				Render("[DELETED]")
			// Format the deleted row with strikethrough
			pathSection := fmt.Sprintf("%-*s %6s %8s", maxPathWidth-4, displayPath, lastMod, size)
			row = fmt.Sprintf("%s%s    %s", prefix, statusText, 
				lipgloss.NewStyle().
					Foreground(lipgloss.Color("240")).
					Strikethrough(true).
					Render(pathSection))
		case StateError:
			statusText = lipgloss.NewStyle().
				Foreground(lipgloss.Color("196")).
				Render("[ERROR]")
			row = fmt.Sprintf("%s%s      %-*s %6s %8s", prefix, statusText, maxPathWidth-4, displayPath, lastMod, size)
		default:
			row = fmt.Sprintf("%s             %-*s %6s %8s", prefix, maxPathWidth-4, displayPath, lastMod, size)
		}
		
		// Apply cursor highlighting (blue background) only for non-deleted items
		if i == m.cursor && item.State != StateDeleted {
			row = lipgloss.NewStyle().
				Background(lipgloss.Color("33")).
				Foreground(lipgloss.Color("255")).
				Render(row)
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
  Space, Del   Delete selected folder
  PgUp/PgDn    Page up/down
  Home/End     Jump to first/last
  /            Filter results
  ESC          Clear filter
  s            Cycle sort (size/date/name/path)
  x            Toggle selection
  a/A          Select all / none
  d            Delete selected items
  o            Open in file explorer
  q, Ctrl+C    Quit
  ?            Toggle this help

Press ? to return`
	
	return lipgloss.NewStyle().
		Padding(2).
		Foreground(lipgloss.Color("252")).
		Render(help)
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
	switch m.config.SortBy {
	case "size":
		sort.Slice(m.items, func(i, j int) bool {
			return m.items[i].Module.Size > m.items[j].Module.Size
		})
	case "name":
		sort.Slice(m.items, func(i, j int) bool {
			return m.items[i].Module.ParentName < m.items[j].Module.ParentName
		})
	case "path":
		sort.Slice(m.items, func(i, j int) bool {
			return m.items[i].Module.Path < m.items[j].Module.Path
		})
	case "date":
		sort.Slice(m.items, func(i, j int) bool {
			return m.items[i].Module.LastModified.After(m.items[j].Module.LastModified)
		})
	}
	// Also sort filtered items
	if m.filteredItems != nil {
		switch m.config.SortBy {
		case "size":
			sort.Slice(m.filteredItems, func(i, j int) bool {
				return m.filteredItems[i].Module.Size > m.filteredItems[j].Module.Size
			})
		case "name":
			sort.Slice(m.filteredItems, func(i, j int) bool {
				return m.filteredItems[i].Module.ParentName < m.filteredItems[j].Module.ParentName
			})
		case "path":
			sort.Slice(m.filteredItems, func(i, j int) bool {
				return m.filteredItems[i].Module.Path < m.filteredItems[j].Module.Path
			})
		case "date":
			sort.Slice(m.filteredItems, func(i, j int) bool {
				return m.filteredItems[i].Module.LastModified.After(m.filteredItems[j].Module.LastModified)
			})
		}
	}
}

func (m *Model) deleteItem(index int) tea.Cmd {
	return func() tea.Msg {
		if index >= len(m.items) {
			return nil
		}
		
		item := m.items[index]
		err := m.deleter.Delete(item.Module.Path)
		
		return deletedMsg{
			index: index,
			err:   err,
		}
	}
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

func formatBytes(bytes int64) string {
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
	index int
	err   error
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

func (m *Model) deleteSelected() tea.Cmd {
	var cmds []tea.Cmd
	
	// Mark all selected items as deleting
	for i, item := range m.items {
		if item.Selected && (item.State == StateNormal || item.State == StateError) {
			item.State = StateDeleting
			item.Selected = false
			cmds = append(cmds, m.deleteItem(i))
		}
	}
	
	m.selectedCount = 0
	
	if len(cmds) == 0 {
		return nil
	}
	
	return tea.Batch(cmds...)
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
		if len(m.filterInput) > 0 {
			m.filterInput = m.filterInput[:len(m.filterInput)-1]
			m.applyFilter()
		}
		return m, nil
		
	case "left":
		if m.filterCursor > 0 {
			m.filterCursor--
		}
		return m, nil
		
	case "right":
		if m.filterCursor < len(m.filterInput) {
			m.filterCursor++
		}
		return m, nil
		
	default:
		// Add character to filter
		if len(key.String()) == 1 {
			m.filterInput += key.String()
			m.filterCursor = len(m.filterInput)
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