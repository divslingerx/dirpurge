package tui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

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

func (m Model) handleFilterInput(key tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch key.String() {
	case "esc":
		// Exit filter mode
		m.filterMode = false
		m.filterInput = ""
		m.keepCursorOnItem(m.applyFilter)
		return m, nil

	case "enter":
		// Apply filter and exit filter mode. An empty one shows all items again
		m.filterMode = false
		m.keepCursorOnItem(m.applyFilter)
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

func (m *Model) matchesFilter(item *ListItem) bool {
	return strings.Contains(strings.ToLower(item.Module.Path), strings.ToLower(m.filterInput))
}

func (m *Model) applyFilter() {
	if m.filterInput == "" {
		// No filter, show all items
		m.filteredItems = m.items
	} else {
		// Apply filter
		m.filteredItems = make([]*ListItem, 0)
		for _, item := range m.items {
			if m.matchesFilter(item) {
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
	m.adjustScroll()
}
