package tui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/jaylen/factorio-modpackmanager/internal/config"
	"github.com/jaylen/factorio-modpackmanager/internal/factorio"
	"github.com/jaylen/factorio-modpackmanager/internal/pack"
	"github.com/jaylen/factorio-modpackmanager/internal/pool"
	"github.com/jaylen/factorio-modpackmanager/internal/portal"
	"github.com/jaylen/factorio-modpackmanager/internal/resolver"
)

type paneFocus int

const (
	focusPacks paneFocus = iota
	focusRight
)

type rightTab int

const (
	tabInstalled rightTab = iota
	tabPortal
	tabHealth
	tabSettings
	tabDeps
)

type modalKind int

const (
	modalNone modalKind = iota
	modalNewPack
	modalClonePack
	modalAddLocal
	modalImport
	modalExport
	modalEditSetting
	modalRollbackMod
	modalSnapshots
	modalPool
	modalWhyMod
	modalUpdatePreview
	modalDiagnose
	modalConfirmDeletePack
	modalConfirmRemoveMod
	modalHelp
)

type statusLevel int

const (
	statusInfo statusLevel = iota
	statusSuccess
	statusWarn
	statusErr
)

// Async Bubble Tea messages.
type catalogSyncedMsg struct {
	count   int
	fetched bool
	err     error
}

type installDoneMsg struct {
	modName string
	res     *pack.InstallResult
	err     error
}

type updateDoneMsg struct {
	updated  []string
	statuses []pack.UpdateStatus
	err      error
}

type importDoneMsg struct {
	summary *pack.ImportSummary
	err     error
}

type progressUpdateMsg struct {
	done  int
	total int
	item  string
}

type snapshotCreatedMsg struct {
	snap *pack.Snapshot
	err  error
}

type snapshotRestoredMsg struct {
	snapID string
	mf     *pack.Manifest
	warns  []string
	err    error
}

type importDirDoneMsg struct {
	mf    *pack.Manifest
	warns []string
	err   error
}

type cloneDoneMsg struct {
	mf  *pack.Manifest
	err error
}

type exportDoneMsg struct {
	packName string
	outPath  string
	err      error
}

type activateDoneMsg struct {
	packName string
	backup   string
	err      error
}

type updateCheckDoneMsg struct {
	packID   string
	statuses []pack.UpdateStatus
	err      error
}

type poolOptimizedMsg struct {
	summary *pool.OptimizeSummary
	err     error
}

type poolPrunedMsg struct {
	removed      int
	keptRetained int
	freed        int64
	err          error
}

// Model is the main Bubble Tea model for FMM.
type Model struct {
	mgr    *pack.Manager
	width  int
	height int

	focus paneFocus
	tab   rightTab

	// Packs pane state
	packs       []pack.PackSummary
	packCursor  int
	currentMF   *pack.Manifest
	packMods    []pack.ModEntry
	filteredMod []pack.ModEntry
	modCursor   int
	modFilter   textinput.Model
	filtering   bool
	health      *resolver.CheckReport
	scanWarns   []string

	// Portal browser & pool state
	cacheStats   portal.CacheStats
	poolStats    pool.Stats
	portalInput  textinput.Model
	portalTyping bool
	portalSort   string
	portalMods   []portal.ModSummary
	portalTotal  int
	portalCursor int

	// Mod settings (mod-settings.dat) tab state
	modSettings       *factorio.ModSettingsFile
	hasModSettings    bool
	settingsErr       string
	settingsList      []factorio.SettingEntry
	filteredSettings  []factorio.SettingEntry
	settingsCursor    int
	settingsScope     string // "", "startup", "runtime-global", "runtime-per-user"
	settingsFilter    textinput.Model
	settingsFiltering bool
	editSettingScope  string
	editSettingName   string
	editSettingType   string

	// Rollback & Snapshot modal state
	rollbackModName    string
	rollbackCandidates []pack.RollbackCandidate
	rollbackCursor     int
	packSnapshots      []pack.Snapshot
	snapshotCursor     int
	snapshotCreating   bool

	// Dependency Explorer tab state (5 Deps)
	depTree           *pack.DepTreeReport
	depRoleFilter     string // "all", "root", "standalone", "stray", "lib"
	depFilter         textinput.Model
	depFiltering      bool
	filteredDeps      []string
	depCursor         int
	depFocusMod       string
	depBreadcrumbs    []string
	depNeighbors      []depNeighborItem
	depNeighborCursor int

	// Dependency "Why" & Update Preview modal state
	whyReport        *pack.WhyModReport
	diagnoseReport   *pack.DiagnoseReport
	pendingUpdates   []pack.UpdateStatus
	pendingAllStatus []pack.UpdateStatus
	updateCursor     int
	factorioRunning  bool
	factorioPID      int

	// Modal state
	modal        modalKind
	modalInput1  textinput.Model
	modalInput2  textinput.Model
	modalToggle  bool
	modalFocus   int
	modalTarget  string
	modalErrText string

	// Background activity, live progress bar & status
	busy          bool
	busyLabel     string
	progressWidth int
	progressCh    chan progressUpdateMsg
	progressDone  int
	progressTotal int
	progressItem  string
	spinner       spinner.Model
	statusMsg     string
	statusLvl     statusLevel
}

func listenProgressCmd(ch <-chan progressUpdateMsg) tea.Cmd {
	if ch == nil {
		return nil
	}
	return func() tea.Msg {
		msg, ok := <-ch
		if !ok {
			return nil
		}
		return msg
	}
}

func sendProgress(ch chan progressUpdateMsg, done, total int, item string) {
	if ch == nil {
		return
	}
	msg := progressUpdateMsg{done: done, total: total, item: item}
	select {
	case ch <- msg:
	default:
		// Drop stale frame and enqueue latest so background workers never block on UI!
		select {
		case <-ch:
		default:
		}
		select {
		case ch <- msg:
		default:
		}
	}
}

func (m *Model) beginBusy(label string) {
	m.busy = true
	m.busyLabel = label
	m.progressDone = 0
	m.progressTotal = 0
	m.progressItem = ""
	// Drain any leftover stale progress updates from previous task.
	for {
		select {
		case <-m.progressCh:
		default:
			return
		}
	}
}

func (m *Model) endBusy() {
	m.busy = false
	m.busyLabel = ""
	m.progressDone = 0
	m.progressTotal = 0
	m.progressItem = ""
}

// Run launches the interactive FMM TUI.
func Run(mgr *pack.Manager) error {
	m := NewModel(mgr)
	p := tea.NewProgram(m, tea.WithAltScreen())
	_, err := p.Run()
	return err
}

// NewModel initializes the TUI model.
func NewModel(mgr *pack.Manager) Model {
	sp := spinner.New()
	sp.Spinner = spinner.Dot
	sp.Style = lipgloss.NewStyle().Foreground(colorAmber)

	modFilter := textinput.New()
	modFilter.Placeholder = "filter installed mods..."
	modFilter.CharLimit = 80

	portalInput := textinput.New()
	portalInput.Placeholder = "search cached Factorio Mod Portal..."
	portalInput.CharLimit = 100

	settingsFilter := textinput.New()
	settingsFilter.Placeholder = "filter mod settings..."
	settingsFilter.CharLimit = 80

	depFilter := textinput.New()
	depFilter.Placeholder = "filter deps (400+ mods)..."
	depFilter.CharLimit = 80

	m1 := textinput.New()
	m1.CharLimit = 256
	m2 := textinput.New()
	m2.CharLimit = 128

	mgr.Config.Keybinds.MergeDefaults()
	defaultSort := mgr.Config.DefaultPortalSort
	if defaultSort == "" {
		defaultSort = "downloads"
	}

	m := Model{
		mgr:            mgr,
		width:          110,
		height:         34,
		focus:          focusPacks,
		tab:            tabInstalled,
		modFilter:      modFilter,
		portalInput:    portalInput,
		portalSort:     defaultSort,
		settingsFilter: settingsFilter,
		depFilter:      depFilter,
		depRoleFilter:  "all",
		modalInput1:    m1,
		modalInput2:    m2,
		progressWidth:  24,
		progressCh:     make(chan progressUpdateMsg, 32),
		spinner:        sp,
		statusMsg:      "Welcome to FMM! Press ? for keybindings, n to create a modpack, S in Portal tab to sync cache.",
		statusLvl:      statusInfo,
	}
	m.reloadAll()
	return m
}

func (m Model) Init() tea.Cmd {
	if m.mgr != nil && m.mgr.Config != nil && m.mgr.Portal != nil && m.mgr.Config.IsAutoSyncCatalog() {
		ver := m.mgr.Config.FactorioVersion
		stale := m.cacheStats.CatalogCount == 0 ||
			m.cacheStats.LastCatalogSync.IsZero() ||
			time.Since(m.cacheStats.LastCatalogSync) >= m.mgr.Portal.CacheTTL ||
			(ver != "" && m.cacheStats.CatalogVersion != ver)
		if stale {
			mgr := m.mgr
			return tea.Batch(m.spinner.Tick, func() tea.Msg {
				cnt, fetched, err := mgr.Portal.SyncCatalog(context.Background(), ver, false)
				return catalogSyncedMsg{count: cnt, fetched: fetched, err: err}
			})
		}
	}
	return m.spinner.Tick
}

func (m *Model) reloadAll() {
	packs, err := m.mgr.ListPacks()
	if err == nil {
		m.packs = packs
	}
	if m.packCursor >= len(m.packs) {
		m.packCursor = max(0, len(m.packs)-1)
	}
	m.reloadCurrentPack()
	m.reloadCacheStats()
	m.runPortalSearch()
	m.factorioRunning, m.factorioPID = factorio.IsFactorioRunning()
}

func (m *Model) reloadCurrentPack() {
	if len(m.packs) == 0 || m.packCursor < 0 || m.packCursor >= len(m.packs) {
		m.currentMF = nil
		m.packMods = nil
		m.filteredMod = nil
		m.health = nil
		m.scanWarns = nil
		return
	}
	id := m.packs[m.packCursor].ID
	mf, warns, err := m.mgr.LoadAndReconcile(id)
	if err != nil {
		m.setStatus(statusErr, err.Error())
		return
	}
	m.currentMF = mf
	m.scanWarns = warns
	m.health = resolver.Check(m.mgr.InstalledForResolver(mf), mf.FactorioVersion)

	mods := make([]pack.ModEntry, 0, len(mf.Mods))
	for _, entry := range mf.Mods {
		mods = append(mods, entry)
	}
	sort.Slice(mods, func(i, j int) bool {
		// Built-ins first, then enabled before disabled, then alphabetical.
		bi := mods[i].Source == pack.SourceBuiltin
		bj := mods[j].Source == pack.SourceBuiltin
		if bi != bj {
			return bi
		}
		if mods[i].Enabled != mods[j].Enabled {
			return mods[i].Enabled
		}
		return strings.ToLower(mods[i].Name) < strings.ToLower(mods[j].Name)
	})
	m.packMods = mods
	m.applyModFilter()
	m.reloadModSettings()
	m.reloadDepTree()
}

func (m *Model) reloadModSettings() {
	m.modSettings = nil
	m.hasModSettings = false
	m.settingsErr = ""
	m.settingsList = nil
	m.filteredSettings = nil
	if m.currentMF == nil {
		return
	}
	ms, exists, err := m.mgr.LoadModSettings(m.currentMF.ID)
	if err != nil {
		m.settingsErr = err.Error()
		m.hasModSettings = exists
		return
	}
	m.modSettings = ms
	m.hasModSettings = exists
	if exists && ms != nil {
		m.settingsList = ms.ListSettings("")
	}
	m.applySettingsFilter()
}

func (m *Model) applySettingsFilter() {
	q := strings.ToLower(strings.TrimSpace(m.settingsFilter.Value()))
	var out []factorio.SettingEntry
	for _, s := range m.settingsList {
		if m.settingsScope != "" && s.Scope != m.settingsScope {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(s.Name), q) &&
			!strings.Contains(strings.ToLower(s.Value), q) &&
			!strings.Contains(strings.ToLower(s.Scope), q) {
			continue
		}
		out = append(out, s)
	}
	m.filteredSettings = out
	if m.settingsCursor >= len(m.filteredSettings) {
		m.settingsCursor = max(0, len(m.filteredSettings)-1)
	}
}

func (m *Model) applyModFilter() {
	q := strings.ToLower(strings.TrimSpace(m.modFilter.Value()))
	if q == "" {
		m.filteredMod = m.packMods
	} else {
		var out []pack.ModEntry
		for _, mod := range m.packMods {
			if strings.Contains(strings.ToLower(mod.Name), q) ||
				strings.Contains(strings.ToLower(mod.Title), q) ||
				strings.Contains(strings.ToLower(string(mod.Source)), q) {
				out = append(out, mod)
			}
		}
		m.filteredMod = out
	}
	if m.modCursor >= len(m.filteredMod) {
		m.modCursor = max(0, len(m.filteredMod)-1)
	}
}

