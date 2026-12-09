package tui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/progress"
	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"

	"forkbox/internal/api"
	"forkbox/internal/profile"
)

// Tabs, in header order; the tab number in the header is the index plus one.
const (
	tabStatus = iota
	tabLogs
	tabConnections
	tabSettings
	tabCount
)

// tabTitles are the tab names in tab order.
var tabTitles = []string{"Status", "Logs", "Connections", "Settings"}

// Sub-pages of the Settings tab, in sidebar order. Routing lives here too:
// it is the second page, right after the profile form.
const (
	settingsProfile = iota
	settingsRouting
	settingsSources
	settingsProfiles
	settingsCores
	settingsGroups
	settingsLayout
	settingsPageCount
)

// settingsPageTitles are the sidebar entries in page order.
var settingsPageTitles = []string{"Profile", "Routing", "Sources", "Profiles", "Cores", "Groups", "Layout"}

const (
	maxLogLines  = 1000
	logBacklog   = 500
	errLifetime  = 5 * time.Second
	sseMinDelay  = time.Second
	sseMaxDelay  = 8 * time.Second
	defaultPoll  = 2 * time.Second
	defaultWidth = 120
	defaultHeigh = 40
	infoLifetime = 4 * time.Second
)

// Options tunes the model.
type Options struct {
	PollEvery     time.Duration    // status/nodes/groups poll, default 2s
	Now           func() time.Time // clock, default time.Now
	PersistLayout bool             // load and save the layout in the user's config directory
}

// Model is the TUI state. Update and View are pure state functions so tests
// can drive them without a tea.Program.
type Model struct {
	api  API
	opts Options
	ctx  context.Context

	tab int

	status      api.Status
	nodes       []api.Node
	groups      []api.Group
	profiles    api.ProfilesList
	cores       api.CoresList
	connections []api.Connection
	traffic     trafficHistory
	subs        []api.SubscriptionInfo
	// profileNodes are the manual node entries of the active profile: they
	// carry the switched-off state the API nodes do not have.
	profileNodes []profile.ManualNode

	jobs     map[string]api.Job
	progress map[string]api.JobProgress

	logs       []api.LogEntry
	logSource  string // "" all, daemon, core, api
	logFollow  bool
	logVP      viewport.Model
	logSearchS string

	cursorNodes       int
	cursorGroups      int
	cursorProfiles    int
	cursorSubs        int
	cursorManual      int
	cursorCores       int
	cursorConnections int
	cursorDetail      int
	pending           []tea.Cmd

	settingsPage    int // the selected Settings sub-page
	sourcesFocus    int // Sources page: 0 subscriptions, 1 manual nodes
	dashboardLayout []layoutBlock
	dashboardCursor int
	dashboardOffset int
	hideHints       bool // the action bar is switched off in Settings → Layout
	dashboardPath   string

	groupDetail bool
	nodeIndex   []nodeRowRef // selectable proxy-list rows, top to bottom
	sortByDelay bool

	filtering bool
	filterIn  textinput.Model
	searching bool
	searchIn  textinput.Model

	confirm *confirmState
	form    *form // the open modal editor, nil when none
	help    bool  // the help screen is open

	routing routingModel // the Routing tab: rules, rule editor, geo sets

	errText  string
	errSeq   int
	infoText string // the last confirmation, shown above the action bar
	infoSeq  int

	width  int
	height int

	evCh      chan api.Event
	evErr     chan error
	sseActive bool
	sseDelay  time.Duration
	sseCancel context.CancelFunc

	progressBar progress.Model
}

type confirmState struct {
	kind string
	text string
	arg  string
	arg2 string
}

// Messages.

type tickMsg time.Time
type sseMsg struct{ ev api.Event }
type sseErrMsg struct{ err error }
type sseClosedMsg struct{}
type streamStartedMsg struct{}
type sseReconnectMsg struct{}
type errMsg struct{ err error }
type clearErrMsg struct{ seq int }
type clearInfoMsg struct{ seq int }

