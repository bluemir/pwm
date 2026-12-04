package main

import (
	"fmt"
	"os"

	"github.com/cockroachdb/errors"

	"github.com/bluemir/pwm/cmd"
	"github.com/bluemir/pwm/internal/tui"
)

func main() {
	if err := cmd.Run(); err != nil {
		if !errors.Is(err, tui.ErrCanceled) {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
		}
		os.Exit(1)
	}
}
