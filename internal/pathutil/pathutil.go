// Package pathutil provides shared path comparison utilities.
package pathutil

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// IsEqualOrDescendant reports whether path equals root or is a descendant of root.
// Both path and root are cleaned before comparison.
func IsEqualOrDescendant(path, root string) bool {
	cleanPath := filepath.Clean(path)
	cleanRoot := filepath.Clean(root)
	if cleanPath == cleanRoot {
		return true
	}
	prefix := cleanRoot
	if !strings.HasSuffix(prefix, string(filepath.Separator)) {
		prefix += string(filepath.Separator)
	}
	return strings.HasPrefix(cleanPath, prefix)
}

// EvalExistingAncestor resolves symlinks for the deepest existing ancestor of path
// and appends any remaining non-existent path components.
func EvalExistingAncestor(path string) (string, error) {
	curr := filepath.Clean(path)
	if !filepath.IsAbs(curr) {
		return "", fmt.Errorf("path must be absolute: %q", path)
	}
	var suffix []string
	for {
		resolved, err := filepath.EvalSymlinks(curr)
		if err == nil {
			for i := len(suffix) - 1; i >= 0; i-- {
				resolved = filepath.Join(resolved, suffix[i])
			}
			return resolved, nil
		}
		if !os.IsNotExist(err) {
			return "", err
		}
		parent := filepath.Dir(curr)
		if parent == curr {
			return "", err
		}
		suffix = append(suffix, filepath.Base(curr))
		curr = parent
	}
}

// CanonicalizeKeepFinalSymlink resolves symlinks in all parent components of path
// while keeping the final path component unchanged.
func CanonicalizeKeepFinalSymlink(path string) (string, error) {
	clean := filepath.Clean(path)
	if !filepath.IsAbs(clean) {
		return "", fmt.Errorf("path must be absolute: %q", path)
	}
	if clean == string(filepath.Separator) {
		return clean, nil
	}
	parent, err := EvalExistingAncestor(filepath.Dir(clean))
	if err != nil {
		return "", err
	}
	return filepath.Join(parent, filepath.Base(clean)), nil
}