// selectTarget is the group and proxy a select command asked the daemon for.
type selectTarget struct {
	group string
	tag   string
}

// apiMsg carries the result of a request issued by a command.
type apiMsg struct {
	key string
	val any
	err error
}

// New builds a model bound to the given API.
func New(c API, opts Options) *Model {
	if opts.PollEvery <= 0 {
		opts.PollEvery = defaultPoll
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	m := &Model{
		api:             c,
		opts:            opts,
		ctx:             context.Background(),
		tab:             tabStatus,
		jobs:            map[string]api.Job{},
		progress:        map[string]api.JobProgress{},
		logFollow:       true,
		sortByDelay:     true,
		dashboardLayout: defaultDashboardLayout(),
		width:           defaultWidth,
		height:          defaultHeigh,
		sseDelay:        sseMinDelay,
		logVP:           viewport.New(defaultWidth-10, defaultHeigh-16),
		filterIn:        textinput.New(),
		searchIn:        textinput.New(),
		progressBar:     progress.New(progress.WithDefaultGradient()),
	}
	m.initDashboardPreferences()
	m.filterIn.Placeholder = "filter by tag or name"
	m.searchIn.Placeholder = "search in logs"
	m.filterIn.Prompt = ""
	m.searchIn.Prompt = ""
	m.refreshNodeRows()
	m.refreshLogs()
	return m
}

// Init returns the first batch of commands: initial loads, SSE and the tick.
func (m *Model) Init() tea.Cmd {
	return tea.Batch(
		m.cmdStatus(), m.cmdProfiles(), m.cmdCores(),
		m.cmdNodes(), m.cmdGroups(),
		m.cmdStartSSE(), m.cmdTick(),
	)
}

func (m *Model) cmdTick() tea.Cmd {
	return tea.Tick(m.opts.PollEvery, func(t time.Time) tea.Msg { return tickMsg(t) })
}

// Commands.

func (m *Model) cmdStatus() tea.Cmd {
	return func() tea.Msg {
		v, err := m.api.Status(m.ctx)
		return apiMsg{"status", v, err}
	}
}

func (m *Model) cmdNodes() tea.Cmd {
	return func() tea.Msg {
		v, err := m.api.Nodes(m.ctx)
		return apiMsg{"nodes", v, err}
	}
}

func (m *Model) cmdGroups() tea.Cmd {
	return func() tea.Msg {
		v, err := m.api.Groups(m.ctx)
		return apiMsg{"groups", v, err}
	}
}

func (m *Model) cmdProfiles() tea.Cmd {
	return func() tea.Msg {
		v, err := m.api.Profiles(m.ctx)
		return apiMsg{"profiles", v, err}
	}
}

func (m *Model) cmdCores() tea.Cmd {
	return func() tea.Msg {
		v, err := m.api.Cores(m.ctx)
		return apiMsg{"cores", v, err}
	}
}

func (m *Model) cmdConnections() tea.Cmd {
	return func() tea.Msg {
		v, err := m.api.Connections(m.ctx)
		return apiMsg{"connections", v, err}
	}
}

// cmdSubs loads the subscriptions of the active profile.
func (m *Model) cmdSubs() tea.Cmd {
	return func() tea.Msg {
		v, err := m.api.Subscriptions(m.ctx)
		return apiMsg{"subs", v, err}
	}
}

func (m *Model) cmdLogs() tea.Cmd {
	return func() tea.Msg {
		v, err := m.api.Logs(m.ctx, logBacklog, nil)
		return apiMsg{"logs", v, err}
	}
}

func (m *Model) cmdApply() tea.Cmd {
	return func() tea.Msg {
		v, err := m.api.Apply(m.ctx)
		return apiMsg{"apply", v, err}
	}
}

func (m *Model) cmdDown() tea.Cmd {
	return func() tea.Msg {
		v, err := m.api.Down(m.ctx)
		return apiMsg{"down", v, err}
	}
}

func (m *Model) cmdRestart() tea.Cmd {
	return func() tea.Msg {
		v, err := m.api.Restart(m.ctx)
		return apiMsg{"restart", v, err}
	}
}

func (m *Model) cmdActivate(name string) tea.Cmd {
	return func() tea.Msg {
		_, err := m.api.ActivateProfile(m.ctx, name)
		return apiMsg{"activate", name, err}
	}
}

func (m *Model) cmdSelect(group, tag string) tea.Cmd {
	return func() tea.Msg {
		err := m.api.SelectNode(m.ctx, group, tag)
		return apiMsg{"select", selectTarget{group: group, tag: tag}, err}
	}
}

func (m *Model) cmdTest(tags []string) tea.Cmd {
	return func() tea.Msg {
		v, err := m.api.TestNodes(m.ctx, tags)
		return apiMsg{"test", v, err}
	}
}

func (m *Model) cmdInstall(name string) tea.Cmd {
	return func() tea.Msg {
		v, err := m.api.InstallCore(m.ctx, name)
		return apiMsg{"install", v, err}
	}
}

func (m *Model) cmdUpdate(name string) tea.Cmd {
	return func() tea.Msg {
		v, err := m.api.UpdateCore(m.ctx, name)
		return apiMsg{"update", v, err}
	}
}

func (m *Model) cmdRemoveCore(name, version string) tea.Cmd {
	return func() tea.Msg {
		err := m.api.RemoveCoreVersion(m.ctx, name, version)
		return apiMsg{"removecore", nil, err}
	}
}

func (m *Model) cmdSetDefaultCore(name string) tea.Cmd {
	return func() tea.Msg {
		err := m.api.SetDefaultCore(m.ctx, name)
		return apiMsg{"defaultcore", nil, err}
	}
}

func (m *Model) cmdCloseConn(id string) tea.Cmd {
	return func() tea.Msg {
		err := m.api.CloseConnection(m.ctx, id)
		return apiMsg{"closeconn", nil, err}
	}
}

func (m *Model) cmdStartSSE() tea.Cmd {
	if m.sseActive {
		return nil
	}
	ctx, cancel := context.WithCancel(m.ctx)
	m.sseCancel = cancel
	m.evCh = make(chan api.Event, 64)
	m.evErr = make(chan error, 1)
	m.sseActive = true
	ch, errCh, c := m.evCh, m.evErr, m.api
	return func() tea.Msg {
		go func() {
			err := c.Events(ctx, func(ev api.Event) error {
				select {
				case ch <- ev:
					return nil
				case <-ctx.Done():
					return ctx.Err()
				}
			})
			if err != nil && !errors.Is(err, context.Canceled) {
				select {
				case errCh <- err:
				default:
				}
			}
			close(ch)
		}()
		return streamStartedMsg{}
	}
}

func waitSSE(ch <-chan api.Event, errCh <-chan error) tea.Cmd {
	return func() tea.Msg {
		ev, ok := <-ch
		if ok {
			return sseMsg{ev}
		}
		select {
		case err := <-errCh:
			return sseErrMsg{err}
		default:
			return sseClosedMsg{}
		}
	}
}

// Update implements tea.Model.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.resize()
		return m, nil

	case tea.KeyMsg:
		if m.help {
			switch msg.String() {
			case "?", "esc":
				m.help = false
			case "q", "ctrl+c":
				return m, tea.Quit
			}
			return m, nil
		}
		if m.form != nil {
			return m, m.formUpdate(msg)
		}
		k := msg.String()
		if k == "?" {
			m.help = true
			return m, nil
		}
		if m.routing.geoSearching {
			return m, m.routing.geoSearchKey(msg, k)
		}
		if m.filtering {
			switch k {
			case "enter":
				m.filtering = false
				m.filterIn.Blur()
				m.refreshNodeRows()
				return m, nil
			case "esc":
				m.filtering = false
				m.filterIn.SetValue("")
				m.filterIn.Blur()
				m.refreshNodeRows()
				return m, nil
			}
			var cmd tea.Cmd
			m.filterIn, cmd = m.filterIn.Update(msg)
			m.refreshNodeRows()
			return m, cmd
		}
		if m.searching {
			switch k {
			case "enter", "esc":
				m.searching = false
				m.searchIn.Blur()
				return m, nil
			}
			var cmd tea.Cmd
			m.searchIn, cmd = m.searchIn.Update(msg)
			m.logSearchS = m.searchIn.Value()
			m.refreshLogs()
			return m, cmd
		}
		return m, m.handleKey(usKey(k))

	case tickMsg:
		cmds := []tea.Cmd{m.cmdStatus(), m.cmdNodes(), m.cmdGroups(), m.cmdTick()}
		if m.tab == tabConnections || (m.tab == tabStatus && !m.coreStopped() && m.dashboardEnabled(layoutConnections)) {
			cmds = append(cmds, m.cmdConnections())
		}
		return m, tea.Batch(cmds...)

	case streamStartedMsg:
		return m, waitSSE(m.evCh, m.evErr)

	case sseMsg:
		m.applyEvent(msg.ev)
		cmds := []tea.Cmd{waitSSE(m.evCh, m.evErr)}
		if len(m.pending) > 0 {
			cmds = append(cmds, m.pending...)
			m.pending = nil
		}
		return m, tea.Batch(cmds...)

	case sseErrMsg:
		m.sseActive = false
		m.scheduleReconnect()
		return m, m.reconnectCmd(msg.err)

	case sseClosedMsg:
		m.sseActive = false
		m.scheduleReconnect()
		return m, m.reconnectCmd(nil)

	case sseReconnectMsg:
		return m, m.cmdStartSSE()

	case apiMsg:
		return m, m.applyAPI(msg)

	case errMsg:
		return m, m.setErr(msg.err)

	case clearErrMsg:
		if msg.seq == m.errSeq {
			m.errText = ""
		}
		return m, nil

	case clearInfoMsg:
		if msg.seq == m.infoSeq {
			m.infoText = ""
		}
		return m, nil
	}

	// Non-key messages go to the focused widget.
	if m.filtering {
		var cmd tea.Cmd
		m.filterIn, cmd = m.filterIn.Update(msg)
		return m, cmd
	}
	if m.searching {
		var cmd tea.Cmd
		m.searchIn, cmd = m.searchIn.Update(msg)
		return m, cmd
	}
	if m.routing.geoSearching {
		var cmd tea.Cmd
		m.routing.geoSearchIn, cmd = m.routing.geoSearchIn.Update(msg)
		return m, cmd
	}
	if m.tab == tabLogs {
		var cmd tea.Cmd
		m.logVP, cmd = m.logVP.Update(msg)
		return m, cmd
	}
	return m, nil
}

