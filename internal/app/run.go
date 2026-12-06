package app

import (
	"fmt"
	"io"
	"os"
)

// Command runs one remu command line and returns its exit code. It never ends
// the process: a harness that embeds remu (lait and others) calls this instead
// of starting the binary, so the agent never needs a shell and the harness keeps
// its own lifetime and error handling.
//
// The streams are the ones the caller passes; a nil stdout or stderr falls back
// to os.Stdout/os.Stderr, which is what the CLI wants.
func Command(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	root := NewRootCmd()
	root.SetArgs(args)
	if stdin != nil {
		root.SetIn(stdin)
	}
	if stdout != nil {
		root.SetOut(stdout)
	} else {
		root.SetOut(os.Stdout)
	}
	if stderr != nil {
		root.SetErr(stderr)
	} else {
		root.SetErr(os.Stderr)
	}
	if err := root.Execute(); err != nil {
		message := err.Error()
		// Cobra prints its own message only for errors it raises after parsing;
		// remu keeps SilenceErrors on and prints once, here.
		if message != "" {
			fmt.Fprintf(root.ErrOrStderr(), "remu: %s\n", message)
		}
		return ExitCode(err)
	}
	return 0
}
