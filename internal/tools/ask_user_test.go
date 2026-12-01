package tools

import (
	"strings"
	"testing"
)

func TestAskUserDefinitionAndParse(t *testing.T) {
	def := AskUserDefinition()
	if def.Name != ToolAskUser || len(def.InputSchema) == 0 {
		t.Fatalf("unexpected definition: %+v", def)
	}
	schema := string(def.InputSchema)
	for _, want := range []string{`"question"`, `"options"`, `"label"`, `"description"`} {
		if !strings.Contains(schema, want) {
			t.Fatalf("schema missing %s: %s", want, schema)
		}
	}

	args, err := ParseAskUserArgs(`{
		"question": "  优先排查哪台主机？ ",
		"options": [
			{"label": " web1 (推荐) ", "description": " 502 占比 87% "},
			{"label": "", "description": "ignored"},
			{"label": "web2"}
		]
	}`)
	if err != nil {
		t.Fatalf("ParseAskUserArgs: %v", err)
	}
	if args.Question != "优先排查哪台主机？" {
		t.Fatalf("question = %q", args.Question)
	}
	if len(args.Options) != 2 || args.Options[0].Label != "web1 (推荐)" || args.Options[0].Description != "502 占比 87%" || args.Options[1].Label != "web2" {
		t.Fatalf("options = %+v", args.Options)
	}

	display, err := DecodeInvocation(ToolAskUser, `{"question":"q","options":[{"label":"a"},{"label":"b"}]}`)
	if err != nil {
		t.Fatalf("DecodeInvocation: %v", err)
	}
	if display.ToolName() != ToolAskUser {
		t.Fatalf("ToolName = %q", display.ToolName())
	}
}

func TestParseAskUserArgsRejectsInvalidInput(t *testing.T) {
	for _, raw := range []string{
		`{"question":"","options":[{"label":"a"},{"label":"b"}]}`,
		`{"question":"only one","options":[{"label":"a"}]}`,
		`{"question":"empty labels","options":[{"label":" "},{"label":""}]}`,
		`not-json`,
	} {
		if _, err := ParseAskUserArgs(raw); err == nil {
			t.Fatalf("expected error for %s", raw)
		}
	}
}
