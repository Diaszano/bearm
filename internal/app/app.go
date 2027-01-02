// Package app coordinates Bearm use cases.
package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/Diaszano/bearm/internal/buildinfo"
	"github.com/Diaszano/bearm/internal/cli"
	"github.com/Diaszano/bearm/internal/domain"
	"github.com/Diaszano/bearm/internal/i18n"
	"github.com/Diaszano/bearm/internal/pathutil"
	"github.com/Diaszano/bearm/internal/planner"
	"github.com/Diaszano/bearm/internal/removal"
	"github.com/Diaszano/bearm/internal/restore"
)

// App is the Bearm application shell.
type App struct {
	stdin        io.Reader
	out          io.Writer
	err          io.Writer
	info         buildinfo.Info
	getenv       func(string) string
	dependencies Dependencies
}

func ignoreWrite(_ int, _ error) {}

const nativeHelp = `Usage: bearm <command> [options]

Commands:
  rm [options] target...
  list [--limit N] [--operation ID] [--json]
  restore ITEM_ID... | --operation ID | --last
  purge ITEM_ID... | --operation ID | --last [--yes]
  doctor [--json] [--repair | --reconcile | --compact]
  config path|check
  version
  help
`

// NewWithDependencies creates an application with explicit infrastructure.
func NewWithDependencies(
	stdin io.Reader,
	stdout, stderr io.Writer,
	info buildinfo.Info,
	dependencies Dependencies,
) *App {
	return &App{
		stdin:        stdin,
		out:          stdout,
		err:          stderr,
		info:         info,
		getenv:       os.Getenv,
		dependencies: dependencies,
	}
}

// Run executes one Bearm invocation and returns a process exit code.
func (a *App) Run(ctx context.Context, argv []string) int {
	invocation, err := cli.ResolveInvocation(argv)
	if err != nil {
		ignoreWrite(fmt.Fprintln(a.err, err))
		return 2
	}

	if invocation.Mode == cli.ModeCompatibility {
		return a.runCompatibility(ctx, invocation.Args)
	}

	return a.runNative(ctx, invocation.Args)
}

func (a *App) runCompatibility(ctx context.Context, args []string) int {
	profile := resolveConfiguredProfile(
		a.dependencies.Config.CompatibilityProfile,
		a.getenv,
		runtime.GOOS,
	)
	language := i18n.ResolveCompatibilityLanguage(a.getenv)
	renderer := cli.NewCompatibilityRenderer(profile, language, "rm")

	defaultPreserveRoot := domain.PreserveRootDefault
	if a.dependencies.Config.Language != "" && !a.dependencies.Config.Safety.PreserveRoot {
		defaultPreserveRoot = domain.PreserveRootNone
	}
	request, err := cli.ParseCompatibilityWithDefaults(args, profile, defaultPreserveRoot)
	if err != nil {
		var usageErr *cli.UsageError
		if errors.As(err, &usageErr) {
			ignoreWrite(fmt.Fprint(a.err, renderer.UnsupportedOption(usageErr)))
			ignoreWrite(fmt.Fprint(a.err, renderer.Usage()))
			return usageCode(profile)
		}
		ignoreWrite(fmt.Fprintf(a.err, "rm: %v\n", err))
		return usageCode(profile)
	}

	if request.Options.ShowVersion {
		ignoreWrite(fmt.Fprintln(a.out, a.info.String()))
		return 0
	}
	if request.Options.ShowHelp {
		ignoreWrite(fmt.Fprintln(a.out, "Usage: rm [OPTION]... [FILE]..."))
		return 0
	}

	if err := request.Validate(); err != nil {
		ignoreWrite(fmt.Fprint(a.err, renderer.MissingOperand()))
		if profile == domain.ProfileBSD {
			ignoreWrite(fmt.Fprint(a.err, renderer.Usage()))
		}
		return usageCode(profile)
	}

	if len(request.Operands) == 0 {
		return 0
	}
	if a.dependencies.Backend == nil || a.dependencies.Repository == nil || a.dependencies.Policy == nil {
		ignoreWrite(fmt.Fprintln(a.err, "rm: removal infrastructure is not configured"))
		return 1
	}

	instance := planner.New(a.dependencies.Policy, pathutil.NewID)
	plan, planningFailures := instance.Plan(ctx, request)
	executor := removal.NewExecutor(
		a.dependencies.Backend,
		a.dependencies.Repository,
		a.dependencies.Policy,
		removal.NewPrompter(a.stdin, a.err, renderer),
		a.out,
	)
	result := executor.Execute(ctx, plan)
	result.Items = append(planningFailures, result.Items...)

	for _, item := range result.Items {
		if item.Status == domain.ItemFailed && item.Err != nil {
			if !item.HasPath && item.Path == "" {
				ignoreWrite(fmt.Fprintf(a.err, "rm: %v\n", item.Err))
				continue
			}
			ignoreWrite(fmt.Fprint(a.err, renderer.PathError(item.Path, item.Err)))
		}
	}
	return result.ExitCode(profile)
}

