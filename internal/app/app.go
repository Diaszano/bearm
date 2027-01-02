// Package app coordinates Bearm use cases.
package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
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
  doctor [--json]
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

	request, err := cli.ParseCompatibility(args, profile)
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

func (a *App) runNative(ctx context.Context, args []string) int {
	catalog := i18n.NewCatalog(i18n.ResolveNativeLanguage(a.getenv))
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
				ignoreWrite(fmt.Fprintf(a.err, "bearm: configuração inválida: %v\n", err))
				return 3
			}
			ignoreWrite(fmt.Fprintln(a.out, "Configuração válida."))
			return 0
		default:
			ignoreWrite(fmt.Fprintln(a.err, "bearm: operação de configuração inválida"))
			return 2
		}
	}

	if a.dependencies.Repository == nil {
		ignoreWrite(fmt.Fprintln(a.err, "bearm: repositório de histórico não configurado"))
		return 1
	}

	switch request.Command {
	case cli.CommandList:
		return a.runList(ctx, request)
	case cli.CommandRestore:
		return a.runRestore(ctx, request)
	case cli.CommandPurge:
		return a.runPurge(ctx, request)
	case cli.CommandDoctor:
		return a.runDoctor(ctx, request)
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

func (a *App) selectRecords(ctx context.Context, request cli.NativeRequest) ([]domain.TrashRecord, error) {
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
			return nil, errors.New("operação ativa não encontrada")
		}
		return records, nil
	}
	return a.dependencies.Repository.FindItems(ctx, request.ItemIDs)
}

func (a *App) runRestore(ctx context.Context, request cli.NativeRequest) int {
	records, err := a.selectRecords(ctx, request)
	if err != nil {
		ignoreWrite(fmt.Fprintf(a.err, "bearm: %v\n", err))
		return 1
	}

	policy := restore.CollisionPolicy(a.dependencies.Config.Restore.CollisionPolicy)
	if policy == restore.CollisionOverwrite {
		ignoreWrite(fmt.Fprintln(a.err, "bearm: overwrite exige confirmação explícita e não é usado por restore padrão"))
		return 2
	}
	service := restore.NewService(a.dependencies.Repository, time.Now)
	results := service.Restore(ctx, records, policy)
	return renderNativeResults(a.out, a.err, results)
}

func (a *App) runPurge(ctx context.Context, request cli.NativeRequest) int {
	records, err := a.selectRecords(ctx, request)
	if err != nil {
		ignoreWrite(fmt.Fprintf(a.err, "bearm: %v\n", err))
		return 1
	}

	confirmed := request.Yes
	if !confirmed {
		prompter := removal.NewPrompter(a.stdin, a.err, nil)
		confirmed, err = prompter.ConfirmTarget("itens selecionados permanentemente")
		if err != nil {
			ignoreWrite(fmt.Fprintf(a.err, "bearm: %v\n", err))
			return 1
		}
	}

	roots := make([]string, 0, len(records))
	for _, record := range records {
		if a.dependencies.Backend == nil || a.dependencies.Backend.Name() != record.Backend {
			roots = nil
			break
		}
		destination, err := a.dependencies.Backend.Resolve(ctx, domain.PlannedTarget{AbsolutePath: record.OriginalPath})
		if err != nil {
			roots = nil
			break
		}
		roots = append(roots, destination.FilesDir)
	}
	purger := restore.NewPurger(a.dependencies.Repository, time.Now, roots)
	results := purger.Purge(ctx, records, confirmed)
	return renderNativeResults(a.out, a.err, results)
}

func (a *App) runDoctor(ctx context.Context, request cli.NativeRequest) int {
	findings, err := restore.Check(ctx, a.dependencies.Repository)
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
		ignoreWrite(fmt.Fprintln(a.out, "Nenhum problema encontrado."))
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
