package app

import (
	"context"
	"fmt"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/glamour"
	"github.com/charmbracelet/glamour/ansi"
	"github.com/charmbracelet/glamour/styles"
	"github.com/charmbracelet/lipgloss"

	"github.com/vinitkumar/github-pr-attention/internal/github"
)

type githubClient interface {
	ListAttentionPRs(context.Context) ([]github.PullRequest, error)
	GetPullRequest(context.Context, string, string, int) (github.PullRequestDetail, error)
	GetPullRequestFiles(context.Context, string, string, int) ([]github.PullRequestFile, error)
	AddComment(context.Context, string, string, int, string) error
	SubmitReview(context.Context, string, string, int, github.ReviewEvent, string) error
	Merge(context.Context, string, string, int) error
	ClosePullRequest(context.Context, string, string, int) error
}

type viewMode int

const (
	modeList viewMode = iota
	modeDetail
	modeCompose
)

type detailTab int

const (
	tabDescription detailTab = iota
	tabChanges
)

type composeAction int

const (
	composeComment composeAction = iota
	composeApprove
	composeRequestChanges
)

// UpdateNotice reports background upgrades independently of inbox refreshes.
type UpdateNotice string

type Model struct {
	updateNotice UpdateNotice
	client       githubClient

	mode       viewMode
	prs        []github.PullRequest
	selected   int
	listOffset int
	detail     *github.PullRequestDetail
	files      []github.PullRequestFile
	detailTab  detailTab
	width      int
	height     int
	loading    bool
	detailBusy bool
	filesBusy  bool
	detailReq  int
	status     string
	err        error
	textarea   textarea.Model
	viewport   viewport.Model
	composing  composeAction
	confirming string
	filter     string
	filtering  bool
}

type listLoadedMsg struct {
	prs []github.PullRequest
	err error
}

type detailLoadedMsg struct {
	requestID int
	detail    github.PullRequestDetail
	err       error
}

type filesLoadedMsg struct {
	requestID int
	files     []github.PullRequestFile
	err       error
}

type actionDoneMsg struct {
	message string
	err     error
	refresh bool
}

func New(client githubClient) Model {
	input := textarea.New()
	input.Placeholder = "Write your response..."
	input.CharLimit = 8000
	input.SetHeight(8)
	input.ShowLineNumbers = false

	return Model{
		client:   client,
		mode:     modeList,
		loading:  true,
		status:   "Loading pull requests...",
		textarea: input,
	}
}

func (m Model) Init() tea.Cmd {
	return m.loadList()
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case UpdateNotice:
		m.updateNotice = msg
		return m, nil
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.textarea.SetWidth(max(20, msg.Width-6))
		m.viewport.Width = max(20, msg.Width-2)
		m.viewport.Height = max(4, msg.Height-4)
		m.clampListViewport()
		if m.detail != nil {
			m.viewport.SetContent(m.renderDetailContent())
		}
		return m, nil
	case listLoadedMsg:
		m.loading = false
		m.err = msg.err
		if msg.err != nil {
			m.status = "Refresh failed"
			return m, nil
		}
		m.prs = msg.prs
		filtered := m.filteredPRs()
		if m.selected >= len(filtered) {
			m.selected = max(0, len(filtered)-1)
		}
		m.clampListViewport()
		m.status = m.listStatus()
		return m, nil
	case detailLoadedMsg:
		if msg.requestID != m.detailReq || !m.detailBusy {
			return m, nil
		}
		m.detailBusy = false
		m.loading = m.detailBusy || m.filesBusy
		m.err = msg.err
		if msg.err != nil {
			m.filesBusy = false
			m.loading = false
			m.status = "Could not load PR detail"
			return m, nil
		}
		m.detail = &msg.detail
		m.detailTab = tabDescription
		m.mode = modeDetail
		m.viewport.Width = max(20, m.width-2)
		m.viewport.Height = max(4, m.height-4)
		m.viewport.SetContent(m.renderDetailContent())
		m.viewport.GotoTop()
		m.status = "Detail loaded"
		if m.filesBusy {
			m.status = "Detail loaded; loading changes..."
		}
		return m, nil
	case filesLoadedMsg:
		if msg.requestID != m.detailReq || (!m.detailBusy && m.detail == nil) {
			return m, nil
		}
		m.filesBusy = false
		m.loading = m.detailBusy || m.filesBusy
		if msg.err != nil {
			m.err = msg.err
			if m.detail != nil {
				m.status = "Could not load changed files"
			}
			return m, nil
		}
		m.files = msg.files
		if m.detail != nil {
			m.viewport.SetContent(m.renderDetailContent())
			if m.detailTab == tabChanges {
				m.status = fmt.Sprintf("%d changed files", len(m.files))
			} else {
				m.status = "Detail loaded"
			}
		}
		return m, nil
	case actionDoneMsg:
		m.loading = false
		m.err = msg.err
		m.confirming = ""
		if msg.err != nil {
			m.status = msg.message
			if m.status == "" {
				m.status = "Action failed"
			}
			return m, nil
		}
		m.status = msg.message
		if msg.refresh {
			m.loading = true
			m.mode = modeList
			m.detail = nil
			m.files = nil
			return m, m.loadList()
		}
		return m, nil
	case tea.KeyMsg:
		return m.updateKey(msg)
	}

	if m.mode == modeCompose {
		var cmd tea.Cmd
		m.textarea, cmd = m.textarea.Update(msg)
		return m, cmd
	}
	if m.mode == modeDetail {
		var cmd tea.Cmd
		m.viewport, cmd = m.viewport.Update(msg)
		return m, cmd
	}
	return m, nil
}

