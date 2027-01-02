package removal

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/Diaszano/bearm/internal/domain"
	"github.com/Diaszano/bearm/internal/pathutil"
	"github.com/Diaszano/bearm/internal/safety"
)

// Journal appends durable trash records.
type Journal interface {
	Append(context.Context, []domain.TrashRecord) error
}

// Executor moves planned targets and records completed operations.
type Executor struct {
	backend  domain.TrashBackend
	journal  Journal
	policy   *safety.Policy
	prompter *Prompter
	verbose  io.Writer
}

// NewExecutor creates a removal executor.
func NewExecutor(
	backend domain.TrashBackend,
	journal Journal,
	policy *safety.Policy,
	prompter *Prompter,
	verbose io.Writer,
) *Executor {
	if verbose == nil {
		verbose = io.Discard
	}
	return &Executor{
		backend: backend, journal: journal, policy: policy, prompter: prompter, verbose: verbose,
	}
}

// Execute performs one immutable removal plan.
func (e *Executor) Execute(ctx context.Context, plan domain.RemovalPlan) domain.RemovalResult {
	result := domain.RemovalResult{OperationID: plan.ID}
	if err := ctx.Err(); err != nil {
		result.Items = append(result.Items, domain.ItemResult{Status: domain.ItemFailed, Err: err})
		return result
	}

	if NeedsOncePrompt(plan) {
		accepted, err := e.prompter.ConfirmOnce(plan)
		if err != nil {
			result.Items = append(result.Items, domain.ItemResult{Status: domain.ItemFailed, Err: err})
			return result
		}
		if !accepted {
			result.InteractiveOnceDeclined = true
			for _, target := range plan.Targets {
				result.Items = append(result.Items, domain.ItemResult{
					Path: target.InputPath, Status: domain.ItemDeclined,
				})
			}
			return result
		}
	}

	retainedAncestors := make(map[string]struct{})
	retainAncestors := func(absPath string) {
		current := filepath.Dir(absPath)
		for {
			if current == "" {
				break
			}
			if _, exists := retainedAncestors[current]; exists {
				break
			}
			retainedAncestors[current] = struct{}{}
			parent := filepath.Dir(current)
			if parent == current {
				break
			}
			current = parent
		}
	}
	resolvedByDevice := make(map[uint64]domain.Destination)

	records := make([]domain.TrashRecord, 0, len(plan.Targets))
	for _, target := range plan.Targets {
		if err := ctx.Err(); err != nil {
			result.Items = append(result.Items, domain.ItemResult{
				Path: target.InputPath, HasPath: true, Status: domain.ItemFailed, Err: err,
			})
			break
		}
		if target.Kind == domain.TargetDir {
			if _, keep := retainedAncestors[target.AbsolutePath]; keep {
				continue
			}
		}
		if err := e.policy.Check(target.AbsolutePath); err != nil {
			retainAncestors(target.AbsolutePath)
			result.Items = append(result.Items, domain.ItemResult{
				Path: target.InputPath, HasPath: true, Status: domain.ItemFailed, Err: err,
			})
			continue
		}

		if plan.Request.Options.Interactive == domain.InteractiveAlways {
			accepted, err := e.prompter.ConfirmTarget(target.InputPath)
			if err != nil {
				retainAncestors(target.AbsolutePath)
				result.Items = append(result.Items, domain.ItemResult{
					Path: target.InputPath, HasPath: true, Status: domain.ItemFailed, Err: err,
				})
				continue
			}
			if !accepted {
				retainAncestors(target.AbsolutePath)
				result.Items = append(result.Items, domain.ItemResult{
					Path: target.InputPath, HasPath: true, Status: domain.ItemDeclined,
				})
				continue
			}
		}

		destination, cached := resolvedByDevice[target.DeviceID]
		if !cached || target.DeviceID == 0 {
			var err error
			destination, err = e.backend.Resolve(ctx, target)
			if err != nil {
				retainAncestors(target.AbsolutePath)
				result.Items = append(result.Items, domain.ItemResult{
					Path: target.InputPath, HasPath: true, Status: domain.ItemFailed, Err: err,
				})
				continue
			}
			if target.DeviceID != 0 {
				resolvedByDevice[target.DeviceID] = destination
			}
		}
		if pathutil.IsEqualOrDescendant(target.AbsolutePath, destination.Root) {
			retainAncestors(target.AbsolutePath)
			result.Items = append(result.Items, domain.ItemResult{
				Path:    target.InputPath,
				HasPath: true,
				Status:  domain.ItemFailed,
				Err:     errors.New("target is inside Bearm-managed trash"),
			})
			continue
		}
		record, err := e.backend.Move(ctx, target, destination, plan.ID)
		if err != nil {
			if os.IsNotExist(err) && plan.Request.Options.Force {
				continue
			}
			retainAncestors(target.AbsolutePath)
			result.Items = append(result.Items, domain.ItemResult{
				Path: target.InputPath, HasPath: true, Status: domain.ItemFailed, Err: err,
			})
			continue
		}

		records = append(records, record)
		recordCopy := record
		result.Items = append(result.Items, domain.ItemResult{
			Path: target.InputPath, HasPath: true, Status: domain.ItemTrashed, Record: &recordCopy,
		})
		if plan.Request.Options.Verbose {
			writeVerbose(e.verbose, plan.Request.Profile, target)
		}
	}

	if len(records) > 0 {
		if err := e.journal.Append(context.WithoutCancel(ctx), records); err != nil {
			result.Items = append(result.Items, domain.ItemResult{
				Status: domain.ItemFailed,
				Err:    fmt.Errorf("append operation journal: %w", err),
			})
		}
	}

	return result
}

func writeVerbose(w io.Writer, profile domain.CompatibilityProfile, target domain.PlannedTarget) {
	entries := target.VerboseEntries
	if len(entries) == 0 {
		entries = []domain.VerboseEntry{{
			Path:  target.InputPath,
			IsDir: target.Kind == domain.TargetDir,
		}}
	}
	for _, entry := range entries {
		if profile == domain.ProfileGNU {
			if entry.IsDir {
				_, _ = fmt.Fprintf(w, "removed directory '%s'\n", entry.Path)
			} else {
				_, _ = fmt.Fprintf(w, "removed '%s'\n", entry.Path)
			}
			continue
		}
		_, _ = fmt.Fprintln(w, entry.Path)
	}
}