func (m *Model) reloadCacheStats() {
	if m.mgr.Portal != nil {
		if st, err := m.mgr.Portal.Cache.Stats(context.Background()); err == nil {
			m.cacheStats = st
		}
	}
	if m.mgr.Pool != nil {
		if pst, err := m.mgr.Pool.Stats(); err == nil {
			m.poolStats = pst
		}
	}
}

func (m *Model) runPortalSearch() {
	if m.mgr.Portal == nil {
		return
	}
	fv := ""
	if m.currentMF != nil {
		fv = m.currentMF.FactorioVersion
	}
	res, total, err := m.mgr.Portal.Search(context.Background(), portal.SearchOptions{
		Query:           m.portalInput.Value(),
		FactorioVersion: fv,
		SortBy:          m.portalSort,
		Limit:           100,
	})
	if err == nil {
		m.portalMods = res
		m.portalTotal = total
		if m.portalCursor >= len(m.portalMods) {
			m.portalCursor = max(0, len(m.portalMods)-1)
		}
	}
}

func (m *Model) setStatus(lvl statusLevel, msg string) {
	m.statusLvl = lvl
	m.statusMsg = msg
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		leftW := max(28, min(38, m.width/3))
		rightInnerW := max(24, m.width-leftW-5)
		inputW := max(10, min(30, rightInnerW-40))
		m.portalInput.Width = inputW
		m.modFilter.Width = inputW
		m.settingsFilter.Width = inputW
		m.depFilter.Width = inputW
		m.progressWidth = max(14, min(32, m.width/4))
		return m, nil

	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		return m, cmd

	case progressUpdateMsg:
		if m.busy {
			m.progressDone = msg.done
			m.progressTotal = msg.total
			m.progressItem = msg.item
			return m, listenProgressCmd(m.progressCh)
		}
		return m, nil

	case catalogSyncedMsg:
		m.endBusy()
		if msg.err != nil {
			m.setStatus(statusErr, "Portal sync failed: "+msg.err.Error())
		} else if msg.fetched {
			m.setStatus(statusSuccess, fmt.Sprintf("Synced %d mods from Factorio Mod Portal into local SQLite cache!", msg.count))
		} else {
			m.setStatus(statusInfo, fmt.Sprintf("Cache is already fresh (%d mods cached).", msg.count))
		}
		m.reloadCacheStats()
		m.runPortalSearch()
		return m, nil

	case installDoneMsg:
		m.endBusy()
		if msg.err != nil {
			m.setStatus(statusErr, fmt.Sprintf("Install %s failed: %v", msg.modName, msg.err))
		} else {
			parts := []string{}
			if len(msg.res.FromPool) > 0 {
				parts = append(parts, fmt.Sprintf("from pool: %s", strings.Join(msg.res.FromPool, ", ")))
			}
			if len(msg.res.Downloaded) > 0 {
				parts = append(parts, fmt.Sprintf("downloaded: %s", strings.Join(msg.res.Downloaded, ", ")))
			} else if len(msg.res.Installed) > 0 && len(msg.res.FromPool) == 0 {
				parts = append(parts, fmt.Sprintf("installed %s", strings.Join(msg.res.Installed, ", ")))
			}
			if len(msg.res.Enabled) > 0 {
				parts = append(parts, fmt.Sprintf("enabled %s", strings.Join(msg.res.Enabled, ", ")))
			}
			if len(msg.res.Unresolved) > 0 {
				parts = append(parts, fmt.Sprintf("unresolved: %s", strings.Join(msg.res.Unresolved, "; ")))
			}
			if len(parts) == 0 {
				parts = append(parts, fmt.Sprintf("%s already satisfied", msg.modName))
			}
			lvl := statusSuccess
			if len(msg.res.Unresolved) > 0 || len(msg.res.Conflicts) > 0 {
				lvl = statusWarn
			}
			m.setStatus(lvl, strings.Join(parts, " | "))
		}
		m.reloadAll()
		return m, nil

	case updateDoneMsg:
		m.endBusy()
		if msg.err != nil {
			m.setStatus(statusErr, "Update failed: "+msg.err.Error())
		} else {
			localCount := 0
			for _, st := range msg.statuses {
				if st.Status == "local" {
					localCount++
				}
			}
			if len(msg.updated) == 0 {
				m.setStatus(statusSuccess, fmt.Sprintf("All portal mods are up to date (%d local/non-uploaded mods safely skipped).", localCount))
			} else {
				m.setStatus(statusSuccess, fmt.Sprintf("Updated %d mod(s): %s (%d local skipped)", len(msg.updated), strings.Join(msg.updated, ", "), localCount))
			}
		}
		m.reloadAll()
		return m, nil

	case importDoneMsg:
		m.endBusy()
		if msg.err != nil {
			m.setStatus(statusErr, "Import failed: "+msg.err.Error())
		} else {
			msgText := fmt.Sprintf("Imported pack %q (%s): %d downloaded, %d bundled local",
				msg.summary.Manifest.Name, msg.summary.SourceType, len(msg.summary.Installed), len(msg.summary.Bundled))
			if len(msg.summary.Warnings) > 0 {
				msgText += fmt.Sprintf(" (%d warnings)", len(msg.summary.Warnings))
				m.setStatus(statusWarn, msgText)
			} else {
				m.setStatus(statusSuccess, msgText)
			}
			m.reloadAll()
			for i, p := range m.packs {
				if p.ID == msg.summary.Manifest.ID {
					m.packCursor = i
					m.reloadCurrentPack()
					break
				}
			}
		}
		return m, nil

	case snapshotCreatedMsg:
		m.endBusy()
		if msg.err != nil {
			m.setStatus(statusErr, "Snapshot failed: "+msg.err.Error())
		} else {
			m.setStatus(statusSuccess, fmt.Sprintf("Created snapshot %s (%d mods, %d CoW-cloned files)",
				msg.snap.ID, msg.snap.ModCount, msg.snap.CoWFiles))
			m.reloadAll()
		}
		return m, nil

	case snapshotRestoredMsg:
		m.endBusy()
		if msg.err != nil {
			m.setStatus(statusErr, "Restore snapshot failed: "+msg.err.Error())
		} else if len(msg.warns) > 0 {
			m.setStatus(statusWarn, fmt.Sprintf("Restored snapshot %s (%d warnings)", msg.snapID, len(msg.warns)))
			m.reloadAll()
		} else {
			m.setStatus(statusSuccess, fmt.Sprintf("Restored snapshot %s (%s)!", msg.snapID, msg.mf.Name))
			m.reloadAll()
		}
		return m, nil

	case importDirDoneMsg:
		m.endBusy()
		if msg.err != nil {
			m.setStatus(statusErr, "Import dir failed: "+msg.err.Error())
		} else {
			m.setStatus(statusSuccess, fmt.Sprintf("Imported %d entries into %q (Factorio %s, %d warnings)",
				len(msg.mf.Mods), msg.mf.Name, msg.mf.FactorioVersion, len(msg.warns)))
			m.reloadAll()
			for i, p := range m.packs {
				if p.ID == msg.mf.ID {
					m.packCursor = i
					m.reloadCurrentPack()
					break
				}
			}
		}
		return m, nil

	case cloneDoneMsg:
		m.endBusy()
		if msg.err != nil {
			m.setStatus(statusErr, "Clone failed: "+msg.err.Error())
		} else {
			m.setStatus(statusSuccess, fmt.Sprintf("Cloned pack into %q.", msg.mf.Name))
			m.reloadAll()
		}
		return m, nil

	case exportDoneMsg:
		m.endBusy()
		if msg.err != nil {
			m.setStatus(statusErr, "Export failed: "+msg.err.Error())
		} else {
			m.setStatus(statusSuccess, fmt.Sprintf("Exported %q to %s", msg.packName, msg.outPath))
		}
		return m, nil

	case activateDoneMsg:
		m.endBusy()
		if msg.err != nil {
			m.setStatus(statusErr, "Activate failed: "+msg.err.Error())
		} else if msg.backup != "" {
			m.setStatus(statusSuccess, fmt.Sprintf("Activated %q! Existing Factorio mods backed up to %s", msg.packName, msg.backup))
		} else {
			m.setStatus(statusSuccess, fmt.Sprintf("Activated %q -> %s", msg.packName, m.mgr.Config.FactorioModsDir()))
		}
		m.reloadAll()
		return m, nil

	case updateCheckDoneMsg:
		m.endBusy()
		if msg.err != nil {
			m.setStatus(statusErr, "Update check failed: "+msg.err.Error())
			return m, nil
		}
		var avail []pack.UpdateStatus
		pinnedCount, localCount := 0, 0
		for _, st := range msg.statuses {
			if st.HasUpdate {
				avail = append(avail, st)
			} else if st.Pinned {
				pinnedCount++
			} else if st.Status == "local" {
				localCount++
			}
		}
		if len(avail) == 0 {
			m.setStatus(statusSuccess, fmt.Sprintf("All unpinned portal mods are up to date (%d pinned, %d local skipped).", pinnedCount, localCount))
			return m, nil
		}
		m.pendingAllStatus = msg.statuses
		m.pendingUpdates = avail
		m.updateCursor = 0
		m.modal = modalUpdatePreview
		m.modalErrText = ""
		return m, nil

	case poolOptimizedMsg:
		m.endBusy()
		if msg.err != nil {
			m.setStatus(statusErr, "Pool optimize failed: "+msg.err.Error())
		} else {
			m.setStatus(statusSuccess, fmt.Sprintf("Optimized %d zip(s), cold-deduped %d version(s) — saved %s!",
				msg.summary.Optimized, msg.summary.ColdDeduped, formatBytesTUI(msg.summary.BytesSaved())))
		}
		m.reloadAll()
		return m, nil

	case poolPrunedMsg:
		m.endBusy()
		if msg.err != nil {
			m.setStatus(statusErr, "Pool prune failed: "+msg.err.Error())
		} else {
			m.setStatus(statusSuccess, fmt.Sprintf("Pruned %d archive(s) (%s freed, %d retained kept).",
				msg.removed, formatBytesTUI(msg.freed), msg.keptRetained))
		}
		m.reloadAll()
		return m, nil

	case tea.KeyMsg:
		if m.modal != modalNone {
			return m.handleModalKey(msg)
		}
		if m.filtering {
			return m.handleModFilterKey(msg)
		}
		if m.portalTyping {
			return m.handlePortalSearchKey(msg)
		}
		if m.settingsFiltering {
			return m.handleSettingsFilterKey(msg)
		}
		if m.depFiltering {
			return m.handleDepFilterKey(msg)
		}
		return m.handleMainKey(msg)
	}

	return m, nil
}

func (m Model) handleModFilterKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.filtering = false
		m.modFilter.Blur()
		m.modFilter.SetValue("")
		m.applyModFilter()
		return m, nil
	case "enter":
		m.filtering = false
		m.modFilter.Blur()
		return m, nil
	}
	var cmd tea.Cmd
	m.modFilter, cmd = m.modFilter.Update(msg)
	m.applyModFilter()
	return m, cmd
}

func (m Model) handlePortalSearchKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.portalTyping = false
		m.portalInput.Blur()
		return m, nil
	case "enter":
		m.portalTyping = false
		m.portalInput.Blur()
		m.runPortalSearch()
		return m, nil
	}
	var cmd tea.Cmd
	m.portalInput, cmd = m.portalInput.Update(msg)
	m.runPortalSearch()
	return m, cmd
}

func (m Model) handleSettingsFilterKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.settingsFiltering = false
		m.settingsFilter.Blur()
		m.settingsFilter.SetValue("")
		m.applySettingsFilter()
		return m, nil
	case "enter":
		m.settingsFiltering = false
		m.settingsFilter.Blur()
		return m, nil
	}
	var cmd tea.Cmd
	m.settingsFilter, cmd = m.settingsFilter.Update(msg)
	m.applySettingsFilter()
	return m, cmd
}

func (m Model) handleMainKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	k := msg.String()
	kb := &m.mgr.Config.Keybinds

	switch {
	case config.MatchesKey(k, kb.Quit):
		return m, tea.Quit
	case config.MatchesKey(k, kb.Help):
		m.modal = modalHelp
		return m, nil
	case config.MatchesKey(k, kb.SwitchPane):
		if m.focus == focusPacks {
			m.focus = focusRight
		} else {
			m.focus = focusPacks
		}
		return m, nil
	case config.MatchesKey(k, kb.TabInstalled):
		m.tab = tabInstalled
		m.focus = focusRight
		return m, nil
	case config.MatchesKey(k, kb.TabPortal):
		m.tab = tabPortal
		m.focus = focusRight
		m.runPortalSearch()
		return m, nil
	case config.MatchesKey(k, kb.TabHealth):
		m.tab = tabHealth
		m.focus = focusRight
		return m, nil
	case config.MatchesKey(k, kb.TabSettings):
		m.tab = tabSettings
		m.focus = focusRight
		m.reloadModSettings()
		return m, nil
	case config.MatchesKey(k, kb.TabDeps):
		m.tab = tabDeps
		m.focus = focusRight
		m.reloadDepTree()
		return m, nil
	case config.MatchesKey(k, kb.TabPrev):
		m.tab = rightTab((int(m.tab) + 4) % 5)
		return m, nil
	case config.MatchesKey(k, kb.TabNext):
		m.tab = rightTab((int(m.tab) + 1) % 5)
		return m, nil
	}

	if m.focus == focusPacks {
		return m.handlePacksKey(k)
	}
	switch m.tab {
	case tabInstalled:
		return m.handleInstalledModsKey(k)
	case tabPortal:
		return m.handlePortalKey(k)
	case tabHealth:
		return m.handleHealthKey(k)
	case tabSettings:
		return m.handleSettingsKey(k)
	case tabDeps:
		return m.handleDepsKey(k)
	}
	return m, nil
}