func (m Model) updateKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.filtering {
		return m.updateFilterKey(msg)
	}

	if m.mode == modeCompose {
		switch msg.String() {
		case "esc":
			m.mode = modeDetail
			m.status = "Compose cancelled"
			m.textarea.Reset()
			return m, nil
		case "ctrl+s":
			return m.submitCompose()
		}
		var cmd tea.Cmd
		m.textarea, cmd = m.textarea.Update(msg)
		return m, cmd
	}

	if m.mode == modeDetail {
		switch msg.String() {
		case "tab":
			if m.detail != nil {
				m.toggleDetailTab()
			}
			return m, nil
		case "esc", "b", "backspace", "left":
			m.mode = modeList
			m.detail = nil
			m.files = nil
			m.detailBusy = false
			m.filesBusy = false
			m.loading = false
			m.status = m.listStatus()
			return m, nil
		case "j", "down", "k", "up", "pgdown", "pgup", "home", "end":
			var cmd tea.Cmd
			m.viewport, cmd = m.viewport.Update(msg)
			return m, cmd
		}
	}

	switch msg.String() {
	case "q", "ctrl+c":
		return m, tea.Quit
	case "r":
		m.loading = true
		m.status = "Refreshing..."
		return m, m.loadList()
	case "j", "down":
		if m.selected < len(m.filteredPRs())-1 {
			m.selected++
		}
		m.ensureSelectionVisible()
	case "k", "up":
		if m.selected > 0 {
			m.selected--
		}
		m.ensureSelectionVisible()
	case "pgdown":
		filtered := m.filteredPRs()
		if len(filtered) > 0 {
			m.selected = min(len(filtered)-1, m.selected+m.listVisibleRows(filtered))
			m.ensureSelectionVisible()
		}
	case "pgup":
		if len(m.filteredPRs()) > 0 {
			m.selected = max(0, m.selected-m.listVisibleRows(m.filteredPRs()))
			m.ensureSelectionVisible()
		}
	case "home":
		if len(m.filteredPRs()) > 0 {
			m.selected = 0
			m.listOffset = 0
		}
	case "end":
		filtered := m.filteredPRs()
		if len(filtered) > 0 {
			m.selected = len(filtered) - 1
			m.ensureSelectionVisible()
		}
	case "enter":
		if pr, ok := m.currentPR(); ok {
			m.detailReq++
			m.loading = true
			m.detailBusy = true
			m.filesBusy = true
			m.status = "Loading detail..."
			m.mode = modeDetail
			m.detail = nil
			m.files = nil
			return m, tea.Batch(m.loadDetail(pr, m.detailReq), m.loadFiles(pr, m.detailReq))
		}
	case "esc":
		if m.mode == modeDetail {
			m.mode = modeList
			m.detail = nil
			m.status = m.listStatus()
		}
	case "/":
		if m.mode == modeList {
			m.filtering = true
			m.confirming = ""
			m.status = "/" + m.filter
		}
	case "o":
		if pr, ok := m.activePR(); ok {
			return m, openBrowser(pr.URL)
		}
	case "c":
		if _, ok := m.activePR(); ok {
			return m.startCompose(composeComment, "Comment")
		}
	case "a":
		if _, ok := m.activePR(); ok {
			return m.startCompose(composeApprove, "Approve")
		}
	case "x":
		if _, ok := m.activePR(); ok {
			return m.startCompose(composeRequestChanges, "Request changes")
		}
	case "m":
		if pr, ok := m.activePR(); ok {
			if m.confirming != "merge" {
				m.confirming = "merge"
				m.status = "Press m again to squash merge"
				return m, nil
			}
			m.loading = true
			m.status = "Merging..."
			return m, m.merge(pr)
		}
	case "M":
		if m.mode == modeList {
			prs := m.filteredPRs()
			if len(prs) == 0 {
				m.status = "No visible PRs to merge"
				return m, nil
			}
			if m.confirming != "bulk-merge" {
				m.confirming = "bulk-merge"
				m.status = fmt.Sprintf("Press M again to squash merge %d listed PRs", len(prs))
				return m, nil
			}
			m.loading = true
			m.status = fmt.Sprintf("Merging %d PRs...", len(prs))
			return m, m.mergePullRequests(prs)
		}
	case "d":
		if pr, ok := m.activePR(); ok {
			if m.confirming != "close" {
				m.confirming = "close"
				m.status = "Press d again to close without merging"
				return m, nil
			}
			m.loading = true
			m.status = "Closing..."
			return m, m.closePullRequest(pr)
		}
	default:
		m.confirming = ""
	}
	return m, nil
}

func (m Model) updateFilterKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "enter", "esc":
		m.filtering = false
		m.status = m.listStatus()
	case "backspace", "ctrl+h":
		if m.filter != "" {
			m.filter = m.filter[:len(m.filter)-1]
			m.selected = 0
			m.listOffset = 0
		}
		m.status = "/" + m.filter
	case "ctrl+u":
		m.filter = ""
		m.selected = 0
		m.listOffset = 0
		m.status = "/"
	default:
		if msg.Type == tea.KeyRunes {
			m.filter += string(msg.Runes)
			m.selected = 0
			m.listOffset = 0
			m.status = "/" + m.filter
		}
	}
	return m, nil
}

