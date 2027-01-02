package cli

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/Diaszano/bearm/internal/domain"
	"github.com/Diaszano/bearm/internal/i18n"
)

// CompatibilityRenderer renders profile-specific rm diagnostics.
type CompatibilityRenderer struct {
	profile domain.CompatibilityProfile
	program string
	catalog i18n.Catalog
}

// NewCompatibilityRenderer creates a deterministic compatibility renderer.
func NewCompatibilityRenderer(
	profile domain.CompatibilityProfile,
	language i18n.Language,
	program string,
) CompatibilityRenderer {
	return CompatibilityRenderer{
		profile: profile,
		program: program,
		catalog: i18n.NewCatalog(language),
	}
}

// Usage renders the selected profile usage text.
func (r CompatibilityRenderer) Usage() string {
	if r.profile == domain.ProfileBSD {
		return fmt.Sprintf("usage: %s [-f | -i] [-dIPRrvWx] file ...\n       unlink [--] file\n", r.program)
	}
	return fmt.Sprintf("Usage: %s [OPTION]... [FILE]...\n", r.program)
}

// MissingOperand renders a missing operand diagnostic.
func (r CompatibilityRenderer) MissingOperand() string {
	if r.profile == domain.ProfileBSD {
		return ""
	}
	msg := fmt.Sprintf("%s: %s\n", r.program, r.catalog.Text(i18n.MessageMissingOperand))
	if r.profile == domain.ProfileGNU {
		msg += fmt.Sprintf("%s\n", fmt.Sprintf(r.catalog.Text(i18n.MessageMissingOperandTryHelp), r.program))
	}
	return msg
}

// UnsupportedOption renders a typed parser usage error.
func (r CompatibilityRenderer) UnsupportedOption(err *UsageError) string {
	if err == nil {
		return ""
	}
	if err.Kind == "invalid-interactive" {
		return fmt.Sprintf("%s: invalid argument '%s' for '%s'\n", r.program, err.Value, err.Option)
	}
	if r.profile == domain.ProfileBSD && strings.HasPrefix(err.Option, "--") {
		return fmt.Sprintf("%s: illegal option -- -\n", r.program)
	}
	if r.profile == domain.ProfileBSD && strings.HasPrefix(err.Option, "-") && !strings.HasPrefix(err.Option, "--") {
		return fmt.Sprintf("%s: illegal option -- %s\n", r.program, strings.TrimPrefix(err.Option, "-"))
	}
	if strings.HasPrefix(err.Option, "--") {
		return fmt.Sprintf("%s: unrecognized option '%s'\n", r.program, err.Option)
	}
	return fmt.Sprintf("%s: invalid option -- '%s'\n", r.program, strings.TrimPrefix(err.Option, "-"))
}

// PathError renders an operational path error.
func (r CompatibilityRenderer) PathError(path string, err error) string {
	if r.profile == domain.ProfileBSD {
		return fmt.Sprintf("%s: %s: %s\n", r.program, path, formatError(err))
	}
	return fmt.Sprintf("%s: cannot remove '%s': %s\n", r.program, path, formatError(err))
}

func formatError(err error) string {
	if err == nil {
		return ""
	}
	var pe *os.PathError
	msg := err.Error()
	if errors.As(err, &pe) && pe.Err != nil {
		msg = pe.Err.Error()
	}
	if len(msg) > 0 && msg[0] >= 'a' && msg[0] <= 'z' {
		msg = string(msg[0]-'a'+'A') + msg[1:]
	}
	return msg
}

// PromptOnce renders the once-only confirmation prompt.
func (r CompatibilityRenderer) PromptOnce(plan domain.RemovalPlan) string {
	if r.profile == domain.ProfileBSD {
		return bsdPromptOnce(plan)
	}
	return fmt.Sprintf("%s: remove all arguments? ", r.program)
}

func bsdPromptOnce(plan domain.RemovalPlan) string {
	operands := plan.ValidatedOperands
	if !plan.Request.Options.Recursive {
		return fmt.Sprintf("remove %d files? ", len(operands))
	}

	if len(operands) == 1 {
		return fmt.Sprintf("recursively remove %s? ", operands[0].InputPath)
	}

	directories := make([]string, 0, len(operands))
	files := 0
	for _, operand := range operands {
		if operand.Kind == domain.TargetDir {
			directories = append(directories, operand.InputPath)
			continue
		}
		files++
	}

	parts := make([]string, 0, 2)
	if len(directories) == 1 {
		parts = append(parts, directories[0])
	} else if len(directories) > 1 {
		parts = append(parts, fmt.Sprintf("%d dirs", len(directories)))
	}
	if files == 1 {
		parts = append(parts, "1 file")
	} else if files > 1 {
		parts = append(parts, fmt.Sprintf("%d files", files))
	}

	return fmt.Sprintf("recursively remove %s? ", strings.Join(parts, " and "))
}

// PromptTarget renders a per-target confirmation prompt.
func (r CompatibilityRenderer) PromptTarget(path string) string {
	return fmt.Sprintf("%s: remove '%s'? ", r.program, path)
}
