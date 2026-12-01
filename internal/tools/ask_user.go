package tools

import (
	"encoding/json"
	"strings"
)

const askUserDescription = `Ask the user a structured multiple-choice question when a decision, clarification, or missing business context is needed before continuing.

When to use:
- Multiple viable troubleshooting or remediation paths exist and the user should choose (e.g. which host/service to target, restart vs rollback vs inspect further).
- A critical preference or missing requirement cannot be inferred from the system or Memory.

When NOT to use:
- Do NOT use ask_user to confirm a shell command or file edit; shell_execute and file_edit already provide built-in confirmation UIs.
- Do NOT use ask_user when you can inspect the answer yourself with read-only commands.
- Do NOT include a generic "Other" option; the UI automatically appends a custom free-text option.`

type askUserOptionProperty struct {
	Type        string `json:"type"`
	Description string `json:"description"`
}

type askUserOptionSchema struct {
	Type       string `json:"type"`
	Properties struct {
		Label       askUserOptionProperty `json:"label"`
		Description askUserOptionProperty `json:"description"`
	} `json:"properties"`
	Required []string `json:"required"`
}

type askUserInputSchema struct {
	Type       string `json:"type"`
	Properties struct {
		Question struct {
			Type        string `json:"type"`
			Description string `json:"description"`
		} `json:"question"`
		Options struct {
			Type        string              `json:"type"`
			Description string              `json:"description"`
			MinItems    int                 `json:"minItems"`
			MaxItems    int                 `json:"maxItems"`
			Items       askUserOptionSchema `json:"items"`
		} `json:"options"`
	} `json:"properties"`
	Required []string `json:"required"`
}

var askUserSchemaJSON = func() json.RawMessage {
	var schema askUserInputSchema
	schema.Type = "object"
	schema.Properties.Question.Type = "string"
	schema.Properties.Question.Description = "Clear, concise question for the user"
	schema.Properties.Options.Type = "array"
	schema.Properties.Options.Description = "2 to 5 concise choices; put the recommended option first when applicable. Do not include an 'Other' option."
	schema.Properties.Options.MinItems = 2
	schema.Properties.Options.MaxItems = 5
	schema.Properties.Options.Items.Type = "object"
	schema.Properties.Options.Items.Properties.Label = askUserOptionProperty{
		Type:        "string",
		Description: "Short option label (1-8 words)",
	}
	schema.Properties.Options.Items.Properties.Description = askUserOptionProperty{
		Type:        "string",
		Description: "Optional brief explanation of the option or its tradeoff",
	}
	schema.Properties.Options.Items.Required = []string{"label"}
	schema.Required = []string{"question", "options"}

	raw, err := json.Marshal(schema)
	if err != nil {
		panic(err)
	}
	return raw
}()

// AskUserDefinition returns the ask_user tool definition.
func AskUserDefinition() Definition {
	return Definition{
		Name:        ToolAskUser,
		Description: askUserDescription,
		InputSchema: askUserSchemaJSON,
	}
}

// AskUserOption is one selectable choice in an ask_user tool call.
type AskUserOption struct {
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

// AskUserArgs holds the parsed arguments of an ask_user tool call.
type AskUserArgs struct {
	Question string          `json:"question"`
	Options  []AskUserOption `json:"options"`
}

// ParseAskUserArgs parses and validates ask_user tool arguments.
func ParseAskUserArgs(raw string) (AskUserArgs, error) {
	var args AskUserArgs
	if err := json.Unmarshal([]byte(raw), &args); err != nil {
		return AskUserArgs{}, err
	}
	args.Question = strings.TrimSpace(args.Question)
	if args.Question == "" {
		return AskUserArgs{}, errInvalidToolArgs(ToolAskUser)
	}
	cleaned := make([]AskUserOption, 0, len(args.Options))
	for _, opt := range args.Options {
		label := strings.TrimSpace(opt.Label)
		if label == "" {
			continue
		}
		cleaned = append(cleaned, AskUserOption{
			Label:       label,
			Description: strings.TrimSpace(opt.Description),
		})
	}
	if len(cleaned) < 2 {
		return AskUserArgs{}, errInvalidToolArgs(ToolAskUser)
	}
	args.Options = cleaned
	return args, nil
}

// ToolName returns the canonical tool name.
func (a AskUserArgs) ToolName() string { return ToolAskUser }

// FormatInvocation renders the question for human display.
func (a AskUserArgs) FormatInvocation(t Translator) string {
	return t.T("tool.invoke.ask_user", a.Question)
}

// FormatResult renders the invocation plus a localized status.
func (a AskUserArgs) FormatResult(outcome ToolOutcome, t Translator) string {
	return formatResult(a.FormatInvocation(t), outcome, t)
}