func (m *Model) scheduleReconnect() {
	if m.sseCancel != nil {
		m.sseCancel()
		m.sseCancel = nil
	}
	m.sseDelay *= 2
	if m.sseDelay > sseMaxDelay {
		m.sseDelay = sseMaxDelay
	}
}

func (m *Model) reconnectCmd(cause error) tea.Cmd {
	if cause != nil {
		m.setErrText(cause.Error())
	}
	delay := m.sseDelay
	if delay <= 0 {
		delay = sseMinDelay
	}
	return tea.Tick(delay, func(time.Time) tea.Msg { return sseReconnectMsg{} })
}

func (m *Model) resize() {
	h := m.height - 16
	if h < 4 {
		h = 4
	}
	m.logVP.Width = m.width - 10
	m.logVP.Height = h
	m.refreshNodeRows()
	m.refreshLogs()
}

// applyAPI folds a request response into the model.
func (m *Model) applyAPI(msg apiMsg) tea.Cmd {
	// The editing flows decide themselves what an error means (a validation
	// failure or a save conflict stays inside the open form).
	switch msg.key {
	case "routingload", "routingsave", "geodownload", "ruleupdate", "rulesetdelete":
		return m.applyRoutingMsg(msg)
	case "settingsopen", "settingsreload":
		if m.tab != tabSettings || m.settingsPage != settingsProfile {
			return nil
		}
		if msg.err != nil {
			return m.setErr(msg.err)
		}
		if v, ok := msg.val.(api.ProfileDoc); ok {
			m.openSettingsForm(v)
		}
		return nil
	case "settingsave":
		return m.applySettingsSave(msg)
	case "profilenodes":
		if msg.err != nil {
			return m.setErr(msg.err)
		}
		if v, ok := msg.val.([]profile.ManualNode); ok {
			m.profileNodes = v
			m.clampCursors()
		}
		return nil
	case "sourcetoggle":
		if msg.err != nil {
			return m.setErr(msg.err)
		}
		if r, ok := msg.val.(sourceToggle); ok {
			state := "on"
			if r.off {
				state = "off"
			}
			m.flash(fmt.Sprintf("%s switched %s; apply to update the core.", r.label, state))
			return tea.Batch(m.cmdSubs(), m.cmdNodes(), m.cmdGroups(), m.cmdProfileNodes())
		}
		return nil
	case "nodeadd":
		return m.applyNodeAdd(msg)
	case "profilecreated":
		if msg.err != nil {
			return m.setErr(msg.err)
		}
		if v, ok := msg.val.(api.ProfileDoc); ok {
			m.openSettingsForm(v)
			return m.cmdProfiles()
		}
		return nil
	case "profiledelete":
		if msg.err != nil {
			return m.setErr(msg.err)
		}
		name, _ := msg.val.(string)
		m.flash(fmt.Sprintf("Profile %s deleted.", name))
		return m.cmdProfiles()
	case "sourceadd":
		if msg.err != nil {
			return m.setErr(msg.err)
		}
		r, _ := msg.val.(sourceResult)
		m.form = nil
		parts := make([]string, 0, 2)
		if len(r.nodes) > 0 {
			parts = append(parts, fmt.Sprintf("%d node(s) added", len(r.nodes)))
		}
		if r.subs > 0 {
			parts = append(parts, fmt.Sprintf("%d subscription(s) added; their nodes appear after the next Apply", r.subs))
		}
		m.flash(strings.Join(parts, " and ") + ".")
		if m.tab == tabSettings && m.settingsPage == settingsSources {
			return tea.Batch(m.cmdSubs(), m.cmdNodes())
		}
		return tea.Batch(m.cmdNodes(), m.cmdSubs())
	case "subadd":
		if msg.err != nil {
			return m.setErr(msg.err)
		}
		if m.form != nil {
			m.form = nil
		}
		m.flash("Subscription added; its nodes appear after the next Apply.")
		return m.cmdSubs()
	case "subupdate":
		if msg.err != nil {
			return m.setErr(msg.err)
		}
		id, _ := msg.val.(string)
		m.flash(fmt.Sprintf("Subscription %s updated.", id))
		return m.cmdSubs()
	case "subdelete":
		if msg.err != nil {
			return m.setErr(msg.err)
		}
		id, _ := msg.val.(string)
		m.flash(fmt.Sprintf("Subscription %s removed.", id))
		return m.cmdSubs()
	case "coreused":
		if msg.err != nil {
			return m.setErr(msg.err)
		}
		core, _ := msg.val.(string)
		m.flash(fmt.Sprintf("Profile %s now uses core %s.", m.activeProfileName(), core))
		return tea.Batch(m.cmdProfiles(), m.cmdStatus(), m.cmdApply())
	case "grouptolerance":
		if msg.err != nil {
			return m.setErr(fmt.Errorf("cannot change tolerance: %w", msg.err))
		}
		g, _ := msg.val.(formSaveResult)
		m.flash(fmt.Sprintf("Group %s tolerance saved. Apply to take effect.", g.name))
		return tea.Batch(m.cmdGroups(), m.cmdApply())
	case "select":
		if msg.err != nil {
			return m.setErr(fmt.Errorf("cannot switch proxy: %w", msg.err))
		}
		if t, ok := msg.val.(selectTarget); ok {
			m.flash(fmt.Sprintf("Group %s now uses %s.", t.group, t.tag))
		}
		return tea.Batch(m.cmdGroups(), m.cmdNodes())
	case "nodedel":
		if msg.err != nil {
			return m.setErr(msg.err)
		}
		name, _ := msg.val.(string)
		m.flash(fmt.Sprintf("Node %s deleted; apply to update the core.", name))
		return tea.Batch(m.cmdNodes(), m.cmdGroups(), m.cmdProfiles())
	}

	if msg.err != nil {
		if msg.key == "connections" && m.tab != tabConnections {
			m.connections = nil
			return nil
		}
		return m.setErr(msg.err)
	}
	switch msg.key {
	case "status":
		if v, ok := msg.val.(api.Status); ok {
			m.status = v
			if v.Traffic != nil && !m.coreStopped() {
				m.traffic.add(*v.Traffic)
			}
		}
	case "nodes":
		if v, ok := msg.val.([]api.Node); ok {
			m.nodes = v
			m.sortNodes()
			m.refreshNodeRows()
		}
	case "groups":
		if v, ok := msg.val.([]api.Group); ok {
			m.groups = v
			m.refreshNodeRows()
			m.clampCursors()
		}
	case "profiles":
		if v, ok := msg.val.(api.ProfilesList); ok {
			m.profiles = v
			m.clampCursors()
		}
	case "cores":
		if v, ok := msg.val.(api.CoresList); ok {
			m.cores = v
			m.clampCursors()
		}
	case "connections":
		if v, ok := msg.val.([]api.Connection); ok {
			m.connections = v
			m.clampCursors()
		}
	case "subs":
		if v, ok := msg.val.([]api.SubscriptionInfo); ok {
			m.subs = v
			m.clampCursors()
		}
	case "logs":
		if v, ok := msg.val.([]api.LogEntry); ok {
			m.logs = v
			if len(m.logs) > maxLogLines {
				m.logs = m.logs[len(m.logs)-maxLogLines:]
			}
			m.refreshLogs()
		}
	case "apply", "restart", "up":
		m.setInfo(msg.key)
		return tea.Batch(m.cmdStatus(), m.cmdNodes(), m.cmdGroups(), m.cmdProfiles(), m.infoClearCmd())
	case "down":
		if v, ok := msg.val.(api.Status); ok {
			m.status = v
		}
		return tea.Batch(m.cmdStatus(), m.cmdNodes())
	case "activate":
		name, _ := msg.val.(string)
		m.infoText = fmt.Sprintf("Profile %s is active; it is applied when the core runs.", name)
		m.infoSeq++
		return tea.Batch(m.cmdStatus(), m.cmdProfiles(), m.cmdGroups(), m.cmdSubs())
	case "test":
		if v, ok := msg.val.(api.JobRef); ok {
			m.jobs[v.JobID] = api.Job{ID: v.JobID, Kind: api.JobNodesTest, State: api.JobRunning}
		}
	case "install":
		if v, ok := msg.val.(api.JobRef); ok {
			m.jobs[v.JobID] = api.Job{ID: v.JobID, Kind: api.JobCoreInstall, State: api.JobRunning}
		}
	case "update":
		if v, ok := msg.val.(api.JobRef); ok {
			m.jobs[v.JobID] = api.Job{ID: v.JobID, Kind: api.JobCoreUpdate, State: api.JobRunning}
		}
	case "removecore", "defaultcore":
		return m.cmdCores()
	case "closeconn":
		return m.cmdConnections()
	}
	return nil
}