func (a *App) nativeLanguage() i18n.Language {
	return i18n.ResolveConfiguredNativeLanguage(a.dependencies.Config.Language, a.getenv)
}

func (a *App) runNative(ctx context.Context, args []string) int {
	language := a.nativeLanguage()
	catalog := i18n.NewCatalog(language)
	request, err := cli.ParseNative(args)
	if err != nil {
		if errors.Is(err, cli.ErrUnknownCommand) {
			ignoreWrite(fmt.Fprintf(a.err, "bearm: %s\n", catalog.Text(i18n.MessageUnknownCommand)))
		} else {
			ignoreWrite(fmt.Fprintf(a.err, "bearm: %v\n", err))
		}
		return 2
	}
	if request.Command == cli.CommandHelp {
		ignoreWrite(fmt.Fprint(a.out, nativeHelp))
		return 0
	}

	if request.Command == cli.CommandVersion {
		ignoreWrite(fmt.Fprintln(a.out, a.info.String()))
		return 0
	}

	if request.Command == cli.CommandConfig {
		switch request.ConfigOp {
		case "path":
			ignoreWrite(fmt.Fprintln(a.out, a.dependencies.ConfigPath))
			return 0
		case "check":
			if err := a.dependencies.Config.Validate(); err != nil {
				ignoreWrite(fmt.Fprintf(a.err, "bearm: "+catalog.Text(i18n.MessageConfigInvalid)+"\n", err))
				return 3
			}
			ignoreWrite(fmt.Fprintln(a.out, catalog.Text(i18n.MessageConfigValid)))
			return 0
		default:
			ignoreWrite(fmt.Fprintf(a.err, "bearm: %s\n", catalog.Text(i18n.MessageConfigOpInvalid)))
			return 2
		}
	}

	if a.dependencies.Repository == nil {
		ignoreWrite(fmt.Fprintf(a.err, "bearm: %s\n", catalog.Text(i18n.MessageRepoNotConfigured)))
		return 1
	}

	switch request.Command {
	case cli.CommandList:
		return a.runList(ctx, request)
	case cli.CommandRestore:
		return a.runRestore(ctx, request, catalog)
	case cli.CommandPurge:
		return a.runPurge(ctx, request, language, catalog)
	case cli.CommandDoctor:
		return a.runDoctor(ctx, request, catalog)
	case cli.CommandHelp, cli.CommandVersion, cli.CommandConfig:
		return 2
	default:
		ignoreWrite(fmt.Fprintf(a.err, "bearm: %s\n", catalog.Text(i18n.MessageUnknownCommand)))
		return 2
	}
}

func (a *App) runList(ctx context.Context, request cli.NativeRequest) int {
	records, err := a.dependencies.Repository.ActiveItems(ctx)
	if err != nil {
		ignoreWrite(fmt.Fprintf(a.err, "bearm: %v\n", err))
		return 1
	}
	if request.Operation != "" {
		filtered := make([]domain.TrashRecord, 0, len(records))
		for _, record := range records {
			if record.OperationID == request.Operation {
				filtered = append(filtered, record)
			}
		}
		records = filtered
	}
	if len(records) > request.Limit {
		records = records[:request.Limit]
	}

	if request.JSON {
		encoder := json.NewEncoder(a.out)
		encoder.SetEscapeHTML(false)
		if err := encoder.Encode(records); err != nil {
			ignoreWrite(fmt.Fprintf(a.err, "bearm: %v\n", err))
			return 1
		}
		return 0
	}

	for _, record := range records {
		ignoreWrite(fmt.Fprintf(
			a.out,
			"%s\t%s\t%s\n",
			record.ItemID,
			record.DeletedAt.Local().Format(time.RFC3339),
			record.OriginalPath,
		))
	}
	return 0
}

type nativePromptFormatter struct {
	message string
}

