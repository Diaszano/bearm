package removal_test

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Diaszano/bearm/internal/domain"
	"github.com/Diaszano/bearm/internal/removal"
	"github.com/Diaszano/bearm/internal/safety"
	"github.com/Diaszano/bearm/internal/testutil"
)

func TestExecuteMovesIndependentTargetsAndAppendsJournal(t *testing.T) {
	t.Parallel()

	policy, _ := safety.NewPolicy(safety.Config{})
	backend := &testutil.Backend{}
	journal := &testutil.Journal{}
	var output bytes.Buffer
	executor := removal.NewExecutor(
		backend,
		journal,
		policy,
		removal.NewPrompter(strings.NewReader(""), &output, nil),
		&output,
	)

	plan := domain.RemovalPlan{
		ID: "operation-1",
		Request: domain.RemoveRequest{
			Profile: domain.ProfileGNU,
			Options: domain.RemoveOptions{
				Interactive: domain.InteractiveNever,
			},
		},
		Targets: []domain.PlannedTarget{
			{InputPath: "a", AbsolutePath: "/work/a", Kind: domain.TargetFile},
			{InputPath: "b", AbsolutePath: "/work/b", Kind: domain.TargetFile},
		},
	}

	result := executor.Execute(context.Background(), plan)
	if result.HasFailures() {
		t.Fatalf("result = %#v", result)
	}
	if len(backend.Moved) != 2 || len(journal.Records) != 2 {
		t.Fatalf("moved = %#v, journal = %#v", backend.Moved, journal.Records)
	}
}

func TestExecuteContinuesAfterIndependentFailure(t *testing.T) {
	t.Parallel()

	policy, _ := safety.NewPolicy(safety.Config{})
	backend := &testutil.Backend{FailForPath: "/work/a"}
	journal := &testutil.Journal{}
	var output bytes.Buffer
	executor := removal.NewExecutor(
		backend,
		journal,
		policy,
		removal.NewPrompter(strings.NewReader(""), &output, nil),
		&output,
	)

	plan := domain.RemovalPlan{
		ID:      "operation-1",
		Request: domain.RemoveRequest{Profile: domain.ProfileGNU},
		Targets: []domain.PlannedTarget{
			{InputPath: "a", AbsolutePath: "/work/a", Kind: domain.TargetFile},
			{InputPath: "b", AbsolutePath: "/work/b", Kind: domain.TargetFile},
		},
	}

	result := executor.Execute(context.Background(), plan)
	if !result.HasFailures() {
		t.Fatal("HasFailures() = false, want true")
	}
	if len(backend.Moved) != 1 || backend.Moved[0] != "/work/b" {
		t.Fatalf("Moved = %#v", backend.Moved)
	}
}

func TestExecuteDeclinesOncePromptWithoutMoves(t *testing.T) {
	t.Parallel()

	policy, _ := safety.NewPolicy(safety.Config{})
	backend := &testutil.Backend{}
	journal := &testutil.Journal{}
	var output bytes.Buffer
	executor := removal.NewExecutor(
		backend,
		journal,
		policy,
		removal.NewPrompter(strings.NewReader("no\n"), &output, nil),
		&output,
	)

	plan := domain.RemovalPlan{
		ID: "operation-1",
		Request: domain.RemoveRequest{
			Profile: domain.ProfileGNU,
			Options: domain.RemoveOptions{
				Interactive: domain.InteractiveOnce,
				Recursive:   true,
			},
		},
		Targets: []domain.PlannedTarget{
			{InputPath: "dir", AbsolutePath: "/work/dir", Kind: domain.TargetDir},
		},
		ValidatedOperands: []domain.ValidatedOperand{{InputPath: "dir", Kind: domain.TargetDir}},
	}

	result := executor.Execute(context.Background(), plan)
	if result.HasFailures() {
		t.Fatalf("result = %#v", result)
	}
	if len(backend.Moved) != 0 {
		t.Fatalf("Moved = %#v", backend.Moved)
	}
}

func TestExecuteReportsJournalFailure(t *testing.T) {
	t.Parallel()

	policy, _ := safety.NewPolicy(safety.Config{})
	backend := &testutil.Backend{}
	journal := &testutil.Journal{Err: errors.New("journal failed")}
	var output bytes.Buffer
	executor := removal.NewExecutor(
		backend,
		journal,
		policy,
		removal.NewPrompter(strings.NewReader(""), &output, nil),
		&output,
	)

	plan := domain.RemovalPlan{
		ID:      "operation-1",
		Request: domain.RemoveRequest{Profile: domain.ProfileGNU},
		Targets: []domain.PlannedTarget{
			{InputPath: "a", AbsolutePath: "/work/a", Kind: domain.TargetFile},
		},
	}

	result := executor.Execute(context.Background(), plan)
	if !result.HasFailures() {
		t.Fatal("HasFailures() = false, want true")
	}
}

