package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/divslingerx/dirpurge/internal/config"
	"github.com/divslingerx/dirpurge/internal/scanner"
)

func newTestModel() Model {
	cfg := config.NewConfig()
	s := scanner.New(cfg)
	m := *newModel(make(chan *scanner.NodeModule), s, cfg)
	m.width, m.height = 120, 40
	return m
}

func update(m Model, msg tea.Msg) (Model, tea.Cmd) {
	next, cmd := m.Update(msg)
	return next.(Model), cmd
}

// press sends each key in turn and returns the last command.
func press(m Model, keys ...string) (Model, tea.Cmd) {
	var cmd tea.Cmd
	for _, k := range keys {
		msg := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
		if k == "enter" {
			msg = tea.KeyMsg{Type: tea.KeyEnter}
		}
		m, cmd = update(m, msg)
	}
	return m, cmd
}

// finish runs a delete command, including batches, and feeds back its messages.
func finish(m Model, cmd tea.Cmd) Model {
	if cmd == nil {
		return m
	}
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		for _, c := range batch {
			m = finish(m, c)
		}
		return m
	}
	m, _ = update(m, msg)
	return m
}

// addDirs creates real directories, listed largest first, and adds them to m.
func addDirs(t *testing.T, m Model, risky bool, names ...string) (Model, map[string]string) {
	t.Helper()
	root := t.TempDir()
	paths := map[string]string{}
	for i, name := range names {
		p := filepath.Join(root, name)
		if err := os.Mkdir(p, 0o755); err != nil {
			t.Fatal(err)
		}
		paths[name] = p
		nm := &scanner.NodeModule{Path: p, ParentName: name, Size: int64(1000 - i), IsRisky: risky}
		if risky {
			nm.RiskReason = "System directory"
		}
		m, _ = update(m, nm)
	}
	return m, paths
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func stateOf(m Model, path string) ItemState {
	for _, item := range m.items {
		if item.Module.Path == path {
			return item.State
		}
	}
	return -1
}

func TestDelete_TargetsChosenItemWhenSortedBeforeDeleteRuns(t *testing.T) {
	m, paths := addDirs(t, newTestModel(), false, "c", "b", "a")
	m, del := press(m, " ")
	m, _ = press(m, "s", "s") // size -> date -> name
	m = finish(m, del)

	if exists(paths["c"]) || !exists(paths["a"]) || !exists(paths["b"]) {
		t.Errorf("exists: a=%v b=%v c=%v, want only c deleted",
			exists(paths["a"]), exists(paths["b"]), exists(paths["c"]))
	}
	if got := stateOf(m, paths["c"]); got != StateDeleted {
		t.Errorf("state of c = %d, want StateDeleted", got)
	}
}

func TestDelete_MarksChosenItemWhenSortedDuringDelete(t *testing.T) {
	m, paths := addDirs(t, newTestModel(), false, "c", "b", "a")
	m, del := press(m, " ")
	msg := del()
	m, _ = press(m, "s", "s")
	m, _ = update(m, msg)

	if got := stateOf(m, paths["c"]); got != StateDeleted {
		t.Errorf("state of c = %d, want StateDeleted", got)
	}
	if got := stateOf(m, paths["a"]); got != StateNormal {
		t.Errorf("state of a = %d, want StateNormal", got)
	}
}

func TestCursor_StaysOnItemWhenNewResultArrives(t *testing.T) {
	m, paths := addDirs(t, newTestModel(), false, "b", "a")
	m, _ = update(m, &scanner.NodeModule{Path: "/new/biggest", Size: 1 << 30})
	if got := m.filteredItems[m.cursor].Module.Path; got != paths["b"] {
		t.Errorf("cursor moved to %s, want %s", got, paths["b"])
	}
}

func TestBatchDelete_ExcludesItemsClearedWhileFiltered(t *testing.T) {
	m, paths := addDirs(t, newTestModel(), false, "keepme", "purge")
	m, _ = press(m, "a", "/", "p", "u", "r", "g", "e", "enter", "A", "x")
	if !strings.Contains(m.View(), "Selected: 1") {
		t.Error("view does not show Selected: 1")
	}
	m, del := press(m, "d", "y")
	m = finish(m, del)

	if !exists(paths["keepme"]) || stateOf(m, paths["keepme"]) != StateNormal {
		t.Error("deselected item was deleted")
	}
	if exists(paths["purge"]) {
		t.Error("selected item was not deleted")
	}
}

func TestSelectionCount_IncludesItemsHiddenByFilter(t *testing.T) {
	m, _ := addDirs(t, newTestModel(), false, "keepme", "purge")
	m, _ = press(m, "a", "/", "p", "u", "r", "g", "e", "enter", "a")
	if !strings.Contains(m.View(), "Selected: 2") {
		t.Error("view does not count the selected item hidden by the filter")
	}
}

func TestRiskyItem_IsMarked(t *testing.T) {
	m, _ := addDirs(t, newTestModel(), true, "app")
	if !strings.Contains(m.View(), "⚠") {
		t.Error("risky item has no warning marker")
	}
	m, _ = addDirs(t, newTestModel(), false, "app")
	if strings.Contains(m.View(), "⚠") {
		t.Error("safe item has a warning marker")
	}
}

func TestRiskyItem_DeleteNeedsConfirmation(t *testing.T) {
	m, paths := addDirs(t, newTestModel(), true, "app")

	m, cmd := press(m, " ")
	if cmd != nil || stateOf(m, paths["app"]) != StateNormal {
		t.Fatal("risky item was deleted without confirmation")
	}
	if !strings.Contains(m.View(), "System directory") {
		t.Error("prompt does not show the risk reason")
	}

	m, cmd = press(m, "n")
	if cmd != nil || stateOf(m, paths["app"]) != StateNormal {
		t.Fatal("cancelling still started a delete")
	}

	m, cmd = press(m, " ", "y")
	m = finish(m, cmd)
	if exists(paths["app"]) || stateOf(m, paths["app"]) != StateDeleted {
		t.Error("confirmed delete did not remove the item")
	}
}

func TestBatchDelete_NeedsConfirmation(t *testing.T) {
	m, paths := addDirs(t, newTestModel(), false, "a", "b")
	m, cmd := press(m, "a", "d")
	if cmd != nil || stateOf(m, paths["a"]) != StateNormal {
		t.Fatal("batch was deleted without confirmation")
	}
	m, cmd = press(m, "y")
	finish(m, cmd)
	if exists(paths["a"]) || exists(paths["b"]) {
		t.Error("confirmed batch was not deleted")
	}
}

// receive delivers a scan result and runs the command it triggers.
func receive(m Model, nm *scanner.NodeModule) Model {
	done := make(chan *scanner.NodeModule)
	close(done) // Let the "wait for next result" command return immediately
	m.results = done
	m, cmd := update(m, nm)
	return finish(m, cmd)
}

func TestDeleteAll_DeletesSafeFoldersAsFound(t *testing.T) {
	for _, tc := range []struct {
		name              string
		deleteAll, dryRun bool
		wantExists        bool
		wantState         ItemState
	}{
		{"enabled", true, false, false, StateDeleted},
		{"dry run", true, true, true, StateDeleted},
		{"disabled", false, false, true, StateNormal},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cfg := config.NewConfig()
			cfg.DeleteAll, cfg.DryRun = tc.deleteAll, tc.dryRun
			m := *newModel(nil, scanner.New(cfg), cfg)
			dir := t.TempDir()

			m = receive(m, &scanner.NodeModule{Path: dir, Size: 1})

			if exists(dir) != tc.wantExists {
				t.Errorf("folder exists = %v, want %v", exists(dir), tc.wantExists)
			}
			if got := stateOf(m, dir); got != tc.wantState {
				t.Errorf("state = %d, want %d", got, tc.wantState)
			}
		})
	}
}

