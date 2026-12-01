// Package cli builds the ax command tree and runs it.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/davidpdrsn/ax/internal/commands/calendar"
	"github.com/davidpdrsn/ax/internal/commands/site"
	"github.com/davidpdrsn/ax/internal/commands/weather"
	"github.com/spf13/cobra"
)

// version is set at build time with -ldflags "-X .../internal/cli.version=...".
var version = "dev"

// Exit codes. Agents rely on these, so keep them stable.
const (
	exitOK     = 0
	exitFailed = 1
	exitUsage  = 2
)

// Main runs ax with args and returns the process exit code.
func Main(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	root := newRoot()
	root.SetArgs(args)
	root.SetOut(stdout)
	root.SetErr(stderr)

	err := root.ExecuteContext(ctx)
	if err == nil {
		return exitOK
	}
	// If stderr is broken there is nowhere left to report that, so the write
	// errors are ignored.
	_, _ = fmt.Fprintf(stderr, "ax: %v\n", err)
	var usage usageError
	if errors.As(err, &usage) {
		_, _ = fmt.Fprintln(stderr, "Run 'ax --help' for usage.")
		return exitUsage
	}
	return exitFailed
}

func newRoot() *cobra.Command {
	root := &cobra.Command{
		Use:           "ax",
		Short:         "One CLI for misc automations",
		SilenceUsage:  true,
		SilenceErrors: true,
		// Without Args, cobra prints help and exits 0 for an unknown command.
		Args: cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				return usageError{fmt.Errorf("unknown command %q", args[0])}
			}
			return cmd.Help()
		},
	}
	root.PersistentFlags().Bool("json", false, "print the result as one JSON value on stdout")
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		return usageError{err}
	})

	// Every command is listed here. Add new ones in alphabetical order.
	root.AddCommand(
		calendar.New(),
		site.New(),
		newSkillCommand(),
		newVersionCommand(),
		weather.New(),
	)

	markArgErrorsAsUsage(root)
	return root
}

// usageError means the command line was wrong, as opposed to the command
// failing. Main exits with exitUsage for it.
type usageError struct{ err error }

func (e usageError) Error() string { return e.err.Error() }
func (e usageError) Unwrap() error { return e.err }

// markArgErrorsAsUsage wraps the positional argument validators of cmd and
// its subcommands, so that commands can use cobra.ExactArgs and friends and
// still exit with exitUsage. A command can also check its flags in Args.
//
// Cobra checks required flags after Args and returns a plain error, so the
// wrapper checks them first to report a missing flag as a usage error too.
func markArgErrorsAsUsage(cmd *cobra.Command) {
	if validate := cmd.Args; validate != nil {
		cmd.Args = func(cmd *cobra.Command, args []string) error {
			if err := cmd.ValidateRequiredFlags(); err != nil {
				return usageError{err}
			}
			if err := cmd.ValidateFlagGroups(); err != nil {
				return usageError{err}
			}
			if err := validate(cmd, args); err != nil {
				return usageError{err}
			}
			return nil
		}
	}
	for _, sub := range cmd.Commands() {
		markArgErrorsAsUsage(sub)
	}
}