func TestExecuteAcceptsNilVerboseWriter(t *testing.T) {
	t.Parallel()

	policy, _ := safety.NewPolicy(safety.Config{})
	backend := &testutil.Backend{}
	journal := &testutil.Journal{}
	var output bytes.Buffer
	executor := removal.NewExecutor(
		backend,
		journal,
		policy,
		removal.NewPrompter(strings.NewReader(""), &output, nil),
		nil, // nil verbose writer!
	)

	plan := domain.RemovalPlan{
		ID: "operation-1",
		Request: domain.RemoveRequest{
			Profile: domain.ProfileGNU,
			Options: domain.RemoveOptions{
				Verbose: true,
			},
		},
		Targets: []domain.PlannedTarget{
			{InputPath: "a", AbsolutePath: "/work/a", Kind: domain.TargetFile},
		},
	}

	result := executor.Execute(context.Background(), plan)
	if result.HasFailures() {
		t.Fatalf("result = %#v", result)
	}
}

func TestExecuteInteractiveAlways(t *testing.T) {
	t.Parallel()

	policy, _ := safety.NewPolicy(safety.Config{})
	backend := &testutil.Backend{}
	journal := &testutil.Journal{}
	var output bytes.Buffer
	// Provide "y\nn\n" - first is accepted, second is declined.
	executor := removal.NewExecutor(
		backend,
		journal,
		policy,
		removal.NewPrompter(strings.NewReader("y\nn\n"), &output, nil),
		&output,
	)

	plan := domain.RemovalPlan{
		ID: "operation-1",
		Request: domain.RemoveRequest{
			Profile: domain.ProfileGNU,
			Options: domain.RemoveOptions{
				Interactive: domain.InteractiveAlways,
			},
		},
		Targets: []domain.PlannedTarget{
			{InputPath: "a", AbsolutePath: "/work/a", Kind: domain.TargetFile},
			{InputPath: "b", AbsolutePath: "/work/b", Kind: domain.TargetFile},
		},
	}

	result := executor.Execute(context.Background(), plan)
	if result.HasFailures() {
		t.Fatalf("result = %#v", result)
	}

	if len(result.Items) != 2 {
		t.Fatalf("len(Items) = %d", len(result.Items))
	}
	if result.Items[0].Status != domain.ItemTrashed {
		t.Errorf("Item 0 status = %v", result.Items[0].Status)
	}
	if result.Items[1].Status != domain.ItemDeclined {
		t.Errorf("Item 1 status = %v", result.Items[1].Status)
	}
	if len(backend.Moved) != 1 || backend.Moved[0] != "/work/a" {
		t.Fatalf("moved = %#v", backend.Moved)
	}
}

func TestExecuteSafetyPolicyRejection(t *testing.T) {
	t.Parallel()

	// Configure safety policy to protect /work/protected
	policy, _ := safety.NewPolicy(safety.Config{
		HardProtectedRoots: []string{"/work/protected"},
	})
	backend := &testutil.Backend{}
	journal := &testutil.Journal{}
	var output bytes.Buffer
	executor := removal.NewExecutor(
		backend,
		journal,
		policy,
		removal.NewPrompter(strings.NewReader(""), &output, nil),
		&output,
	)

	plan := domain.RemovalPlan{
		ID: "operation-1",
		Request: domain.RemoveRequest{
			Profile: domain.ProfileGNU,
		},
		Targets: []domain.PlannedTarget{
			{InputPath: "a", AbsolutePath: "/work/protected", Kind: domain.TargetFile},
		},
	}

	result := executor.Execute(context.Background(), plan)
	if !result.HasFailures() {
		t.Fatal("expected safety failure, got none")
	}
	if result.Items[0].Status != domain.ItemFailed {
		t.Fatalf("status = %v, want failed", result.Items[0].Status)
	}
	if len(backend.Moved) != 0 {
		t.Fatalf("moved = %#v, want 0", backend.Moved)
	}
}

