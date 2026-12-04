package cmd

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/alecthomas/kingpin/v2"
	"github.com/cockroachdb/errors"
	"github.com/mattn/go-isatty"
	"github.com/sirupsen/logrus"

	"github.com/bluemir/pwm/internal/buildinfo"
	"github.com/bluemir/pwm/internal/config"
	"github.com/bluemir/pwm/internal/pwgen"
	"github.com/bluemir/pwm/internal/tui"
)

const (
	describe        = `Stateless deterministic password generator backed by HMAC-SHA512 and an HJSON config.`
	defaultLogLevel = logrus.WarnLevel
)

func Run() error {
	return runArgs(context.Background(), os.Args[1:], os.Stdin, os.Stdout, os.Stderr)
}

func runArgs(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	var (
		logLevel   int
		configPath string
	)

	app := kingpin.New(buildinfo.AppName, describe)
	app.Version(buildinfo.Version + "\nbuildtime:" + buildinfo.BuildTime + "\nmode:" + buildinfo.BuildMode)
	app.UsageWriter(stderr)
	app.ErrorWriter(stderr)

	app.Flag("verbose", "Log level").
		Short('v').
		CounterVar(&logLevel)
	app.Flag("config", "Path to config.hjson (default: $PWM_CONFIG or ~/.config/pwm/config.hjson)").
		Short('c').
		StringVar(&configPath)

	app.PreAction(func(*kingpin.ParseContext) error {
		level := defaultLogLevel + logrus.Level(logLevel)
		if level > logrus.TraceLevel {
			level = logrus.TraceLevel
		}
		logrus.SetOutput(stderr)
		logrus.SetLevel(level)
		return nil
	})

	resolvePath := func() (string, error) {
		if configPath != "" {
			return configPath, nil
		}
		return config.DefaultPath()
	}

	// Default command: get (runs on bare `pw` or `pw --for <name>`)
	getCmd := app.Command("get", "Generate a password (default command)").Default()
	var (
		getFor  string
		getPrev int
	)
	getCmd.Flag("for", "Target entry name").Short('f').StringVar(&getFor)
	getCmd.Flag("prev", "Use Nth previous salt from rotation history (1-5)").Short('p').Default("0").IntVar(&getPrev)
	getCmd.Action(func(*kingpin.ParseContext) error {
		path, err := resolvePath()
		if err != nil {
			return err
		}
		return runGet(ctx, path, getFor, getPrev, stdin, stdout)
	})

	// add
	addCmd := app.Command("add", "Add a new entry")
	var addOpts addOptions
	addCmd.Arg("name", "Entry name (e.g. github.com)").Required().StringVar(&addOpts.name)
	addCmd.Flag("salt", "Custom salt (random if omitted)").StringVar(&addOpts.salt)
	addCmd.Flag("length", "Password length override").Short('l').IntVar(&addOpts.length)
	addCmd.Flag("symbol", "Symbol group override (repeatable, e.g. -s a-z -s A-Z -s 0-9)").Short('s').StringsVar(&addOpts.symbols)
	addCmd.Flag("memo", "Memo for this entry").Short('m').StringVar(&addOpts.memo)
	addCmd.Flag("comment", "Stored __comment field for this entry").StringVar(&addOpts.comment)
	addCmd.Action(func(*kingpin.ParseContext) error {
		path, err := resolvePath()
		if err != nil {
			return err
		}
		return runAdd(path, addOpts, stderr)
	})

	// list
	listCmd := app.Command("list", "List configured entries").Alias("ls")
	listCmd.Action(func(*kingpin.ParseContext) error {
		path, err := resolvePath()
		if err != nil {
			return err
		}
		return runList(path, stdout)
	})

	// edit
	editCmd := app.Command("edit", "Edit an existing entry")
	var editOpts editOptions
	editCmd.Arg("name", "Entry name").Required().StringVar(&editOpts.name)
	editCmd.Flag("salt", "Replace current salt directly without rotating history").StringVar(&editOpts.salt)
	editCmd.Flag("length", "Password length override").Short('l').IntVar(&editOpts.length)
	editCmd.Flag("symbol", "Symbol group override (repeatable)").Short('s').StringsVar(&editOpts.symbols)
	editCmd.Flag("reset-rule", "Clear entry-specific rule overrides").BoolVar(&editOpts.resetRule)
	editCmd.Flag("memo", "Update memo").Short('m').IsSetByUser(&editOpts.memoSet).StringVar(&editOpts.memo)
	editCmd.Flag("comment", "Update __comment").IsSetByUser(&editOpts.commentSet).StringVar(&editOpts.comment)
	editCmd.Action(func(*kingpin.ParseContext) error {
		path, err := resolvePath()
		if err != nil {
			return err
		}
		return runEdit(path, editOpts, stderr)
	})

	// remove
	removeCmd := app.Command("remove", "Remove an entry").Alias("rm")
	var removeName string
	removeCmd.Arg("name", "Entry name").Required().StringVar(&removeName)
	removeCmd.Action(func(*kingpin.ParseContext) error {
		path, err := resolvePath()
		if err != nil {
			return err
		}
		return runRemove(path, removeName, stderr)
	})

	// rotate
	rotateCmd := app.Command("rotate", "Rotate an entry's salt and output old/new passwords")
	var (
		rotateName string
		rotateSalt string
		rotateMute bool
	)
	rotateCmd.Arg("name", "Entry name").Required().StringVar(&rotateName)
	rotateCmd.Flag("salt", "Custom new salt (random if omitted)").StringVar(&rotateSalt)
	rotateCmd.Flag("mute", "Do not prompt for master key or print passwords").BoolVar(&rotateMute)
	rotateCmd.Action(func(*kingpin.ParseContext) error {
		path, err := resolvePath()
		if err != nil {
			return err
		}
		return runRotate(ctx, path, rotateName, rotateSalt, rotateMute, stdin, stdout, stderr)
	})

	_, err := app.Parse(args)
	return err
}

