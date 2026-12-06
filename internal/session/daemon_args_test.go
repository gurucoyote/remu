package session

import "testing"

// The cap is passed even when it is zero: an omitted flag made the daemon fall
// back to its 64 MiB default, so the documented 0 meant "64 MiB".
func TestDaemonArgsAlwaysCarryTheRecordCap(t *testing.T) {
	cases := []struct {
		limit int64
		want  string
	}{
		{0, "0"},
		{1024, "1024"},
		{64 << 20, "67108864"},
	}
	for _, tc := range cases {
		args := daemonArgs(Config{Name: "s", RecordMaxBytes: tc.limit})
		found := ""
		for i, arg := range args {
			if arg == "--record-max" && i+1 < len(args) {
				found = args[i+1]
			}
		}
		if found != tc.want {
			t.Fatalf("limit %d: args %v carry %q, want %q", tc.limit, args, found, tc.want)
		}
	}
}