func TestExecuteRejectsTargetInsideResolvedTrashRoot(t *testing.T) {
	t.Parallel()

	policy, _ := safety.NewPolicy(safety.Config{})
	backend := &testutil.Backend{}
	journal := &testutil.Journal{}
	executor := removal.NewExecutor(
		backend,
		journal,
		policy,
		removal.NewPrompter(strings.NewReader(""), &bytes.Buffer{}, nil),
		nil,
	)

	plan := domain.RemovalPlan{
		ID:      "operation-1",
		Request: domain.RemoveRequest{Profile: domain.ProfileGNU},
		Targets: []domain.PlannedTarget{
			{
				InputPath:    "/trash/active-item",
				AbsolutePath: "/trash/active-item",
				Kind:         domain.TargetFile,
			},
		},
	}

	result := executor.Execute(context.Background(), plan)
	if !result.HasFailures() {
		t.Fatal("HasFailures() = false, want true")
	}
	if len(result.Items) != 1 || !strings.Contains(result.Items[0].Err.Error(), "managed trash") {
		t.Fatalf("Items = %#v, want managed trash failure", result.Items)
	}
	if len(backend.Moved) != 0 {
		t.Fatalf("Moved = %#v, want no move", backend.Moved)
	}
	if len(journal.Records) != 0 {
		t.Fatalf("Records = %#v, want no journal append", journal.Records)
	}
}

type cancelAfterMoveBackend struct {
	testutil.Backend
	cancel context.CancelFunc
}

func (b *cancelAfterMoveBackend) Move(ctx context.Context, target domain.PlannedTarget, dest domain.Destination, op string) (domain.TrashRecord, error) {
	rec, err := b.Backend.Move(ctx, target, dest, op)
	if err == nil {
		b.cancel()
	}
	return rec, err
}

type contextCheckingJournal struct {
	records []domain.TrashRecord
	ctxErr  error
}

func (j *contextCheckingJournal) Append(ctx context.Context, records []domain.TrashRecord) error {
	j.ctxErr = ctx.Err()
	if j.ctxErr == nil {
		j.records = append(j.records, records...)
	}
	return j.ctxErr
}
func TestExecutePersistsCompletedItemsAfterCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	backend := &cancelAfterMoveBackend{cancel: cancel}
	j := &contextCheckingJournal{}
	policy, _ := safety.NewPolicy(safety.Config{})
	var out bytes.Buffer
	e := removal.NewExecutor(backend, j, policy, removal.NewPrompter(strings.NewReader(""), &out, nil), nil)
	plan := domain.RemovalPlan{ID: "op", Request: domain.RemoveRequest{Profile: domain.ProfileGNU}, Targets: []domain.PlannedTarget{{InputPath: "a", AbsolutePath: "/work/a", Kind: domain.TargetFile}, {InputPath: "b", AbsolutePath: "/work/b", Kind: domain.TargetFile}}}
	result := e.Execute(ctx, plan)
	if j.ctxErr != nil || len(j.records) != 1 || len(backend.Moved) != 1 || !result.HasFailures() {
		t.Fatalf("journal=%#v moved=%#v result=%#v ctxerr=%v", j.records, backend.Moved, result, j.ctxErr)
	}
}

func TestExecuteInteractiveDecliningChildRetainsAncestorDirectories(t *testing.T) {
	t.Parallel()

	policy, _ := safety.NewPolicy(safety.Config{})
	backend := &testutil.Backend{}
	journal := &testutil.Journal{}
	var promptOut bytes.Buffer
	var verboseOut bytes.Buffer
	executor := removal.NewExecutor(
		backend,
		journal,
		policy,
		removal.NewPrompter(strings.NewReader("n\ny\n"), &promptOut, nil),
		&verboseOut,
	)

	plan := domain.RemovalPlan{
		ID: "op-1",
		Request: domain.RemoveRequest{
			Profile: domain.ProfileGNU,
			Options: domain.RemoveOptions{
				Recursive:   true,
				Interactive: domain.InteractiveAlways,
			},
		},
		Targets: []domain.PlannedTarget{
			{InputPath: "dir/a", AbsolutePath: "/work/dir/a", Kind: domain.TargetFile},
			{InputPath: "dir", AbsolutePath: "/work/dir", Kind: domain.TargetDir},
		},
	}

	result := executor.Execute(context.Background(), plan)
	if result.HasFailures() {
		t.Fatalf("result = %#v, want no failures", result)
	}
	if len(backend.Moved) != 0 {
		t.Fatalf("Moved = %#v, want empty", backend.Moved)
	}
	if len(result.Items) != 1 || result.Items[0].Status != domain.ItemDeclined {
		t.Fatalf("Items = %#v, want single ItemDeclined for dir/a (dir skipped)", result.Items)
	}
	if strings.Count(promptOut.String(), "?") != 1 {
		t.Fatalf("promptOut = %q, want exactly 1 prompt (dir should not be prompted)", promptOut.String())
	}
}

