package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bluemir/pwm/internal/pwgen"
)

func TestSaveAndLoadHJSON(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.hjson")

	cfg := NewDefault()
	cfg.Comment = "my personal pw config"
	cfg.Entries["github.com"] = &Entry{
		Comment:   "work account",
		Salt:      "salt-current",
		History:   []string{"salt-prev-1", "salt-prev-2"},
		Memo:      "2fa enabled",
		RotatedAt: "2026-12-04T00:00:00Z",
		Rule: pwgen.Rule{
			Length: 24,
		},
	}

	require.NoError(t, Save(path, cfg))

	info, err := os.Stat(path)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())

	loaded, err := Load(path)
	require.NoError(t, err)
	assert.Equal(t, cfg.Comment, loaded.Comment)
	assert.Equal(t, cfg.Default, loaded.Default)
	require.Contains(t, loaded.Entries, "github.com")
	assert.Equal(t, cfg.Entries["github.com"], loaded.Entries["github.com"])

	eff := loaded.EffectiveRule(loaded.Entries["github.com"])
	assert.Equal(t, 24, eff.Length)
	assert.Equal(t, pwgen.DefaultRule().Symbols, eff.Symbols)
}

func TestRotateKeepsMaxHistory(t *testing.T) {
	entry := &Entry{Salt: "s0"}
	base := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)

	for i := 1; i <= 7; i++ {
		old := entry.Salt
		gotOld := entry.Rotate("s"+string(rune('0'+i)), base.Add(time.Duration(i)*time.Hour))
		assert.Equal(t, old, gotOld)
	}

	assert.Equal(t, "s7", entry.Salt)
	assert.Equal(t, []string{"s6", "s5", "s4", "s3", "s2"}, entry.History)

	salt0, err := entry.SaltAt(0)
	require.NoError(t, err)
	assert.Equal(t, "s7", salt0)

	salt1, err := entry.SaltAt(1)
	require.NoError(t, err)
	assert.Equal(t, "s6", salt1)

	salt5, err := entry.SaltAt(5)
	require.NoError(t, err)
	assert.Equal(t, "s2", salt5)

	_, err = entry.SaltAt(6)
	assert.Error(t, err)
}
