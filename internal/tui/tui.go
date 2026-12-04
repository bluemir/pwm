package tui

import (
	"context"
	"fmt"
	"os"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/cockroachdb/errors"
)

const (
	maxVisibleItems = 8
	newEntryLabel   = "[+] 새 사용처"
)

var ErrCanceled = errors.New("canceled")

type Item struct {
	Name string
	Memo string
}

type Result struct {
	Target    string
	MasterKey string
	NewEntry  *Item
}

var (
	selectedStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("12"))
	addStyle      = lipgloss.NewStyle().Foreground(lipgloss.Color("10"))
	dimStyle      = lipgloss.NewStyle().Foreground(lipgloss.Color("242"))
	labelStyle    = lipgloss.NewStyle().Bold(true)
	errorStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("9"))
)

// SelectAndPromptMasterKey runs a compact inline TUI on /dev/tty to select an
// existing entry (or define a new one) and read the master key without touching stdout.
func SelectAndPromptMasterKey(ctx context.Context, items []Item) (Result, error) {
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return Result{}, errors.Wrap(err, "failed to open /dev/tty")
	}
	defer func() { _ = tty.Close() }()

	model := newSelectModel(items)
	finalModel, err := tea.NewProgram(
		model,
		tea.WithContext(ctx),
		tea.WithInput(tty),
		tea.WithOutput(tty),
	).Run()
	if err != nil {
		return Result{}, err
	}

	return extractResult(finalModel)
}

// PromptMasterKey runs a compact inline master-key prompt on /dev/tty.
func PromptMasterKey(ctx context.Context, target, memo string) (string, error) {
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return "", errors.Wrap(err, "failed to open /dev/tty")
	}
	defer func() { _ = tty.Close() }()

	model := newMasterKeyModel(Item{Name: target, Memo: memo}, nil, nil)
	finalModel, err := tea.NewProgram(
		model,
		tea.WithContext(ctx),
		tea.WithInput(tty),
		tea.WithOutput(tty),
	).Run()
	if err != nil {
		return "", err
	}

	res, err := extractResult(finalModel)
	return res.MasterKey, err
}

func extractResult(finalModel tea.Model) (Result, error) {
	switch m := finalModel.(type) {
	case doneModel:
		return m.result, nil
	case canceledModel:
		return Result{}, ErrCanceled
	default:
		return Result{}, ErrCanceled
	}
}

type doneModel struct {
	result Result
}

func (m doneModel) Init() tea.Cmd                       { return tea.Quit }
func (m doneModel) Update(tea.Msg) (tea.Model, tea.Cmd) { return m, tea.Quit }
func (m doneModel) View() tea.View                      { return tea.NewView("") }

type canceledModel struct{}

func (m canceledModel) Init() tea.Cmd                       { return tea.Quit }
func (m canceledModel) Update(tea.Msg) (tea.Model, tea.Cmd) { return m, tea.Quit }
func (m canceledModel) View() tea.View                      { return tea.NewView("") }

type selectModel struct {
	items    []Item
	existing map[string]struct{}
	filtered []Item
	cursor   int
	offset   int
	filter   textinput.Model
}

func newSelectModel(items []Item) selectModel {
	ti := textinput.New()
	ti.Prompt = "> "
	ti.Placeholder = "search target..."
	ti.SetVirtualCursor(false)
	ti.Focus()

	existing := make(map[string]struct{}, len(items))
	for _, item := range items {
		existing[item.Name] = struct{}{}
	}

	m := selectModel{
		items:    items,
		existing: existing,
		filter:   ti,
	}
	m.applyFilter()
	return m
}

func (m selectModel) totalRows() int {
	return len(m.filtered) + 1
}

func (m selectModel) Init() tea.Cmd {
	return textinput.Blink
}