func (f nativePromptFormatter) PromptOnce(domain.RemovalPlan) string { return f.message }
func (f nativePromptFormatter) PromptTarget(string) string           { return f.message }

func (a *App) selectRecords(ctx context.Context, request cli.NativeRequest, catalog i18n.Catalog) ([]domain.TrashRecord, error) {
	if request.Last {
		return a.dependencies.Repository.LatestOperation(ctx)
	}
	if request.Operation != "" {
		active, err := a.dependencies.Repository.ActiveItems(ctx)
		if err != nil {
			return nil, err
		}
		records := make([]domain.TrashRecord, 0)
		for _, record := range active {
			if record.OperationID == request.Operation {
				records = append(records, record)
			}
		}
		if len(records) == 0 {
			return nil, errors.New(catalog.Text(i18n.MessageActiveOpNotFound))
		}
		return records, nil
	}
	return a.dependencies.Repository.FindItems(ctx, request.ItemIDs)
}

func (a *App) runRestore(ctx context.Context, request cli.NativeRequest, catalog i18n.Catalog) int {
	records, err := a.selectRecords(ctx, request, catalog)
	if err != nil {
		ignoreWrite(fmt.Fprintf(a.err, "bearm: %v\n", err))
		return 1
	}

	policy := restore.CollisionPolicy(a.dependencies.Config.Restore.CollisionPolicy)
	if policy == restore.CollisionOverwrite {
		ignoreWrite(fmt.Fprintf(a.err, "bearm: %s\n", catalog.Text(i18n.MessageOverwriteRejected)))
		return 2
	}
	service := restore.NewService(a.dependencies.Repository, time.Now)
	results := service.Restore(ctx, records, policy)
	return renderNativeResults(a.out, a.err, results)
}

func (a *App) runPurge(ctx context.Context, request cli.NativeRequest, language i18n.Language, catalog i18n.Catalog) int {
	records, err := a.selectRecords(ctx, request, catalog)
	if err != nil {
		ignoreWrite(fmt.Fprintf(a.err, "bearm: %v\n", err))
		return 1
	}

	confirmed := request.Yes
	if !confirmed {
		var isYes func(string) bool
		if language == i18n.LanguagePTBR {
			isYes = func(answer string) bool {
				return len(answer) > 0 && (answer[0] == 'y' || answer[0] == 'Y' || answer[0] == 's' || answer[0] == 'S')
			}
		}
		prompter := removal.NewPrompterWithAffirmative(
			a.stdin,
			a.err,
			nativePromptFormatter{message: catalog.Text(i18n.MessagePurgeConfirm)},
			isYes,
		)
		confirmed, err = prompter.ConfirmTarget("")
		if err != nil {
			ignoreWrite(fmt.Fprintf(a.err, "bearm: %v\n", err))
			return 1
		}
	}

	purger := restore.NewPurgerWithValidator(a.dependencies.Repository, time.Now, func(record domain.TrashRecord) error {
		return a.validatePurgeRecord(ctx, record)
	})
	results := purger.Purge(ctx, records, confirmed)
	return renderNativeResults(a.out, a.err, results)
}

func (a *App) validatePurgeRecord(ctx context.Context, record domain.TrashRecord) error {
	if a.dependencies.Backend == nil || record.Backend != a.dependencies.Backend.Name() {
		return errors.New("trashed path backend does not match configured backend")
	}
	if !filepath.IsAbs(record.TrashedPath) {
		return errors.New("trashed path must be absolute")
	}
	probePath := record.TrashedPath
	if _, err := os.Lstat(probePath); os.IsNotExist(err) {
		probePath = filepath.Dir(record.TrashedPath)
	}
	dest, err := a.dependencies.Backend.Resolve(ctx, domain.PlannedTarget{AbsolutePath: probePath})
	if err != nil {
		return fmt.Errorf("resolve trash root: %w", err)
	}
	if !isStrictDescendantOutsideInfo(record.TrashedPath, dest.FilesDir, dest.InfoDir) {
		return errors.New("trashed path is outside known trash roots")
	}
	canonPath, err := pathutil.CanonicalizeKeepFinalSymlink(record.TrashedPath)
	if err != nil {
		return fmt.Errorf("canonicalize trashed path: %w", err)
	}
	canonFiles, err := pathutil.CanonicalizeKeepFinalSymlink(dest.FilesDir)
	if err != nil {
		return fmt.Errorf("canonicalize trash files dir: %w", err)
	}
	canonInfo := ""
	if dest.InfoDir != "" {
		canonInfo, err = pathutil.CanonicalizeKeepFinalSymlink(dest.InfoDir)
		if err != nil {
			return fmt.Errorf("canonicalize trash info dir: %w", err)
		}
	}
	if !isStrictDescendantOutsideInfo(canonPath, canonFiles, canonInfo) {
		return errors.New("trashed path is outside known trash roots")
	}
	return nil
}

