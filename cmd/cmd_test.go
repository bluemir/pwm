package cmd

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCLILifecycle(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "config.hjson")
	ctx := context.Background()

	run := func(stdin string, args ...string) (string, string, error) {
		fullArgs := append([]string{"--config", cfgPath}, args...)
		var stdout, stderr bytes.Buffer
		err := runArgs(ctx, fullArgs, strings.NewReader(stdin), &stdout, &stderr)
		return stdout.String(), stderr.String(), err
	}

	// 1. Add entry
	_, stderr, err := run("", "add", "github.com", "--salt", "salt-v1", "--memo", "main account", "-l", "24")
	require.NoError(t, err)
	assert.Contains(t, stderr, "added")

	// 2. List entries
	stdout, _, err := run("", "list")
	require.NoError(t, err)
	assert.Contains(t, stdout, "github.com")
	assert.Contains(t, stdout, "main account")

	// 3. Get password via --for and stdin master key (non-TTY stdout has no trailing newline)
	pw1, _, err := run("my-master\n", "--for", "github.com")
	require.NoError(t, err)
	assert.Len(t, []rune(pw1), 24)
	assert.False(t, strings.HasSuffix(pw1, "\n"))

	// 4. Rotate with default output (prints both old and new)
	rotOut, _, err := run("my-master\n", "rotate", "github.com", "--salt", "salt-v2")
	require.NoError(t, err)
	lines := strings.Split(strings.TrimSpace(rotOut), "\n")
	require.Len(t, lines, 2)
	assert.Equal(t, "old: "+pw1, lines[0])
	assert.True(t, strings.HasPrefix(lines[1], "new: "))
	pw2 := strings.TrimPrefix(lines[1], "new: ")
	assert.NotEqual(t, pw1, pw2)

	// 5. --for now returns pw2, and --prev 1 returns pw1
	gotCurrent, _, err := run("my-master\n", "--for", "github.com")
	require.NoError(t, err)
	assert.Equal(t, pw2, gotCurrent)

	gotPrev, _, err := run("my-master\n", "--for", "github.com", "--prev", "1")
	require.NoError(t, err)
	assert.Equal(t, pw1, gotPrev)

	// 6. Rotate with --mute suppresses password output
	muteOut, muteErr, err := run("", "rotate", "github.com", "--salt", "salt-v3", "--mute")
	require.NoError(t, err)
	assert.Empty(t, muteOut)
	assert.Contains(t, muteErr, "rotated")

	// 7. Edit entry
	_, _, err = run("", "edit", "github.com", "--memo", "updated memo", "-s", "a-z", "-s", "0-9")
	require.NoError(t, err)

	pwAlphaNum, _, err := run("my-master\n", "--for", "github.com")
	require.NoError(t, err)
	assert.Len(t, []rune(pwAlphaNum), 24)
	for _, r := range pwAlphaNum {
		assert.True(t, (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'), "unexpected char %q in %q", r, pwAlphaNum)
	}

	// 8. Remove entry
	_, _, err = run("", "remove", "github.com")
	require.NoError(t, err)

	_, _, err = run("my-master\n", "--for", "github.com")
	assert.Error(t, err)
}
