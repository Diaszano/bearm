// Package safety enforces Bearm hard and configured path protections.
package safety

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/Diaszano/bearm/internal/pathutil"
)

// Config contains immutable safety policy inputs.
type Config struct {
	HardProtectedRoots []string
	AllowedRoots       []string
	Patterns           *PatternMatcher
	InspectDescendants bool
}

// Policy validates lexical and symlink-parent-resolved absolute target paths.
type Policy struct {
	hardProtected          []string
	hardProtectedCanonical []string
	allowed                []string
	allowedCanonical       []string
	patterns               *PatternMatcher
	inspectDescendants     bool
}

// NewPolicy validates and creates a safety policy.
func NewPolicy(config Config) (*Policy, error) {
	policy := &Policy{
		patterns:           config.Patterns,
		inspectDescendants: config.InspectDescendants,
	}
	var err error

	policy.hardProtected, err = normalizeRoots(config.HardProtectedRoots)
	if err != nil {
		return nil, fmt.Errorf("hard protected roots: %w", err)
	}
	policy.hardProtectedCanonical = canonicalizeRoots(policy.hardProtected)

	policy.allowed, err = normalizeRoots(config.AllowedRoots)
	if err != nil {
		return nil, fmt.Errorf("allowed roots: %w", err)
	}
	policy.allowedCanonical = canonicalizeRoots(policy.allowed)

	return policy, nil
}

// CheckRawOperand rejects raw operands whose final path component is "." or "..".
// It must be called before filepath.Abs or filepath.Clean removes trailing dot segments.
func CheckRawOperand(operand string) error {
	trimmed := strings.TrimRight(operand, "/")
	if operand != "" && trimmed == "" {
		return nil
	}
	last := trimmed
	if idx := strings.LastIndex(trimmed, "/"); idx >= 0 {
		last = trimmed[idx+1:]
	}
	if last == "." || last == ".." {
		return errors.New("dot and dot-dot may not be removed")
	}
	return nil
}

// Check verifies that path is not hard protected and is inside configured scope.
func (p *Policy) Check(path string) error {
	cleaned := filepath.Clean(path)
	if !filepath.IsAbs(cleaned) {
		return errors.New("safety checks require an absolute path")
	}

	canonical, err := pathutil.CanonicalizeKeepFinalSymlink(cleaned)
	if err != nil {
		canonical = cleaned
	}

	if cleaned == string(filepath.Separator) || canonical == string(filepath.Separator) {
		return errors.New("system root may not be removed")
	}
	if filepath.Base(path) == "." || filepath.Base(path) == ".." || path == "." || path == ".." {
		return errors.New("dot and dot-dot may not be removed")
	}

	for i, root := range p.hardProtected {
		canonicalRoot := p.hardProtectedCanonical[i]
		if pathutil.IsEqualOrDescendant(cleaned, root) ||
			pathutil.IsEqualOrDescendant(canonical, root) ||
			pathutil.IsEqualOrDescendant(cleaned, canonicalRoot) ||
			pathutil.IsEqualOrDescendant(canonical, canonicalRoot) {
			return fmt.Errorf("path is protected by Bearm: %s", root)
		}
	}

	if p.patterns != nil && (p.patterns.Matches(cleaned) || p.patterns.Matches(canonical)) {
		return errors.New("path is protected by configured pattern")
	}

	if len(p.allowed) == 0 {
		return nil
	}
	for _, root := range p.allowedCanonical {
		if pathutil.IsEqualOrDescendant(canonical, root) {
			return nil
		}
	}

	return errors.New("path is outside allowed roots")
}

// InspectDescendants reports whether recursive planning must inspect protected descendants.
func (p *Policy) InspectDescendants() bool {
	return p.inspectDescendants
}

func normalizeRoots(values []string) ([]string, error) {
	roots := make([]string, 0, len(values))
	for _, value := range values {
		if !filepath.IsAbs(value) {
			return nil, fmt.Errorf("%q is not absolute", value)
		}
		roots = append(roots, filepath.Clean(value))
	}
	return roots, nil
}

func canonicalizeRoots(roots []string) []string {
	canonical := make([]string, len(roots))
	for i, root := range roots {
		resolved, err := pathutil.EvalExistingAncestor(root)
		if err != nil {
			canonical[i] = root
			continue
		}
		canonical[i] = resolved
	}
	return canonical
}