func (m Model) View() string {
	if m.width == 0 {
		return "Loading..."
	}

	body := ""
	switch m.mode {
	case modeList:
		body = m.listView()
	case modeDetail:
		body = m.detailView()
	case modeCompose:
		body = m.composeView()
	}

	footer := helpStyle.Render("j/k move  pgup/pgdown page  home/end jump  / filter  enter detail  r refresh  o open  c comment  a approve  x changes  m merge  M merge list  d close  q quit")
	if m.filtering {
		footer = helpStyle.Render("type filter  enter apply  ctrl+u clear  esc close filter")
	}
	if m.mode == modeDetail {
		footer = helpStyle.Render("tab description/changes  j/k scroll  esc/b back  o open  c comment  a approve  x changes  m merge  d close  q quit")
	}
	if m.mode == modeCompose {
		footer = helpStyle.Render("ctrl+s submit  esc cancel")
	}

	return lipgloss.JoinVertical(
		lipgloss.Left,
		m.headerView(),
		body,
		footerBarStyle.Width(max(20, m.width-2)).Render(footer),
	)
}

func (m Model) listView() string {
	if m.loading && len(m.prs) == 0 {
		return "\n" + emptyStateStyle.Width(max(20, m.width-2)).Render("Syncing your review inbox...")
	}
	if len(m.prs) == 0 {
		return "\n" + emptyStateStyle.Width(max(20, m.width-2)).Render("Inbox clear. No open pull requests currently need your attention.")
	}
	filtered := m.filteredPRs()
	if len(filtered) == 0 {
		return "\n" + lipgloss.JoinVertical(
			lipgloss.Left,
			m.inboxSummary(filtered),
			emptyStateStyle.Width(max(20, m.width-2)).Render("No pull requests match /"+m.filter),
		)
	}

	available := m.listVisibleRows(filtered)
	m.clampListViewport()
	start := m.listOffset
	end := min(len(filtered), start+available)

	lines := make([]string, 0, end-start)
	for i := start; i < end; i++ {
		pr := filtered[i]
		lines = append(lines, m.renderPRRow(pr, i == m.selected, i+1, len(filtered)))
	}
	return "\n" + lipgloss.JoinVertical(
		lipgloss.Left,
		m.inboxSummary(filtered),
		strings.Join(lines, "\n"),
	)
}

func (m Model) detailView() string {
	if m.detailBusy && m.detail == nil {
		return "\n  Loading detail..."
	}
	if m.detail == nil {
		return "\n  No PR selected."
	}

	return "\n" + m.viewport.View()
}

func (m Model) renderDetailContent() string {
	if m.detail == nil {
		return ""
	}

	d := m.detail
	bodyWidth := max(32, m.viewport.Width-4)
	contentWidth := max(32, m.viewport.Width-2)
	body := renderMarkdown(d.Body, bodyWidth)
	if strings.TrimSpace(body) == "" {
		body = mutedStyle.Render("No pull request description.")
	}

	header := lipgloss.JoinVertical(
		lipgloss.Left,
		detailTitleStyle.Width(bodyWidth).Render(d.Title),
		mutedStyle.Render(fmt.Sprintf("%s #%d", d.FullName(), d.Number))+" "+reasonBadgeStyle.Render(reasonSummary(d.Reasons)),
		mutedStyle.Render(d.URL),
		"",
		m.detailActionStrip(),
	)

	meta := lipgloss.JoinVertical(
		lipgloss.Left,
		metaLine("Author", d.Author, "State", d.State),
		metaLine("Base", d.BaseRef, "Head", d.HeadRef),
		metaLine("Review", emptyDash(d.ReviewDecision), "Draft", fmt.Sprint(d.Draft)),
		metaLine("CI", formatCIStatus(d.CIStatus), "Head SHA", shortSHA(d.HeadSHA)),
		metaLine("Changes", fmt.Sprintf("+%d -%d", d.Additions, d.Deletions), "Files", fmt.Sprint(d.ChangedFiles)),
	)

	content := body
	section := "Description"
	if m.detailTab == tabChanges {
		section = "Changes"
		content = renderFiles(m.files, bodyWidth)
	}

	metaPanel := metaBoxStyle.Width(bodyWidth).Render(meta)
	healthPanel := metaBoxStyle.Width(bodyWidth).Render(renderHealthPanel(d))
	if contentWidth >= 72 {
		panelWidth := max(32, contentWidth/2-1)
		metaPanel = lipgloss.JoinHorizontal(
			lipgloss.Top,
			metaBoxStyle.Width(panelWidth).Render(meta),
			" ",
			metaBoxStyle.Width(panelWidth).Render(renderHealthPanel(d)),
		)
		healthPanel = ""
	}

	sections := []string{
		header,
		"",
		metaPanel,
	}
	if healthPanel != "" {
		sections = append(sections, "", healthPanel)
	}
	sections = append(sections,
		"",
		renderTabs(m.detailTab),
		sectionStyle.Render(section),
		content,
	)

	return lipgloss.JoinVertical(
		lipgloss.Left,
		sections...,
	)
}

func (m Model) composeView() string {
	label := "Comment"
	if m.composing == composeApprove {
		label = "Approve"
	}
	if m.composing == composeRequestChanges {
		label = "Request changes"
	}
	target := "Selected pull request"
	if pr, ok := m.activePR(); ok {
		target = fmt.Sprintf("%s #%d", pr.FullName(), pr.Number)
	}
	header := lipgloss.JoinVertical(
		lipgloss.Left,
		composeTitleStyle.Render(label),
		mutedStyle.Render(target),
	)
	return "\n" + composeBoxStyle.Width(max(32, m.width-4)).Render(lipgloss.JoinVertical(lipgloss.Left, header, "", m.textarea.View()))
}

