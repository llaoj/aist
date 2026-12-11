package tools

import (
	"strings"
	"testing"
)

func TestParseShellCommandReadsTarget(t *testing.T) {
	cmd, err := ParseShellCommand(RawToolCall{
		ID:       "call-1",
		ToolName: ToolShellExecute,
		ArgumentsJSON: `{
			"reason": "check disk",
			"command": "df -h",
			"read_only": true,
			"target": " web1 "
		}`,
	})
	if err != nil {
		t.Fatalf("parse failed: %v", err)
	}
	if cmd.Target != "web1" || cmd.CommandLine != "df -h" || !cmd.ReadOnly || !cmd.ReadOnlySet {
		t.Fatalf("command = %+v", cmd)
	}

	modifyCmd, err := ParseShellCommand(RawToolCall{
		ID:            "call-1b",
		ToolName:      ToolShellExecute,
		ArgumentsJSON: `{"reason":"restart","command":"systemctl restart nginx","read_only":false}`,
	})
	if err != nil {
		t.Fatalf("parse modify failed: %v", err)
	}
	if modifyCmd.ReadOnly || !modifyCmd.ReadOnlySet {
		t.Fatalf("modifyCmd = %+v, want ReadOnly=false ReadOnlySet=true", modifyCmd)
	}
}

func TestShellExecuteDefinitionIncludesTarget(t *testing.T) {
	def := ShellExecuteDefinition()
	schema := string(def.InputSchema)
	if !strings.Contains(schema, `"target"`) || !strings.Contains(schema, "Never invent a target") {
		t.Fatalf("schema = %s", schema)
	}
	if strings.Index(schema, `"target"`) >= strings.Index(schema, `"command"`) {
		t.Fatalf("expected target to appear before command in schema: %s", schema)
	}
	if strings.Index(schema, `"command"`) >= strings.Index(schema, `"read_only"`) {
		t.Fatalf("expected command to appear before read_only in schema: %s", schema)
	}
	if !strings.Contains(schema, "do NOT prefix it with 'ssh ") {
		t.Fatalf("command property missing no-ssh-prefix rule: %s", schema)
	}
	if strings.Contains(schema, "step_index") {
		t.Fatalf("schema must not ask the model for step_index: %s", schema)
	}
	if !strings.Contains(def.Description, "## Targets") {
		t.Fatalf("description missing target rules: %s", def.Description)
	}
	if !strings.Contains(def.Description, "kubectl get nodes") {
		t.Fatalf("description missing discovered-target rule: %s", def.Description)
	}
	if !strings.Contains(def.Description, `manual "ssh <host>`) || !strings.Contains(def.Description, "ConnectTimeout=10") {
		t.Fatalf("description missing no-manual-ssh / ConnectTimeout rule: %s", def.Description)
	}
	if !strings.Contains(def.Description, "Interactive PTY execution") || !strings.Contains(def.Description, "sudo") {
		t.Fatalf("description missing interactive/sudo support: %s", def.Description)
	}
	if !strings.Contains(def.Description, "Full-screen TUI programs are prohibited") || !strings.Contains(def.Description, "sudo=true") {
		t.Fatalf("description missing TUI block / file_edit sudo guidance: %s", def.Description)
	}
	if strings.Contains(def.Description, "sudo vim") {
		t.Fatalf("description should not suggest vim for file edits: %s", def.Description)
	}
}

func TestParseShellCommandDefaultsReadOnlyFalseWhenMissing(t *testing.T) {
	cmd, err := ParseShellCommand(RawToolCall{
		ID:            "call-2",
		ToolName:      ToolShellExecute,
		ArgumentsJSON: `{"reason":"check","command":"uptime"}`,
	})
	if err != nil {
		t.Fatalf("parse failed: %v", err)
	}
	if cmd.ReadOnly || cmd.ReadOnlySet {
		t.Fatalf("cmd = %+v, want ReadOnly=false ReadOnlySet=false", cmd)
	}
}

func TestParseShellCommandRejectsInvalidReadOnly(t *testing.T) {
	_, err := ParseShellCommand(RawToolCall{
		ID:            "call-3",
		ToolName:      ToolShellExecute,
		ArgumentsJSON: `{"reason":"check","command":"uptime","read_only":"bogus"}`,
	})
	if err == nil {
		t.Fatal("expected invalid read_only error")
	}
}
