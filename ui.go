package main

import (
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

var (
	colorGreen  = lipgloss.Color("2")
	colorYellow = lipgloss.Color("3")
	colorGray   = lipgloss.Color("8")
	colorAccent = lipgloss.Color("6")

	styleDim     = lipgloss.NewStyle().Foreground(colorGray)
	styleTitle   = lipgloss.NewStyle().Bold(true).Foreground(colorAccent)
	styleHeading = lipgloss.NewStyle().Bold(true).Foreground(colorGray)
	styleCursor  = lipgloss.NewStyle().Reverse(true)
	stylePanel   = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(colorGray)
)

const (
	startingServicesNote = "starting services…"
	listWidth            = 32
	logLinesToShow       = 2000
	brewRefreshTime      = 30 * time.Second
	memRefreshTime       = 2 * time.Second
)

// item is one selectable row: a service or a process.
type item struct {
	svc  *Service
	busy bool
	proc *Proc
	rss  int
}

func (it *item) name() string {
	if it.svc != nil {
		return it.svc.Formula
	}
	return it.proc.Spec.Name
}

func (it *item) log() *LogBuffer {
	if it.svc != nil {
		return it.svc.Log
	}
	return it.proc.Log
}

func (it *item) running() bool {
	if it.svc != nil {
		return it.svc.Info.Running
	}
	return it.proc.Running()
}

type (
	tickMsg     struct{}
	memTickMsg  struct{}
	brewTickMsg struct{}
	memMsg      struct{ table ProcessTable }
	brewMsg     struct {
		services []BrewService
		err      error
	}
	svcDoneMsg struct {
		formula string
		start   bool
		output  string
		err     error
	}
	procDoneMsg struct{ name, note string }
)

type model struct {
	project   *Project
	cfg       Config
	autostart bool

	services []*item
	procs    []*item
	cursor   int

	brewLoaded     bool
	pendingProcs   bool
	status         string
	viewport       viewport.Model
	width, height  int
	stopTails      chan struct{}
	confirmEmpty   string
	lastRenderedIx int
}

func newModel(p *Project, cfg Config, specs []ProcSpec, autostart bool) *model {
	m := &model{
		project:        p,
		cfg:            cfg,
		autostart:      autostart,
		stopTails:      make(chan struct{}),
		lastRenderedIx: -1,
	}
	for _, spec := range specs {
		m.procs = append(m.procs, &item{proc: NewProc(spec, p.Dir)})
	}
	return m
}

func (m *model) items() []*item {
	return append(slices.Clone(m.services), m.procs...)
}

func (m *model) selected() *item {
	items := m.items()
	if len(items) == 0 {
		return nil
	}
	m.cursor = min(max(m.cursor, 0), len(items)-1)
	return items[m.cursor]
}

func (m *model) Init() tea.Cmd {
	return tea.Batch(loadBrew, readMem, tick(), brewTick())
}

// brewTick schedules the periodic brew refresh. Only Init and the tick
// itself call it, so there is always exactly one timer.
func brewTick() tea.Cmd {
	return tea.Tick(brewRefreshTime, func(time.Time) tea.Msg { return brewTickMsg{} })
}

func tick() tea.Cmd {
	return tea.Tick(150*time.Millisecond, func(time.Time) tea.Msg { return tickMsg{} })
}

func loadBrew() tea.Msg {
	services, err := ListBrewServices()
	return brewMsg{services, err}
}

func readMem() tea.Msg {
	table, _ := ReadProcessTable()
	return memMsg{table}
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.viewport.Width = max(10, m.width-listWidth-4)
		m.viewport.Height = max(3, m.height-4)
		m.refreshLog(true)
		return m, nil
	case tickMsg:
		if dirty.Swap(false) {
			m.refreshLog(false)
		}
		return m, tick()
	case memTickMsg:
		return m, readMem
	case brewTickMsg:
		return m, tea.Batch(loadBrew, brewTick())
	case memMsg:
		m.applyMem(msg.table)
		return m, tea.Tick(memRefreshTime, func(time.Time) tea.Msg { return memTickMsg{} })
	case brewMsg:
		return m, m.applyBrew(msg)
	case svcDoneMsg:
		return m, m.applySvcDone(msg)
	case procDoneMsg:
		m.clearNote(msg.note)
		for _, it := range m.procs {
			if msg.name == "" || it.proc.Spec.Name == msg.name {
				it.busy = false
			}
		}
		dirty.Store(true)
		return m, nil
	case tea.KeyMsg:
		return m, m.handleKey(msg)
	}
	return m, nil
}