func (m selectModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		switch msg.String() {
		case "ctrl+c", "esc":
			return canceledModel{}, tea.Quit
		case "up", "ctrl+p":
			if m.cursor > 0 {
				m.cursor--
				if m.cursor < m.offset {
					m.offset = m.cursor
				}
			}
			return m, nil
		case "down", "ctrl+n":
			if m.cursor < m.totalRows()-1 {
				m.cursor++
				if m.cursor >= m.offset+maxVisibleItems {
					m.offset = m.cursor - maxVisibleItems + 1
				}
			}
			return m, nil
		case "enter":
			if m.cursor == len(m.filtered) {
				next := newNewEntryModel(strings.TrimSpace(m.filter.Value()), m.existing, m)
				return next, next.Init()
			}
			chosen := m.filtered[m.cursor]
			next := newMasterKeyModel(chosen, nil, m)
			return next, next.Init()
		}
	}

	prevQuery := m.filter.Value()
	var cmd tea.Cmd
	m.filter, cmd = m.filter.Update(msg)
	if m.filter.Value() != prevQuery {
		m.applyFilter()
	}
	return m, cmd
}

func (m *selectModel) applyFilter() {
	query := strings.ToLower(strings.TrimSpace(m.filter.Value()))
	if query == "" {
		m.filtered = m.items
	} else {
		matched := make([]Item, 0, len(m.items))
		for _, item := range m.items {
			if strings.Contains(strings.ToLower(item.Name), query) ||
				strings.Contains(strings.ToLower(item.Memo), query) {
				matched = append(matched, item)
			}
		}
		m.filtered = matched
	}
	m.cursor = 0
	m.offset = 0
}

func (m selectModel) View() tea.View {
	var b strings.Builder
	b.WriteString(m.filter.View())

	total := m.totalRows()
	end := m.offset + maxVisibleItems
	if end > total {
		end = total
	}
	for i := m.offset; i < end; i++ {
		b.WriteString("\n")
		if i == len(m.filtered) {
			if i == m.cursor {
				b.WriteString(selectedStyle.Render("▸ " + newEntryLabel))
			} else {
				b.WriteString("  " + addStyle.Render(newEntryLabel))
			}
			continue
		}

		item := m.filtered[i]
		prefix := "  "
		name := item.Name
		if i == m.cursor {
			prefix = selectedStyle.Render("▸ ")
			name = selectedStyle.Render(item.Name)
		}
		line := prefix + name
		if item.Memo != "" {
			line += "  " + dimStyle.Render(item.Memo)
		}
		b.WriteString(line)
	}
	if total > maxVisibleItems {
		b.WriteString("\n")
		b.WriteString(dimStyle.Render(fmt.Sprintf("  %d/%d", m.cursor+1, total)))
	}

	v := tea.NewView(b.String())
	if c := m.filter.Cursor(); c != nil {
		v.Cursor = c
	}
	return v
}

type newEntryModel struct {
	nameInput textinput.Model
	memoInput textinput.Model
	focus     int // 0 = name, 1 = memo
	errMsg    string
	existing  map[string]struct{}
	parent    tea.Model
}

func newNewEntryModel(initialName string, existing map[string]struct{}, parent tea.Model) newEntryModel {
	nameInput := textinput.New()
	nameInput.Prompt = "Name: "
	nameInput.Placeholder = "e.g. github.com"
	nameInput.SetValue(initialName)
	nameInput.CursorEnd()
	nameInput.SetVirtualCursor(false)
	nameInput.Focus()

	memoInput := textinput.New()
	memoInput.Prompt = "Memo: "
	memoInput.Placeholder = "optional"
	memoInput.SetVirtualCursor(false)

	return newEntryModel{
		nameInput: nameInput,
		memoInput: memoInput,
		focus:     0,
		existing:  existing,
		parent:    parent,
	}
}

func (m newEntryModel) Init() tea.Cmd {
	return textinput.Blink
}

func (m *newEntryModel) setFocus(idx int) tea.Cmd {
	m.focus = idx
	if idx == 0 {
		m.memoInput.Blur()
		return m.nameInput.Focus()
	}
	m.nameInput.Blur()
	return m.memoInput.Focus()
}

