package config

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/cockroachdb/errors"
	"github.com/hjson/hjson-go/v4"

	"github.com/bluemir/pwm/internal/pwgen"
)

const MaxSaltHistory = 5

type Config struct {
	Comment string            `json:"__comment,omitempty"`
	Default pwgen.Rule        `json:"default"`
	Entries map[string]*Entry `json:"entries"`
}

type Entry struct {
	Comment   string     `json:"__comment,omitempty"`
	Salt      string     `json:"salt"`
	History   []string   `json:"history,omitempty"`
	Rule      pwgen.Rule `json:"rule,omitempty"`
	Memo      string     `json:"memo,omitempty"`
	RotatedAt string     `json:"rotated_at,omitempty"`
}

func NewDefault() *Config {
	return &Config{
		Default: pwgen.DefaultRule(),
		Entries: make(map[string]*Entry),
	}
}

func DefaultPath() (string, error) {
	if envPath := os.Getenv("PWM_CONFIG"); envPath != "" {
		return envPath, nil
	}
	if xdgHome := os.Getenv("XDG_CONFIG_HOME"); xdgHome != "" {
		return filepath.Join(xdgHome, "pwm", "config.hjson"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", errors.Wrap(err, "failed to resolve home directory")
	}
	return filepath.Join(home, ".config", "pwm", "config.hjson"), nil
}

func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	var raw any
	if err := hjson.Unmarshal(data, &raw); err != nil {
		return nil, errors.Wrapf(err, "failed to parse config file %s", path)
	}

	jsonBytes, err := json.Marshal(raw)
	if err != nil {
		return nil, errors.Wrap(err, "failed to convert hjson to json")
	}

	cfg := NewDefault()
	if err := json.Unmarshal(jsonBytes, cfg); err != nil {
		return nil, errors.Wrapf(err, "failed to decode config file %s", path)
	}
	if cfg.Entries == nil {
		cfg.Entries = make(map[string]*Entry)
	}
	return cfg, nil
}

func LoadOrDefault(path string) (*Config, error) {
	cfg, err := Load(path)
	if errors.Is(err, os.ErrNotExist) {
		return NewDefault(), nil
	}
	return cfg, err
}

func Save(path string, cfg *Config) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return errors.Wrapf(err, "failed to create config directory %s", dir)
	}

	jsonBytes, err := json.Marshal(cfg)
	if err != nil {
		return errors.Wrap(err, "failed to encode config")
	}

	var generic any
	if err := json.Unmarshal(jsonBytes, &generic); err != nil {
		return errors.Wrap(err, "failed to prepare hjson payload")
	}

	opts := hjson.DefaultOptions()
	opts.IndentBy = "  "
	out, err := hjson.MarshalWithOptions(generic, opts)
	if err != nil {
		return errors.Wrap(err, "failed to marshal hjson")
	}
	out = append(out, '\n')

	tmpFile, err := os.CreateTemp(dir, ".config-*.hjson.tmp")
	if err != nil {
		return errors.Wrap(err, "failed to create temporary config file")
	}
	tmpPath := tmpFile.Name()
	defer func() {
		if tmpPath != "" {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := tmpFile.Chmod(0o600); err != nil {
		_ = tmpFile.Close()
		return errors.Wrap(err, "failed to set config file permissions")
	}
	if _, err := tmpFile.Write(out); err != nil {
		_ = tmpFile.Close()
		return errors.Wrap(err, "failed to write config file")
	}
	if err := tmpFile.Close(); err != nil {
		return errors.Wrap(err, "failed to close temporary config file")
	}

	if err := os.Rename(tmpPath, path); err != nil {
		return errors.Wrapf(err, "failed to save config file %s", path)
	}
	tmpPath = ""
	return nil
}

func (c *Config) EffectiveRule(entry *Entry) pwgen.Rule {
	fallback := pwgen.DefaultRule()

	rule := c.Default
	if rule.Length <= 0 {
		rule.Length = fallback.Length
	}
	if len(rule.Symbols) == 0 {
		rule.Symbols = fallback.Symbols
	}

	if entry.Rule.Length > 0 {
		rule.Length = entry.Rule.Length
	}
	if len(entry.Rule.Symbols) > 0 {
		rule.Symbols = entry.Rule.Symbols
	}

	return rule
}

func (c *Config) SortedNames() []string {
	names := make([]string, 0, len(c.Entries))
	for name := range c.Entries {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func (e *Entry) SaltAt(prev int) (string, error) {
	if prev < 0 {
		return "", errors.Errorf("prev must be non-negative, got %d", prev)
	}
	if prev == 0 {
		return e.Salt, nil
	}
	if prev > len(e.History) {
		return "", errors.Errorf("only %d previous salt(s) available, requested %d", len(e.History), prev)
	}
	return e.History[prev-1], nil
}

func (e *Entry) Rotate(newSalt string, now time.Time) string {
	oldSalt := e.Salt
	if oldSalt != "" {
		history := make([]string, 0, len(e.History)+1)
		history = append(history, oldSalt)
		history = append(history, e.History...)
		if len(history) > MaxSaltHistory {
			history = history[:MaxSaltHistory]
		}
		e.History = history
	}
	e.Salt = newSalt
	e.RotatedAt = now.Format(time.RFC3339)
	return oldSalt
}

func GenerateSalt() (string, error) {
	var raw [18]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", errors.Wrap(err, "failed to generate random salt")
	}
	return base64.RawURLEncoding.EncodeToString(raw[:]), nil
}
