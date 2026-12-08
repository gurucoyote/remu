package app

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/gurucoyote/remu/internal/session"
)

// screenMode is what a screen command line asks for after parsing.
type screenMode int

const (
	screenList screenMode = iota + 1
	screenStart
	screenStuff
	screenHardcopy
	screenQuit
)

// screenPlan is a parsed screen command line. screen mixes single-letter flags
// into one word (-dmS), which the flag package cannot do, so the words are read
// by hand.
type screenPlan struct {
	Mode    screenMode
	Session string
	Text    string
	File    string
	Child   []string
	Rows    int
	Cols    int
}

// parseScreenArgs reads the subset of screen's command line that remu supports:
// -ls, -dmS name [command], -S name -X stuff|hardcopy|quit, and -p for a pane
// target that is accepted and ignored. Everything else is a usage error naming
// what does work, because a silently ignored flag is worse.
func parseScreenArgs(args []string) (screenPlan, error) {
	var plan screenPlan
	detached := false
	childMode := false
	var command string
	var commandArgs []string
	var loose []string

	for i := 0; i < len(args); i++ {
		arg := args[i]
		if childMode {
			loose = append(loose, arg)
			continue
		}
		// Everything after -dmS <name> belongs to the child command, flags and
		// all: screen's own options cannot follow the session name there.
		if detached && plan.Session != "" {
			childMode = true
			loose = append(loose, arg)
			continue
		}
		switch {
		case arg == "-ls" || arg == "-list":
			plan.Mode = screenList
		case arg == "-dmS":
			if i+1 >= len(args) {
				return plan, usageError("-dmS needs a session name")
			}
			i++
			plan.Session = args[i]
			detached = true
		case strings.HasPrefix(arg, "-dmS") && len(arg) > len("-dmS"):
			plan.Session = arg[len("-dmS"):]
			detached = true
		case arg == "-d" || arg == "-m":
			detached = true
		case arg == "-S":
			if i+1 >= len(args) {
				return plan, usageError("-S needs a session name")
			}
			i++
			plan.Session = args[i]
		case arg == "-X":
			if i+1 >= len(args) {
				return plan, usageError("-X needs a command: stuff, hardcopy or quit")
			}
			i++
			command = args[i]
			commandArgs = args[i+1:]
			i = len(args)
		case arg == "-p":
			// A pane target. There is one pane, so any number is the same one.
			if i+1 < len(args) {
				i++
			}
		case arg == "-r" || arg == "-x":
			return plan, usageError("attaching is `remu attach <session>`; screen's -r and -x are not supported")
		case arg == "-h" || arg == "--help":
			return plan, errScreenHelp
		case strings.HasPrefix(arg, "-"):
			return plan, usageError("unknown screen flag %q; supported: -ls, -dmS <name> [command], -S <name> -X stuff|hardcopy|quit", arg)
		default:
			return plan, usageError("unexpected argument %q", arg)
		}
	}

	switch {
	case plan.Mode == screenList:
		return plan, nil
	case command != "":
		if plan.Session == "" {
			return plan, usageError("-X needs -S <session>")
		}
		text := strings.Join(commandArgs, " ")
		switch command {
		case "stuff":
			plan.Mode = screenStuff
			plan.Text = text
		case "hardcopy":
			plan.Mode = screenHardcopy
			plan.File = text
		case "quit":
			plan.Mode = screenQuit
		default:
			return plan, usageError("unknown screen -X command %q; supported: stuff, hardcopy, quit", command)
		}
		return plan, nil
	case detached:
		if plan.Session == "" {
			return plan, usageError("-dmS needs a session name")
		}
		plan.Mode = screenStart
		plan.Child = loose
		plan.Rows, plan.Cols = startupSize(0, 0)
		return plan, nil
	case plan.Session != "":
		return plan, usageError("screen -S %s alone would attach; use `remu attach %s`", plan.Session, plan.Session)
	}
	return plan, usageError("nothing to do; supported: -ls, -dmS <name> [command], -S <name> -X stuff|hardcopy|quit")
}

// errScreenHelp carries "print help" out of the parser without an error exit.
var errScreenHelp = fmt.Errorf("screen help requested")

// newScreenCompatCmd is the command behind a binary named `screen`. It is hidden
// because remu's own `screen` verb prints the rendered screen; this one speaks
// screen's command line.
func newScreenCompatCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:                "screen-compat",
		Hidden:             true,
		Short:              "Speak screen's command line",
		DisableFlagParsing: true,
		Args:               cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			plan, err := parseScreenArgs(args)
			if err == errScreenHelp {
				return cmd.Help()
			}
			if err != nil {
				return err
			}
			if err := runScreenPlan(cmd, plan); err != nil {
				return screenExitCode(err)
			}
			return nil
		},
	}
	return cmd
}

func runScreenPlan(cmd *cobra.Command, plan screenPlan) error {
	switch plan.Mode {
	case screenList:
		infos, err := collectSessionInfos()
		if err != nil {
			return err
		}
		shown := 0
		for _, info := range infos {
			if !info.Running {
				continue
			}
			state := "Detached"
			if len(info.Clients) > 0 {
				state = "Attached"
			}
			if _, err := fmt.Fprintf(cmd.OutOrStdout(), "%s\t(%s)\n", info.Session, state); err != nil {
				return err
			}
			shown++
		}
		if shown == 0 {
			return fmt.Errorf("no sockets found")
		}
		return nil

	case screenStart:
		return startDetached(io.Discard, plan.Session, session.Config{
			Command: plan.Child,
			Rows:    plan.Rows,
			Cols:    plan.Cols,
		})

	case screenStuff:
		paths, err := session.ResolvePaths(plan.Session)
		if err != nil {
			return err
		}
		if _, err := session.SendInputFrom(paths, plan.Session, []byte(plan.Text), false, "screen"); err != nil {
			return err
		}
		return nil

	case screenHardcopy:
		paths, err := session.ResolvePaths(plan.Session)
		if err != nil {
			return err
		}
		text, err := screenText(paths, plan.Session)
		if err != nil {
			return err
		}
		if plan.File == "" {
			_, err = io.WriteString(cmd.OutOrStdout(), text)
			return err
		}
		return os.WriteFile(plan.File, []byte(text), 0o644)

	case screenQuit:
		// screen's quit prints nothing on success.
		silent := *cmd
		silent.SetOut(io.Discard)
		return killOneSession(&silent, plan.Session)
	}
	return usageError("nothing to do")
}

// screenText renders the visible screen as plain text, which is what screen's
// hardcopy writes.
func screenText(paths session.Paths, name string) (string, error) {
	snapshot, history, err := loadScreenWithHistory(paths, name, 0)
	if err != nil {
		return "", err
	}
	return renderScreenRange(snapshot, history, 0), nil
}

// screenExitCode keeps screen's habit of 0 or 1: there is no usage code, so a
// bad command line is also 1.
func screenExitCode(err error) error {
	if err == nil {
		return nil
	}
	return &ExitError{Code: 1, Err: err}
}