func (m newEntryModel) validateName() (string, string) {
	name := strings.TrimSpace(m.nameInput.Value())
	if name == "" {
		return "", "사용처 이름을 입력해 주세요"
	}
	if _, exists := m.existing[name]; exists {
		return "", fmt.Sprintf("이미 존재하는 사용처입니다: %s", name)
	}
	return name, ""
}

func (m newEntryModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		switch msg.String() {
		case "ctrl+c":
			return canceledModel{}, tea.Quit
		case "esc":
			return m.parent, m.parent.Init()
		case "tab", "down":
			if m.focus == 0 {
				return m, m.setFocus(1)
			}
			return m, m.setFocus(0)
		case "shift+tab", "up":
			if m.focus == 1 {
				return m, m.setFocus(0)
			}
			return m, m.setFocus(1)
		case "enter":
			name, errMsg := m.validateName()
			if errMsg != "" {
				m.errMsg = errMsg
				return m, m.setFocus(0)
			}
			m.errMsg = ""
			if m.focus == 0 {
				return m, m.setFocus(1)
			}
			item := Item{
				Name: name,
				Memo: strings.TrimSpace(m.memoInput.Value()),
			}
			next := newMasterKeyModel(item, &item, m)
			return next, next.Init()
		}
	}

	m.errMsg = ""
	var cmd tea.Cmd
	if m.focus == 0 {
		m.nameInput, cmd = m.nameInput.Update(msg)
	} else {
		m.memoInput, cmd = m.memoInput.Update(msg)
	}
	return m, cmd
}

func (m newEntryModel) View() tea.View {
	var b strings.Builder
	b.WriteString(m.nameInput.View())
	b.WriteString("\n")
	b.WriteString(m.memoInput.View())
	if m.errMsg != "" {
		b.WriteString("\n")
		b.WriteString(errorStyle.Render(m.errMsg))
	}

	v := tea.NewView(b.String())
	if m.focus == 0 {
		if c := m.nameInput.Cursor(); c != nil {
			v.Cursor = c
		}
	} else {
		if c := m.memoInput.Cursor(); c != nil {
			c.Position.Y += 1
			v.Cursor = c
		}
	}
	return v
}

type masterKeyModel struct {
	item     Item
	newEntry *Item
	parent   tea.Model
	secret   textinput.Model
}

func newMasterKeyModel(item Item, newEntry *Item, parent tea.Model) masterKeyModel {
	ti := textinput.New()
	ti.Prompt = "Master key: "
	ti.EchoMode = textinput.EchoPassword
	ti.EchoCharacter = '*'
	ti.SetVirtualCursor(false)
	ti.Focus()

	return masterKeyModel{
		item:     item,
		newEntry: newEntry,
		parent:   parent,
		secret:   ti,
	}
}

func (m masterKeyModel) Init() tea.Cmd {
	return textinput.Blink
}

func (m masterKeyModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		switch msg.String() {
		case "ctrl+c":
			return canceledModel{}, tea.Quit
		case "esc":
			if m.parent != nil {
				return m.parent, m.parent.Init()
			}
			return canceledModel{}, tea.Quit
		case "enter":
			return doneModel{
				result: Result{
					Target:    m.item.Name,
					MasterKey: m.secret.Value(),
					NewEntry:  m.newEntry,
				},
			}, tea.Quit
		}
	}

	var cmd tea.Cmd
	m.secret, cmd = m.secret.Update(msg)
	return m, cmd
}

func (m masterKeyModel) View() tea.View {
	header := labelStyle.Render("Target: ") + m.item.Name
	if m.item.Memo != "" {
		header += "  " + dimStyle.Render(m.item.Memo)
	}

	content := header + "\n" + m.secret.View()
	v := tea.NewView(content)
	if c := m.secret.Cursor(); c != nil {
		c.Position.Y += 1
		v.Cursor = c
	}
	return v
}