func TestDeleteAll_RiskyFolderIsSelectedButNeedsConfirmation(t *testing.T) {
	m := newTestModel()
	m.config.DeleteAll = true
	dir := t.TempDir()

	m = receive(m, &scanner.NodeModule{Path: dir, Size: 1, IsRisky: true, RiskReason: "System directory"})
	if !exists(dir) || stateOf(m, dir) != StateNormal {
		t.Fatal("risky folder was deleted without confirmation")
	}
	if !strings.Contains(m.View(), "Selected: 1") {
		t.Error("risky folder is not selected for review")
	}

	m, cmd := press(m, "d", "y")
	finish(m, cmd)
	if exists(dir) {
		t.Error("confirmed risky folder was not deleted")
	}
}

// scannerWithError returns a scanner that failed to read its start directory.
func scannerWithError(t *testing.T, cfg *config.Config) *scanner.Scanner {
	t.Helper()
	cfg.Directory = filepath.Join(t.TempDir(), "unreadable-dir")
	s := scanner.New(cfg)
	for range s.Start() {
	}
	return s
}

func TestErrors_AreCountedAndShownOnRequest(t *testing.T) {
	m := newTestModel()
	m.width = 1000 // Do not truncate long temp paths
	m.scanner = scannerWithError(t, m.config)
	m, _ = update(m, deletedMsg{item: &ListItem{Module: &scanner.NodeModule{Path: "/x/vendor"}}, err: os.ErrPermission})

	if !strings.Contains(m.View(), "2 errors") {
		t.Error("main view does not count scan and delete errors")
	}
	m, _ = press(m, "e")
	if v := m.View(); !strings.Contains(v, "unreadable-dir") || !strings.Contains(v, "permission denied") {
		t.Errorf("error view is missing errors:\n%s", v)
	}
	m, _ = press(m, "e")
	if strings.Contains(m.View(), "unreadable-dir") {
		t.Error("error view did not close")
	}
}