func (m *model) handleKey(msg tea.KeyMsg) tea.Cmd {
	key := msg.String()
	if key != "D" && m.confirmEmpty != "" {
		m.confirmEmpty = ""
		m.status = ""
	}
	switch key {
	case "q", "ctrl+c":
		return tea.Quit
	case "up", "k":
		m.cursor--
		m.selected()
		m.refreshLog(true)
	case "down", "j":
		m.cursor++
		m.selected()
		m.refreshLog(true)
	case " ", "enter":
		return m.toggle()
	case "r":
		if it := m.selected(); it != nil && it.proc != nil && !it.busy {
			it.busy = true
			proc := it.proc
			note := m.showNote("restarting " + proc.Spec.Name + "…")
			return func() tea.Msg {
				_ = proc.Restart()
				return procDoneMsg{proc.Spec.Name, note}
			}
		}
	case "a":
		return m.startDefaults()
	case "x":
		return m.stopAllProcs()
	case "c":
		if it := m.selected(); it != nil {
			it.log().Clear()
		}
	case "D":
		m.emptyLogFiles()
	case "pgup", "b":
		m.viewport.HalfPageUp()
	case "pgdown", "f":
		m.viewport.HalfPageDown()
	case "home", "g":
		m.viewport.GotoTop()
	case "end", "G":
		m.viewport.GotoBottom()
	}
	return nil
}

func (m *model) toggle() tea.Cmd {
	it := m.selected()
	if it == nil {
		return nil
	}
	if it.proc != nil {
		if it.busy {
			return nil
		}
		proc := it.proc
		if proc.Running() {
			it.busy = true
			note := m.showNote("stopping " + proc.Spec.Name + "…")
			return func() tea.Msg {
				proc.Stop()
				return procDoneMsg{proc.Spec.Name, note}
			}
		}
		_ = proc.Start()
		return nil
	}
	svc := it.svc
	if svc.Busy != "" {
		return nil
	}
	if !svc.Info.Running {
		return m.startService(svc)
	}
	return m.stopService(svc)
}

// emptyLogFiles truncates the selected service's log files after the user
// presses D a second time.
func (m *model) emptyLogFiles() {
	it := m.selected()
	if it == nil || it.svc == nil || len(it.svc.LogPaths()) == 0 {
		m.status = "no log file to empty"
		return
	}
	svc := it.svc
	files := strings.Join(svc.LogPaths(), ", ")
	prompt := "Empty " + files + "? Press D again to confirm."
	// Empty only while the prompt is still on screen.
	if m.confirmEmpty != svc.Formula || m.status != prompt {
		m.confirmEmpty = svc.Formula
		m.status = prompt
		return
	}
	m.confirmEmpty = ""
	if err := svc.EmptyLogFiles(); err != nil {
		m.status = err.Error()
		return
	}
	// Other services can write to the same file (php and php@8.5 share
	// php-fpm.log), so their copies of it go too.
	for _, other := range m.services {
		if sharesLogFile(other.svc, svc) {
			other.svc.Log.Clear()
		}
	}
	m.status = "emptied " + files
}

func sharesLogFile(a, b *Service) bool {
	for _, path := range a.LogPaths() {
		if slices.Contains(b.LogPaths(), path) {
			return true
		}
	}
	return false
}

// showNote shows a progress note unless another message, such as an error
// or a prompt, is on screen, and returns the note for clearNote.
func (m *model) showNote(note string) string {
	if m.status == "" {
		m.status = note
	}
	return note
}

// clearNote removes a progress note once its work is done, leaving any
// other message in place.
func (m *model) clearNote(note string) {
	if m.status == note {
		m.status = ""
	}
}

func (m *model) startService(svc *Service) tea.Cmd {
	svc.Busy = "starting"
	formula, info := svc.Formula, svc.Info
	info.Name = formula
	return func() tea.Msg {
		out, err := StartBrewService(info)
		return svcDoneMsg{formula, true, out, err}
	}
}

func (m *model) stopService(svc *Service) tea.Cmd {
	svc.Busy = "stopping"
	formula, info := svc.Formula, svc.Info
	return func() tea.Msg {
		out, err := StopBrewService(info)
		return svcDoneMsg{formula, false, out, err}
	}
}

// startDefaults starts the needed services, then the autostart processes
// once those services have been started.
func (m *model) startDefaults() tea.Cmd {
	var cmds []tea.Cmd
	for _, it := range m.services {
		svc := it.svc
		if svc.Needed && !svc.Info.Running && svc.Busy == "" {
			cmds = append(cmds, m.startService(svc))
		}
	}
	m.pendingProcs = true
	if len(cmds) == 0 {
		m.startPendingProcs()
	} else {
		m.showNote(startingServicesNote)
	}
	return tea.Batch(cmds...)
}