func (m Model) handlePacksKey(k string) (tea.Model, tea.Cmd) {
	kb := &m.mgr.Config.Keybinds
	switch {
	case config.MatchesKey(k, kb.Down):
		if m.packCursor < len(m.packs)-1 {
			m.packCursor++
			m.modCursor = 0
			m.reloadCurrentPack()
			m.runPortalSearch()
		}
	case config.MatchesKey(k, kb.Up):
		if m.packCursor > 0 {
			m.packCursor--
			m.modCursor = 0
			m.reloadCurrentPack()
			m.runPortalSearch()
		}
	case k == "enter" || config.MatchesKey(k, kb.Right):
		if m.currentMF != nil {
			m.focus = focusRight
		}
	case config.MatchesKey(k, kb.NewPack):
		m.openNewPackModal()
	case config.MatchesKey(k, kb.ClonePack):
		if m.currentMF != nil {
			m.openClonePackModal()
		}
	case config.MatchesKey(k, kb.Import):
		m.openImportModal()
	case config.MatchesKey(k, kb.Export):
		if m.currentMF != nil {
			m.openExportModal()
		}
	case config.MatchesKey(k, kb.SnapshotPack):
		if m.currentMF != nil {
			m.openSnapshotsModal()
		}
	case config.MatchesKey(k, kb.PoolManager):
		m.reloadCacheStats()
		m.modal = modalPool
		m.modalErrText = ""
	case k == "D":
		packID := ""
		if m.currentMF != nil {
			packID = m.currentMF.ID
		}
		rep, err := m.mgr.DiagnoseLog(packID, "")
		if err != nil {
			m.setStatus(statusErr, "Diagnose failed: "+err.Error())
		} else {
			m.diagnoseReport = rep
			m.modal = modalDiagnose
			m.modalErrText = ""
		}
	case config.MatchesKey(k, kb.ActivatePack):
		if m.currentMF != nil && !m.busy {
			packID, packName := m.currentMF.ID, m.currentMF.Name
			m.beginBusy(fmt.Sprintf("Activating %s...", packName))
			return m, func() tea.Msg {
				backup, err := m.mgr.ActivatePack(packID)
				return activateDoneMsg{packName: packName, backup: backup, err: err}
			}
		}
	case config.MatchesKey(k, kb.LaunchPack):
		if m.currentMF != nil {
			cmd, err := m.mgr.LaunchPack(m.currentMF.ID, nil)
			if err != nil {
				m.setStatus(statusErr, "Launch failed: "+err.Error())
			} else {
				m.setStatus(statusSuccess, fmt.Sprintf("Launched Factorio (PID %d) with --mod-directory %s", cmd.Process.Pid, m.mgr.PackModsDir(m.currentMF.ID)))
			}
		}
	case config.MatchesKey(k, kb.DeletePack):
		if m.currentMF != nil {
			m.modal = modalConfirmDeletePack
			m.modalTarget = m.currentMF.ID
			m.modalErrText = ""
		}
	case config.MatchesKey(k, kb.Refresh):
		m.reloadAll()
		m.setStatus(statusInfo, "Reloaded modpacks and reconciled local files.")
	}
	return m, nil
}

func (m Model) handleInstalledModsKey(k string) (tea.Model, tea.Cmd) {
	kb := &m.mgr.Config.Keybinds
	switch {
	case config.MatchesKey(k, kb.Left):
		m.focus = focusPacks
	case config.MatchesKey(k, kb.Down):
		if m.modCursor < len(m.filteredMod)-1 {
			m.modCursor++
		}
	case config.MatchesKey(k, kb.Up):
		if m.modCursor > 0 {
			m.modCursor--
		}
	case config.MatchesKey(k, kb.Filter):
		m.filtering = true
		m.modFilter.Focus()
	case config.MatchesKey(k, kb.ToggleMod):
		if m.currentMF != nil && m.modCursor >= 0 && m.modCursor < len(m.filteredMod) {
			mod := m.filteredMod[m.modCursor]
			newState, err := m.mgr.ToggleMod(m.currentMF.ID, mod.Name)
			if err != nil {
				m.setStatus(statusErr, err.Error())
			} else {
				m.reloadAll()
				m.setToggleModStatus(mod.Name, newState)
			}
		}
	case config.MatchesKey(k, kb.AddLocal):
		if m.currentMF != nil {
			m.openAddLocalModal()
		}
	case config.MatchesKey(k, kb.RollbackMod):
		if m.currentMF != nil && m.modCursor >= 0 && m.modCursor < len(m.filteredMod) {
			mod := m.filteredMod[m.modCursor]
			if mod.Source == pack.SourceBuiltin {
				m.setStatus(statusWarn, fmt.Sprintf("Built-in mod %q cannot be rolled back.", mod.Name))
			} else {
				m.openRollbackModal(mod.Name)
			}
		}
	case config.MatchesKey(k, kb.RemoveMod):
		if m.currentMF != nil && m.modCursor >= 0 && m.modCursor < len(m.filteredMod) {
			mod := m.filteredMod[m.modCursor]
			if mod.Source == pack.SourceBuiltin {
				m.setStatus(statusWarn, fmt.Sprintf("Built-in mod %q cannot be removed — press %s to disable it.", mod.Name, config.PrimaryKey(kb.ToggleMod)))
			} else {
				m.modal = modalConfirmRemoveMod
				m.modalTarget = mod.Name
				m.modalErrText = ""
			}
		}
	case config.MatchesKey(k, kb.PinMod):
		if m.currentMF != nil && m.modCursor >= 0 && m.modCursor < len(m.filteredMod) {
			mod := m.filteredMod[m.modCursor]
			pinned, err := m.mgr.ToggleModPin(m.currentMF.ID, mod.Name)
			if err != nil {
				m.setStatus(statusWarn, err.Error())
			} else if pinned {
				m.setStatus(statusSuccess, fmt.Sprintf("Pinned %s at %s (will be skipped by updates).", mod.Name, mod.Version))
				m.reloadAll()
			} else {
				m.setStatus(statusSuccess, fmt.Sprintf("Unpinned %s.", mod.Name))
				m.reloadAll()
			}
		}
	case config.MatchesKey(k, kb.WhyMod):
		if m.currentMF != nil && m.modCursor >= 0 && m.modCursor < len(m.filteredMod) {
			mod := m.filteredMod[m.modCursor]
			if why, err := m.mgr.WhyMod(m.currentMF.ID, mod.Name); err != nil {
				m.setStatus(statusErr, err.Error())
			} else {
				m.whyReport = why
				m.modal = modalWhyMod
				m.modalErrText = ""
			}
		}
	case config.MatchesKey(k, kb.UpdateMods):
		if m.currentMF != nil && !m.busy {
			packID := m.currentMF.ID
			m.beginBusy("Checking Mod Portal for updates & changelogs...")
			return m, func() tea.Msg {
				statuses, err := m.mgr.CheckUpdates(context.Background(), packID, true)
				return updateCheckDoneMsg{packID: packID, statuses: statuses, err: err}
			}
		}
	case config.MatchesKey(k, kb.FixDeps):
		if m.currentMF != nil && !m.busy {
			return m.startFixDeps()
		}
	case config.MatchesKey(k, kb.Refresh):
		m.reloadAll()
		m.setStatus(statusInfo, "Rescanned pack mods/ folder for local zips & unpacked mods.")
	}
	return m, nil
}

func (m Model) handlePortalKey(k string) (tea.Model, tea.Cmd) {
	kb := &m.mgr.Config.Keybinds
	switch {
	case config.MatchesKey(k, kb.Left):
		m.focus = focusPacks
	case config.MatchesKey(k, kb.Down):
		if m.portalCursor < len(m.portalMods)-1 {
			m.portalCursor++
		}
	case config.MatchesKey(k, kb.Up):
		if m.portalCursor > 0 {
			m.portalCursor--
		}
	case config.MatchesKey(k, kb.Filter):
		m.portalTyping = true
		m.portalInput.Focus()
	case config.MatchesKey(k, kb.CycleSort):
		sorts := []string{"downloads", "updated", "score", "name"}
		for i, s := range sorts {
			if s == m.portalSort {
				m.portalSort = sorts[(i+1)%len(sorts)]
				break
			}
		}
		m.runPortalSearch()
		m.setStatus(statusInfo, "Portal sort: "+m.portalSort)
	case config.MatchesKey(k, kb.SyncPortal):
		if !m.busy {
			fv := m.mgr.Config.FactorioVersion
			if m.currentMF != nil && m.currentMF.FactorioVersion != "" {
				fv = m.currentMF.FactorioVersion
			}
			m.beginBusy(fmt.Sprintf("Syncing Factorio %s Mod Portal catalog...", fv))
			return m, func() tea.Msg {
				count, fetched, err := m.mgr.Portal.SyncCatalog(context.Background(), fv, true)
				return catalogSyncedMsg{count: count, fetched: fetched, err: err}
			}
		}
	case config.MatchesKey(k, kb.InstallMod):
		if m.currentMF == nil {
			m.setStatus(statusWarn, "Create or select a modpack first.")
			return m, nil
		}
		if !m.busy && m.portalCursor >= 0 && m.portalCursor < len(m.portalMods) {
			mod := m.portalMods[m.portalCursor]
			packID := m.currentMF.ID
			resolveDeps := m.mgr.Config.IsAutoResolveDeps()
			ch := m.progressCh
			m.beginBusy(fmt.Sprintf("Installing %s", mod.Name))
			return m, tea.Batch(
				listenProgressCmd(ch),
				func() tea.Msg {
					res, err := m.mgr.InstallMods(context.Background(), packID, []string{mod.Name}, nil, resolveDeps, func(modName string, dl, tot int64) {
						if tot > 0 {
							sendProgress(ch, int(dl/1024), int(tot/1024), modName)
						}
					})
					return installDoneMsg{modName: mod.Name, res: res, err: err}
				},
			)
		}
	}
	return m, nil
}

func (m Model) handleHealthKey(k string) (tea.Model, tea.Cmd) {
	kb := &m.mgr.Config.Keybinds
	switch {
	case config.MatchesKey(k, kb.Left):
		m.focus = focusPacks
	case config.MatchesKey(k, kb.FixDeps):
		if m.currentMF != nil && !m.busy {
			return m.startFixDeps()
		}
	case config.MatchesKey(k, kb.Refresh):
		m.reloadAll()
		m.setStatus(statusInfo, "Re-ran dependency & conflict check.")
	}
	return m, nil
}

func (m Model) handleSettingsKey(k string) (tea.Model, tea.Cmd) {
	kb := &m.mgr.Config.Keybinds
	switch {
	case config.MatchesKey(k, kb.Left):
		m.focus = focusPacks
	case config.MatchesKey(k, kb.Down):
		if m.settingsCursor < len(m.filteredSettings)-1 {
			m.settingsCursor++
		}
	case config.MatchesKey(k, kb.Up):
		if m.settingsCursor > 0 {
			m.settingsCursor--
		}
	case config.MatchesKey(k, kb.Filter):
		m.settingsFiltering = true
		m.settingsFilter.Focus()
	case config.MatchesKey(k, kb.CycleScope):
		scopes := []string{"", factorio.ScopeStartup, factorio.ScopeRuntimeGlobal, factorio.ScopeRuntimeUser}
		for i, sc := range scopes {
			if sc == m.settingsScope {
				m.settingsScope = scopes[(i+1)%len(scopes)]
				break
			}
		}
		m.applySettingsFilter()
		label := m.settingsScope
		if label == "" {
			label = "all"
		}
		m.setStatus(statusInfo, "Settings scope filter: "+label)
	case config.MatchesKey(k, kb.EditSetting):
		if m.currentMF == nil || m.modSettings == nil || m.settingsCursor < 0 || m.settingsCursor >= len(m.filteredSettings) {
			return m, nil
		}
		sel := m.filteredSettings[m.settingsCursor]
		if sel.Type == factorio.PropBool {
			nextVal := "true"
			if sel.Value == "true" {
				nextVal = "false"
			}
			if err := m.modSettings.SetSetting(sel.Scope, sel.Name, nextVal, "bool"); err != nil {
				m.setStatus(statusErr, err.Error())
				return m, nil
			}
			if err := m.mgr.SaveModSettings(m.currentMF.ID, m.modSettings); err != nil {
				m.setStatus(statusErr, "Save mod-settings.dat failed: "+err.Error())
				return m, nil
			}
			m.setStatus(statusSuccess, fmt.Sprintf("Saved [%s] %s = %s (mod-settings.dat.bak updated)", sel.Scope, sel.Name, nextVal))
			m.reloadModSettings()
		} else {
			m.modal = modalEditSetting
			m.editSettingScope = sel.Scope
			m.editSettingName = sel.Name
			m.editSettingType = sel.TypeName
			m.modalErrText = ""
			m.modalInput1.SetValue(sel.Value)
			m.modalInput1.Placeholder = "New value"
			m.modalInput1.Focus()
		}
	case config.MatchesKey(k, kb.ResetSetting):
		if m.currentMF != nil && m.modSettings != nil && m.settingsCursor >= 0 && m.settingsCursor < len(m.filteredSettings) {
			sel := m.filteredSettings[m.settingsCursor]
			if m.modSettings.DeleteSetting(sel.Scope, sel.Name) {
				if err := m.mgr.SaveModSettings(m.currentMF.ID, m.modSettings); err != nil {
					m.setStatus(statusErr, "Save mod-settings.dat failed: "+err.Error())
				} else {
					m.setStatus(statusSuccess, fmt.Sprintf("Reset [%s] %s to mod default.", sel.Scope, sel.Name))
					m.reloadModSettings()
				}
			}
		}
	case config.MatchesKey(k, kb.Refresh):
		m.reloadModSettings()
		m.setStatus(statusInfo, "Reloaded mod-settings.dat from disk.")
	}
	return m, nil
}

