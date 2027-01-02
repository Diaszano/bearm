// Package removal executes validated Bearm removal plans.
package removal

import (
	"bufio"
	"fmt"
	"io"
	"strings"

	"github.com/Diaszano/bearm/internal/domain"
)

// PromptFormatter formats confirmation prompts.
type PromptFormatter interface {
	PromptOnce(domain.RemovalPlan) string
	PromptTarget(path string) string
}

// Prompter handles confirmation input and output.
type Prompter struct {
	reader    *bufio.Reader
	writer    io.Writer
	formatter PromptFormatter
	isYes     func(string) bool
}

// NewPrompter creates a confirmation prompter accepting answers starting with y/Y.
func NewPrompter(reader io.Reader, writer io.Writer, formatter PromptFormatter) *Prompter {
	return NewPrompterWithAffirmative(reader, writer, formatter, nil)
}

// NewPrompterWithAffirmative creates a confirmation prompter with a custom affirmative predicate.
func NewPrompterWithAffirmative(
	reader io.Reader,
	writer io.Writer,
	formatter PromptFormatter,
	isYes func(string) bool,
) *Prompter {
	if isYes == nil {
		isYes = defaultIsYes
	}
	return &Prompter{
		reader:    bufio.NewReader(reader),
		writer:    writer,
		formatter: formatter,
		isYes:     isYes,
	}
}

func defaultIsYes(answer string) bool {
	return len(answer) > 0 && (answer[0] == 'y' || answer[0] == 'Y')
}

// NeedsOncePrompt reports whether -I requires one confirmation.
func NeedsOncePrompt(plan domain.RemovalPlan) bool {
	if plan.Request.Options.Interactive != domain.InteractiveOnce {
		return false
	}
	if len(plan.ValidatedOperands) == 0 {
		return false
	}
	if len(plan.ValidatedOperands) > 3 {
		return true
	}
	return plan.Request.Options.Recursive
}

// ConfirmOnce asks for operation-level confirmation.
func (p *Prompter) ConfirmOnce(plan domain.RemovalPlan) (bool, error) {
	msg := "rm: remove all arguments? "
	if p.formatter != nil {
		msg = p.formatter.PromptOnce(plan)
	}
	if _, err := fmt.Fprint(p.writer, msg); err != nil {
		return false, err
	}
	return p.readYes()
}

// ConfirmTarget asks for one target confirmation.
func (p *Prompter) ConfirmTarget(path string) (bool, error) {
	msg := fmt.Sprintf("rm: remove %s? ", path)
	if p.formatter != nil {
		msg = p.formatter.PromptTarget(path)
	}
	if _, err := fmt.Fprint(p.writer, msg); err != nil {
		return false, err
	}
	return p.readYes()
}

func (p *Prompter) readYes() (bool, error) {
	answer, err := p.reader.ReadString('\n')
	if err != nil && err != io.EOF {
		return false, err
	}
	return p.isYes(strings.TrimSpace(answer)), nil
}