func runGet(ctx context.Context, path, target string, prev int, stdin io.Reader, stdout io.Writer) error {
	var (
		cfg       *config.Config
		masterKey string
		err       error
	)

	if target == "" {
		cfg, err = config.LoadOrDefault(path)
		if err != nil {
			return err
		}
		names := cfg.SortedNames()
		items := make([]tui.Item, 0, len(names))
		for _, name := range names {
			items = append(items, tui.Item{
				Name: name,
				Memo: cfg.Entries[name].Memo,
			})
		}
		res, err := tui.SelectAndPromptMasterKey(ctx, items)
		if err != nil {
			return err
		}
		target = res.Target
		masterKey = res.MasterKey

		if res.NewEntry != nil {
			salt, err := config.GenerateSalt()
			if err != nil {
				return err
			}
			cfg.Entries[res.NewEntry.Name] = &config.Entry{
				Salt:      salt,
				Memo:      res.NewEntry.Memo,
				RotatedAt: time.Now().Format(time.RFC3339),
			}
			if err := config.Save(path, cfg); err != nil {
				return err
			}
		}
	} else {
		cfg, err = config.Load(path)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return errors.Errorf("config file not found at %s; add an entry with 'pwm add <name>'", path)
			}
			return err
		}
		entry, ok := cfg.Entries[target]
		if !ok {
			return errors.Errorf("entry %q not found", target)
		}
		masterKey, err = readMasterKey(ctx, target, entry.Memo, stdin)
		if err != nil {
			return err
		}
	}

	entry, ok := cfg.Entries[target]
	if !ok {
		return errors.Errorf("entry %q not found", target)
	}

	salt, err := entry.SaltAt(prev)
	if err != nil {
		return err
	}

	rule := cfg.EffectiveRule(entry)
	password, err := pwgen.Generate(masterKey, salt, rule)
	if err != nil {
		return err
	}

	writePassword(stdout, password)
	return nil
}

type addOptions struct {
	name    string
	salt    string
	length  int
	symbols []string
	memo    string
	comment string
}

func runAdd(path string, opts addOptions, stderr io.Writer) error {
	cfg, err := config.LoadOrDefault(path)
	if err != nil {
		return err
	}
	if _, exists := cfg.Entries[opts.name]; exists {
		return errors.Errorf("entry %q already exists", opts.name)
	}

	salt := opts.salt
	if salt == "" {
		salt, err = config.GenerateSalt()
		if err != nil {
			return err
		}
	}

	entry := &config.Entry{
		Comment:   opts.comment,
		Salt:      salt,
		Memo:      opts.memo,
		RotatedAt: time.Now().Format(time.RFC3339),
		Rule: pwgen.Rule{
			Length:  opts.length,
			Symbols: opts.symbols,
		},
	}

	if _, err := pwgen.Generate("validation-check", entry.Salt, cfg.EffectiveRule(entry)); err != nil {
		return errors.Wrap(err, "invalid rule")
	}

	cfg.Entries[opts.name] = entry
	if err := config.Save(path, cfg); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(stderr, "added %q (%s)\n", opts.name, path)
	return nil
}