func (m Model) startFixDeps() (tea.Model, tea.Cmd) {
	packID := m.currentMF.ID
	ch := m.progressCh
	m.beginBusy("Auto-fixing dependencies")
	return m, tea.Batch(
		listenProgressCmd(ch),
		func() tea.Msg {
			res, err := m.mgr.FixDependencies(context.Background(), packID, func(modName string, dl, tot int64) {
				if tot > 0 {
					sendProgress(ch, int(dl/1024), int(tot/1024), modName)
				}
			})
			return installDoneMsg{modName: "dependencies", res: res, err: err}
		},
	)
}

// --- Modal helpers ---

func (m *Model) openNewPackModal() {
	m.modal = modalNewPack
	m.modalFocus = 0
	m.modalToggle = m.mgr.Config.IsDefaultSpaceAge()
	m.modalErrText = ""
	m.modalInput1.SetValue("")
	m.modalInput1.Placeholder = "e.g. Space Age QoL"
	m.modalInput1.Focus()
	m.modalInput2.SetValue(m.mgr.Config.FactorioVersion)
	m.modalInput2.Placeholder = "2.1"
	m.modalInput2.Blur()
}

func (m *Model) openRollbackModal(modName string) {
	cands, err := m.mgr.ModRollbackCandidates(m.currentMF.ID, modName)
	if err != nil {
		m.setStatus(statusErr, "Rollback lookup failed: "+err.Error())
		return
	}
	if len(cands) == 0 {
		m.setStatus(statusWarn, fmt.Sprintf("No retained previous versions of %q in Mod Cache Pool.", modName))
		return
	}
	m.modal = modalRollbackMod
	m.rollbackModName = modName
	m.rollbackCandidates = cands
	m.rollbackCursor = 0
	m.modalErrText = ""
}

func (m *Model) openSnapshotsModal() {
	snaps, err := m.mgr.ListSnapshots(m.currentMF.ID)
	if err != nil {
		m.setStatus(statusErr, "List snapshots failed: "+err.Error())
		return
	}
	m.modal = modalSnapshots
	m.packSnapshots = snaps
	m.snapshotCursor = 0
	m.snapshotCreating = false
	m.modalErrText = ""
	m.modalInput1.SetValue("")
	m.modalInput1.Placeholder = "Optional snapshot label (e.g. before-update)"
	m.modalInput1.Blur()
}

func (m *Model) openClonePackModal() {
	m.modal = modalClonePack
	m.modalFocus = 0
	m.modalErrText = ""
	m.modalInput1.SetValue(m.currentMF.Name + " Copy")
	m.modalInput1.Placeholder = "New pack name"
	m.modalInput1.Focus()
}

func (m *Model) openAddLocalModal() {
	m.modal = modalAddLocal
	m.modalFocus = 0
	m.modalToggle = false // default copy; toggle for symlink
	m.modalErrText = ""
	m.modalInput1.SetValue("")
	m.modalInput1.Placeholder = "/path/to/my-mod_0.1.0.zip or /path/to/unpacked-mod-dir"
	m.modalInput1.Focus()
}

func (m *Model) openImportModal() {
	m.modal = modalImport
	m.modalFocus = 0
	m.modalToggle = true // download portal mods if importing manifest/save
	m.modalErrText = ""
	defaultMods := m.mgr.Config.FactorioModsDir()
	m.modalInput1.SetValue(defaultMods)
	m.modalInput1.Placeholder = "Path to ~/.factorio/mods, save .zip, .fmmpack.zip, or mod-list.json"
	m.modalInput1.Focus()
	m.modalInput2.SetValue("")
	m.modalInput2.Placeholder = "New pack name (optional)"
	m.modalInput2.Blur()
}

func (m *Model) openExportModal() {
	m.modal = modalExport
	m.modalFocus = 0
	m.modalToggle = true // include local non-uploaded mods in zip bundle
	m.modalErrText = ""
	cwd, _ := os.Getwd()
	m.modalInput1.SetValue(filepath.Join(cwd, m.currentMF.ID+".fmmpack.zip"))
	m.modalInput1.Placeholder = "/path/to/output.fmmpack.zip or .json"
	m.modalInput1.Focus()
}