// applyEvent folds one SSE event into the model.
func (m *Model) applyEvent(ev api.Event) {
	switch ev.Type {
	case api.EventState:
		var v api.Status
		if json.Unmarshal(ev.Data, &v) == nil {
			m.status = v
		}
	case api.EventTraffic:
		var v api.Traffic
		if json.Unmarshal(ev.Data, &v) == nil {
			t := v
			m.status.Traffic = &t
		}
	case api.EventNodes:
		var v []api.Node
		if json.Unmarshal(ev.Data, &v) == nil {
			m.nodes = v
			m.sortNodes()
			m.refreshNodeRows()
		}
	case api.EventGroups:
		var v []api.Group
		if json.Unmarshal(ev.Data, &v) == nil {
			m.groups = v
			m.refreshNodeRows()
		}
	case api.EventProgress:
		var v api.JobProgress
		if json.Unmarshal(ev.Data, &v) == nil {
			m.progress[v.JobID] = v
			if _, ok := m.jobs[v.JobID]; !ok {
				m.jobs[v.JobID] = api.Job{ID: v.JobID, State: api.JobRunning}
			}
		}
	case api.EventJob:
		var v api.Job
		if json.Unmarshal(ev.Data, &v) == nil {
			m.jobs[v.ID] = v
			delete(m.progress, v.ID)
			switch v.Kind {
			case api.JobCoreInstall, api.JobCoreUpdate:
				m.pending = append(m.pending, m.cmdCores())
			case api.JobNodesTest:
				m.pending = append(m.pending, m.cmdNodes())
			}
		}
	case api.EventLog:
		var v api.LogEntry
		if json.Unmarshal(ev.Data, &v) == nil {
			m.appendLog(v)
		}
	}
}

