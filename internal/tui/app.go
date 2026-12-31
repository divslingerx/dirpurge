package tui

import (
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/divslingerx/dirpurge/internal/config"
	"github.com/divslingerx/dirpurge/internal/deleter"
	"github.com/divslingerx/dirpurge/internal/scanner"
)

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
	scanner       *scanner.Scanner
	config        *config.Config
	deleter       *deleter.Deleter
	results       <-chan *scanner.NodeModule
	items         []*ListItem
	filteredItems []*ListItem // Items after filtering
	cursor        int
	scrollOffset  int
	totalSize     int64
	freedSpace    int64
	scanning      bool
	scanStartTime time.Time
	scanDuration  time.Duration
	errors        []string
	width         int
	height        int
	showHelp      bool
	showErrors    bool
	quitting      bool // Waiting for running deletes before exiting
	// Filter state
	filterMode  bool
	filterInput string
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
