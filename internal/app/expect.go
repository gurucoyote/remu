package app

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/gurucoyote/remu/internal/session"
)

// expectResult is the versioned answer of `remu expect`, for scripts and agents
// that need more than the exit code.
type expectResult struct {
	Version   int       `json:"version"`
	Session   string    `json:"session"`
	Condition string    `json:"condition"`
	Matched   bool      `json:"matched"`
	Rejected  bool      `json:"rejected"`
	Text      string    `json:"text,omitempty"`
	Line      int       `json:"line,omitempty"`
	Column    int       `json:"column,omitempty"`
	At        time.Time `json:"at"`
}

// newExpectCmd is the script mode: one call sends, waits and compares, and the
// exit status is the answer.
func newExpectCmd() *cobra.Command {
	var sendText, waitText, rejectText string
	var timeout time.Duration
	var noEnter, caseSensitive, force, asJSON bool
	var origin string

	cmd := &cobra.Command{
		Use:   "expect <session>",
		Short: "Send input, wait for text, and fail on a forbidden text",
		Long: "One command for a script: optionally send text, then wait until --wait\n" +
			"appears on the screen. --reject fails as soon as that text shows up, and is\n" +
			"checked before --wait, so a failure is never mistaken for success.",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			sessionName, err := resolveSessionArg(args)
			if err != nil {
				return usageError("%v", err)
			}
			if !cmd.Flags().Changed("wait") {
				return usageError("--wait is required")
			}
			if strings.TrimSpace(waitText) == "" {
				return usageError("--wait needs text to look for; an empty pattern always times out")
			}
			paths, err := session.ResolvePaths(sessionName)
			if err != nil {
				return err
			}

			if cmd.Flags().Changed("send") {
				payload := []byte(sendText)
				if !noEnter {
					payload = append(payload, '\r')
				}
				if _, err := session.SendInputFrom(paths, sessionName, payload, force, origin); err != nil {
					return err
				}
			}

			result, err := expectScreen(paths, sessionName, expectQuery{
				want:          waitText,
				reject:        rejectText,
				caseSensitive: caseSensitive,
				timeout:       timeout,
			})
			if err != nil {
				return err
			}

			if asJSON {
				enc := json.NewEncoder(cmd.OutOrStdout())
				enc.SetIndent("", "  ")
				if err := enc.Encode(result); err != nil {
					return err
				}
			} else if !result.Rejected {
				_, err := fmt.Fprintf(cmd.OutOrStdout(), "matched %q at line %d, column %d\n", result.Text, result.Line, result.Column)
				if err != nil {
					return err
				}
			}
			if result.Rejected {
				return &ExitError{Code: 1, Err: fmt.Errorf("rejected: found %q at line %d, column %d", result.Text, result.Line, result.Column)}
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&sendText, "send", "", "send this text before waiting (Enter appended)")
	cmd.Flags().BoolVar(&noEnter, "no-enter", false, "with --send: do not append Enter")
	cmd.Flags().StringVar(&waitText, "wait", "", "wait until this text is on the screen")
	cmd.Flags().StringVar(&rejectText, "reject", "", "fail as soon as this text is on the screen")
	cmd.Flags().DurationVar(&timeout, "timeout", 10*time.Second, "give up after this long (0 waits forever)")
	cmd.Flags().BoolVar(&caseSensitive, "case-sensitive", false, "match the text case exactly")
	cmd.Flags().BoolVar(&force, "force", false, "send even while another client controls the session")
	cmd.Flags().StringVar(&origin, "as", "cli", "name recorded as who typed (cli, agent, ...)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the versioned result")
	return cmd
}

type expectQuery struct {
	want          string
	reject        string
	caseSensitive bool
	timeout       time.Duration
}

// expectScreen polls the rendered screen until the wanted text appears, the
// forbidden text appears, or the timeout passes. The forbidden text wins: a
// script must never read a failure as success.
func expectScreen(paths session.Paths, sessionName string, q expectQuery) (expectResult, error) {
	var deadline time.Time
	if q.timeout > 0 {
		deadline = time.Now().Add(q.timeout)
	}
	lastProbe := time.Time{}
	for {
		// A stopped session never changes again. Without this probe, expect
		// worked through its whole timeout (or forever with --timeout 0) while
		// re-parsing the recording twenty times a second.
		if time.Since(lastProbe) >= 200*time.Millisecond {
			lastProbe = time.Now()
			status, statusErr := session.QueryStatus(paths, sessionName)
			if statusErr != nil || !status.Running {
				return expectResult{}, &session.StoppedError{
					Message: fmt.Sprintf("session %q is stopped; there is no screen left to change", sessionName),
				}
			}
		}
		snapshot, err := loadScreenSnapshot(paths, sessionName)
		if err != nil {
			return expectResult{}, err
		}
		if q.reject != "" {
			if match, ok := findScreenMatch(snapshot, q.reject, q.caseSensitive); ok {
				return expectResult{
					Version:   1,
					Session:   sessionName,
					Condition: "expect",
					Rejected:  true,
					Text:      match.Text,
					Line:      match.Line,
					Column:    match.Column,
					At:        time.Now(),
				}, nil
			}
		}
		if match, ok := findScreenMatch(snapshot, q.want, q.caseSensitive); ok {
			return expectResult{
				Version:   1,
				Session:   sessionName,
				Condition: "expect",
				Matched:   true,
				Text:      match.Text,
				Line:      match.Line,
				Column:    match.Column,
				At:        time.Now(),
			}, nil
		}
		if !deadline.IsZero() && time.Now().After(deadline) {
			if q.reject != "" {
				return expectResult{}, fmt.Errorf("%w: neither %q nor %q appeared", ErrWaitTimeout, q.want, q.reject)
			}
			return expectResult{}, fmt.Errorf("%w: text %q did not appear", ErrWaitTimeout, q.want)
		}
		time.Sleep(50 * time.Millisecond)
	}
}
