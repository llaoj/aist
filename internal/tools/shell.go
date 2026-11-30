package tools

import (
	"encoding/json"
	"strings"
)

const shellExecuteDescription = `Execute a shell command step to help answer the user's operations question.
## Command Classification Criteria
When calling shell_execute, set read_only based on actual behavior; wrong classification leads to user misoperation:

read_only=true (read-only commands):
Judgment criteria: Whether command only reads information, does NOT modify system in any way
- If after execution, system state remains unchanged → true
- If command only views, reads, displays information → true
- If command can be safely executed repeatedly with no side effects → true
Typical examples: ls, cat, df, free, ps, grep, find, stat, uname, systemctl status, docker ps, kubectl get

read_only=false (read-write / state-changing commands):
Judgment criteria: Whether command changes system state or performs write operations
- If after execution, system state changes → false
- If command creates, deletes, modifies, installs, uninstalls, starts, stops → false
- If command has irreversible operations or side effects → false
- If command affects managed infrastructure (Kubernetes, Docker, cloud APIs) → false
Typical examples: install, remove, rm, mv, cp, mkdir, chmod, chown, kill, start, stop, restart, enable, disable

Judgment examples:
- systemctl status nginx → only views status, system unchanged → read_only: true
- sudo systemctl status nginx → sudo used only to view status, system unchanged → read_only: true
- systemctl restart nginx → restarts service, system changed → read_only: false
- sudo rm /usr/local/bin/foo → deletes system file, system changed → read_only: false
- cat /etc/hosts → only reads file, system unchanged → read_only: true
- sysctl -w net.ipv4.ip_forward=1 → changes kernel setting, system changed → read_only: false
- docker ps → views containers, system unchanged → read_only: true
- docker rm xxx → deletes container, system changed → read_only: false
- brew install xxx → installs software, system changed → read_only: false
- curl -X GET http://api/metrics → only fetches data, no system change → read_only: true
- curl -X POST http://api/restart → triggers service restart, system changed → read_only: false

## Targets
- Omit target to run on the local machine.
- Set target (host, IP, user@host, or SSH alias) when the user or Memory names that host, or when a command you actually ran discovered it (for example kubectl get nodes).
- Always run remote commands by setting target and placing the plain remote command in command. Do NOT omit target and wrap commands in manual "ssh <host> '...'" or "timeout ... ssh ..." locally (even if the user says "ssh to <host>"), except when multi-hop chaining cannot be expressed via target. The SSH runner already sets ConnectTimeout=10.
- Never invent a target and do not scrape known_hosts, ssh config, hosts files or inventories to guess one.
- SSH aliases and user@host targets are resolved by the system ssh client.

## Core Rules
- Interactive PTY execution: commands run in a real PTY attached to the user's terminal (locally and over ssh -t). Prompt-based interactive commands (such as sudo, ssh/MFA, passwd, package managers, and [y/N] confirmations) are supported.
- Full-screen TUI programs are prohibited and blocked at runtime: NEVER run full-screen editors (vi, vim, nvim, nano, emacs, visudo, crontab -e), full-screen pagers/monitors (less, more, htop, btop, watch, file managers, or top without -b or -l <samples>), or interactive tmux/screen sessions. Use file_edit to create or edit files (supports remote target and sudo=true).
- Non-paging / bounded inspection: pass non-paging or bounded flags where appropriate (for example --no-pager, top -b -n 1 on Linux / top -l 1 on macOS, ping -c 4, tail -n 100) so diagnostics finish automatically.
- System differences: consider OS differences (Linux/macOS), use compatible commands, avoid OS-specific syntax`

type shellSchemaProperty struct {
	Type        string   `json:"type"`
	Enum        []string `json:"enum,omitempty"`
	Description string   `json:"description"`
}

// shellSchemaProperties uses a struct instead of a map so JSON serialization
// emits target BEFORE command (preventing left-to-right models from writing a
// manual "ssh <host> ..." prefix) and command BEFORE read_only.
type shellSchemaProperties struct {
	StepIndex shellSchemaProperty `json:"step_index"`
	Reason    shellSchemaProperty `json:"reason"`
	Target    shellSchemaProperty `json:"target"`
	Command   shellSchemaProperty `json:"command"`
	ReadOnly  shellSchemaProperty `json:"read_only"`
}