func (m Model) handleModalKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	k := msg.String()
	if k == "esc" {
		m.modal = modalNone
		m.modalInput1.Blur()
		m.modalInput2.Blur()
		return m, nil
	}

	switch m.modal {
	case modalHelp:
		if k == "?" || k == "q" || k == "enter" {
			m.modal = modalNone
		}
		return m, nil

	case modalWhyMod:
		if k == "q" || k == "enter" || k == "w" {
			m.modal = modalNone
		}
		return m, nil

	case modalDiagnose:
		if k == "q" || k == "enter" || k == "D" {
			m.modal = modalNone
		}
		return m, nil

	case modalPool:
		if k == "q" {
			m.modal = modalNone
			return m, nil
		}
		if m.busy {
			m.modalErrText = "Busy — wait for current task to finish."
			return m, nil
		}
		switch k {
		case "o", "enter":
			m.modal = modalNone
			opts := m.mgr.DefaultOptimizeOptions()
			ch := m.progressCh
			m.beginBusy("Optimizing & deduping pool")
			return m, tea.Batch(
				listenProgressCmd(ch),
				func() tea.Msg {
					sum, err := m.mgr.OptimizePool(opts, func(done, total int, item string) {
						sendProgress(ch, done, total, item)
					})
					return poolOptimizedMsg{summary: sum, err: err}
				},
			)
		case "p":
			m.modal = modalNone
			m.beginBusy("Pruning expired unreferenced pool archives...")
			return m, func() tea.Msg {
				rem, kept, freed, err := m.mgr.PrunePool(false)
				return poolPrunedMsg{removed: rem, keptRetained: kept, freed: freed, err: err}
			}
		case "F":
			m.modal = modalNone
			m.beginBusy("Force-pruning unreferenced pool archives...")
			return m, func() tea.Msg {
				rem, kept, freed, err := m.mgr.PrunePool(true)
				return poolPrunedMsg{removed: rem, keptRetained: kept, freed: freed, err: err}
			}
		}
		return m, nil

	case modalUpdatePreview:
		switch k {
		case "q":
			m.modal = modalNone
			return m, nil
		case "j", "down":
			if m.updateCursor < len(m.pendingUpdates)-1 {
				m.updateCursor++
			}
			return m, nil
		case "k", "up":
			if m.updateCursor > 0 {
				m.updateCursor--
			}
			return m, nil
		case "enter", "y":
			if m.currentMF != nil && !m.busy {
				packID := m.currentMF.ID
				ch := m.progressCh
				m.modal = modalNone
				m.beginBusy("Updating portal mods")
				return m, tea.Batch(
					listenProgressCmd(ch),
					func() tea.Msg {
						statuses, updated, err := m.mgr.UpdateMods(context.Background(), packID, func(modName string, dl, tot int64) {
							if tot > 0 {
								sendProgress(ch, int(dl/1024), int(tot/1024), modName)
							}
						})
						return updateDoneMsg{updated: updated, statuses: statuses, err: err}
					},
				)
			}
		}
		return m, nil

	case modalConfirmDeletePack:
		if k == "y" || k == "enter" {
			id := m.modalTarget
			m.modal = modalNone
			if err := m.mgr.DeletePack(id); err != nil {
				m.setStatus(statusErr, err.Error())
			} else {
				m.setStatus(statusSuccess, fmt.Sprintf("Deleted modpack %q.", id))
				m.reloadAll()
			}
		} else if k == "n" {
			m.modal = modalNone
		}
		return m, nil

	case modalConfirmRemoveMod:
		if k == "y" || k == "enter" {
			modName := m.modalTarget
			m.modal = modalNone
			if m.currentMF != nil {
				if err := m.mgr.RemoveMod(m.currentMF.ID, modName); err != nil {
					m.setStatus(statusErr, err.Error())
				} else {
					m.setStatus(statusSuccess, fmt.Sprintf("Removed %q from %s.", modName, m.currentMF.Name))
					m.reloadAll()
				}
			}
		} else if k == "n" {
			m.modal = modalNone
		}
		return m, nil

	case modalNewPack:
		if k == "tab" {
			m.modalFocus = (m.modalFocus + 1) % 3
			m.syncNewPackFocus()
			return m, nil
		}
		if m.modalFocus == 2 && (k == " " || k == "left" || k == "right") {
			m.modalToggle = !m.modalToggle
			return m, nil
		}
		if k == "enter" {
			name := strings.TrimSpace(m.modalInput1.Value())
			ver := strings.TrimSpace(m.modalInput2.Value())
			if name == "" {
				m.modalErrText = "Pack name is required."
				return m, nil
			}
			mf, err := m.mgr.CreatePack(name, ver, "", m.modalToggle)
			if err != nil {
				m.modalErrText = err.Error()
				return m, nil
			}
			m.modal = modalNone
			m.setStatus(statusSuccess, fmt.Sprintf("Created modpack %q (Factorio %s).", mf.Name, mf.FactorioVersion))
			m.reloadAll()
			for i, p := range m.packs {
				if p.ID == mf.ID {
					m.packCursor = i
					m.reloadCurrentPack()
					break
				}
			}
			return m, nil
		}
		var cmd tea.Cmd
		if m.modalFocus == 0 {
			m.modalInput1, cmd = m.modalInput1.Update(msg)
		} else if m.modalFocus == 1 {
			m.modalInput2, cmd = m.modalInput2.Update(msg)
		}
		return m, cmd

	case modalClonePack:
		if k == "enter" {
			dst := strings.TrimSpace(m.modalInput1.Value())
			if dst == "" {
				m.modalErrText = "Target name is required."
				return m, nil
			}
			if m.busy {
				m.modalErrText = "Busy — wait for current task to finish."
				return m, nil
			}
			srcID := m.currentMF.ID
			m.modal = modalNone
			m.modalInput1.Blur()
			m.beginBusy(fmt.Sprintf("Cloning %s -> %s...", srcID, dst))
			return m, func() tea.Msg {
				mf, err := m.mgr.ClonePack(srcID, dst)
				return cloneDoneMsg{mf: mf, err: err}
			}
		}
		var cmd tea.Cmd
		m.modalInput1, cmd = m.modalInput1.Update(msg)
		return m, cmd

	case modalAddLocal:
		if k == "tab" {
			m.modalFocus = (m.modalFocus + 1) % 2
			if m.modalFocus == 0 {
				m.modalInput1.Focus()
			} else {
				m.modalInput1.Blur()
			}
			return m, nil
		}
		if m.modalFocus == 1 && (k == " " || k == "left" || k == "right") {
			m.modalToggle = !m.modalToggle
			return m, nil
		}
		if k == "enter" {
			p := expandHome(strings.TrimSpace(m.modalInput1.Value()))
			if p == "" {
				m.modalErrText = "Path to .zip or unpacked mod directory is required."
				return m, nil
			}
			entry, err := m.mgr.AddLocalMod(m.currentMF.ID, p, m.modalToggle)
			if err != nil {
				m.modalErrText = err.Error()
				return m, nil
			}
			m.modal = modalNone
			m.setStatus(statusSuccess, fmt.Sprintf("Added local/non-uploaded mod %s (%s) to %s!", entry.Name, entry.Version, m.currentMF.Name))
			m.reloadAll()
			return m, nil
		}
		var cmd tea.Cmd
		if m.modalFocus == 0 {
			m.modalInput1, cmd = m.modalInput1.Update(msg)
		}
		return m, cmd

	case modalImport:
		if k == "tab" {
			m.modalFocus = (m.modalFocus + 1) % 3
			m.syncNewPackFocus()
			return m, nil
		}
		if m.modalFocus == 2 && (k == " " || k == "left" || k == "right") {
			m.modalToggle = !m.modalToggle
			return m, nil
		}
		if k == "enter" {
			src := expandHome(strings.TrimSpace(m.modalInput1.Value()))
			name := strings.TrimSpace(m.modalInput2.Value())
			if src == "" {
				m.modalErrText = "Source path is required."
				return m, nil
			}
			st, err := os.Stat(src)
			if err != nil {
				m.modalErrText = err.Error()
				return m, nil
			}
			m.modal = modalNone
			m.modalInput1.Blur()
			m.modalInput2.Blur()
			ch := m.progressCh
			if st.IsDir() {
				if name == "" {
					name = "imported-factorio-mods"
				}
				m.beginBusy(fmt.Sprintf("Importing %s", name))
				return m, tea.Batch(
					listenProgressCmd(ch),
					func() tea.Msg {
						mf, warns, err := m.mgr.ImportModsDirWithProgress(name, src, "", func(done, total int, item string) {
							sendProgress(ch, done, total, item)
						})
						return importDirDoneMsg{mf: mf, warns: warns, err: err}
					},
				)
			}
			dl := m.modalToggle
			m.beginBusy(fmt.Sprintf("Importing %s", filepath.Base(src)))
			return m, tea.Batch(
				listenProgressCmd(ch),
				func() tea.Msg {
					summary, err := m.mgr.ImportPack(context.Background(), src, name, dl, func(modName string, dlBytes, totBytes int64) {
						if totBytes > 0 {
							sendProgress(ch, int(dlBytes/1024), int(totBytes/1024), modName)
						}
					})
					return importDoneMsg{summary: summary, err: err}
				},
			)
		}
		var cmd tea.Cmd
		if m.modalFocus == 0 {
			m.modalInput1, cmd = m.modalInput1.Update(msg)
		} else if m.modalFocus == 1 {
			m.modalInput2, cmd = m.modalInput2.Update(msg)
		}
		return m, cmd

	case modalExport:
		if k == "tab" {
			m.modalFocus = (m.modalFocus + 1) % 2
			if m.modalFocus == 0 {
				m.modalInput1.Focus()
			} else {
				m.modalInput1.Blur()
			}
			return m, nil
		}
		if m.modalFocus == 1 && (k == " " || k == "left" || k == "right") {
			m.modalToggle = !m.modalToggle
			return m, nil
		}
		if k == "enter" {
			out := expandHome(strings.TrimSpace(m.modalInput1.Value()))
			if out == "" {
				m.modalErrText = "Output path is required."
				return m, nil
			}
			if m.busy {
				m.modalErrText = "Busy — wait for current task to finish."
				return m, nil
			}
			packID, packName := m.currentMF.ID, m.currentMF.Name
			incLocal := m.modalToggle
			m.modal = modalNone
			m.modalInput1.Blur()
			m.beginBusy(fmt.Sprintf("Exporting %s...", packName))
			return m, func() tea.Msg {
				var err error
				if strings.HasSuffix(strings.ToLower(out), ".json") {
					err = m.mgr.ExportJSON(packID, out)
				} else {
					err = m.mgr.ExportBundle(packID, out, incLocal)
				}
				return exportDoneMsg{packName: packName, outPath: out, err: err}
			}
		}
		var cmd tea.Cmd
		if m.modalFocus == 0 {
			m.modalInput1, cmd = m.modalInput1.Update(msg)
		}
		return m, cmd

	case modalEditSetting:
		if k == "enter" {
			val := m.modalInput1.Value()
			if m.currentMF == nil || m.modSettings == nil {
				m.modal = modalNone
				return m, nil
			}
			if err := m.modSettings.SetSetting(m.editSettingScope, m.editSettingName, val, "auto"); err != nil {
				m.modalErrText = err.Error()
				return m, nil
			}
			if err := m.mgr.SaveModSettings(m.currentMF.ID, m.modSettings); err != nil {
				m.modalErrText = err.Error()
				return m, nil
			}
			m.modal = modalNone
			m.modalInput1.Blur()
			m.setStatus(statusSuccess, fmt.Sprintf("Saved [%s] %s = %s (mod-settings.dat.bak updated)", m.editSettingScope, m.editSettingName, val))
			m.reloadModSettings()
			return m, nil
		}
		var cmd tea.Cmd
		m.modalInput1, cmd = m.modalInput1.Update(msg)
		return m, cmd

	case modalRollbackMod:
		switch k {
		case "j", "down":
			if m.rollbackCursor < len(m.rollbackCandidates)-1 {
				m.rollbackCursor++
			}
		case "k", "up":
			if m.rollbackCursor > 0 {
				m.rollbackCursor--
			}
		case "enter":
			if m.currentMF != nil && m.rollbackCursor >= 0 && m.rollbackCursor < len(m.rollbackCandidates) {
				cand := m.rollbackCandidates[m.rollbackCursor]
				fromV, toV, err := m.mgr.RollbackMod(m.currentMF.ID, m.rollbackModName, cand.Version)
				if err != nil {
					m.modalErrText = err.Error()
					return m, nil
				}
				m.modal = modalNone
				m.setStatus(statusSuccess, fmt.Sprintf("Rolled back %s: %s -> %s (instant from Mod Cache Pool!)", m.rollbackModName, fromV, toV))
				m.reloadAll()
			}
		}
		return m, nil

	case modalSnapshots:
		if m.snapshotCreating {
			if k == "enter" {
				if m.busy {
					m.modalErrText = "Busy — wait for current task to finish."
					return m, nil
				}
				label := strings.TrimSpace(m.modalInput1.Value())
				packID, packName := m.currentMF.ID, m.currentMF.Name
				ch := m.progressCh
				m.snapshotCreating = false
				m.modalInput1.Blur()
				m.modal = modalNone
				m.beginBusy(fmt.Sprintf("Snapshotting %s", packName))
				return m, tea.Batch(
					listenProgressCmd(ch),
					func() tea.Msg {
						snap, err := m.mgr.CreateSnapshotWithProgress(packID, label, func(done, total int, item string) {
							sendProgress(ch, done, total, item)
						})
						return snapshotCreatedMsg{snap: snap, err: err}
					},
				)
			}
			var cmd tea.Cmd
			m.modalInput1, cmd = m.modalInput1.Update(msg)
			return m, cmd
		}
		switch k {
		case "j", "down":
			if m.snapshotCursor < len(m.packSnapshots)-1 {
				m.snapshotCursor++
			}
		case "k", "up":
			if m.snapshotCursor > 0 {
				m.snapshotCursor--
			}
		case "n":
			m.snapshotCreating = true
			m.modalErrText = ""
			m.modalInput1.SetValue("")
			m.modalInput1.Focus()
		case "enter":
			if m.currentMF != nil && m.snapshotCursor >= 0 && m.snapshotCursor < len(m.packSnapshots) {
				if m.busy {
					m.modalErrText = "Busy — wait for current task to finish."
					return m, nil
				}
				snap := m.packSnapshots[m.snapshotCursor]
				packID := m.currentMF.ID
				ch := m.progressCh
				m.modal = modalNone
				m.beginBusy(fmt.Sprintf("Restoring %s", snap.ID))
				return m, tea.Batch(
					listenProgressCmd(ch),
					func() tea.Msg {
						mf, warns, err := m.mgr.RestoreSnapshotWithProgress(packID, snap.ID, func(done, total int, item string) {
							sendProgress(ch, done, total, item)
						})
						return snapshotRestoredMsg{snapID: snap.ID, mf: mf, warns: warns, err: err}
					},
				)
			}
		case "d", "x":
			if m.currentMF != nil && m.snapshotCursor >= 0 && m.snapshotCursor < len(m.packSnapshots) {
				snap := m.packSnapshots[m.snapshotCursor]
				if err := m.mgr.DeleteSnapshot(m.currentMF.ID, snap.ID); err != nil {
					m.modalErrText = err.Error()
				} else {
					m.packSnapshots, _ = m.mgr.ListSnapshots(m.currentMF.ID)
					if m.snapshotCursor >= len(m.packSnapshots) {
						m.snapshotCursor = max(0, len(m.packSnapshots)-1)
					}
					m.setStatus(statusSuccess, fmt.Sprintf("Deleted snapshot %s.", snap.ID))
				}
			}
		}
		return m, nil
	}
	return m, nil
}

func (m *Model) syncNewPackFocus() {
	if m.modalFocus == 0 {
		m.modalInput1.Focus()
		m.modalInput2.Blur()
	} else if m.modalFocus == 1 {
		m.modalInput1.Blur()
		m.modalInput2.Focus()
	} else {
		m.modalInput1.Blur()
		m.modalInput2.Blur()
	}
}

func expandHome(p string) string {
	if strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, p[2:])
		}
	}
	return p
}

// --- Rendering ---

func (m Model) View() string {
	if m.width < 40 || m.height < 14 {
		return "Terminal too small for FMM TUI. Resize window or use CLI commands (`fmm --help`)."
	}

	header := m.renderHeader()
	bodyHeight := m.height - 4 // header + status + help
	leftWidth := max(28, min(38, m.width/3))
	rightWidth := m.width - leftWidth - 1

	leftPane := m.renderPacksPane(leftWidth, bodyHeight)
	rightPane := m.renderRightPane(rightWidth, bodyHeight)

	body := lipgloss.JoinHorizontal(lipgloss.Top, leftPane, " ", rightPane)
	statusBar := m.renderStatusBar()
	helpBar := m.renderHelpBar()

	base := lipgloss.JoinVertical(lipgloss.Left, header, body, statusBar, helpBar)
	if m.modal != modalNone {
		return m.renderModalOverlay()
	}
	return base
}

func (m Model) renderHeader() string {
	title := headerStyle.Render(" FMM · Factorio ModPack Manager ")
	activePack := "none"
	if m.mgr.Config.ActivePack != "" {
		activePack = m.mgr.Config.ActivePack
	}
	creds := m.mgr.Config.ResolveCredentials()
	authStr := "Auth: none"
	if creds.Username != "" {
		authStr = fmt.Sprintf("Auth: %s", creds.Username)
	}
	cacheStr := fmt.Sprintf("API: %d", m.cacheStats.CatalogCount)
	if !m.cacheStats.LastCatalogSync.IsZero() {
		cacheStr += fmt.Sprintf(" (%s ago)", time.Since(m.cacheStats.LastCatalogSync).Round(time.Minute))
	}
	poolStr := fmt.Sprintf("Pool: %d zips", m.poolStats.Count)
	runBadge := ""
	if m.factorioRunning {
		runBadge = " " + badgeErrorStyle.Render("⚠ FACTORIO RUNNING")
	}
	meta := headerMetaStyle.Render(fmt.Sprintf(" Active: %s │ %s │ %s │ %s ", activePack, poolStr, cacheStr, authStr))
	left := title + runBadge
	gap := max(0, m.width-lipgloss.Width(left)-lipgloss.Width(meta))
	return clampLine(left+strings.Repeat(" ", gap)+meta, m.width)
}

func (m Model) renderPacksPane(width, height int) string {
	innerW := max(10, width-4)
	innerH := max(5, height-2)

	var lines []string
	lines = append(lines, paneTitleStyle.Render(fmt.Sprintf("MODPACKS (%d)", len(m.packs))))
	lines = append(lines, mutedStyle.Render(strings.Repeat("─", innerW)))

	if len(m.packs) == 0 {
		lines = append(lines, "")
		lines = append(lines, mutedStyle.Render("No modpacks yet."))
		lines = append(lines, mutedStyle.Render("Press 'n' to create one"))
		lines = append(lines, mutedStyle.Render("or 'i' to import existing"))
		lines = append(lines, mutedStyle.Render("~/.factorio/mods or save!"))
	} else {
		listH := innerH - 4
		start := 0
		if m.packCursor >= listH {
			start = m.packCursor - listH + 1
		}
		for i := start; i < len(m.packs) && len(lines) < innerH-2; i++ {
			p := m.packs[i]
			marker := "  "
			if p.IsActive {
				marker = badgeActivePackStyle.Render("★ ")
			}
			localTag := ""
			if p.LocalMods > 0 {
				localTag = fmt.Sprintf(" +%dl", p.LocalMods)
			}
			label := fmt.Sprintf("%s [%s] %d/%d%s", p.Name, p.FactorioVersion, p.EnabledMods, p.TotalMods, localTag)
			label = truncate(label, innerW-2)
			row := marker + label
			if i == m.packCursor {
				lines = append(lines, selectedLine(row, innerW))
			} else {
				lines = append(lines, clampLine(normalRowStyle.Render(row), innerW))
			}
		}
	}

	for len(lines) < innerH-1 {
		lines = append(lines, "")
	}
	lines = append(lines, clampLine(mutedStyle.Render("n:new c:clone i:import e:exp a:act L:play"), innerW))

	content := strings.Join(lines[:min(len(lines), innerH)], "\n")
	style := paneStyle
	if m.focus == focusPacks {
		style = activePaneStyle
	}
	return style.Width(width - 2).Height(height - 2).MaxHeight(height).Render(content)
}

