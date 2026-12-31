package tui

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/divslingerx/dirpurge/internal/scanner"
)

// deletable reports whether the item can be selected or deleted
func (i *ListItem) deletable() bool {
	return i.State == StateNormal || i.State == StateError
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.adjustScroll() // A smaller window could hide the row under the cursor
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

		case "esc":
			// Clear an applied filter
			m.filterInput = ""
			m.keepCursorOnItem(m.applyFilter)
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
		m.totalSize += msg.Size
		m.keepCursorOnItem(func() { m.insertItem(item) })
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
		return sortsBefore(items[i], items[j], key)
	})
}

func sortsBefore(x, y *ListItem, key string) bool {
	a, b := x.Module, y.Module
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
}

// insertItem adds a new item at its sorted position, which avoids sorting and
// filtering the whole list again for every result.
func (m *Model) insertItem(item *ListItem) {
	m.items = insertSorted(m.items, item, m.config.SortBy)
	if m.filterInput == "" {
		m.filteredItems = m.items
	} else if m.matchesFilter(item) {
		m.filteredItems = insertSorted(m.filteredItems, item, m.config.SortBy)
	}
}

// insertSorted inserts item into a sorted list, after any items equal to it.
func insertSorted(items []*ListItem, item *ListItem, key string) []*ListItem {
	i := sort.Search(len(items), func(i int) bool { return sortsBefore(item, items[i], key) })
	return slices.Insert(items, i, item)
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
	oldScroll, row := m.scrollOffset, m.cursor-m.scrollOffset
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
	// Keep the cursor on the same screen row, unless the list was at the top,
	// where new items should stay visible
	m.scrollOffset = 0
	if oldScroll > 0 {
		m.scrollOffset = max(0, m.cursor-row)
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
			return nil // Channel closed, sizes all calculated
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