func runList(path string, stdout io.Writer) error {
	cfg, err := config.Load(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return errors.Errorf("config file not found at %s", path)
		}
		return err
	}

	writer := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(writer, "NAME\tROTATED_AT\tHISTORY\tMEMO")
	for _, name := range cfg.SortedNames() {
		entry := cfg.Entries[name]
		_, _ = fmt.Fprintf(writer, "%s\t%s\t%d\t%s\n", name, entry.RotatedAt, len(entry.History), entry.Memo)
	}
	return writer.Flush()
}

type editOptions struct {
	name       string
	salt       string
	length     int
	symbols    []string
	resetRule  bool
	memo       string
	memoSet    bool
	comment    string
	commentSet bool
}

func runEdit(path string, opts editOptions, stderr io.Writer) error {
	cfg, err := config.Load(path)
	if err != nil {
		return err
	}
	entry, ok := cfg.Entries[opts.name]
	if !ok {
		return errors.Errorf("entry %q not found", opts.name)
	}

	if opts.salt != "" {
		entry.Salt = opts.salt
	}
	if opts.resetRule {
		entry.Rule = pwgen.Rule{}
	}
	if opts.length > 0 {
		entry.Rule.Length = opts.length
	}
	if len(opts.symbols) > 0 {
		entry.Rule.Symbols = opts.symbols
	}
	if opts.memoSet {
		entry.Memo = opts.memo
	}
	if opts.commentSet {
		entry.Comment = opts.comment
	}

	if _, err := pwgen.Generate("validation-check", entry.Salt, cfg.EffectiveRule(entry)); err != nil {
		return errors.Wrap(err, "invalid rule")
	}

	if err := config.Save(path, cfg); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(stderr, "updated %q\n", opts.name)
	return nil
}

func runRemove(path, name string, stderr io.Writer) error {
	cfg, err := config.Load(path)
	if err != nil {
		return err
	}
	if _, ok := cfg.Entries[name]; !ok {
		return errors.Errorf("entry %q not found", name)
	}
	delete(cfg.Entries, name)
	if err := config.Save(path, cfg); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(stderr, "removed %q\n", name)
	return nil
}

func runRotate(ctx context.Context, path, name, newSalt string, mute bool, stdin io.Reader, stdout, stderr io.Writer) error {
	cfg, err := config.Load(path)
	if err != nil {
		return err
	}
	entry, ok := cfg.Entries[name]
	if !ok {
		return errors.Errorf("entry %q not found", name)
	}

	var masterKey string
	if !mute {
		masterKey, err = readMasterKey(ctx, name, entry.Memo, stdin)
		if err != nil {
			return err
		}
	}

	if newSalt == "" {
		newSalt, err = config.GenerateSalt()
		if err != nil {
			return err
		}
	}

	oldSalt := entry.Rotate(newSalt, time.Now())
	if err := config.Save(path, cfg); err != nil {
		return err
	}

	if mute {
		_, _ = fmt.Fprintf(stderr, "rotated %q\n", name)
		return nil
	}

	rule := cfg.EffectiveRule(entry)
	if oldSalt != "" {
		oldPassword, err := pwgen.Generate(masterKey, oldSalt, rule)
		if err != nil {
			return err
		}
		_, _ = fmt.Fprintf(stdout, "old: %s\n", oldPassword)
	}
	newPassword, err := pwgen.Generate(masterKey, entry.Salt, rule)
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintf(stdout, "new: %s\n", newPassword)
	return nil
}

func readMasterKey(ctx context.Context, target, memo string, stdin io.Reader) (string, error) {
	if isTerminalReader(stdin) {
		return tui.PromptMasterKey(ctx, target, memo)
	}
	reader := bufio.NewReader(stdin)
	line, err := reader.ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", errors.Wrap(err, "failed to read master key from stdin")
	}
	return strings.TrimRight(line, "\r\n"), nil
}

func isTerminalReader(r io.Reader) bool {
	file, ok := r.(*os.File)
	if !ok {
		return false
	}
	fd := file.Fd()
	return isatty.IsTerminal(fd) || isatty.IsCygwinTerminal(fd)
}

func writePassword(w io.Writer, password string) {
	if file, ok := w.(*os.File); ok {
		fd := file.Fd()
		if isatty.IsTerminal(fd) || isatty.IsCygwinTerminal(fd) {
			_, _ = fmt.Fprintln(w, password)
			return
		}
	}
	_, _ = fmt.Fprint(w, password)
}