func TestErrors_HiddenWhenConfigured(t *testing.T) {
	m := newTestModel()
	m.config.HideErrors = true
	m.scanner = scannerWithError(t, m.config)
	if strings.Contains(m.View(), "1 error") {
		t.Error("error count shown despite HideErrors")
	}
	m, _ = press(m, "e")
	if strings.Contains(m.View(), "unreadable-dir") {
		t.Error("errors shown despite HideErrors")
	}
}

func TestCtrlC_QuitsFromEveryMode(t *testing.T) {
	for _, mode := range []string{"", "/", "?", "e"} {
		m := newTestModel()
		if mode != "" {
			m, _ = press(m, mode)
		}
		_, cmd := update(m, tea.KeyMsg{Type: tea.KeyCtrlC})
		if cmd == nil {
			t.Errorf("mode %q: ctrl+c did nothing", mode)
		} else if _, ok := cmd().(tea.QuitMsg); !ok {
			t.Errorf("mode %q: ctrl+c did not quit", mode)
		}
	}
}

func TestFilter_HandlesNonASCII(t *testing.T) {
	m := newTestModel()
	m, _ = press(m, "/", "c", "é", "ü")
	m, _ = update(m, tea.KeyMsg{Type: tea.KeyBackspace})
	if m.filterInput != "cé" {
		t.Errorf("filter = %q, want %q", m.filterInput, "cé")
	}
}

func TestSizeUnit_IsApplied(t *testing.T) {
	for unit, want := range map[string]string{"auto": "1.50 GB", "mb": "1536.00 MB", "gb": "1.50 GB"} {
		m := newTestModel()
		m.config.SizeUnit = unit
		m, _ = update(m, &scanner.NodeModule{Path: "/x/vendor", Size: 3 << 29})
		if strings.Count(m.View(), want) != 2 { // Total and row
			t.Errorf("unit %s: view does not show %s twice", unit, want)
		}
	}
}

func TestBgColor_ChangesHighlight(t *testing.T) {
	m := newTestModel()
	blue := m.highlightStyle().GetBackground()
	m.config.BgColor = "red"
	if m.highlightStyle().GetBackground() == blue {
		t.Error("highlight did not change with BgColor")
	}
}

