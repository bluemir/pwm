package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSelectAndMasterKeyFlow(t *testing.T) {
	items := []Item{
		{Name: "aws.amazon.com", Memo: "prod"},
		{Name: "github.com", Memo: "personal"},
		{Name: "reg.test.co", Memo: "docker"},
	}

	m := tea.Model(newSelectModel(items))

	// Filter to "git"
	for _, r := range "git" {
		m, _ = m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	sm, ok := m.(selectModel)
	require.True(t, ok)
	require.Len(t, sm.filtered, 1)
	assert.Equal(t, "github.com", sm.filtered[0].Name)
	assert.NotNil(t, sm.View().Cursor)
	assert.Equal(t, 0, sm.View().Cursor.Position.Y)

	// Press enter to move to master key prompt
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	mm, ok := m.(masterKeyModel)
	require.True(t, ok)
	assert.Equal(t, "github.com", mm.item.Name)
	assert.NotNil(t, mm.View().Cursor)
	assert.Equal(t, 1, mm.View().Cursor.Position.Y)

	// Type master key and press enter
	for _, r := range "s3cr3t" {
		m, _ = m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})

	res, err := extractResult(m)
	require.NoError(t, err)
	assert.Equal(t, "github.com", res.Target)
	assert.Equal(t, "s3cr3t", res.MasterKey)
	assert.Nil(t, res.NewEntry)
}

func TestNewEntryFlowFromList(t *testing.T) {
	items := []Item{
		{Name: "github.com", Memo: "personal"},
	}

	m := tea.Model(newSelectModel(items))

	// Move down to "[+] 새 사용처"
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})

	nm, ok := m.(newEntryModel)
	require.True(t, ok)
	assert.NotNil(t, nm.View().Cursor)
	assert.Equal(t, 0, nm.View().Cursor.Position.Y)

	// Duplicate name is rejected
	for _, r := range "github.com" {
		m, _ = m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	nm, ok = m.(newEntryModel)
	require.True(t, ok)
	assert.NotEmpty(t, nm.errMsg)

	// Clear and type a fresh name
	nm.nameInput.SetValue("gitlab.com")
	m = nm
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	nm, ok = m.(newEntryModel)
	require.True(t, ok)
	assert.Equal(t, 1, nm.focus)
	assert.NotNil(t, nm.View().Cursor)
	assert.Equal(t, 1, nm.View().Cursor.Position.Y)

	// Type memo and proceed to master key
	for _, r := range "work" {
		m, _ = m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	_, ok = m.(masterKeyModel)
	require.True(t, ok)

	for _, r := range "my-pass" {
		m, _ = m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})

	res, err := extractResult(m)
	require.NoError(t, err)
	assert.Equal(t, "gitlab.com", res.Target)
	assert.Equal(t, "my-pass", res.MasterKey)
	require.NotNil(t, res.NewEntry)
	assert.Equal(t, "gitlab.com", res.NewEntry.Name)
	assert.Equal(t, "work", res.NewEntry.Memo)
}

func TestNewEntryPrefillsSearchQuery(t *testing.T) {
	m := tea.Model(newSelectModel(nil))

	for _, r := range "docker.io" {
		m, _ = m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})

	nm, ok := m.(newEntryModel)
	require.True(t, ok)
	assert.Equal(t, "docker.io", nm.nameInput.Value())
}

func TestEscapeReturnsToSelectOrCancels(t *testing.T) {
	items := []Item{{Name: "github.com"}}
	m := tea.Model(newSelectModel(items))

	// Enter master key screen
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	_, ok := m.(masterKeyModel)
	require.True(t, ok)

	// Escape goes back to select screen
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	_, ok = m.(selectModel)
	require.True(t, ok)

	// Escape on select screen cancels
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	_, err := extractResult(m)
	assert.ErrorIs(t, err, ErrCanceled)
}
