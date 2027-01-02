package planner

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/Diaszano/bearm/internal/domain"
	"github.com/Diaszano/bearm/internal/pathutil"
	"github.com/Diaszano/bearm/internal/platform"
	"github.com/Diaszano/bearm/internal/safety"
)

// ExpandTarget expands a traversal-required directory into child-first targets.
func ExpandTarget(
	root domain.PlannedTarget,
	options domain.RemoveOptions,
	policy *safety.Policy,
) ([]domain.PlannedTarget, []domain.ItemResult, error) {
	return expandTarget(root, options, policy, platform.StatTarget)
}

func expandTarget(
	root domain.PlannedTarget,
	options domain.RemoveOptions,
	policy *safety.Policy,
	statFn func(string) (os.FileInfo, uint64, error),
) ([]domain.PlannedTarget, []domain.ItemResult, error) {
	type entry struct {
		path     string
		kind     domain.TargetKind
		deviceID uint64
	}

	entries := make([]entry, 0)
	protected := make(map[string]struct{})
	skipped := make([]domain.ItemResult, 0)

	var visit func(string) error
	visit = func(path string) error {
		info, deviceID, err := statFn(path)
		if err != nil {
			return err
		}
		if options.OneFileSystem && root.DeviceID != 0 && deviceID != root.DeviceID {
			protected[path] = struct{}{}
			skipped = append(skipped, domain.ItemResult{
				Path:    relativeInputPath(root, path),
				HasPath: true,
				Status:  domain.ItemFailed,
				Err:     errors.New("skipping mount point on a different filesystem"),
			})
			return nil
		}

		if info.IsDir() && info.Mode()&os.ModeSymlink == 0 {
			children, err := os.ReadDir(path)
			if err != nil {
				return err
			}
			for _, child := range children {
				if err := visit(filepath.Join(path, child.Name())); err != nil {
					return err
				}
			}
		}

		kind := classify(info)
		if err := policy.Check(path); err != nil {
			protected[path] = struct{}{}
			skipped = append(skipped, domain.ItemResult{
				Path:    relativeInputPath(root, path),
				HasPath: true,
				Status:  domain.ItemFailed,
				Err:     err,
			})
		}
		entries = append(entries, entry{path: path, kind: kind, deviceID: deviceID})
		return nil
	}

	if err := visit(root.AbsolutePath); err != nil {
		return nil, nil, err
	}

	blocked := make(map[string]struct{})
	for path := range protected {
		current := path
		for pathutil.IsEqualOrDescendant(current, root.AbsolutePath) {
			blocked[current] = struct{}{}
			if current == root.AbsolutePath {
				break
			}
			current = filepath.Dir(current)
		}
	}

	if options.Interactive != domain.InteractiveAlways && len(blocked) == 0 {
		collapsed := root
		collapsed.RequiresWalk = false
		if options.Verbose {
			verboseEntries := make([]domain.VerboseEntry, 0, len(entries))
			for _, current := range entries {
				verboseEntries = append(verboseEntries, domain.VerboseEntry{
					Path:  relativeInputPath(root, current.path),
					IsDir: current.kind == domain.TargetDir,
				})
			}
			collapsed.VerboseEntries = verboseEntries
		}
		return []domain.PlannedTarget{collapsed}, skipped, nil
	}

	targets := make([]domain.PlannedTarget, 0, len(entries))
	for _, current := range entries {
		if _, isBlocked := blocked[current.path]; isBlocked {
			continue
		}
		targets = append(targets, domain.PlannedTarget{
			InputPath:    relativeInputPath(root, current.path),
			AbsolutePath: current.path,
			Kind:         current.kind,
			DeviceID:     current.deviceID,
			RequiresWalk: false,
		})
	}
	return targets, skipped, nil
}

func relativeInputPath(root domain.PlannedTarget, path string) string {
	if root.InputPath == "" {
		return path
	}
	rel, err := filepath.Rel(root.AbsolutePath, path)
	if err != nil {
		return path
	}
	if rel == "." {
		return root.InputPath
	}
	return filepath.Join(root.InputPath, rel)
}