type shellInputSchema struct {
	Type       string                `json:"type"`
	Properties shellSchemaProperties `json:"properties"`
	Required   []string              `json:"required"`
}

var shellExecuteSchemaJSON = func() json.RawMessage {
	raw, err := json.Marshal(shellInputSchema{
		Type: "object",
		Properties: shellSchemaProperties{
			StepIndex: shellSchemaProperty{
				Type:        "integer",
				Description: "Step sequence number, starting from 1",
			},
			Reason: shellSchemaProperty{
				Type:        "string",
				Description: "One-sentence explanation of what this command does and why it is needed",
			},
			Target: shellSchemaProperty{
				Type:        "string",
				Description: "Optional SSH host, IP, user@host, or alias from the user, Memory, or a command you actually ran. Omit for the local machine. Use this instead of wrapping commands in manual 'ssh <host> ...'. Never invent a target.",
			},
			Command: shellSchemaProperty{
				Type:        "string",
				Description: "The raw executable shell command only. When target is set, this command already runs on that remote host—do NOT prefix it with 'ssh <host>'. **Do NOT include commentary, natural-language explanations, step numbers, or markdown fences.**",
			},
			ReadOnly: shellSchemaProperty{
				Type:        "boolean",
				Description: "true=read-only with no side effects, false=changes system state; must follow classification rules above",
			},
		},
		Required: []string{"step_index", "reason", "command", "read_only"},
	})
	if err != nil {
		panic(err)
	}
	return raw
}()

// ShellExecuteDefinition returns the shell_execute tool definition in a
// protocol-neutral form.
func ShellExecuteDefinition() Definition {
	return Definition{
		Name:        ToolShellExecute,
		Description: shellExecuteDescription,
		InputSchema: shellExecuteSchemaJSON,
	}
}

// ShellCommand represents a shell command step from an LLM tool call.
type ShellCommand struct {
	StepIndex   int
	Reason      string
	CommandLine string
	Target      string
	ReadOnly    bool
	ReadOnlySet bool
	ToolCallID  string
}

// RawToolCall is a minimal representation of an LLM tool call.
type RawToolCall struct {
	ID            string
	ToolName      string
	ArgumentsJSON string
}

// shellExecuteArgs is used to unmarshal tool call arguments.
type shellExecuteArgs struct {
	StepIndex   int    `json:"step_index"`
	Reason      string `json:"reason"`
	CommandLine string `json:"command"`
	ReadOnly    *bool  `json:"read_only"`
	Target      string `json:"target"`
}

// ParseShellCommand converts one LLM tool call into a ShellCommand.
func ParseShellCommand(tc RawToolCall) (ShellCommand, error) {
	if tc.ToolName != ToolShellExecute {
		return ShellCommand{}, errInvalidToolArgs(tc.ToolName)
	}
	var args shellExecuteArgs
	if err := json.Unmarshal([]byte(tc.ArgumentsJSON), &args); err != nil {
		return ShellCommand{}, err
	}
	cmd := ShellCommand{
		StepIndex:   args.StepIndex,
		Reason:      args.Reason,
		CommandLine: args.CommandLine,
		Target:      strings.TrimSpace(args.Target),
		ToolCallID:  tc.ID,
	}
	if args.ReadOnly != nil {
		cmd.ReadOnly = *args.ReadOnly
		cmd.ReadOnlySet = true
	}
	return cmd, nil
}

// ToolName returns the canonical tool name.
func (c ShellCommand) ToolName() string { return ToolShellExecute }

// FormatInvocation renders the command, target and step for humans.
func (c ShellCommand) FormatInvocation(t Translator) string {
	target := c.Target
	if target == "" {
		target = t.T("tool.target.local")
	}
	return t.T("tool.invoke.shell_execute", target, c.CommandLine)
}

// FormatResult renders the invocation plus a localized status.
func (c ShellCommand) FormatResult(outcome ToolOutcome, t Translator) string {
	return formatResult(c.FormatInvocation(t), outcome, t)
}