func (m Model) renderRightPane(width, height int) string {
	innerW := max(20, width-4)
	innerH := max(5, height-2)

	// Tab header (automatically compacts labels on narrow terminals so all 5 tabs stay visible!)
	installedLabel := "1 Installed"
	healthLabel := "3 Health"
	settingsLabel := "4 Settings"
	depsLabel := "5 Deps"
	if innerW < 64 {
		installedLabel = "1 Mods"
		healthLabel = "3 Hlth"
		settingsLabel = "4 Cfg"
		depsLabel = "5 Deps"
	} else {
		if m.health != nil && len(m.health.Issues) > 0 {
			healthLabel = fmt.Sprintf("3 Health (%d!)", len(m.health.Issues))
		}
		if len(m.settingsList) > 0 {
			settingsLabel = fmt.Sprintf("4 Settings (%d)", len(m.settingsList))
		}
		if m.depTree != nil && len(m.depTree.UnusedLibraries) > 0 {
			depsLabel = fmt.Sprintf("5 Deps (%d?)", len(m.depTree.UnusedLibraries))
		}
	}
	tabs := []string{
		renderTab(installedLabel, m.tab == tabInstalled),
		renderTab("2 Portal", m.tab == tabPortal),
		renderTab(healthLabel, m.tab == tabHealth),
		renderTab(settingsLabel, m.tab == tabSettings),
		renderTab(depsLabel, m.tab == tabDeps),
	}
	tabRow := clampLine(strings.Join(tabs, " "), innerW)

	var bodyLines []string
	bodyLines = append(bodyLines, tabRow)
	bodyLines = append(bodyLines, mutedStyle.Render(strings.Repeat("─", innerW)))

	availH := innerH - 2
	switch m.tab {
	case tabInstalled:
		bodyLines = append(bodyLines, m.renderInstalledTab(innerW, availH)...)
	case tabPortal:
		bodyLines = append(bodyLines, m.renderPortalTab(innerW, availH)...)
	case tabHealth:
		bodyLines = append(bodyLines, m.renderHealthTab(innerW, availH)...)
	case tabSettings:
		bodyLines = append(bodyLines, m.renderSettingsTab(innerW, availH)...)
	case tabDeps:
		bodyLines = append(bodyLines, m.renderDepsTab(innerW, availH)...)
	}

	// Ensure every line is strictly single-line so nothing can ever push the header/search bar off-screen!
	if len(bodyLines) > innerH {
		bodyLines = bodyLines[:innerH]
	}
	for i := range bodyLines {
		bodyLines[i] = clampLine(bodyLines[i], innerW)
	}

	content := strings.Join(bodyLines, "\n")
	style := paneStyle
	if m.focus == focusRight {
		style = activePaneStyle
	}
	return style.Width(width - 2).Height(height - 2).MaxHeight(height).Render(content)
}

func renderTab(label string, active bool) string {
	if active {
		return tabActiveStyle.Render(label)
	}
	return tabInactiveStyle.Render(label)
}

func (m Model) renderInstalledTab(width, height int) []string {
	var lines []string
	if m.currentMF == nil {
		lines = append(lines, mutedStyle.Render("Select or create a modpack on the left to manage its mods."))
		return lines
	}

	// Filter bar
	filterLine := fmt.Sprintf("Pack: %s (Factorio %s)  │  Filter: %s",
		paneTitleStyle.Render(m.currentMF.Name), m.currentMF.FactorioVersion, m.modFilter.View())
	lines = append(lines, clampLine(filterLine, width))

	listH := max(3, height-5)
	if len(m.filteredMod) == 0 {
		lines = append(lines, "", mutedStyle.Render("No matching mods. Switch to [2 Portal] or press 'a' to add a local mod."))
	} else {
		start := 0
		if m.modCursor >= listH {
			start = m.modCursor - listH + 1
		}
		nameW := max(14, width-30)
		for i := start; i < len(m.filteredMod) && len(lines) < listH+1; i++ {
			mod := m.filteredMod[i]
			chk := badgeDisabledStyle.Render("[ ]")
			if mod.Enabled {
				chk = badgeEnabledStyle.Render("[x]")
			}
			var srcBadge string
			switch {
			case mod.MissingFile:
				srcBadge = badgeErrorStyle.Render("[missing]")
			case mod.Source == pack.SourceBuiltin:
				srcBadge = badgeBuiltinStyle.Render("[builtin]")
			case mod.Source == pack.SourceLocal && mod.IsDir:
				srcBadge = badgeLocalStyle.Render("[local/dir]")
			case mod.Source == pack.SourceLocal:
				srcBadge = badgeLocalStyle.Render("[local]")
			default:
				srcBadge = badgePortalStyle.Render("[portal]")
			}

			verStr := mod.Version
			if verStr == "" {
				verStr = "-"
			}
			pinBadge := ""
			if mod.Pinned {
				pinBadge = " " + badgeActivePackStyle.Render("[PIN]")
			}
			nameCol := padRightVisual(truncate(mod.Name, nameW), nameW)
			row := fmt.Sprintf("%s %s %-10s %s%s", chk, nameCol, truncate(verStr, 10), srcBadge, pinBadge)
			if i == m.modCursor {
				lines = append(lines, selectedLine(row, width))
			} else {
				lines = append(lines, clampLine(row, width))
			}
		}
	}

	// Selected mod details footer
	for len(lines) < height-3 {
		lines = append(lines, "")
	}
	lines = append(lines, mutedStyle.Render(strings.Repeat("─", width)))
	if m.modCursor >= 0 && m.modCursor < len(m.filteredMod) {
		sel := m.filteredMod[m.modCursor]
		author := sel.Author
		if author == "" {
			author = "unknown"
		}
		depCount := len(sel.Dependencies)
		fileInfo := sel.FileName
		if fileInfo == "" {
			fileInfo = "(built-in)"
		}
		lines = append(lines, clampLine(fmt.Sprintf("%s │ by %s │ file: %s │ %d deps", sel.Title, author, fileInfo, depCount), width))
		if depCount > 0 {
			lines = append(lines, clampLine(mutedStyle.Render("Deps: "+strings.Join(sel.Dependencies, ", ")), width))
		}
	}
	return lines
}

func (m Model) renderPortalTab(width, height int) []string {
	var lines []string
	searchLine := fmt.Sprintf("Search: %s  │  Sort: %s  │  Matches: %d",
		m.portalInput.View(), badgeActivePackStyle.Render(m.portalSort), m.portalTotal)
	lines = append(lines, clampLine(searchLine, width))

	if m.cacheStats.CatalogCount == 0 {
		lines = append(lines, "",
			badgeActivePackStyle.Render("Local SQLite portal cache is empty!"),
			"Press 'S' to sync the Factorio Mod Portal catalog locally.",
			mutedStyle.Render("Once cached, browsing & searching thousands of mods is instant and works offline."))
		return lines
	}

	listH := max(3, height-5)
	start := 0
	if m.portalCursor >= listH {
		start = m.portalCursor - listH + 1
	}
	// Fixed column budget: "[✓] " (4) + title (titleW) + "  " (2) + ver (9) + "  " (2) + dl (6) + "  by " (5) + owner (12) = 40 + titleW
	titleW := max(12, width-41)
	for i := start; i < len(m.portalMods) && len(lines) < listH+1; i++ {
		mod := m.portalMods[i]
		instCol := mutedStyle.Render("   ")
		if m.currentMF != nil {
			if _, ok := m.currentMF.Mods[mod.Name]; ok {
				instCol = badgeEnabledStyle.Render("[✓]")
			}
		}
		ver := ""
		if mod.LatestRelease != nil {
			ver = mod.LatestRelease.Version
		}
		dlStr := formatDownloads(mod.DownloadsCount)
		titleCol := padRightVisual(truncate(mod.Title, titleW), titleW)
		row := fmt.Sprintf("%s %s  %-9s  %6s  by %-12s",
			instCol, titleCol, truncate(ver, 9), dlStr, truncate(mod.Owner, 12))
		if i == m.portalCursor {
			lines = append(lines, selectedLine(row, width))
		} else {
			lines = append(lines, clampLine(row, width))
		}
	}

	for len(lines) < height-3 {
		lines = append(lines, "")
	}
	lines = append(lines, mutedStyle.Render(strings.Repeat("─", width)))
	if m.portalCursor >= 0 && m.portalCursor < len(m.portalMods) {
		sel := m.portalMods[m.portalCursor]
		instTag := ""
		if m.currentMF != nil {
			if _, ok := m.currentMF.Mods[sel.Name]; ok {
				instTag = " " + badgeEnabledStyle.Render("[installed]")
			}
		}
		lines = append(lines, clampLine(fmt.Sprintf("%s (%s) — %s%s", sel.Title, sel.Name, sel.Category, instTag), width))
		lines = append(lines, clampLine(mutedStyle.Render(sel.Summary), width))
	}
	return lines
}

func (m Model) renderHealthTab(width, height int) []string {
	var lines []string
	if m.currentMF == nil {
		lines = append(lines, mutedStyle.Render("Select a modpack to inspect dependency & conflict health."))
		return lines
	}

	localCount := 0
	for _, mod := range m.currentMF.Mods {
		if mod.Source == pack.SourceLocal {
			localCount++
		}
	}
	lines = append(lines, fmt.Sprintf("Dependency & Conflict Report for %s (includes %d local/non-uploaded mods)",
		paneTitleStyle.Render(m.currentMF.Name), localCount))
	lines = append(lines, "")

	if m.health == nil || (len(m.health.Issues) == 0 && len(m.scanWarns) == 0) {
		lines = append(lines, badgeEnabledStyle.Render("✓ All enabled mods have satisfied dependencies and zero conflicts!"))
		lines = append(lines, mutedStyle.Render("  Built-in, portal, and local/unpacked mods are all healthy."))
		return lines
	}

	for _, iss := range m.health.Issues {
		icon := badgeErrorStyle.Render("✗ [ERR]")
		if iss.Severity == resolver.SeverityWarning {
			icon = badgeActivePackStyle.Render("! [WARN]")
		}
		lines = append(lines, truncate(fmt.Sprintf("%s %s", icon, iss.Message), width))
	}
	if len(m.scanWarns) > 0 {
		lines = append(lines, "", badgeActivePackStyle.Render("Disk scan warnings:"))
		for _, w := range m.scanWarns {
			lines = append(lines, mutedStyle.Render("  • "+truncate(w, width-4)))
		}
	}
	lines = append(lines, "", mutedStyle.Render("Press 'f' to auto-fix (enable disabled deps & download missing portal deps)."))
	return lines
}

func (m Model) renderSettingsTab(width, height int) []string {
	var lines []string
	if m.currentMF == nil {
		lines = append(lines, mutedStyle.Render("Select a modpack to inspect or edit mod-settings.dat."))
		return lines
	}

	scopeLabel := m.settingsScope
	if scopeLabel == "" {
		scopeLabel = "all"
	}
	lines = append(lines, fmt.Sprintf("Scope: %s  │  Filter: %s  │  Shown: %d/%d",
		badgeActivePackStyle.Render(scopeLabel), m.settingsFilter.View(), len(m.filteredSettings), len(m.settingsList)))

	if m.settingsErr != "" {
		lines = append(lines, "", badgeErrorStyle.Render("Could not parse mod-settings.dat: "+m.settingsErr))
		return lines
	}
	if !m.hasModSettings {
		lines = append(lines, "",
			mutedStyle.Render("This modpack does not have a mod-settings.dat file yet."),
			mutedStyle.Render("Factorio creates it automatically inside this pack's mods/ folder when you edit"),
			mutedStyle.Render("mod settings in-game, or you can copy one with `fmm settings copy <from> <to>`."))
		return lines
	}

	listH := max(3, height-5)
	if len(m.filteredSettings) == 0 {
		lines = append(lines, "", mutedStyle.Render("No matching settings in mod-settings.dat."))
	} else {
		start := 0
		if m.settingsCursor >= listH {
			start = m.settingsCursor - listH + 1
		}
		nameW := max(20, width-38)
		for i := start; i < len(m.filteredSettings) && len(lines) < listH+1; i++ {
			s := m.filteredSettings[i]
			var scopeBadge string
			switch s.Scope {
			case factorio.ScopeStartup:
				scopeBadge = badgeActivePackStyle.Render("[startup]")
			case factorio.ScopeRuntimeGlobal:
				scopeBadge = badgePortalStyle.Render("[global] ")
			default:
				scopeBadge = badgeLocalStyle.Render("[user]   ")
			}
			valStr := truncate(s.Value, 16)
			if s.Type == factorio.PropBool {
				if s.Value == "true" {
					valStr = badgeEnabledStyle.Render("true")
				} else {
					valStr = badgeDisabledStyle.Render("false")
				}
			}
			nameCol := padRightVisual(truncate(s.Name, nameW), nameW)
			row := fmt.Sprintf("%s %s %-6s %s", scopeBadge, nameCol, truncate(s.TypeName, 6), valStr)
			if i == m.settingsCursor {
				lines = append(lines, selectedLine(row, width))
			} else {
				lines = append(lines, clampLine(row, width))
			}
		}
	}

	for len(lines) < height-3 {
		lines = append(lines, "")
	}
	lines = append(lines, mutedStyle.Render(strings.Repeat("─", width)))
	if m.settingsCursor >= 0 && m.settingsCursor < len(m.filteredSettings) {
		sel := m.filteredSettings[m.settingsCursor]
		lines = append(lines, truncate(fmt.Sprintf("[%s] %s (%s) = %s", sel.Scope, sel.Name, sel.TypeName, sel.Value), width))
		if sel.Type == factorio.PropBool {
			lines = append(lines, mutedStyle.Render("Space/Enter: toggle true/false  •  d: reset to default  •  s: scope filter  •  /: search"))
		} else {
			lines = append(lines, mutedStyle.Render("Enter: edit value  •  d: reset to default  •  s: scope filter  •  /: search"))
		}
	}
	return lines
}