func (m *Model) appendLog(e api.LogEntry) {
	if len(m.logs) >= maxLogLines {
		copy(m.logs, m.logs[1:])
		m.logs = m.logs[:maxLogLines-1]
	}
	m.logs = append(m.logs, e)
	if m.tab == tabLogs {
		m.refreshLogs()
	}
}

func (m *Model) setErr(err error) tea.Cmd {
	if err == nil {
		return nil
	}
	m.setErrText(err.Error())
	m.errSeq++
	return tea.Tick(errLifetime, func(time.Time) tea.Msg { return clearErrMsg{m.errSeq} })
}

func (m *Model) setErrText(s string) { m.errText = s }

// flash replaces the info line without scheduling its own fade: the next
// action or the regular info timer owns the clearing.
func (m *Model) flash(text string) {
	m.infoText = text
	m.infoSeq++
}

// applySettingsSave handles the result of a settings save: validation errors
// and a revision conflict stay inside the form, success closes it and offers
// to apply the saved profile.
func (m *Model) applySettingsSave(msg apiMsg) tea.Cmd {
	if msg.err != nil {
		var ae *api.APIError
		if errors.As(msg.err, &ae) && ae.Status == 409 && m.form != nil {
			m.form.errText = "The profile changed on disk; press ctrl+r to reload."
			m.form.canReload = true
			return nil
		}
		return m.setErr(msg.err)
	}
	r, _ := msg.val.(formSaveResult)
	if len(r.errors) > 0 {
		if m.form != nil {
			m.form.errText = strings.Join(r.errors, "; ")
		}
		return nil
	}
	if m.form != nil {
		m.form = nil
	}
	name := r.name
	if name == "" {
		name = m.activeProfileName()
	}
	m.infoText = fmt.Sprintf("Profile %s saved.", name)
	m.infoSeq++
	m.confirm = &confirmState{kind: "apply", text: "Apply the saved profile now? The core restarts."}
	return m.cmdProfiles()
}