func (m Model) startCompose(action composeAction, label string) (tea.Model, tea.Cmd) {
	m.mode = modeCompose
	m.composing = action
	m.status = label + " compose"
	m.textarea.Reset()
	m.textarea.Focus()
	return m, textarea.Blink
}

func (m Model) submitCompose() (tea.Model, tea.Cmd) {
	pr, ok := m.activePR()
	if !ok {
		return m, nil
	}
	body := m.textarea.Value()
	m.mode = modeDetail
	m.textarea.Reset()
	m.loading = true

	switch m.composing {
	case composeComment:
		m.status = "Posting comment..."
		return m, m.comment(pr, body)
	case composeApprove:
		m.status = "Submitting approval..."
		return m, m.review(pr, github.ReviewApprove, body)
	case composeRequestChanges:
		m.status = "Requesting changes..."
		return m, m.review(pr, github.ReviewRequestChanges, body)
	default:
		m.loading = false
		return m, nil
	}
}

func (m Model) loadList() tea.Cmd {
	return func() tea.Msg {
		prs, err := m.client.ListAttentionPRs(context.Background())
		return listLoadedMsg{prs: prs, err: err}
	}
}

func (m Model) loadDetail(pr github.PullRequest, requestID int) tea.Cmd {
	return func() tea.Msg {
		detail, err := m.client.GetPullRequest(context.Background(), pr.Owner, pr.Repo, pr.Number)
		if err != nil {
			return detailLoadedMsg{requestID: requestID, err: err}
		}
		detail.Reasons = pr.Reasons
		return detailLoadedMsg{requestID: requestID, detail: detail}
	}
}

func (m Model) loadFiles(pr github.PullRequest, requestID int) tea.Cmd {
	return func() tea.Msg {
		files, err := m.client.GetPullRequestFiles(context.Background(), pr.Owner, pr.Repo, pr.Number)
		return filesLoadedMsg{requestID: requestID, files: files, err: err}
	}
}

func (m *Model) toggleDetailTab() {
	if m.detailTab == tabDescription {
		m.detailTab = tabChanges
		m.status = fmt.Sprintf("%d changed files", len(m.files))
	} else {
		m.detailTab = tabDescription
		m.status = "Detail loaded"
	}
	m.viewport.SetContent(m.renderDetailContent())
	m.viewport.GotoTop()
}

func (m Model) comment(pr github.PullRequest, body string) tea.Cmd {
	return func() tea.Msg {
		err := m.client.AddComment(context.Background(), pr.Owner, pr.Repo, pr.Number, body)
		return actionDoneMsg{message: "Comment posted", err: err}
	}
}

func (m Model) review(pr github.PullRequest, event github.ReviewEvent, body string) tea.Cmd {
	return func() tea.Msg {
		err := m.client.SubmitReview(context.Background(), pr.Owner, pr.Repo, pr.Number, event, body)
		return actionDoneMsg{message: "Review submitted", err: err, refresh: true}
	}
}

func (m Model) merge(pr github.PullRequest) tea.Cmd {
	return func() tea.Msg {
		err := m.client.Merge(context.Background(), pr.Owner, pr.Repo, pr.Number)
		return actionDoneMsg{message: "PR merged", err: err, refresh: true}
	}
}

func (m Model) mergePullRequests(prs []github.PullRequest) tea.Cmd {
	return func() tea.Msg {
		failures := []string{}
		merged := 0
		for _, pr := range prs {
			if err := m.client.Merge(context.Background(), pr.Owner, pr.Repo, pr.Number); err != nil {
				failures = append(failures, fmt.Sprintf("%s #%d: %v", pr.FullName(), pr.Number, err))
				continue
			}
			merged++
		}
		if len(failures) == 0 {
			return actionDoneMsg{message: fmt.Sprintf("Merged %d PRs", merged), refresh: true}
		}
		message := fmt.Sprintf("Merged %d/%d PRs; failed: %s", merged, len(prs), strings.Join(failures, "; "))
		if merged == 0 {
			return actionDoneMsg{message: "Bulk merge failed", err: fmt.Errorf("%s", message)}
		}
		return actionDoneMsg{message: fmt.Sprintf("Merged %d/%d PRs; %d failed", merged, len(prs), len(failures)), err: fmt.Errorf("%s", strings.Join(failures, "\n"))}
	}
}

func (m Model) closePullRequest(pr github.PullRequest) tea.Cmd {
	return func() tea.Msg {
		err := m.client.ClosePullRequest(context.Background(), pr.Owner, pr.Repo, pr.Number)
		return actionDoneMsg{message: "PR closed", err: err, refresh: true}
	}
}

func (m Model) currentPR() (github.PullRequest, bool) {
	filtered := m.filteredPRs()
	if m.selected < 0 || m.selected >= len(filtered) {
		return github.PullRequest{}, false
	}
	return filtered[m.selected], true
}

func (m Model) activePR() (github.PullRequest, bool) {
	if m.detail != nil {
		return m.detail.PullRequest, true
	}
	return m.currentPR()
}

func (m Model) filteredPRs() []github.PullRequest {
	query := strings.ToLower(strings.TrimSpace(m.filter))
	if query == "" {
		return m.prs
	}
	filtered := make([]github.PullRequest, 0, len(m.prs))
	for _, pr := range m.prs {
		if strings.Contains(strings.ToLower(prSearchText(pr)), query) {
			filtered = append(filtered, pr)
		}
	}
	return filtered
}

