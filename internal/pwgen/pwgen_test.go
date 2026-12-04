package pwgen

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestExpandSymbolGroup(t *testing.T) {
	tests := []struct {
		name string
		spec string
		want string
	}{
		{
			name: "lowercase range",
			spec: "a-f",
			want: "abcdef",
		},
		{
			name: "uppercase range",
			spec: "A-D",
			want: "ABCD",
		},
		{
			name: "digit range",
			spec: "0-9",
			want: "0123456789",
		},
		{
			name: "mixed ranges and literals",
			spec: "a-c0-2!@",
			want: "abc012!@",
		},
		{
			name: "symbols with literal hyphen",
			spec: "!@#$%^&*()-_=+",
			want: "!@#$%^&*()-_=+",
		},
		{
			name: "deduplicates repeated chars",
			spec: "a-ca-b!a",
			want: "abc!",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ExpandSymbolGroup(tc.spec)
			require.NoError(t, err)
			assert.Equal(t, tc.want, string(got))
		})
	}
}

func TestGenerateDeterministicAndSatisfiesGroups(t *testing.T) {
	rule := DefaultRule()

	pw1, err := Generate("my-master-key", "github-salt-1", rule)
	require.NoError(t, err)
	pw2, err := Generate("my-master-key", "github-salt-1", rule)
	require.NoError(t, err)
	pw3, err := Generate("my-master-key", "github-salt-2", rule)
	require.NoError(t, err)

	assert.Equal(t, pw1, pw2)
	assert.NotEqual(t, pw1, pw3)
	assert.Len(t, []rune(pw1), rule.Length)

	for _, groupSpec := range rule.Symbols {
		groupRunes, err := ExpandSymbolGroup(groupSpec)
		require.NoError(t, err)
		assert.True(t, strings.ContainsAny(pw1, string(groupRunes)), "password %q missing char from group %q", pw1, groupSpec)
	}
}

func TestGenerateLongPassword(t *testing.T) {
	rule := Rule{
		Length:  128,
		Symbols: []string{"a-z", "A-Z", "0-9"},
	}

	pw, err := Generate("master", "salt", rule)
	require.NoError(t, err)
	assert.Len(t, []rune(pw), 128)
}

func TestGenerateValidationErrors(t *testing.T) {
	_, err := Generate("m", "s", Rule{Length: 0, Symbols: []string{"a-z"}})
	assert.Error(t, err)

	_, err = Generate("m", "s", Rule{Length: 10, Symbols: nil})
	assert.Error(t, err)

	_, err = Generate("m", "s", Rule{Length: 2, Symbols: []string{"a-z", "A-Z", "0-9"}})
	assert.Error(t, err)
}
