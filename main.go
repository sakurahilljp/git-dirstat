package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/sakurahilljp/git-dirstat/cmd"
	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	exitCode := run(ctx, os.Args[1:], os.Stderr)
	stop()
	if exitCode != 0 {
		os.Exit(exitCode)
	}
}

func run(ctx context.Context, args []string, stderr io.Writer) int {
	if ctx == nil {
		ctx = context.Background()
	}
	rootCmd := cmd.NewRootCommand()
	if args != nil {
		rootCmd.SetArgs(args)
	}
	if err := rootCmd.ExecuteContext(ctx); err != nil {
		if ctx.Err() != nil && (errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)) {
			return 130
		}
		fmt.Fprintf(stderr, "Error: %v\n", err)

		var exitErr *model.ExitCodeError
		if errors.As(err, &exitErr) {
			return exitErr.Code
		}

		// Cobra / pflag syntax errors are User Input errors (Exit Code 2)
		errMsg := err.Error()
		if strings.Contains(errMsg, "unknown flag") ||
			strings.Contains(errMsg, "unknown shorthand flag") ||
			strings.Contains(errMsg, "flag needs an argument") ||
			strings.Contains(errMsg, "invalid argument") ||
			strings.Contains(errMsg, "bad flag syntax") {
			return 2
		}

		return 1
	}
	return 0
}
