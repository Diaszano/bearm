package macosputback_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/Diaszano/bearm/internal/trash/macosputback"
)

func TestJXARunnerPassesAdversarialFilenamesViaArgv(t *testing.T) {
	t.Parallel()

	inputs := []string{
		"/Users/a/quote ' \" $(pwn)\nline.txt",
		"/Users/a/-rf",
		"/Users/a/ação.txt",
	}
	wantTrashed := []string{
		"/Users/a/.Trash/quote ' \" $(pwn)\nline.txt",
		"/Users/a/.Trash/-rf",
		"/Users/a/.Trash/ação.txt",
	}

	var (
		gotName  string
		gotArgs  []string
		gotStdin string
	)
	runner := func(_ context.Context, stdin string, name string, args ...string) ([]byte, []byte, error) {
		gotStdin = stdin
		gotName = name
		gotArgs = append([]string(nil), args...)
		out, err := json.Marshal(wantTrashed)
		return out, nil, err
	}

	got, err := macosputback.MoveViaFinderJXA(context.Background(), runner, inputs)
	if err != nil {
		t.Fatalf("MoveViaFinderJXA() error = %v", err)
	}
	if gotName != "/usr/bin/osascript" {
		t.Fatalf("command name = %q, want /usr/bin/osascript", gotName)
	}
	if len(gotArgs) < 3 || !reflect.DeepEqual(gotArgs[:3], []string{"-l", "JavaScript", "-"}) {
		t.Fatalf("args prefix = %#v, want [-l JavaScript -]", gotArgs)
	}
	if !reflect.DeepEqual(gotArgs[3:], inputs) {
		t.Fatalf("argv paths = %#v, want %#v", gotArgs[3:], inputs)
	}
	for _, p := range inputs {
		if strings.Contains(gotStdin, p) {
			t.Fatalf("JXA script stdin leaked path %q", p)
		}
	}
	if strings.Contains(gotStdin, "$(pwn)") || strings.Contains(gotStdin, "ação.txt") || strings.Contains(gotStdin, "-rf") {
		t.Fatalf("JXA script stdin contains interpolated path fragments: %s", gotStdin)
	}
	if !reflect.DeepEqual(got, wantTrashed) {
		t.Fatalf("trashed paths = %#v, want %#v", got, wantTrashed)
	}
}

func TestJXARunnerClassifiesTCCError1743AndHeadlessErrors(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name            string
		stderr          string
		wantTCC         bool
		wantUnavailable bool
	}{
		{
			name:            "tcc code -1743",
			stderr:          "execution error: Error: Error: Not authorized to send Apple events to Finder. (-1743)",
			wantTCC:         true,
			wantUnavailable: true,
		},
		{
			name:            "tcc message without code",
			stderr:          "Not authorized to send Apple events to Finder.",
			wantTCC:         true,
			wantUnavailable: true,
		},
		{
			name:            "finder not running -600",
			stderr:          "execution error: Finder got an error: Application isn't running. (-600)",
			wantTCC:         false,
			wantUnavailable: true,
		},
		{
			name:            "headless launch -10810",
			stderr:          "execution error: Finder got an error: (-10810)",
			wantTCC:         false,
			wantUnavailable: true,
		},
		{
			name:            "unrelated error",
			stderr:          "execution error: File wasn't found. (-43)",
			wantTCC:         false,
			wantUnavailable: false,
		},
		{
			name:            "stderr no such file or directory is not unavailable",
			stderr:          "execution error: no such file or directory",
			wantTCC:         false,
			wantUnavailable: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			runner := func(context.Context, string, string, ...string) ([]byte, []byte, error) {
				return nil, []byte(tc.stderr), errors.New("exit status 1")
			}
			_, err := macosputback.MoveViaFinderJXA(context.Background(), runner, []string{"/Users/a/file.txt"})
			if err == nil {
				t.Fatal("MoveViaFinderJXA() error = nil, want non-nil")
			}
			if got := macosputback.IsTCCAutomationDenied(err); got != tc.wantTCC {
				t.Fatalf("IsTCCAutomationDenied(%v) = %v, want %v", err, got, tc.wantTCC)
			}
			if got := macosputback.IsFinderUnavailable(err); got != tc.wantUnavailable {
				t.Fatalf("IsFinderUnavailable(%v) = %v, want %v", err, got, tc.wantUnavailable)
			}
		})
	}
}

func TestJXARunnerRejectsCountMismatchOrRelativeReturnedPaths(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name   string
		stdout string
	}{
		{
			name:   "fewer paths than inputs",
			stdout: `["/Users/a/.Trash/one.txt"]`,
		},
		{
			name:   "relative returned path",
			stdout: `["/Users/a/.Trash/one.txt",".Trash/two.txt"]`,
		},
		{
			name:   "invalid json",
			stdout: `not-json`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			runner := func(context.Context, string, string, ...string) ([]byte, []byte, error) {
				return []byte(tc.stdout), nil, nil
			}
			_, err := macosputback.MoveViaFinderJXA(context.Background(), runner, []string{"/Users/a/one.txt", "/Users/a/two.txt"})
			if err == nil {
				t.Fatalf("MoveViaFinderJXA() error = nil for %s, want non-nil", tc.name)
			}
		})
	}
}
