package i18n

// Message identifies one translated message.
type Message string

const (
	// MessageUnknownCommand reports an unsupported native command.
	MessageUnknownCommand Message = "unknown_command"
	// MessageMissingOperand reports an empty compatibility operand list.
	MessageMissingOperand Message = "missing_operand"
	// MessageMissingOperandTryHelp renders the 'try --help' suggestion.
	MessageMissingOperandTryHelp Message = "missing_operand_try_help"
	// MessageConfigValid reports a valid Bearm configuration.
	MessageConfigValid Message = "config_valid"
	// MessageConfigInvalid formats an invalid Bearm configuration error.
	MessageConfigInvalid Message = "config_invalid"
	// MessageConfigOpInvalid reports an unknown config subcommand.
	MessageConfigOpInvalid Message = "config_op_invalid"
	// MessageRepoNotConfigured reports a missing history repository dependency.
	MessageRepoNotConfigured Message = "repo_not_configured"
	// MessageActiveOpNotFound reports that no active journal entries matched an operation ID.
	MessageActiveOpNotFound Message = "active_op_not_found"
	// MessageOverwriteRejected reports that overwrite collision policy is disallowed on default restore.
	MessageOverwriteRejected Message = "overwrite_rejected"
	// MessageDoctorClean reports that doctor found no journal or trash issues.
	MessageDoctorClean Message = "doctor_clean"
	// MessagePurgeConfirm prompts for permanent purge confirmation.
	MessagePurgeConfirm Message = "purge_confirm"
	// MessageInvalidPatterns reports invalid configured protection patterns.
	MessageInvalidPatterns Message = "invalid_patterns"
)

// Catalog renders typed messages.
type Catalog struct {
	messages map[Message]string
}

// NewCatalog creates a complete catalog for language.
func NewCatalog(language Language) Catalog {
	if language == LanguagePTBR {
		return Catalog{messages: map[Message]string{
			MessageUnknownCommand:        "comando desconhecido", //nolint:misspell // "comando" is Portuguese.
			MessageMissingOperand:        "operando ausente",
			MessageMissingOperandTryHelp: "Experimente '%s --help' para mais informações.",
			MessageConfigValid:           "Configuração válida.",
			MessageConfigInvalid:         "configuração inválida: %v",
			MessageConfigOpInvalid:       "operação de configuração inválida",
			MessageRepoNotConfigured:     "repositório de histórico não configurado",
			MessageActiveOpNotFound:      "operação ativa não encontrada",
			MessageOverwriteRejected:     "overwrite exige confirmação explícita e não é usado por restore padrão",
			MessageDoctorClean:           "Nenhum problema encontrado.",
			MessagePurgeConfirm:          "bearm: remover permanentemente os itens selecionados? ",
			MessageInvalidPatterns:       "padrões de proteção inválidos",
		}}
	}

	return Catalog{messages: map[Message]string{
		MessageUnknownCommand:        "unknown command",
		MessageMissingOperand:        "missing operand",
		MessageMissingOperandTryHelp: "Try '%s --help' for more information.",
		MessageConfigValid:           "Valid configuration.",
		MessageConfigInvalid:         "invalid configuration: %v",
		MessageConfigOpInvalid:       "invalid configuration operation",
		MessageRepoNotConfigured:     "history repository is not configured",
		MessageActiveOpNotFound:      "active operation not found",
		MessageOverwriteRejected:     "overwrite requires explicit confirmation and is not used by default restore",
		MessageDoctorClean:           "No issues found.",
		MessagePurgeConfirm:          "bearm: permanently remove selected items? ",
		MessageInvalidPatterns:       "invalid protected patterns",
	}}
}

// Text returns the translated text for key.
func (c Catalog) Text(key Message) string {
	return c.messages[key]
}
