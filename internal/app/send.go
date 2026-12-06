package app

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/gurucoyote/remu/internal/session"
)

var sendKeys = map[string]string{
	"enter":  "\r",
	"tab":    "\t",
	"esc":    "\x1b",
	"ctrl-c": "\x03",
}

func newSendCmd() *cobra.Command {
	var (
		text    string
		raw     string
		key     string
		force   bool
		noEnter bool
		origin  string
	)

	cmd := &cobra.Command{
		Use:   "send <session>",
		Short: "Write input into a session without attaching",
		Long: "Write bytes into a running session without a terminal.\n\n" +
			"--text writes the text followed by Enter, --raw writes exactly the\n" +
			"given bytes, --key writes one key. send never takes control: if an\n" +
			"attached client owns input, send refuses and names it unless --force\n" +
			"is set.",
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) > 1 {
				return usageError("expected at most one session name, got %d arguments", len(args))
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			textSet := cmd.Flags().Changed("text")
			rawSet := cmd.Flags().Changed("raw")
			keySet := cmd.Flags().Changed("key")
			if boolCount(textSet, rawSet, keySet) != 1 {
				return usageError("exactly one of --text, --raw, --key is required")
			}

			payload, err := buildSendPayload(text, textSet, raw, rawSet, key, keySet, noEnter)
			if err != nil {
				return err
			}

			sessionName, err := resolveSessionArg(args)
			if err != nil {
				return usageError("%v", err)
			}
			paths, err := session.ResolvePaths(sessionName)
			if err != nil {
				return err
			}
			written, err := session.SendInputFrom(paths, sessionName, payload, force, origin)
			if err != nil {
				return err
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "sent %d bytes to session %q\n", written, sessionName)
			return err
		},
	}

	cmd.Flags().StringVar(&text, "text", "", "write this text followed by Enter")
	cmd.Flags().StringVar(&raw, "raw", "", "write exactly these bytes, no Enter appended")
	cmd.Flags().StringVar(&key, "key", "", "write one key: enter, tab, esc, ctrl-c")
	cmd.Flags().BoolVar(&force, "force", false, "write even while an attached client controls the session")
	cmd.Flags().BoolVar(&noEnter, "no-enter", false, "with --text: do not append Enter")
	cmd.Flags().StringVar(&origin, "as", "cli", "name recorded as who typed (cli, agent, ...)")
	return cmd
}

func boolCount(values ...bool) int {
	count := 0
	for _, value := range values {
		if value {
			count++
		}
	}
	return count
}

func buildSendPayload(text string, textSet bool, raw string, rawSet bool, key string, keySet bool, noEnter bool) ([]byte, error) {
	switch {
	case textSet:
		if noEnter {
			return []byte(text), nil
		}
		return []byte(text + "\r"), nil
	case rawSet:
		if raw == "" {
			return nil, usageError("--raw needs a value")
		}
		return []byte(raw), nil
	case keySet:
		seq, ok := sendKeys[key]
		if !ok {
			return nil, usageError("unknown key %q, want enter, tab, esc or ctrl-c", key)
		}
		return []byte(seq), nil
	default:
		return nil, errors.New("no input given")
	}
}