func TestEmptyResult_NamesTargets(t *testing.T) {
	m := newTestModel()
	m.config.TargetFolders = []string{"vendor", "target"}
	m, _ = update(m, scanCompleteMsg{})
	if !strings.Contains(m.View(), "No vendor, target found") {
		t.Error("message does not name the targets")
	}
}

func TestLongPath_IsTruncatedOnCharacterBoundary(t *testing.T) {
	m := newTestModel()
	for i := range 3 { // Cover each byte alignment of a 3-byte character
		m, _ = update(m, &scanner.NodeModule{Path: "/" + strings.Repeat("x", i) + strings.Repeat("日", 100), Size: 1})
	}
	if !utf8.ValidString(m.View()) {
		t.Error("truncated path is not valid UTF-8")
	}
}

func isQuit(cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}
	_, ok := cmd().(tea.QuitMsg)
	return ok
}

func TestQuit_WaitsForRunningDeletes(t *testing.T) {
	m, _ := addDirs(t, newTestModel(), false, "a", "b")
	m, delA := press(m, " ")
	m, delB := press(m, "j", " ")

	m, cmd := press(m, "q")
	if cmd != nil {
		t.Fatal("q did not wait for running deletes")
	}
	if !strings.Contains(m.View(), "Finishing 2 delete(s)") {
		t.Error("view does not say deletes are finishing")
	}
	if m, cmd = update(m, delA()); isQuit(cmd) {
		t.Fatal("quit while a delete was still running")
	}
	if _, cmd = update(m, delB()); !isQuit(cmd) {
		t.Error("did not quit after the last delete")
	}
}

func TestQuit_StartsNoNewDeletesWhileFinishing(t *testing.T) {
	m, paths := addDirs(t, newTestModel(), false, "a", "b")
	m, _ = press(m, " ", "q")
	m.config.DeleteAll = true

	m, cmd := press(m, "j", " ")
	if cmd != nil || stateOf(m, paths["b"]) != StateNormal {
		t.Error("a key started a delete while quitting")
	}
	late := t.TempDir()
	m, _ = update(m, &scanner.NodeModule{Path: late, Size: 1})
	if stateOf(m, late) != StateNormal {
		t.Error("delete-all started a delete while quitting")
	}
	if _, cmd = update(m, tea.KeyMsg{Type: tea.KeyCtrlC}); !isQuit(cmd) {
		t.Error("ctrl+c did not quit immediately")
	}
}

func TestQuit_IsImmediateWhenNothingIsDeleting(t *testing.T) {
	if _, cmd := press(newTestModel(), "q"); !isQuit(cmd) {
		t.Error("q did not quit")
	}
}

func TestScroll_KeepsRowWhenNewResultArrives(t *testing.T) {
	m := newTestModel()
	for i := range 100 {
		m, _ = update(m, &scanner.NodeModule{Path: fmt.Sprintf("/p%d", i), Size: int64(1000 - i)})
	}
	for range 60 {
		m, _ = press(m, "j")
	}
	for range 5 {
		m, _ = press(m, "k") // Move off the bottom row
	}
	row := m.cursor - m.scrollOffset

	m, _ = update(m, &scanner.NodeModule{Path: "/new", Size: 5000})
	if got := m.cursor - m.scrollOffset; got != row {
		t.Errorf("cursor moved from screen row %d to %d", row, got)
	}
}

func TestFilter_KeepsCursorVisible(t *testing.T) {
	m := newTestModel()
	for i := range 100 {
		m, _ = update(m, &scanner.NodeModule{Path: fmt.Sprintf("/p%d", i), Size: int64(1000 - i)})
	}
	m, _ = press(m, "G", "/", "p")
	if m.cursor-m.scrollOffset >= m.height {
		t.Errorf("cursor %d is off screen at scroll offset %d", m.cursor, m.scrollOffset)
	}
}