func TestExecuteFailedChildRetainsAncestorDirectories(t *testing.T) {
	t.Parallel()

	policy, _ := safety.NewPolicy(safety.Config{})
	backend := &testutil.Backend{FailForPath: "/work/dir/a"}
	journal := &testutil.Journal{}
	var output bytes.Buffer
	executor := removal.NewExecutor(
		backend,
		journal,
		policy,
		removal.NewPrompter(strings.NewReader(""), &output, nil),
		&output,
	)

	plan := domain.RemovalPlan{
		ID: "op-1",
		Request: domain.RemoveRequest{
			Profile: domain.ProfileGNU,
			Options: domain.RemoveOptions{Recursive: true},
		},
		Targets: []domain.PlannedTarget{
			{InputPath: "dir/a", AbsolutePath: "/work/dir/a", Kind: domain.TargetFile},
			{InputPath: "dir", AbsolutePath: "/work/dir", Kind: domain.TargetDir},
		},
	}

	result := executor.Execute(context.Background(), plan)
	if !result.HasFailures() {
		t.Fatal("HasFailures() = false, want true")
	}
	if len(backend.Moved) != 0 {
		t.Fatalf("Moved = %#v, want empty (ancestor dir must not be moved)", backend.Moved)
	}
}

func TestExecuteFormatsVerbosePerProfile(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		profile domain.CompatibilityProfile
		want    string
	}{
		{
			name:    "gnu",
			profile: domain.ProfileGNU,
			want:    "removed 'a'\nremoved directory 'dir'\n",
		},
		{
			name:    "bsd",
			profile: domain.ProfileBSD,
			want:    "a\ndir\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			policy, _ := safety.NewPolicy(safety.Config{})
			backend := &testutil.Backend{}
			journal := &testutil.Journal{}
			var verboseOut bytes.Buffer
			executor := removal.NewExecutor(
				backend,
				journal,
				policy,
				removal.NewPrompter(strings.NewReader(""), &bytes.Buffer{}, nil),
				&verboseOut,
			)

			plan := domain.RemovalPlan{
				ID: "op-1",
				Request: domain.RemoveRequest{
					Profile: tt.profile,
					Options: domain.RemoveOptions{Recursive: true, Verbose: true},
				},
				Targets: []domain.PlannedTarget{
					{
						InputPath:    "dir",
						AbsolutePath: "/work/dir",
						Kind:         domain.TargetDir,
						VerboseEntries: []domain.VerboseEntry{
							{Path: "a", IsDir: false},
							{Path: "dir", IsDir: true},
						},
					},
				},
			}

			result := executor.Execute(context.Background(), plan)
			if result.HasFailures() {
				t.Fatalf("result = %#v", result)
			}
			if got := verboseOut.String(); got != tt.want {
				t.Fatalf("verbose = %q, want %q", got, tt.want)
			}
		})
	}
}

type resolveCountingBackend struct {
	testutil.Backend
	resolveCalls int
}

func (b *resolveCountingBackend) Resolve(ctx context.Context, target domain.PlannedTarget) (domain.Destination, error) {
	b.resolveCalls++
	return b.Backend.Resolve(ctx, target)
}

func TestExecuteCachesResolvePerDeviceID(t *testing.T) {
	t.Parallel()

	policy, _ := safety.NewPolicy(safety.Config{})
	backend := &resolveCountingBackend{}
	journal := &testutil.Journal{}
	executor := removal.NewExecutor(
		backend,
		journal,
		policy,
		removal.NewPrompter(strings.NewReader(""), &bytes.Buffer{}, nil),
		nil,
	)

	targets := make([]domain.PlannedTarget, 0, 5)
	for i := 0; i < 5; i++ {
		name := string(rune('a' + i))
		targets = append(targets, domain.PlannedTarget{
			InputPath:    name,
			AbsolutePath: "/work/" + name,
			Kind:         domain.TargetFile,
			DeviceID:     42,
		})
	}

	result := executor.Execute(context.Background(), domain.RemovalPlan{
		ID:      "op-1",
		Request: domain.RemoveRequest{Profile: domain.ProfileGNU},
		Targets: targets,
	})
	if result.HasFailures() {
		t.Fatalf("result = %#v", result)
	}
	if backend.resolveCalls != 1 {
		t.Fatalf("resolveCalls = %d, want 1", backend.resolveCalls)
	}
}