func (m *model) startPendingProcs() {
	if !m.pendingProcs {
		return
	}
	for _, it := range m.services {
		if it.svc.Busy == "starting" {
			return
		}
	}
	m.pendingProcs = false
	m.clearNote(startingServicesNote)
	for _, it := range m.procs {
		if it.proc.Spec.Autostart {
			_ = it.proc.Start()
		}
	}
}

func (m *model) stopAllProcs() tea.Cmd {
	var procs []*Proc
	for _, it := range m.procs {
		procs = append(procs, it.proc)
	}
	note := m.showNote("stopping processes…")
	return func() tea.Msg {
		StopAll(procs)
		return procDoneMsg{"", note}
	}
}

// StopAll stops every process in parallel.
func StopAll(procs []*Proc) {
	done := make(chan struct{})
	for _, p := range procs {
		go func() {
			p.Stop()
			done <- struct{}{}
		}()
	}
	for range procs {
		<-done
	}
}

func (m *model) applyBrew(msg brewMsg) tea.Cmd {
	if msg.err != nil {
		m.status = msg.err.Error()
		return nil
	}
	if !m.brewLoaded {
		m.addServices(msg.services)
	}
	for _, it := range m.services {
		for _, info := range msg.services {
			if info.Name == it.svc.Formula {
				it.svc.Info = info
				it.svc.TailLog(m.stopTails)
			}
		}
	}
	// List every other Homebrew service, running or not, so any of them can
	// be started or stopped from here.
	for _, info := range msg.services {
		if m.findService(info.Name) == nil {
			it := &item{svc: NewService(info.Name, false)}
			it.svc.Info = info
			it.svc.TailLog(m.stopTails)
			m.services = append(m.services, it)
		}
	}
	dirty.Store(true)
	if !m.brewLoaded {
		m.brewLoaded = true
		m.refreshLog(true)
		if m.autostart {
			return m.startDefaults()
		}
	}
	return nil
}

// addServices adds the services the project needs, needed ones first.
func (m *model) addServices(infos []BrewService) {
	var formulas []string
	for _, family := range NeededServiceFamilies(m.project.Env) {
		formula, ok := ResolveFormula(family, m.cfg, infos)
		if !ok {
			m.status = "no Homebrew service found for " + family
			continue
		}
		formulas = append(formulas, formula)
	}
	formulas = append(formulas, m.cfg.Services...)
	for _, formula := range formulas {
		if m.findService(formula) != nil {
			continue
		}
		m.services = append(m.services, &item{svc: NewService(formula, true)})
	}
}

func (m *model) findService(formula string) *item {
	for _, it := range m.services {
		if it.svc.Formula == formula {
			return it
		}
	}
	return nil
}

func (m *model) applySvcDone(msg svcDoneMsg) tea.Cmd {
	it := m.findService(msg.formula)
	if it == nil {
		return nil
	}
	it.svc.Busy = ""
	command, output, _ := strings.Cut(strings.TrimSpace(msg.output), "\n")
	if command != "" {
		it.svc.Log.Println(styleDim.Render("$ " + command))
	}
	if strings.TrimSpace(output) != "" {
		it.svc.Log.Println(strings.TrimSpace(output))
	}
	if msg.err != nil {
		m.status = msg.formula + ": " + msg.err.Error()
		if msg.start && m.pendingProcs {
			// The processes would only fail without this service.
			m.pendingProcs = false
			m.status += " (processes not started; press a to retry)"
		}
	} else {
		it.svc.Info.Running = msg.start
	}
	m.startPendingProcs()
	return loadBrew
}

func (m *model) applyMem(table ProcessTable) {
	for _, it := range m.items() {
		pid := 0
		if it.svc != nil {
			pid = it.svc.Info.PID
		} else {
			pid = it.proc.PID()
		}
		rss, ok := table.TreeRSS(pid)
		if !ok {
			rss = 0
		}
		it.rss = rss
	}
}

// refreshLog shows the selected item's log, following the end unless the
// user scrolled up. force also applies when the selection changed.
func (m *model) refreshLog(force bool) {
	it := m.selected()
	if it == nil || m.viewport.Width == 0 {
		return
	}
	following := m.viewport.AtBottom() || force || m.lastRenderedIx != m.cursor
	m.lastRenderedIx = m.cursor
	text := it.log().String()
	if text == "" {
		text = styleDim.Render(emptyLogHint(it))
	}
	lines := strings.Split(text, "\n")
	if len(lines) > logLinesToShow {
		lines = lines[len(lines)-logLinesToShow:]
	}
	for i, line := range lines {
		lines[i] = ansi.Hardwrap(line, m.viewport.Width, true)
	}
	m.viewport.SetContent(strings.Join(lines, "\n"))
	if following {
		m.viewport.GotoBottom()
	}
}