// applyNodeAdd handles the manual node save; validation errors keep the form
// open.
func (m *Model) applyNodeAdd(msg apiMsg) tea.Cmd {
	if msg.err != nil {
		return m.setErr(msg.err)
	}
	if sr, ok := msg.val.(sourceResult); ok {
		m.form = nil
		m.flash(fmt.Sprintf("%d node(s) added to the active profile; apply to use them.", len(sr.nodes)))
		return tea.Batch(m.cmdProfiles(), m.cmdNodes())
	}
	r, _ := msg.val.(formSaveResult)
	if len(r.errors) > 0 {
		if m.form != nil {
			m.form.errText = strings.Join(r.errors, "; ")
		}
		return nil
	}
	if m.form != nil {
		m.form = nil
	}
	m.flash(fmt.Sprintf("Node %s added to profile %s; apply to use it.", r.name, r.profile))
	return tea.Batch(m.cmdProfiles(), m.cmdNodes())
}

// setInfo shows a short confirmation above the action bar; it fades after
// infoLifetime.
func (m *Model) setInfo(key string) {
	m.infoText, m.infoSeq = infoMessage(key), m.infoSeq+1
}

func (m *Model) infoClearCmd() tea.Cmd {
	return tea.Tick(infoLifetime, func(time.Time) tea.Msg { return clearInfoMsg{m.infoSeq} })
}