func TestNames_AreEscaped(t *testing.T) {
	m := newTestModel()
	m, _ = update(m, &scanner.NodeModule{Path: "/a\x1b]0;x/vendor", Size: 1, IsRisky: true})
	if strings.Contains(m.View(), "\x1b]0;") {
		t.Error("list prints raw control characters")
	}
	m, _ = press(m, " ")
	if strings.Contains(m.View(), "\x1b]0;") {
		t.Error("confirmation prompt prints raw control characters")
	}
}

func TestEsc_ClearsAppliedFilter(t *testing.T) {
	m := newTestModel()
	for _, path := range []string{"/a/vendor", "/b/vendor"} {
		m, _ = update(m, &scanner.NodeModule{Path: path})
	}
	m, _ = press(m, "/", "b", "/", "enter")
	if len(m.filteredItems) != 1 {
		t.Fatalf("filter shows %d items, want 1", len(m.filteredItems))
	}
	m, _ = update(m, tea.KeyMsg{Type: tea.KeyEsc})
	if len(m.filteredItems) != 2 || m.filterInput != "" {
		t.Errorf("shows %d items with filter %q, want 2 without a filter", len(m.filteredItems), m.filterInput)
	}
	if got := m.filteredItems[m.cursor].Module.Path; got != "/b/vendor" {
		t.Errorf("cursor moved to %s, want /b/vendor", got)
	}
}

func TestFilterMode_KeepsCursorOnItemWhenCleared(t *testing.T) {
	for _, key := range []tea.KeyType{tea.KeyEsc, tea.KeyEnter} {
		m := newTestModel()
		for _, path := range []string{"/a/vendor", "/b/vendor"} {
			m, _ = update(m, &scanner.NodeModule{Path: path})
		}
		// Reopening the filter empties it, so either key then clears it
		m, _ = press(m, "/", "b/", "enter", "/")
		m, _ = update(m, tea.KeyMsg{Type: key})
		if len(m.filteredItems) != 2 {
			t.Fatalf("%v: shows %d items, want 2", key, len(m.filteredItems))
		}
		if got := m.filteredItems[m.cursor].Module.Path; got != "/b/vendor" {
			t.Errorf("%v: cursor moved to %s, want /b/vendor", key, got)
		}
	}
}

func TestResults_StaySortedAndFilteredAsTheyArrive(t *testing.T) {
	for _, key := range []string{"size", "date", "name", "path"} {
		for _, filter := range []string{"", "keep"} {
			m := newTestModel()
			m.config.SortBy, m.filterInput = key, filter
			var want []*ListItem
			for i := range 200 {
				n := i * 37 % 50 // Out of order, with ties
				nm := &scanner.NodeModule{
					Path:         fmt.Sprintf("/%s/%02d", []string{"keep", "drop"}[i%2], n),
					ParentName:   fmt.Sprintf("%02d", n),
					Size:         int64(n),
					LastModified: time.Unix(int64(n), 0),
				}
				m, _ = update(m, nm)
				if strings.Contains(nm.Path, filter) {
					want = append(want, &ListItem{Module: nm})
				}
			}
			sortBy(want, key)
			if len(m.items) != 200 || len(m.filteredItems) != len(want) {
				t.Fatalf("%s/%q: %d items, %d shown; want 200 and %d", key, filter, len(m.items), len(m.filteredItems), len(want))
			}
			for i := range want {
				if m.filteredItems[i].Module != want[i].Module {
					t.Fatalf("%s/%q: wrong item at row %d", key, filter, i)
				}
			}
		}
	}
}

func TestResize_KeepsCursorVisible(t *testing.T) {
	m := newTestModel()
	for n := range 30 {
		m = receive(m, &scanner.NodeModule{Path: fmt.Sprintf("/p/item%02d", n), Size: int64(100 - n)})
	}
	m, _ = press(m, "G")
	m, _ = update(m, tea.WindowSizeMsg{Width: 120, Height: 20})
	if !strings.Contains(m.View(), "item29") {
		t.Error("the row under the cursor is off screen after shrinking the window")
	}
}