func (m Model) listVisibleRows(filtered []github.PullRequest) int {
	if m.height <= 0 {
		return max(1, len(filtered))
	}

	summaryHeight := lipgloss.Height(m.inboxSummary(filtered))
	headerHeight := lipgloss.Height(m.headerView())
	footerHeight := 1
	leadingBlankLine := 1
	rowHeight := 2

	availableLines := m.height - headerHeight - footerHeight - leadingBlankLine - summaryHeight
	return clamp(availableLines/rowHeight, 1, max(1, len(filtered)))
}

func (m *Model) clampListViewport() {
	filtered := m.filteredPRs()
	if len(filtered) == 0 {
		m.selected = 0
		m.listOffset = 0
		return
	}
	m.selected = clamp(m.selected, 0, len(filtered)-1)
	visibleRows := m.listVisibleRows(filtered)
	maxOffset := max(0, len(filtered)-visibleRows)
	m.listOffset = clamp(m.listOffset, 0, maxOffset)
}

func (m *Model) ensureSelectionVisible() {
	filtered := m.filteredPRs()
	if len(filtered) == 0 {
		m.selected = 0
		m.listOffset = 0
		return
	}
	m.selected = clamp(m.selected, 0, len(filtered)-1)
	visibleRows := m.listVisibleRows(filtered)
	if m.selected < m.listOffset {
		m.listOffset = m.selected
	}
	if m.selected >= m.listOffset+visibleRows {
		m.listOffset = m.selected - visibleRows + 1
	}
	m.clampListViewport()
}

func (m Model) listStatus() string {
	if strings.TrimSpace(m.filter) == "" {
		return fmt.Sprintf("%d PRs need attention", len(m.prs))
	}
	return fmt.Sprintf("%d/%d PRs match /%s", len(m.filteredPRs()), len(m.prs), m.filter)
}

func (m Model) headerView() string {
	width := max(20, m.width-2)
	left := titleStyle.Render("PR Attention")
	mode := "Inbox"
	switch m.mode {
	case modeDetail:
		mode = "Review"
	case modeCompose:
		mode = "Compose"
	}

	status := statusStyle.Render(mode + " / " + m.status)
	header := lipgloss.JoinHorizontal(lipgloss.Center, left, "  ", status)
	if m.updateNotice != "" {
		header += "  " + string(m.updateNotice)
	}
	if m.err != nil {
		return lipgloss.JoinVertical(
			lipgloss.Left,
			headerBarStyle.Width(width).Render(header),
			errorStyle.Width(width).Render(m.err.Error()),
		)
	}
	return headerBarStyle.Width(width).Render(header)
}

func (m Model) inboxSummary(filtered []github.PullRequest) string {
	width := max(20, m.width-2)
	counts := map[github.AttentionReason]int{}
	for _, pr := range m.prs {
		for _, reason := range pr.Reasons {
			counts[reason]++
		}
	}

	filter := "all"
	if strings.TrimSpace(m.filter) != "" {
		filter = "/" + m.filter
	}
	selected := "-"
	if pr, ok := m.currentPR(); ok {
		selected = fmt.Sprintf("%s #%d", pr.FullName(), pr.Number)
	}

	stats := []string{
		statPillStyle.Render(fmt.Sprintf("%d visible", len(filtered))),
		statPillStyle.Render(fmt.Sprintf("%d total", len(m.prs))),
		statPillStyle.Render(fmt.Sprintf("%d reviews", counts[github.ReasonReviewRequested])),
		statPillStyle.Render(fmt.Sprintf("%d assigned", counts[github.ReasonAssigned])),
		statPillStyle.Render("filter " + filter),
	}
	return summaryStyle.Width(width).Render(lipgloss.JoinVertical(
		lipgloss.Left,
		lipgloss.JoinHorizontal(lipgloss.Top, stats...),
		mutedStyle.Render("Next up: "+truncate(selected, max(10, width-10))),
	))
}

func (m Model) renderPRRow(pr github.PullRequest, selected bool, index int, total int) string {
	width := max(20, m.width-2)
	rowWidth := max(20, width-4)
	position := fmt.Sprintf("%d/%d", index, total)
	repo := truncate(fmt.Sprintf("%s #%d", pr.FullName(), pr.Number), max(12, rowWidth/3))
	author := truncate(emptyDash(pr.Author), max(8, rowWidth/6))
	reason := truncate(reasonSummary(pr.Reasons), max(10, rowWidth/5))
	titleWidth := max(10, rowWidth-7)
	title := truncate(pr.Title, titleWidth)
	titleRendered := itemTitleStyle.Width(titleWidth).Render(title)
	meta := lipgloss.JoinHorizontal(
		lipgloss.Top,
		mutedStyle.Render(repo),
		"  ",
		mutedStyle.Render("by "+author),
		"  ",
		mutedStyle.Render("updated "+relativeTime(pr.UpdatedAt)),
		"  ",
		reasonBadgeStyle.Render(reason),
	)
	line := lipgloss.JoinHorizontal(
		lipgloss.Top,
		listIndexStyle.Render(position),
		"  ",
		lipgloss.JoinVertical(lipgloss.Left, titleRendered, meta),
	)
	style := rowStyle
	if selected {
		style = selectedRowStyle
	}
	return style.Width(width).Render(line)
}

func (m Model) detailActionStrip() string {
	actions := []string{
		actionPillStyle.Render("o open"),
		actionPillStyle.Render("c comment"),
		actionPillStyle.Render("a approve"),
		actionPillStyle.Render("x changes"),
		actionPillStyle.Render("m merge"),
		actionPillStyle.Render("d close"),
	}
	return lipgloss.JoinHorizontal(lipgloss.Top, actions...)
}