func (m Model) renderStatusBar() string {
	var text string
	if m.busy {
		if m.progressTotal > 0 {
			pct := float64(m.progressDone) / float64(m.progressTotal)
			if pct < 0 {
				pct = 0
			} else if pct > 1 {
				pct = 1
			}
			barW := m.progressWidth
			if barW <= 0 {
				barW = 20
			}
			bar := renderProgressBar(pct, barW)
			text = fmt.Sprintf("%s %s %s %3.0f%% (%d/%d)", m.spinner.View(), m.busyLabel, bar, pct*100, m.progressDone, m.progressTotal)
			if m.progressItem != "" {
				text += " " + mutedStyle.Render(m.progressItem)
			}
		} else {
			text = fmt.Sprintf("%s %s", m.spinner.View(), m.busyLabel)
			if m.progressItem != "" {
				text += " " + mutedStyle.Render(m.progressItem)
			}
		}
	} else {
		switch m.statusLvl {
		case statusSuccess:
			text = badgeEnabledStyle.Render("✓ ") + m.statusMsg
		case statusWarn:
			text = badgeActivePackStyle.Render("! ") + m.statusMsg
		case statusErr:
			text = badgeErrorStyle.Render("✗ ") + m.statusMsg
		default:
			text = mutedStyle.Render("• ") + m.statusMsg
		}
	}
	return statusBarStyle.Width(m.width).Render(clampLine(text, max(1, m.width-2)))
}

func (m Model) renderHelpBar() string {
	kb := &m.mgr.Config.Keybinds
	var hint string
	if m.focus == focusPacks {
		hint = fmt.Sprintf("%s/%s:sel %s:mods %s:new %s:clone %s:snap %s:pool %s:imp %s:exp %s:act %s:play %s:del %s:help %s:quit",
			config.PrimaryKey(kb.Up), config.PrimaryKey(kb.Down), config.PrimaryKey(kb.SwitchPane),
			config.PrimaryKey(kb.NewPack), config.PrimaryKey(kb.ClonePack), config.PrimaryKey(kb.SnapshotPack),
			config.PrimaryKey(kb.PoolManager),
			config.PrimaryKey(kb.Import), config.PrimaryKey(kb.Export), config.PrimaryKey(kb.ActivatePack),
			config.PrimaryKey(kb.LaunchPack), config.PrimaryKey(kb.DeletePack), config.PrimaryKey(kb.Help), config.PrimaryKey(kb.Quit))
	} else {
		switch m.tab {
		case tabInstalled:
			hint = fmt.Sprintf("%s:toggle %s:pin %s:why %s:filter %s:local %s:update %s:rollback %s:deps %s:rm %s:packs %s:quit",
				config.PrimaryKey(kb.ToggleMod), config.PrimaryKey(kb.PinMod), config.PrimaryKey(kb.WhyMod),
				config.PrimaryKey(kb.Filter), config.PrimaryKey(kb.AddLocal),
				config.PrimaryKey(kb.UpdateMods), config.PrimaryKey(kb.RollbackMod), config.PrimaryKey(kb.FixDeps),
				config.PrimaryKey(kb.RemoveMod), config.PrimaryKey(kb.SwitchPane), config.PrimaryKey(kb.Quit))
		case tabPortal:
			hint = fmt.Sprintf("%s:search %s:install %s:sort %s:sync-cache %s:packs %s:quit",
				config.PrimaryKey(kb.Filter), config.PrimaryKey(kb.InstallMod), config.PrimaryKey(kb.CycleSort),
				config.PrimaryKey(kb.SyncPortal), config.PrimaryKey(kb.SwitchPane), config.PrimaryKey(kb.Quit))
		case tabHealth:
			hint = fmt.Sprintf("%s:auto-fix-deps %s:recheck %s:packs %s:quit",
				config.PrimaryKey(kb.FixDeps), config.PrimaryKey(kb.Refresh), config.PrimaryKey(kb.SwitchPane), config.PrimaryKey(kb.Quit))
		case tabSettings:
			hint = fmt.Sprintf("%s:toggle/edit %s:filter %s:scope %s:reset %s:reload %s:packs %s:quit",
				config.PrimaryKey(kb.EditSetting), config.PrimaryKey(kb.Filter), config.PrimaryKey(kb.CycleScope),
				config.PrimaryKey(kb.ResetSetting), config.PrimaryKey(kb.Refresh), config.PrimaryKey(kb.SwitchPane), config.PrimaryKey(kb.Quit))
		case tabDeps:
			if m.depFocusMod != "" {
				hint = fmt.Sprintf("Enter:jump-neighbor Backspace/Esc:back Space:toggle %s:packs %s:quit",
					config.PrimaryKey(kb.SwitchPane), config.PrimaryKey(kb.Quit))
			} else {
				hint = fmt.Sprintf("Enter:drill-in f:role(all/root/standalone/stray/lib) %s:search Space:toggle e:export-html %s:packs %s:quit",
					config.PrimaryKey(kb.Filter), config.PrimaryKey(kb.SwitchPane), config.PrimaryKey(kb.Quit))
			}
		}
	}
	return helpBarStyle.Render(truncate(hint, m.width-2))
}

