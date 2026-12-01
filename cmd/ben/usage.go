package main

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"
	"hop.top/kit/go/console/output"
)

// usageErr wraps err as a USAGE-coded *output.Error (exit 2). Errors that
// already carry a structured envelope (AsCLIError) keep their own code.
func usageErr(err error) error {
	if err == nil {
		return nil
	}
	var ce interface{ AsCLIError() *output.Error }
	if errors.As(err, &ce) {
		return err
	}
	return output.UsageError(err.Error())
}

// unknownSubcommand reports a positional that names no subcommand of a
// non-runnable group (root, suite, registry, ...). Cobra never validates
// Args on non-runnable commands: it prints help and exits 0. Making the
// groups runnable would turn them into leaves for kit's validator, so the
// check runs ahead of Execute instead.
func unknownSubcommand(root *cobra.Command, args []string) error {
	cmd, rest, err := root.Find(args)
	if err != nil || !cmd.HasSubCommands() || cmd.Runnable() {
		return nil
	}
	// Flag errors are reported by Execute; only positionals matter here.
	_ = cmd.ParseFlags(rest)
	if pos := cmd.Flags().Args(); len(pos) > 0 {
		return output.UsageError(fmt.Sprintf(
			"unknown command %q for %q; see `%s --help`",
			pos[0], cmd.CommandPath(), cmd.CommandPath()))
	}
	return nil
}

// installUsageErrors routes every cobra parse-time failure through exit 2:
// flag parse errors (unknown flag, bad value) via SetFlagErrorFunc, and
// positional-arg validation (arity validators, unknown subcommand) by
// wrapping each command's Args. Runtime errors from RunE are untouched.
func installUsageErrors(root *cobra.Command) {
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		return usageErr(err)
	})
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		c.Args = wrapArgs(c)
		for _, sub := range c.Commands() {
			walk(sub)
		}
	}
	walk(root)
}

func wrapArgs(c *cobra.Command) cobra.PositionalArgs {
	orig := c.Args
	if c.HasSubCommands() {
		// Group command: any positional that did not resolve to a
		// subcommand is an unknown command.
		return func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				return usageErr(fmt.Errorf("unknown command %q for %q", args[0], cmd.CommandPath()))
			}
			if orig != nil {
				return usageErr(orig(cmd, args))
			}
			return nil
		}
	}
	if orig == nil {
		// Runnable leaf with no declared validator takes no positionals;
		// cobra would otherwise accept and silently ignore extras.
		if c.Runnable() {
			orig = cobra.NoArgs
		} else {
			return nil
		}
	}
	return func(cmd *cobra.Command, args []string) error {
		return usageErr(orig(cmd, args))
	}
}