func prSearchText(pr github.PullRequest) string {
	return strings.Join([]string{
		pr.FullName(),
		fmt.Sprint(pr.Number),
		pr.Title,
		pr.Author,
		reasons(pr.Reasons),
	}, " ")
}

func openBrowser(target string) tea.Cmd {
	return func() tea.Msg {
		var command string
		var args []string
		switch runtime.GOOS {
		case "darwin":
			command = "open"
			args = []string{target}
		case "windows":
			command = "rundll32"
			args = []string{"url.dll,FileProtocolHandler", target}
		default:
			command = "xdg-open"
			args = []string{target}
		}
		err := exec.Command(command, args...).Start()
		return actionDoneMsg{message: "Opened browser", err: err}
	}
}

func reasons(input []github.AttentionReason) string {
	parts := make([]string, len(input))
	for i, reason := range input {
		parts[i] = string(reason)
	}
	return strings.Join(parts, ", ")
}

func reasonSummary(input []github.AttentionReason) string {
	if len(input) == 0 {
		return "attention"
	}
	parts := make([]string, 0, len(input))
	for _, reason := range input {
		switch reason {
		case github.ReasonReviewRequested:
			parts = append(parts, "review")
		case github.ReasonAssigned:
			parts = append(parts, "assigned")
		case github.ReasonMentioned:
			parts = append(parts, "mentioned")
		case github.ReasonAuthored:
			parts = append(parts, "authored")
		default:
			parts = append(parts, string(reason))
		}
	}
	return strings.Join(parts, " + ")
}

func emptyDash(value string) string {
	if value == "" {
		return "-"
	}
	return value
}

func renderMarkdown(value string, width int) string {
	renderer, err := glamour.NewTermRenderer(
		glamour.WithStyles(markdownStyle()),
		glamour.WithWordWrap(width),
	)
	if err != nil {
		return wrapText(value, width, 200)
	}
	rendered, err := renderer.Render(value)
	if err != nil {
		return wrapText(value, width, 200)
	}
	return strings.TrimRight(rendered, "\n")
}

func markdownStyle() ansi.StyleConfig {
	style := styles.LightStyleConfig
	style.Document.Color = stringPointer("#1F2937")
	style.Paragraph.Color = stringPointer("#1F2937")
	style.Text.Color = stringPointer("#1F2937")
	style.Heading.Color = stringPointer("#0369A1")
	style.H1.Color = stringPointer("#0F172A")
	style.H1.BackgroundColor = stringPointer("#DCEEFF")
	style.H2.Color = stringPointer("#0369A1")
	style.H3.Color = stringPointer("#0F766E")
	style.H4.Color = stringPointer("#334155")
	style.H5.Color = stringPointer("#334155")
	style.H6.Color = stringPointer("#64748B")
	style.Item.Color = stringPointer("#475569")
	style.Enumeration.Color = stringPointer("#475569")
	style.Link.Color = stringPointer("#2563EB")
	style.LinkText.Color = stringPointer("#075985")
	style.Code.Color = stringPointer("#991B1B")
	style.Code.BackgroundColor = stringPointer("#F1F5F9")
	style.CodeBlock.Color = stringPointer("#334155")
	style.CodeBlock.Chroma = nil
	style.CodeBlock.Theme = ""
	style.BlockQuote.Color = stringPointer("#475569")
	style.HorizontalRule.Color = stringPointer("#CBD5E1")

	if lipgloss.HasDarkBackground() {
		style = styles.DarkStyleConfig
		style.Document.Color = stringPointer("#E5E7EB")
		style.Paragraph.Color = stringPointer("#E5E7EB")
		style.Text.Color = stringPointer("#E5E7EB")
		style.Heading.Color = stringPointer("#67E8F9")
		style.H1.Color = stringPointer("#DDF7FF")
		style.H1.BackgroundColor = stringPointer("#123B46")
		style.H2.Color = stringPointer("#67E8F9")
		style.H3.Color = stringPointer("#5EEAD4")
		style.H4.Color = stringPointer("#CBD5E1")
		style.H5.Color = stringPointer("#CBD5E1")
		style.H6.Color = stringPointer("#94A3B8")
		style.Item.Color = stringPointer("#CBD5E1")
		style.Enumeration.Color = stringPointer("#CBD5E1")
		style.Link.Color = stringPointer("#93C5FD")
		style.LinkText.Color = stringPointer("#BFDBFE")
		style.Code.Color = stringPointer("#FCA5A5")
		style.Code.BackgroundColor = stringPointer("#263241")
		style.CodeBlock.Color = stringPointer("#CBD5E1")
		style.CodeBlock.Chroma = nil
		style.CodeBlock.Theme = ""
		style.BlockQuote.Color = stringPointer("#CBD5E1")
		style.HorizontalRule.Color = stringPointer("#334155")
	}

	return style
}

func renderTabs(active detailTab) string {
	description := tabStyle.Render("Description")
	changes := tabStyle.Render("Changes")
	if active == tabDescription {
		description = activeTabStyle.Render("Description")
	} else {
		changes = activeTabStyle.Render("Changes")
	}
	return lipgloss.JoinHorizontal(lipgloss.Top, description, " ", changes)
}

