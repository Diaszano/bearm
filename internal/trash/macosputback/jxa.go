// Package macosputback provides safe argv-based macOS Finder JXA trash integration.
package macosputback

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
)

// CommandFunc executes an external command with optional stdin and returns stdout, stderr, and error.
type CommandFunc func(ctx context.Context, stdin string, name string, args ...string) ([]byte, []byte, error)

const osascriptPath = "/usr/bin/osascript"

const finderJXAScript = `function run(argv) {
  ObjC.import('Foundation');
  const finder = Application('Finder');
  const items = [];
  for (let i = 0; i < argv.length; i++) {
    items.push(Path(argv[i]));
  }
  const res = finder.delete(items);
  const list = Array.isArray(res) ? res : [res];
  const out = [];
  for (let i = 0; i < list.length; i++) {
    const urlStr = list[i].url();
    const nsurl = $.NSURL.URLWithString($(urlStr));
    if (!nsurl || nsurl.isNil()) {
      throw new Error('failed to decode Finder trash URL: ' + urlStr);
    }
    out.push(ObjC.unwrap(nsurl.path));
  }
  return JSON.stringify(out);
}
`

// DefaultCommandFunc runs commands via exec.CommandContext without shell interpolation.
func DefaultCommandFunc(ctx context.Context, stdin string, name string, args ...string) ([]byte, []byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdin = strings.NewReader(stdin)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stdout.Bytes(), stderr.Bytes(), err
}

// MoveViaFinderJXA asks macOS Finder to move paths to Trash so Finder records native "Put Back" metadata.
// Paths are passed exclusively as discrete argv elements after `-` to prevent script or shell injection.
func MoveViaFinderJXA(ctx context.Context, run CommandFunc, paths []string) ([]string, error) {
	if len(paths) == 0 {
		return nil, nil
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if run == nil {
		run = DefaultCommandFunc
	}

	args := make([]string, 0, 3+len(paths))
	args = append(args, "-l", "JavaScript", "-")
	args = append(args, paths...)

	stdout, stderr, err := run(ctx, finderJXAScript, osascriptPath, args...)
	if err != nil {
		msg := strings.TrimSpace(string(stderr))
		if msg != "" {
			return nil, fmt.Errorf("finder jxa trash failed: %s: %w", msg, err)
		}
		return nil, fmt.Errorf("finder jxa trash failed: %w", err)
	}

	var out []string
	if err := json.Unmarshal(bytes.TrimSpace(stdout), &out); err != nil {
		return nil, fmt.Errorf("decode finder jxa output: %w", err)
	}
	if len(out) != len(paths) {
		return nil, fmt.Errorf("finder jxa returned %d paths for %d inputs", len(out), len(paths))
	}
	for i, p := range out {
		if !filepath.IsAbs(p) {
			return nil, fmt.Errorf("finder jxa returned non-absolute path at index %d: %q", i, p)
		}
	}
	return out, nil
}

// IsTCCAutomationDenied reports whether err indicates macOS TCC denied Automation permission to Finder (-1743).
func IsTCCAutomationDenied(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "(-1743)") ||
		strings.Contains(msg, "Not authorized to send Apple events to Finder")
}

// IsFinderUnavailable reports whether err indicates Finder cannot be used in the current session.
func IsFinderUnavailable(err error) bool {
	if err == nil {
		return false
	}
	if IsTCCAutomationDenied(err) {
		return true
	}
	if errors.Is(err, exec.ErrNotFound) {
		return true
	}
	msg := err.Error()
	return strings.Contains(msg, "(-600)") ||
		strings.Contains(msg, "(-10810)") ||
		strings.Contains(msg, "Application isn't running") ||
		strings.Contains(msg, "no such file or directory")
}
