package cli

import (
	"errors"
	"strconv"
)

// NativeCommand identifies a Bearm-native command.
type NativeCommand string

const (
	// CommandHelp prints Bearm-native command help.
	CommandHelp NativeCommand = "help"
	// CommandVersion prints Bearm build information.
	CommandVersion NativeCommand = "version"
	// CommandList lists active trash items.
	CommandList NativeCommand = "list"
	// CommandRestore restores selected trash items.
	CommandRestore NativeCommand = "restore"
	// CommandPurge permanently deletes selected trash items.
	CommandPurge NativeCommand = "purge"
	// CommandDoctor diagnoses journal and trash consistency.
	CommandDoctor NativeCommand = "doctor"
	// CommandConfig inspects or validates Bearm configuration.
	CommandConfig NativeCommand = "config"
)

// NativeRequest contains parsed native command arguments.
type NativeRequest struct {
	Command   NativeCommand
	ItemIDs   []string
	Operation string
	Last      bool
	Limit     int
	JSON      bool
	Yes       bool
	Repair    bool
	Reconcile bool
	Compact   bool
	ConfigOp  string
}

var (
	// ErrUnknownCommand reports an unknown native command.
	ErrUnknownCommand = errors.New("unknown native command")
)

// ParseNative parses Bearm-native command arguments.
func ParseNative(args []string) (NativeRequest, error) {
	if len(args) == 0 {
		return NativeRequest{Command: CommandHelp}, nil
	}

	request := NativeRequest{Command: NativeCommand(args[0]), Limit: 50}
	switch request.Command {
	case CommandHelp, "-h", "--help":
		if len(args) != 1 {
			return NativeRequest{}, errors.New("help accepts no arguments")
		}
		request.Command = CommandHelp
		return request, nil
	case CommandVersion:
		if len(args) != 1 {
			return NativeRequest{}, errors.New("version accepts no arguments")
		}
		return request, nil
	case CommandList:
		return parseNativeList(request, args[1:])
	case CommandRestore:
		return parseNativeSelection(request, args[1:], false)
	case CommandPurge:
		return parseNativeSelection(request, args[1:], true)
	case CommandDoctor:
		return parseNativeDoctor(request, args[1:])
	case CommandConfig:
		if len(args) != 2 || (args[1] != "path" && args[1] != "check") {
			return NativeRequest{}, errors.New("config requires path or check")
		}
		request.ConfigOp = args[1]
		return request, nil
	default:
		return NativeRequest{}, ErrUnknownCommand
	}
}

func parseNativeList(request NativeRequest, args []string) (NativeRequest, error) {
	for index := 0; index < len(args); index++ {
		switch args[index] {
		case "--json":
			request.JSON = true
		case "--operation":
			index++
			if index >= len(args) {
				return NativeRequest{}, errors.New("--operation requires a value")
			}
			request.Operation = args[index]
		case "--limit":
			index++
			if index >= len(args) {
				return NativeRequest{}, errors.New("--limit requires a value")
			}
			value, err := strconv.Atoi(args[index])
			if err != nil || value < 1 {
				return NativeRequest{}, errors.New("--limit must be a positive integer")
			}
			request.Limit = value
		default:
			return NativeRequest{}, errors.New("unsupported list option")
		}
	}

	return request, nil
}

func parseNativeSelection(request NativeRequest, args []string, allowYes bool) (NativeRequest, error) {
	for index := 0; index < len(args); index++ {
		switch args[index] {
		case "--last":
			request.Last = true
		case "--operation":
			index++
			if index >= len(args) {
				return NativeRequest{}, errors.New("--operation requires a value")
			}
			request.Operation = args[index]
		case "--yes":
			if !allowYes {
				return NativeRequest{}, errors.New("--yes is valid only for purge")
			}
			request.Yes = true
		default:
			if len(args[index]) > 0 && args[index][0] == '-' {
				return NativeRequest{}, errors.New("unsupported selection option")
			}
			request.ItemIDs = append(request.ItemIDs, args[index])
		}
	}

	selectors := 0
	if request.Last {
		selectors++
	}
	if request.Operation != "" {
		selectors++
	}
	if len(request.ItemIDs) > 0 {
		selectors++
	}
	if selectors != 1 {
		return NativeRequest{}, errors.New("select exactly one of item IDs, --operation, or --last")
	}

	return request, nil
}

func parseNativeDoctor(request NativeRequest, args []string) (NativeRequest, error) {
	for _, arg := range args {
		switch arg {
		case "--json":
			request.JSON = true
		case "--repair":
			request.Repair = true
		case "--reconcile":
			request.Reconcile = true
		case "--compact":
			request.Compact = true
		default:
			return NativeRequest{}, errors.New("unsupported doctor option")
		}
	}
	modes := 0
	if request.Repair {
		modes++
	}
	if request.Reconcile {
		modes++
	}
	if request.Compact {
		modes++
	}
	if modes > 1 {
		return NativeRequest{}, errors.New("doctor accepts at most one of --repair, --reconcile, or --compact")
	}
	return request, nil
}