func renderFiles(files []github.PullRequestFile, width int) string {
	if len(files) == 0 {
		return mutedStyle.Render("No changed files returned by GitHub.")
	}

	sections := make([]string, 0, len(files))
	for _, file := range files {
		header := fileHeaderStyle.Render(
			fmt.Sprintf("%s  %s  +%d -%d", file.Filename, file.Status, file.Additions, file.Deletions),
		)
		patch := renderPatch(file.Patch, width)
		if strings.TrimSpace(patch) == "" {
			patch = mutedStyle.Render("Binary file or patch too large to display.")
		}
		sections = append(sections, lipgloss.JoinVertical(lipgloss.Left, header, patch))
	}
	return strings.Join(sections, "\n\n")
}

func renderHealthPanel(d *github.PullRequestDetail) string {
	mergeable := "checking"
	if d.Mergeable != nil {
		mergeable = fmt.Sprint(*d.Mergeable)
	}
	lines := []string{
		metaLine("CI", formatCIStatus(d.CIStatus), "Mergeable", mergeable),
		metaLine("Age", relativeTime(d.CreatedAt), "Updated", relativeTime(d.UpdatedAt)),
		changeMeter(d.Additions, d.Deletions),
	}
	if len(d.CIStatus.Checks) > 0 {
		lines = append(lines, "")
		lines = append(lines, labelStyle.Render("Checks:"))
		for _, check := range d.CIStatus.Checks[:min(len(d.CIStatus.Checks), 5)] {
			lines = append(lines, checkLine(check))
		}
	}
	return lipgloss.JoinVertical(lipgloss.Left, lines...)
}

func checkLine(check github.CICheck) string {
	state := string(ciStateForDisplay(check))
	name := truncate(check.Name, 28)
	return mutedStyle.Render("- ") + valueStyle.Render(state) + mutedStyle.Render("  "+name)
}

func ciStateForDisplay(check github.CICheck) github.CIState {
	status := strings.ToLower(check.Status)
	conclusion := strings.ToLower(check.Conclusion)
	switch {
	case status == "pending" || status == "queued" || status == "in_progress":
		return github.CIStatePending
	case conclusion == "success" || conclusion == "neutral" || conclusion == "skipped":
		return github.CIStateSuccess
	case conclusion == "failure" || conclusion == "timed_out" || conclusion == "cancelled" || conclusion == "action_required" || status == "failure" || status == "error":
		return github.CIStateFailure
	default:
		return github.CIStateUnknown
	}
}

func changeMeter(additions int, deletions int) string {
	total := additions + deletions
	if total == 0 {
		return mutedStyle.Render("Changes: no line changes reported")
	}
	width := 18
	addWidth := max(1, additions*width/total)
	if deletions == 0 {
		addWidth = width
	}
	deleteWidth := width - addWidth
	bar := patchAddStyle.Render(strings.Repeat("+", addWidth)) + patchDeleteStyle.Render(strings.Repeat("-", deleteWidth))
	return labelStyle.Render("Balance:") + " " + bar + valueStyle.Render(fmt.Sprintf(" +%d -%d", additions, deletions))
}

func formatCIStatus(status github.CIStatus) string {
	state := string(status.State)
	if status.State == "" {
		state = string(github.CIStateUnknown)
	}
	if status.Summary == "" {
		return state
	}
	return state + " (" + status.Summary + ")"
}

func shortSHA(sha string) string {
	if sha == "" {
		return "-"
	}
	return truncate(sha, 7)
}

func relativeTime(value time.Time) string {
	if value.IsZero() {
		return "-"
	}
	duration := time.Since(value)
	if duration < 0 {
		duration = -duration
	}
	switch {
	case duration < time.Minute:
		return "now"
	case duration < time.Hour:
		return fmt.Sprintf("%dm ago", int(duration.Minutes()))
	case duration < 48*time.Hour:
		return fmt.Sprintf("%dh ago", int(duration.Hours()))
	case duration < 14*24*time.Hour:
		return fmt.Sprintf("%dd ago", int(duration.Hours()/24))
	default:
		return value.Format("Jan 2")
	}
}

func renderPatch(patch string, width int) string {
	lines := strings.Split(strings.TrimRight(patch, "\n"), "\n")
	rendered := make([]string, 0, len(lines))
	for _, line := range lines {
		style := patchContextStyle
		switch {
		case strings.HasPrefix(line, "@@"):
			style = patchHunkStyle
		case strings.HasPrefix(line, "+"):
			style = patchAddStyle
		case strings.HasPrefix(line, "-"):
			style = patchDeleteStyle
		}
		rendered = append(rendered, style.Render(truncate(line, width)))
	}
	return strings.Join(rendered, "\n")
}

func metaLine(leftLabel, leftValue, rightLabel, rightValue string) string {
	left := labelStyle.Render(leftLabel+":") + " " + valueStyle.Render(leftValue)
	right := labelStyle.Render(rightLabel+":") + " " + valueStyle.Render(rightValue)
	return lipgloss.JoinHorizontal(lipgloss.Top, left, strings.Repeat(" ", 4), right)
}