func (m Model) renderModalOverlay() string {
	var body string
	switch m.modal {
	case modalNewPack:
		sa := "[ ] Disabled"
		if m.modalToggle {
			sa = badgeEnabledStyle.Render("[x] Enabled (Space Age + Quality + Elevated Rails)")
		}
		f3 := "  Space Age DLC: " + sa
		if m.modalFocus == 2 {
			f3 = badgeActivePackStyle.Render("> Space Age DLC: ") + sa
		}
		body = fmt.Sprintf("%s\n\nName:\n%s\n\nFactorio Version:\n%s\n\n%s\n\n%s",
			paneTitleStyle.Render("Create New Modpack"),
			m.modalInput1.View(),
			m.modalInput2.View(),
			f3,
			mutedStyle.Render("Tab: next field  •  Space: toggle DLC  •  Enter: create  •  Esc: cancel"),
		)
	case modalClonePack:
		body = fmt.Sprintf("%s\n\nClone %q as:\n%s\n\n%s",
			paneTitleStyle.Render("Clone Modpack"),
			m.currentMF.Name,
			m.modalInput1.View(),
			mutedStyle.Render("Enter: clone  •  Esc: cancel"),
		)
	case modalAddLocal:
		mode := "[ ] Copy into pack (self-contained)"
		if m.modalToggle {
			mode = badgeLocalStyle.Render("[x] Symlink (great for live mod development!)")
		}
		mLine := "  Mode: " + mode
		if m.modalFocus == 1 {
			mLine = badgeActivePackStyle.Render("> Mode: ") + mode
		}
		body = fmt.Sprintf("%s\n\nPath to local .zip or unpacked mod folder:\n%s\n\n%s\n\n%s",
			paneTitleStyle.Render("Add Local / Non-Uploaded Mod"),
			m.modalInput1.View(),
			mLine,
			mutedStyle.Render("Tab: switch  •  Space: toggle copy/symlink  •  Enter: add  •  Esc: cancel"),
		)
	case modalImport:
		dl := "[ ] Manifest only (skip portal downloads)"
		if m.modalToggle {
			dl = badgeEnabledStyle.Render("[x] Auto-download portal mods")
		}
		dlLine := "  Downloads: " + dl
		if m.modalFocus == 2 {
			dlLine = badgeActivePackStyle.Render("> Downloads: ") + dl
		}
		body = fmt.Sprintf("%s\n\nSource (Factorio mods/ dir, save .zip, .fmmpack.zip, or mod-list.json):\n%s\n\nPack Name (optional):\n%s\n\n%s\n\n%s",
			paneTitleStyle.Render("Import Modpack / Save / Mods Folder"),
			m.modalInput1.View(),
			m.modalInput2.View(),
			dlLine,
			mutedStyle.Render("Tab: next  •  Space: toggle download  •  Enter: import  •  Esc: cancel"),
		)
	case modalExport:
		inc := "[ ] Exclude local mods (manifest only)"
		if m.modalToggle {
			inc = badgeEnabledStyle.Render("[x] Bundle non-uploaded local mods inside .zip")
		}
		incLine := "  Local Mods: " + inc
		if m.modalFocus == 1 {
			incLine = badgeActivePackStyle.Render("> Local Mods: ") + inc
		}
		body = fmt.Sprintf("%s\n\nExport Path (.fmmpack.zip or .json):\n%s\n\n%s\n\n%s",
			paneTitleStyle.Render("Export Modpack"),
			m.modalInput1.View(),
			incLine,
			mutedStyle.Render("Tab: switch  •  Space: toggle local bundle  •  Enter: export  •  Esc: cancel"),
		)
	case modalEditSetting:
		body = fmt.Sprintf("%s\n\nSetting: %s (%s)\nScope:   %s\n\nValue:\n%s\n\n%s",
			paneTitleStyle.Render("Edit Mod Setting (mod-settings.dat)"),
			badgeActivePackStyle.Render(m.editSettingName),
			m.editSettingType,
			m.editSettingScope,
			m.modalInput1.View(),
			mutedStyle.Render("Enter: save (auto-creates mod-settings.dat.bak)  •  Esc: cancel"),
		)
	case modalRollbackMod:
		var lines []string
		lines = append(lines, paneTitleStyle.Render(fmt.Sprintf("Rollback Mod: %s", m.rollbackModName)), "")
		for i, cand := range m.rollbackCandidates {
			meta := cand.FileName
			if !cand.ReplacedAt.IsZero() {
				meta = fmt.Sprintf("replaced %s", cand.ReplacedAt.Local().Format("2006-01-02 15:04"))
			}
			if !cand.RetainUntil.IsZero() {
				meta += fmt.Sprintf(" (kept until %s)", cand.RetainUntil.Local().Format("2006-01-02"))
			}
			row := fmt.Sprintf("  %-12s  %s", cand.Version, mutedStyle.Render(meta))
			if i == m.rollbackCursor {
				row = badgeActivePackStyle.Render("> ") + fmt.Sprintf("%-12s  %s", cand.Version, meta)
			}
			lines = append(lines, row)
		}
		lines = append(lines, "", mutedStyle.Render("↑/↓: select version  •  Enter: rollback from pool  •  Esc: cancel"))
		body = strings.Join(lines, "\n")

	case modalSnapshots:
		var lines []string
		lines = append(lines, paneTitleStyle.Render(fmt.Sprintf("CoW Snapshots: %s", m.currentMF.Name)), "")
		if m.snapshotCreating {
			lines = append(lines, "Snapshot label (optional):", m.modalInput1.View(), "",
				mutedStyle.Render("Enter: create CoW snapshot  •  Esc: cancel"))
		} else {
			if len(m.packSnapshots) == 0 {
				lines = append(lines, mutedStyle.Render("No snapshots yet. Press 'n' to create one!"))
			} else {
				for i, snap := range m.packSnapshots {
					cowTag := ""
					if snap.CoWFiles > 0 {
						cowTag = fmt.Sprintf(" [%d CoW]", snap.CoWFiles)
					}
					label := snap.Label
					if label == "" {
						label = "manual"
					}
					row := fmt.Sprintf("  %-22s  %-14s  %d mods%s", snap.ID, truncate(label, 14), snap.ModCount, cowTag)
					if i == m.snapshotCursor {
						row = badgeActivePackStyle.Render("> ") + fmt.Sprintf("%-22s  %-14s  %d mods%s", snap.ID, truncate(label, 14), snap.ModCount, cowTag)
					}
					lines = append(lines, row)
				}
			}
			lines = append(lines, "", mutedStyle.Render("n: new snapshot  •  Enter: restore selected  •  d: delete  •  Esc: close"))
		}
		body = strings.Join(lines, "\n")

	case modalPool:
		st := m.poolStats
		engine := m.mgr.Config.Compression.EffectiveMode()
		if engine == "auto" {
			if m.mgr.Config.Compression.ResolveOxipng() != "" {
				engine = fmt.Sprintf("auto (oxipng -o%d + DEFLATE-9)", m.mgr.Config.Compression.EffectiveLevel())
			} else {
				engine = "auto (DEFLATE-9; oxipng not found)"
			}
		}
		lines := []string{
			paneTitleStyle.Render("Mod Cache Pool & Storage Optimizer"),
			"",
			fmt.Sprintf("Pool Directory:      %s", st.Dir),
			fmt.Sprintf("Cached Zips:         %d  (optimized: %d)", st.Count, st.OptimizedCount),
			fmt.Sprintf("Cold-Deduped Mods:   %d  (blob store: %s)", st.ColdCount, formatBytesTUI(st.BlobBytes)),
			fmt.Sprintf("Retained (Rollback): %d", st.RetainedCount),
			fmt.Sprintf("Total Disk Usage:    %s", formatBytesTUI(st.TotalBytes)),
			fmt.Sprintf("Total Space Saved:   %s", badgeEnabledStyle.Render(formatBytesTUI(st.SavedBytes))),
			fmt.Sprintf("Compression Engine:  %s", engine),
			fmt.Sprintf("Cold Version Dedup:  %v", m.mgr.Config.Compression.IsColdDedupEnabled()),
			"",
			mutedStyle.Render("o / Enter: optimize & cold-dedup pool  •  p: prune expired  •  F: force-prune  •  Esc: close"),
		}
		body = strings.Join(lines, "\n")

	case modalWhyMod:
		if m.whyReport == nil {
			body = "No dependency data."
		} else {
			w := m.whyReport
			pinTag := ""
			if w.Mod.Pinned {
				pinTag = " " + badgeActivePackStyle.Render("[PINNED]")
			}
			lines := []string{
				paneTitleStyle.Render(fmt.Sprintf("Dependency Info: %s (%s)", w.Mod.Name, w.Mod.Version)) + pinTag,
				"",
			}
			if w.IsRoot {
				lines = append(lines, badgeEnabledStyle.Render("Top-level mod")+" — not required by any other enabled mod.")
			} else {
				lines = append(lines, fmt.Sprintf("Required by:  %s", strings.Join(w.RequiredBy, ", ")))
			}
			if len(w.OptionalBy) > 0 {
				lines = append(lines, fmt.Sprintf("Optional for: %s", strings.Join(w.OptionalBy, ", ")))
			}
			if len(w.Chains) > 0 {
				lines = append(lines, "", paneTitleStyle.Render("Dependency Chains:"))
				for i, ch := range w.Chains {
					if i >= 6 {
						lines = append(lines, mutedStyle.Render(fmt.Sprintf("  ... and %d more", len(w.Chains)-i)))
						break
					}
					lines = append(lines, "  "+strings.Join(ch, " -> "))
				}
			}
			if len(w.DependsOn) > 0 {
				lines = append(lines, "", paneTitleStyle.Render("Depends On:"))
				for i, d := range w.DependsOn {
					if i >= 8 {
						lines = append(lines, mutedStyle.Render(fmt.Sprintf("  ... and %d more", len(w.DependsOn)-i)))
						break
					}
					opt := ""
					if d.Optional {
						opt = " (optional)"
					}
					lines = append(lines, "  - "+d.Raw+opt)
				}
			}
			lines = append(lines, "", mutedStyle.Render("Press Esc, w, or Enter to close."))
			body = strings.Join(lines, "\n")
		}

	case modalUpdatePreview:
		pinnedCnt, localCnt := 0, 0
		for _, st := range m.pendingAllStatus {
			if st.Pinned {
				pinnedCnt++
			} else if st.Status == "local" {
				localCnt++
			}
		}
		lines := []string{
			paneTitleStyle.Render(fmt.Sprintf("Update Preview (%d update(s); %d pinned, %d local skipped)", len(m.pendingUpdates), pinnedCnt, localCnt)),
			"",
		}
		maxRows := 7
		start := 0
		if m.updateCursor >= maxRows {
			start = m.updateCursor - maxRows + 1
		}
		for i := start; i < len(m.pendingUpdates) && i < start+maxRows; i++ {
			st := m.pendingUpdates[i]
			row := fmt.Sprintf("  %-26s  %s -> %s", truncate(st.ModName, 26), st.CurrentVersion, st.LatestVersion)
			if i == m.updateCursor {
				row = badgeActivePackStyle.Render("> ") + fmt.Sprintf("%-26s  %s -> %s", truncate(st.ModName, 26), st.CurrentVersion, st.LatestVersion)
			}
			lines = append(lines, row)
		}
		lines = append(lines, "", mutedStyle.Render(strings.Repeat("─", min(76, max(20, m.width-12)))))
		if m.updateCursor >= 0 && m.updateCursor < len(m.pendingUpdates) {
			sel := m.pendingUpdates[m.updateCursor]
			lines = append(lines, paneTitleStyle.Render(fmt.Sprintf("Changelog: %s (%s -> %s)", sel.ModName, sel.CurrentVersion, sel.LatestVersion)))
			if sel.Changelog == "" {
				lines = append(lines, mutedStyle.Render("  (No changelog entries provided by mod author.)"))
			} else {
				clLines := strings.Split(sel.Changelog, "\n")
				if len(clLines) > 10 {
					clLines = append(clLines[:10], "  ... (run `fmm portal changelog "+sel.ModName+"` for full notes)")
				}
				for _, cl := range clLines {
					lines = append(lines, truncate(cl, min(78, max(24, m.width-10))))
				}
			}
		}
		lines = append(lines, "", mutedStyle.Render("↑/↓: inspect changelogs  •  Enter/y: apply updates (auto-snapshots first)  •  Esc: cancel"))
		body = strings.Join(lines, "\n")

	case modalDiagnose:
		if m.diagnoseReport == nil {
			body = "No Factorio log report loaded."
		} else {
			r := m.diagnoseReport
			lines := []string{
				paneTitleStyle.Render("Factorio Crash & Startup Log Analyzer"),
				mutedStyle.Render("Log: " + r.LogPath),
				"",
			}
			if len(r.ErrorLines) == 0 && len(r.ImplicatedMods) == 0 {
				lines = append(lines, badgeEnabledStyle.Render("✓ No mod load errors or crashes found in the latest Factorio log."))
			} else {
				if r.ErrorSummary != "" {
					lines = append(lines, badgeErrorStyle.Render("Error: ")+truncate(r.ErrorSummary, 72))
				}
				if len(r.ImplicatedMods) > 0 {
					lines = append(lines, "", paneTitleStyle.Render(fmt.Sprintf("Implicated Mod(s) (%d):", len(r.ImplicatedMods))))
					for i, dm := range r.ImplicatedMods {
						if i >= 6 {
							lines = append(lines, mutedStyle.Render(fmt.Sprintf("  ... and %d more", len(r.ImplicatedMods)-i)))
							break
						}
						rb := ""
						if dm.CanRollback {
							rb = " " + badgeEnabledStyle.Render("[rollback -> "+dm.RollbackVer+"]")
						}
						lines = append(lines, fmt.Sprintf("  • %s (%s)%s", dm.Name, dm.Version, rb))
					}
				}
				if len(r.Suggestions) > 0 {
					lines = append(lines, "", paneTitleStyle.Render("Suggested CLI Fixes:"))
					for i, s := range r.Suggestions {
						if i >= 5 {
							break
						}
						lines = append(lines, "  "+truncate(s, 76))
					}
				}
			}
			lines = append(lines, "", mutedStyle.Render("Press Esc, D, or Enter to close."))
			body = strings.Join(lines, "\n")
		}

	case modalConfirmDeletePack:
		body = fmt.Sprintf("%s\n\nPermanently delete modpack %q and its isolated mods/ folder?\n(Shared portal downloads cache is preserved.)\n\n%s",
			badgeErrorStyle.Render("Confirm Delete Modpack"),
			m.modalTarget,
			mutedStyle.Render("y / Enter: delete  •  n / Esc: cancel"),
		)
	case modalConfirmRemoveMod:
		body = fmt.Sprintf("%s\n\nRemove mod %q from pack %q?\n\n%s",
			badgeErrorStyle.Render("Confirm Remove Mod"),
			m.modalTarget,
			m.currentMF.Name,
			mutedStyle.Render("y / Enter: remove  •  n / Esc: cancel"),
		)
	case modalHelp:
		kb := &m.mgr.Config.Keybinds
		body = strings.Join([]string{
			paneTitleStyle.Render("FMM Keybindings (configurable in ~/.config/fmm/config.json)"),
			"",
			fmt.Sprintf("Global:   %s (pane) • %s/%s/%s/%s or %s/%s (tabs) • %s (help) • %s (quit)",
				config.FormatKeys(kb.SwitchPane), config.PrimaryKey(kb.TabInstalled), config.PrimaryKey(kb.TabPortal),
				config.PrimaryKey(kb.TabHealth), config.PrimaryKey(kb.TabSettings), config.PrimaryKey(kb.TabPrev),
				config.PrimaryKey(kb.TabNext), config.PrimaryKey(kb.Help), config.FormatKeys(kb.Quit)),
			fmt.Sprintf("Packs:    %s (new) • %s (clone) • %s (snapshots) • %s (pool/optimize) • %s (import) • %s (export) • %s (activate) • %s (launch) • %s (delete)",
				config.PrimaryKey(kb.NewPack), config.PrimaryKey(kb.ClonePack), config.PrimaryKey(kb.SnapshotPack),
				config.PrimaryKey(kb.PoolManager),
				config.PrimaryKey(kb.Import), config.PrimaryKey(kb.Export), config.PrimaryKey(kb.ActivatePack),
				config.PrimaryKey(kb.LaunchPack), config.FormatKeys(kb.DeletePack)),
			fmt.Sprintf("Mods:     %s (toggle) • %s (pin) • %s (why/deps) • %s (filter) • %s (add local) • %s (update+changelog) • %s (rollback) • %s (fix deps) • %s (remove)",
				config.FormatKeys(kb.ToggleMod), config.PrimaryKey(kb.PinMod), config.PrimaryKey(kb.WhyMod),
				config.PrimaryKey(kb.Filter), config.PrimaryKey(kb.AddLocal),
				config.PrimaryKey(kb.UpdateMods), config.PrimaryKey(kb.RollbackMod), config.PrimaryKey(kb.FixDeps),
				config.FormatKeys(kb.RemoveMod)),
			fmt.Sprintf("Portal:   %s (search) • %s (sync cache) • %s (sort) • %s (install + deps)",
				config.PrimaryKey(kb.Filter), config.PrimaryKey(kb.SyncPortal), config.PrimaryKey(kb.CycleSort),
				config.FormatKeys(kb.InstallMod)),
			fmt.Sprintf("Settings: %s (toggle/edit) • %s (filter) • %s (scope) • %s (reset default)",
				config.FormatKeys(kb.EditSetting), config.PrimaryKey(kb.Filter), config.PrimaryKey(kb.CycleScope),
				config.FormatKeys(kb.ResetSetting)),
			fmt.Sprintf("Deps (%s): Enter (drill into neighbors) • f (filter All/Roots/Standalone/Stray/Libs) • %s (search) • Space (toggle) • e (HTML graph)",
				config.PrimaryKey(kb.TabDeps), config.PrimaryKey(kb.Filter)),
			"",
			mutedStyle.Render("Tip: Customize all keybinds & retention policy in ~/.config/fmm/config.json (or Nix Home Manager)."),
			mutedStyle.Render("Press Esc or Enter to close."),
		}, "\n")
	}

	if m.modalErrText != "" {
		body += "\n\n" + badgeErrorStyle.Render("Error: "+m.modalErrText)
	}
	box := modalBoxStyle.Width(min(84, m.width-6)).Render(body)
	return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, box)
}

func renderProgressBar(pct float64, width int) string {
	if width <= 0 {
		return ""
	}
	if pct < 0 {
		pct = 0
	} else if pct > 1 {
		pct = 1
	}
	filled := int(pct*float64(width) + 0.5)
	if filled > width {
		filled = width
	}
	filledStr := lipgloss.NewStyle().Foreground(colorAmber).Render(strings.Repeat("█", filled))
	emptyStr := mutedStyle.Render(strings.Repeat("░", width-filled))
	return "[" + filledStr + emptyStr + "]"
}

func clampLine(s string, maxW int) string {
	if maxW <= 0 {
		return ""
	}
	return lipgloss.NewStyle().Inline(true).MaxWidth(maxW).Render(s)
}

func selectedLine(s string, maxW int) string {
	if maxW <= 0 {
		return ""
	}
	clamped := clampLine(s, maxW)
	return selectedRowStyle.Inline(true).Width(maxW).MaxWidth(maxW).Render(clamped)
}

func padRightVisual(s string, width int) string {
	w := lipgloss.Width(s)
	if w >= width {
		return s
	}
	return s + strings.Repeat(" ", width-w)
}

func truncate(s string, maxLen int) string {
	if maxLen <= 0 {
		return ""
	}
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	r := []rune(s)
	if len(r) <= maxLen {
		return s
	}
	if maxLen <= 1 {
		return string(r[:maxLen])
	}
	return string(r[:maxLen-1]) + "…"
}

func formatBytesTUI(b int64) string {
	switch {
	case b >= 1<<30:
		return fmt.Sprintf("%.2f GiB", float64(b)/(1<<30))
	case b >= 1<<20:
		return fmt.Sprintf("%.1f MiB", float64(b)/(1<<20))
	case b >= 1<<10:
		return fmt.Sprintf("%.1f KiB", float64(b)/(1<<10))
	default:
		return fmt.Sprintf("%d B", b)
	}
}

func formatDownloads(n int) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1_000_000)
	case n >= 1_000:
		return fmt.Sprintf("%.1fK", float64(n)/1_000)
	default:
		return fmt.Sprintf("%d", n)
	}
}

// Keep unused import check satisfied if factorio types are referenced.
var _ = factorio.IsBuiltinMod