func isStrictDescendantOutsideInfo(path, filesDir, infoDir string) bool {
	if filesDir == "" {
		return false
	}
	cleanPath := filepath.Clean(path)
	cleanFiles := filepath.Clean(filesDir)
	if cleanPath == cleanFiles || !pathutil.IsEqualOrDescendant(cleanPath, cleanFiles) {
		return false
	}
	if infoDir != "" && pathutil.IsEqualOrDescendant(cleanPath, filepath.Clean(infoDir)) {
		return false
	}
	return true
}

func (a *App) runDoctor(ctx context.Context, request cli.NativeRequest, catalog i18n.Catalog) int {
	switch {
	case request.Repair:
		backupPath, repaired, err := a.dependencies.Repository.RepairIncompleteTail(ctx)
		if err != nil {
			ignoreWrite(fmt.Fprintf(a.err, "bearm: %v\n", err))
			return 1
		}
		if request.JSON {
			payload := struct {
				Repaired   bool   `json:"repaired"`
				BackupPath string `json:"backup_path,omitempty"`
			}{
				Repaired:   repaired,
				BackupPath: backupPath,
			}
			if err := json.NewEncoder(a.out).Encode(payload); err != nil {
				ignoreWrite(fmt.Fprintf(a.err, "bearm: %v\n", err))
				return 1
			}
			return 0
		}
		if repaired {
			ignoreWrite(fmt.Fprintf(a.out, "repaired: %s (backup: %s)\n", a.dependencies.Repository.Path(), backupPath))
		} else {
			ignoreWrite(fmt.Fprintln(a.out, catalog.Text(i18n.MessageDoctorClean)))
		}
		return 0
	case request.Compact:
		backupPath, beforeLines, afterLines, err := a.dependencies.Repository.Compact(ctx)
		if err != nil {
			ignoreWrite(fmt.Fprintf(a.err, "bearm: %v\n", err))
			return 1
		}
		if request.JSON {
			payload := struct {
				BackupPath  string `json:"backup_path,omitempty"`
				BeforeLines int    `json:"before_lines"`
				AfterLines  int    `json:"after_lines"`
			}{
				BackupPath:  backupPath,
				BeforeLines: beforeLines,
				AfterLines:  afterLines,
			}
			if err := json.NewEncoder(a.out).Encode(payload); err != nil {
				ignoreWrite(fmt.Fprintf(a.err, "bearm: %v\n", err))
				return 1
			}
			return 0
		}
		if backupPath != "" {
			ignoreWrite(fmt.Fprintf(a.out, "compacted: %d -> %d lines (backup: %s)\n", beforeLines, afterLines, backupPath))
		} else {
			ignoreWrite(fmt.Fprintf(a.out, "compacted: %d -> %d lines\n", beforeLines, afterLines))
		}
		return 0
	case request.Reconcile:
		results, err := restore.Reconcile(ctx, a.dependencies.Repository, time.Now)
		if err != nil {
			ignoreWrite(fmt.Fprintf(a.err, "bearm: %v\n", err))
			return 1
		}
		if request.JSON {
			type jsonResult struct {
				Status string `json:"status"`
				Path   string `json:"path,omitempty"`
				Error  string `json:"error,omitempty"`
			}
			items := make([]jsonResult, 0, len(results))
			failed := false
			for _, result := range results {
				jr := jsonResult{Status: string(result.Status), Path: result.Path}
				if result.Status == domain.ItemFailed {
					failed = true
					if result.Err != nil {
						jr.Error = result.Err.Error()
					}
				}
				items = append(items, jr)
			}
			if err := json.NewEncoder(a.out).Encode(items); err != nil {
				ignoreWrite(fmt.Fprintf(a.err, "bearm: %v\n", err))
				return 1
			}
			if failed {
				return 1
			}
			return 0
		}
		return renderNativeResults(a.out, a.err, results)
	}

	opts := restore.DoctorOptions{
		TrashRoots: a.doctorTrashRoots(ctx),
	}
	findings, err := restore.CheckWithOptions(ctx, a.dependencies.Repository, opts)
	if err != nil {
		ignoreWrite(fmt.Fprintf(a.err, "bearm: %v\n", err))
		return 1
	}

	switch {
	case request.JSON:
		if err := json.NewEncoder(a.out).Encode(findings); err != nil {
			ignoreWrite(fmt.Fprintf(a.err, "bearm: %v\n", err))
			return 1
		}
	case len(findings) == 0:
		ignoreWrite(fmt.Fprintln(a.out, catalog.Text(i18n.MessageDoctorClean)))
	default:
		for _, finding := range findings {
			ignoreWrite(fmt.Fprintf(a.out, "%s: %s (%s)\n", finding.Code, finding.Message, finding.Path))
		}
	}

	if len(findings) > 0 {
		return 1
	}
	return 0
}