func wrapText(value string, width int, maxLines int) string {
	words := strings.Fields(value)
	if len(words) == 0 {
		return ""
	}
	lines := []string{}
	line := ""
	for _, word := range words {
		if len(line)+len(word)+1 > width {
			lines = append(lines, line)
			line = word
			if len(lines) >= maxLines {
				return strings.Join(lines, "\n")
			}
			continue
		}
		if line == "" {
			line = word
		} else {
			line += " " + word
		}
	}
	if line != "" && len(lines) < maxLines {
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

func truncate(value string, width int) string {
	if len(value) <= width {
		return value
	}
	if width <= 3 {
		return value[:width]
	}
	return value[:width-3] + "..."
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func clamp(value, low, high int) int {
	return max(low, min(value, high))
}

func adaptive(light string, dark string) lipgloss.AdaptiveColor {
	return lipgloss.AdaptiveColor{Light: light, Dark: dark}
}

func stringPointer(value string) *string {
	return &value
}

var (
	colorText        = adaptive("#1F2937", "#E5E7EB")
	colorTextStrong  = adaptive("#0F172A", "#F8FAFC")
	colorMuted       = adaptive("#64748B", "#94A3B8")
	colorSubtle      = adaptive("#94A3B8", "#64748B")
	colorBorder      = adaptive("#CBD5E1", "#334155")
	colorHeaderFG    = adaptive("#113A5C", "#DDF7FF")
	colorHeaderBG    = adaptive("#DCEEFF", "#123B46")
	colorStatus      = adaptive("#0F766E", "#8EE6D2")
	colorAccentSoft  = adaptive("#D9EDEB", "#164E63")
	colorPillFG      = adaptive("#075985", "#BFDBFE")
	colorPillBG      = adaptive("#E0F2FE", "#1E3A5F")
	colorBadgeFG     = adaptive("#6B21A8", "#F5D0FE")
	colorBadgeBG     = adaptive("#F3E8FF", "#4C1D95")
	colorActionFG    = adaptive("#243B53", "#D7E0EA")
	colorActionBG    = adaptive("#E8EEF5", "#263241")
	colorSection     = adaptive("#0369A1", "#67E8F9")
	colorErrorFG     = adaptive("#991B1B", "#FECACA")
	colorErrorBG     = adaptive("#FEE2E2", "#7F1D1D")
	colorFile        = adaptive("#0369A1", "#67E8F9")
	colorPatchHunk   = adaptive("#7C3AED", "#C4B5FD")
	colorPatchAdd    = adaptive("#15803D", "#4ADE80")
	colorPatchDelete = adaptive("#B91C1C", "#F87171")

	titleStyle        = lipgloss.NewStyle().Bold(true).Foreground(colorTextStrong)
	headerBarStyle    = lipgloss.NewStyle().Foreground(colorHeaderFG).Background(colorHeaderBG).Padding(0, 1)
	statusStyle       = lipgloss.NewStyle().Foreground(colorStatus)
	errorStyle        = lipgloss.NewStyle().Foreground(colorErrorFG).Background(colorErrorBG).Padding(0, 1)
	rowStyle          = lipgloss.NewStyle().Foreground(colorText).Padding(0, 1)
	selectedRowStyle  = lipgloss.NewStyle().Foreground(colorTextStrong).Background(colorAccentSoft).Padding(0, 1)
	listIndexStyle    = lipgloss.NewStyle().Foreground(colorSubtle)
	itemTitleStyle    = lipgloss.NewStyle().Bold(true).Foreground(colorTextStrong)
	helpStyle         = lipgloss.NewStyle().Foreground(colorMuted)
	footerBarStyle    = lipgloss.NewStyle().Padding(0, 1)
	summaryStyle      = lipgloss.NewStyle().Border(lipgloss.NormalBorder(), false, false, true, false).BorderForeground(colorBorder).Padding(0, 1, 1, 1)
	statPillStyle     = lipgloss.NewStyle().Foreground(colorPillFG).Background(colorPillBG).Padding(0, 1).MarginRight(1)
	emptyStateStyle   = lipgloss.NewStyle().Foreground(colorMuted).Border(lipgloss.NormalBorder()).BorderForeground(colorBorder).Padding(1, 2)
	detailTitleStyle  = lipgloss.NewStyle().Bold(true).Foreground(colorTextStrong).MarginBottom(1).Border(lipgloss.NormalBorder(), false, false, true, false).BorderForeground(colorBorder)
	metaBoxStyle      = lipgloss.NewStyle().Border(lipgloss.NormalBorder()).BorderForeground(colorBorder).Padding(0, 1)
	labelStyle        = lipgloss.NewStyle().Foreground(colorMuted)
	valueStyle        = lipgloss.NewStyle().Foreground(colorText)
	sectionStyle      = lipgloss.NewStyle().Bold(true).Foreground(colorSection)
	mutedStyle        = lipgloss.NewStyle().Foreground(colorMuted)
	tabStyle          = lipgloss.NewStyle().Foreground(colorMuted).Padding(0, 1)
	activeTabStyle    = lipgloss.NewStyle().Bold(true).Foreground(colorTextStrong).Background(colorAccentSoft).Padding(0, 1)
	reasonBadgeStyle  = lipgloss.NewStyle().Foreground(colorBadgeFG).Background(colorBadgeBG).Padding(0, 1)
	actionPillStyle   = lipgloss.NewStyle().Foreground(colorActionFG).Background(colorActionBG).Padding(0, 1).MarginRight(1)
	composeTitleStyle = lipgloss.NewStyle().Bold(true).Foreground(colorTextStrong)
	composeBoxStyle   = lipgloss.NewStyle().Border(lipgloss.NormalBorder()).BorderForeground(colorBorder).Padding(1, 2)
	fileHeaderStyle   = lipgloss.NewStyle().Bold(true).Foreground(colorFile)
	patchHunkStyle    = lipgloss.NewStyle().Foreground(colorPatchHunk)
	patchAddStyle     = lipgloss.NewStyle().Foreground(colorPatchAdd)
	patchDeleteStyle  = lipgloss.NewStyle().Foreground(colorPatchDelete)
	patchContextStyle = lipgloss.NewStyle().Foreground(colorText)
)