// infoMessage is the English confirmation of an action.
func infoMessage(key string) string {
	switch key {
	case "apply":
		return "Profile applied: the core runs the new configuration."
	case "restart":
		return "Core restarted."
	case "up":
		return "Core started."
	case "activate":
		return "Profile is now active; press [A] to apply it."
	}
	return ""
}

func (m *Model) sortNodes() {
	if !m.sortByDelay {
		return
	}
	// Stable insertion-free sort; unknown delays last.
	for i := 1; i < len(m.nodes); i++ {
		for j := i; j > 0; j-- {
			a, b := m.nodes[j-1], m.nodes[j]
			if delayLess(b, a) && delayKey(a) != delayKey(b) {
				m.nodes[j-1], m.nodes[j] = m.nodes[j], m.nodes[j-1]
			} else {
				break
			}
		}
	}
}

func delayKey(n api.Node) int {
	if n.Delay <= 0 {
		return 1 << 30
	}
	return n.Delay
}

func delayLess(a, b api.Node) bool { return delayKey(a) < delayKey(b) }

func (m *Model) clampCursors() {
	m.cursorNodes = clamp(m.cursorNodes, 0, len(m.nodes)-1)
	m.cursorGroups = clamp(m.cursorGroups, 0, len(m.groups)-1)
	m.cursorProfiles = clamp(m.cursorProfiles, 0, len(m.profiles.Items)-1)
	m.cursorSubs = clamp(m.cursorSubs, 0, len(m.subs)-1)
	m.cursorManual = clamp(m.cursorManual, 0, len(m.manualNodes())-1)
	m.cursorCores = clamp(m.cursorCores, 0, len(m.cores.Items)-1)
	m.cursorConnections = clamp(m.cursorConnections, 0, len(m.connections)-1)
	m.cursorDetail = clamp(m.cursorDetail, 0, len(m.groupOutbounds())-1)
}

func clamp(v, lo, hi int) int {
	if hi < lo {
		return lo
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// groupOutbounds returns the outbound tags of the selected group.
func (m *Model) groupOutbounds() []string {
	if len(m.groups) == 0 {
		return nil
	}
	g := m.groups[clamp(m.cursorGroups, 0, len(m.groups)-1)]
	return g.Outbounds
}

// nodeByTag finds a node by tag.
func (m *Model) nodeByTag(tag string) (api.Node, bool) {
	for _, n := range m.nodes {
		if n.Tag == tag {
			return n, true
		}
	}
	return api.Node{}, false
}