func (a *App) doctorTrashRoots(ctx context.Context) []restore.TrashScanRoot {
	var roots []restore.TrashScanRoot
	seen := make(map[string]struct{})
	addRoot := func(root restore.TrashScanRoot) {
		if root.Root == "" {
			return
		}
		clean := filepath.Clean(root.Root)
		if _, exists := seen[clean]; exists {
			return
		}
		seen[clean] = struct{}{}
		root.Root = clean
		roots = append(roots, root)
	}

	if a.dependencies.Config.Trash.CustomPath != "" {
		customRoot := filepath.Clean(a.dependencies.Config.Trash.CustomPath)
		addRoot(restore.TrashScanRoot{
			Backend:  "custom-trash",
			Root:     customRoot,
			FilesDir: filepath.Join(customRoot, "files"),
			InfoDir:  filepath.Join(customRoot, "info"),
		})
	}

	if a.dependencies.Backend == nil {
		return roots
	}

	backendName := a.dependencies.Backend.Name()
	if backendName != "linux-freedesktop" && backendName != "darwin-system-trash" {
		return roots
	}
	if a.dependencies.Repository == nil {
		return roots
	}

	records, err := a.dependencies.Repository.ActiveItems(ctx)
	if err != nil {
		return roots
	}

	seenParents := make(map[string]struct{})
	for _, record := range records {
		if record.TrashedPath == "" {
			continue
		}
		parent := filepath.Clean(filepath.Dir(record.TrashedPath))
		if _, ok := seenParents[parent]; ok {
			continue
		}
		seenParents[parent] = struct{}{}

		dest, resolveErr := a.dependencies.Backend.Resolve(ctx, domain.PlannedTarget{AbsolutePath: parent})
		if resolveErr != nil || dest.Root == "" {
			continue
		}
		addRoot(restore.TrashScanRoot{
			Backend:  backendName,
			Root:     dest.Root,
			FilesDir: dest.FilesDir,
			InfoDir:  dest.InfoDir,
		})
	}

	return roots
}

func renderNativeResults(stdout, stderr io.Writer, results []domain.ItemResult) int {
	failed := false
	for _, result := range results {
		if result.Status == domain.ItemFailed {
			failed = true
			if !result.HasPath && result.Path == "" {
				ignoreWrite(fmt.Fprintf(stderr, "bearm: %v\n", result.Err))
				continue
			}
			ignoreWrite(fmt.Fprintf(stderr, "bearm: %s: %v\n", result.Path, result.Err))
			continue
		}
		ignoreWrite(fmt.Fprintf(stdout, "%s\t%s\n", result.Status, result.Path))
	}
	if failed {
		return 1
	}
	return 0
}

func resolveConfiguredProfile(
	configured string,
	getenv func(string) string,
	goos string,
) domain.CompatibilityProfile {
	if configured != "" && configured != "auto" {
		switch configured {
		case "gnu":
			return domain.ProfileGNU
		case "bsd":
			return domain.ProfileBSD
		case "posix":
			return domain.ProfilePOSIX
		}
	}
	return resolveProfile(getenv, goos)
}

func resolveProfile(getenv func(string) string, goos string) domain.CompatibilityProfile {
	switch strings.ToLower(getenv("BEARM_COMPAT")) {
	case "gnu":
		return domain.ProfileGNU
	case "bsd":
		return domain.ProfileBSD
	case "posix":
		return domain.ProfilePOSIX
	}

	if goos == "darwin" {
		return domain.ProfileBSD
	}
	return domain.ProfileGNU
}

func usageCode(profile domain.CompatibilityProfile) int {
	if profile == domain.ProfileBSD {
		return 64
	}
	return 1
}