func emptyLogHint(it *item) string {
	if it.proc != nil {
		return "$ " + it.proc.Spec.Command + "\n\nPress space to start."
	}
	return "Homebrew has no log file for " + it.svc.Formula +
		".\nOutput of brew services commands appears here."
}

func (m *model) View() string {
	if m.width == 0 {
		return ""
	}
	header := m.headerView()
	list := stylePanel.Width(listWidth).Height(m.viewport.Height).Render(m.listView())
	logPanel := stylePanel.Width(m.viewport.Width).Height(m.viewport.Height).
		Render(m.viewport.View())
	body := lipgloss.JoinHorizontal(lipgloss.Top, list, logPanel)
	return lipgloss.JoinVertical(lipgloss.Left, header, body, m.footerView())
}

func (m *model) headerView() string {
	total := 0
	for _, it := range m.items() {
		total += it.rss
	}
	left := styleTitle.Render("stoke") + " " + m.project.Name + " " +
		styleDim.Render(m.project.Dir)
	right := "total " + FormatKiB(total)
	left = ansi.Truncate(left, max(0, m.width-lipgloss.Width(right)-1), "…")
	gap := max(1, m.width-lipgloss.Width(left)-lipgloss.Width(right))
	return ansi.Truncate(left+strings.Repeat(" ", gap)+right, m.width, "…")
}

func (m *model) listView() string {
	var lines []string
	cursorLine := 0
	addRow := func(it *item, index int) {
		if index == m.cursor {
			cursorLine = len(lines)
		}
		lines = append(lines, m.rowView(it, index))
	}
	index := 0
	lines = append(lines, styleHeading.Render("SERVICES"))
	if !m.brewLoaded {
		lines = append(lines, styleDim.Render("  loading…"))
	} else if len(m.services) == 0 {
		lines = append(lines, styleDim.Render("  none"))
	}
	shownOther := false
	for _, it := range m.services {
		if !it.svc.Needed && !shownOther {
			lines = append(lines, "", styleHeading.Render("OTHER SERVICES"))
			shownOther = true
		}
		addRow(it, index)
		index++
	}
	lines = append(lines, "", styleHeading.Render("PROCESSES"))
	for _, it := range m.procs {
		addRow(it, index)
		index++
	}
	return strings.Join(visibleWindow(lines, cursorLine, m.viewport.Height), "\n")
}

// visibleWindow returns at most height lines that include cursor, scrolling
// only as far as needed to keep it in view.
func visibleWindow(lines []string, cursor, height int) []string {
	if height <= 0 || len(lines) <= height {
		return lines
	}
	start := max(0, cursor-height+1)
	return lines[start : start+height]
}

func (m *model) rowView(it *item, index int) string {
	dot := lipgloss.NewStyle().Foreground(colorGray).Render("○")
	if it.running() {
		dot = lipgloss.NewStyle().Foreground(colorGreen).Render("●")
	}
	if it.svc != nil && it.svc.Busy != "" {
		dot = lipgloss.NewStyle().Foreground(colorYellow).Render("◐")
	}
	name := it.name()
	if it.svc != nil && !it.svc.Needed {
		name = styleDim.Render(name)
	}
	right := ""
	if it.rss > 0 {
		right = FormatKiB(it.rss)
	} else if it.svc != nil && it.svc.Busy != "" {
		right = it.svc.Busy + "…"
	}
	marker := " "
	if index == m.cursor {
		marker = "▸"
	}
	left := marker + dot + " " + ansi.Truncate(name, listWidth-13, "…")
	gap := max(1, listWidth-lipgloss.Width(left)-lipgloss.Width(right))
	row := left + strings.Repeat(" ", gap) + right
	if index == m.cursor {
		return styleCursor.Render(ansi.Strip(row))
	}
	return row
}

func (m *model) footerView() string {
	text := "↑↓ select  space start/stop  r restart  a start all" +
		"  x stop processes  c clear  D empty log file  q quit"
	style := styleDim
	if m.status != "" {
		text = m.status
		style = lipgloss.NewStyle().Foreground(colorYellow)
	}
	// One line only: a wrapped footer would push the header off screen.
	return style.Render(ansi.Truncate(text, m.width, "…"))
}
