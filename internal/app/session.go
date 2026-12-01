package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/fatih/color"
	"github.com/llaoj/aist/internal/executor"
	"github.com/llaoj/aist/internal/fileedit"
	"github.com/llaoj/aist/internal/i18n"
	"github.com/llaoj/aist/internal/interactive"
	"github.com/llaoj/aist/internal/tools"
	"github.com/llaoj/aist/internal/ui"
)

// terminalRenderer is the terminal implementation of interactive.Renderer.
type terminalRenderer struct {
	translator  *i18n.I18n
	upgradeHint string
}

func (r terminalRenderer) RenderWelcome(version string) {
	ui.PrintWelcome(
		r.translator.T("interactive.welcome"),
		version,
		r.translator.T("interactive.exit_hint"),
		r.upgradeHint,
	)
}

func (r terminalRenderer) RenderUserMessage(text string) {
	text = ui.SanitizeTerminalOutput(strings.TrimRight(text, "\r\n"))
	fmt.Printf("%s:\n%s\n", r.translator.T("interactive.user_label"), text)
	ui.PrintRegionEnd()
}

func (r terminalRenderer) RenderAssistantMessage(content string) {
	if content == "" {
		return
	}
	content = ui.RenderThinkContent(content, r.translator.T("interactive.think_content"))
	content = strings.TrimSpace(content)
	content = ui.RemoveBlankLines(ui.RenderMarkdown(content))
	content = ui.SanitizeTerminalOutput(content)
	if content == "" {
		return
	}
	fmt.Printf("AI:\n%s\n", content)
	ui.PrintRegionEnd()
}

func (r terminalRenderer) RenderShellCommand(stepIndex string, cmd tools.ShellCommand) {
	ui.PrintShellCommand(stepIndex, cmd, r.translator)
}

func (r terminalRenderer) RenderFileChange(change *fileedit.Change) {
	color.Red("%s:", r.translator.T("interactive.file_change"))
	if change.Reason != "" {
		color.Red("%s: %s", r.translator.T("interactive.file_change_reason"), change.Reason)
	}
	color.Red("%s: %s", r.translator.T("interactive.file_change_target"), change.LocationLabel())
	if diff := strings.TrimRight(change.Diff, "\n"); diff != "" {
		fmt.Println(ui.ColorizeDiff(diff))
	}
	ui.PrintRegionEnd()
}

func (r terminalRenderer) RenderExecutionOutput(text string) {
	text = ui.SanitizeTerminalOutput(strings.TrimRight(text, "\r\n"))
	if text == "" {
		return
	}
	fmt.Println(text)
}

func (r terminalRenderer) RenderExecutionOutputHeader(string) {
	fmt.Printf("%s:\n", r.translator.T("interactive.execution_output"))
}

func (r terminalRenderer) RenderExecutionFinished(exitCode int, err error) {
	fmt.Println()
	if err != nil {
		color.Red(r.translator.T("executor.execute_failed", r.renderExecutionError(err)))
	} else if exitCode != 0 {
		color.Green(r.translator.T("executor.execute_success_exit_code", exitCode))
	} else {
		color.Green(r.translator.T("executor.execute_success"))
	}
	ui.PrintRegionEnd()
}

func (r terminalRenderer) renderExecutionError(err error) string {
	var timeoutErr *executor.TimeoutError
	if errors.As(err, &timeoutErr) {
		return r.translator.T("executor.command_timeout", timeoutErr.Timeout)
	}
	var stuckErr *executor.StuckExitError
	if errors.As(err, &stuckErr) {
		return r.translator.T("executor.command_stuck_exit", stuckErr.Grace)
	}
	var sshErr *executor.SSHUnreachableError
	if errors.As(err, &sshErr) {
		return r.translator.T("executor.ssh_unreachable", sshErr.Host)
	}
	if errors.Is(err, context.Canceled) {
		return r.translator.T("executor.command_canceled")
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return r.translator.T("executor.command_deadline_exceeded")
	}
	return err.Error()
}

func (r terminalRenderer) RenderNotice(level interactive.NoticeLevel, message string) {
	message = strings.TrimRight(message, "\n")
	switch level {
	case interactive.NoticeLevelError:
		color.Red("%s", r.translator.T("error.general", message))
	case interactive.NoticeLevelWarning:
		color.Yellow("%s", message)
	case interactive.NoticeLevelSuccess:
		color.Green("%s", message)
	default:
		fmt.Println(message)
	}
	ui.PrintRegionEnd()
}

func (r terminalRenderer) RenderInterruptedNotice() {
	color.Yellow(r.translator.T("interactive.esc_interrupt"))
	ui.PrintRegionEnd()
}

func (r terminalRenderer) RenderBlacklistNotice(pattern string) {
	color.Red(r.translator.T("executor.blacklisted", pattern))
	fmt.Println(r.translator.T("executor.blacklist_hint"))
	ui.PrintRegionEnd()
}

func (r terminalRenderer) RenderTurnComplete() {
	color.Green(r.translator.T("interactive.turn_complete"))
	ui.PrintRegionEnd()
}

func (r terminalRenderer) RenderHistoryHeader(text string) {
	color.New(color.Faint).Printf("─────── %s ───────\n", text)
	ui.PrintRegionEnd()
}

func (r terminalRenderer) RenderToolSummary(text string) {
	fmt.Printf("[%s] %s\n", r.translator.T("tool.history.prefix"), ui.SanitizeTerminalOutput(text))
	ui.PrintRegionEnd()
}

func (r terminalRenderer) Sync() {
	_ = os.Stdout.Sync()
}

// terminalInput is the bubbletea-backed user input adapter.
type terminalInput struct {
	translator *i18n.I18n
}

func (i terminalInput) ReadInput() (string, error) {
	input, err := ui.PromptEditor(
		i.translator.T("interactive.input_prompt"),
		i.translator.T("interactive.input_key_hint"),
		i.translator.T("interactive.ctrl_c_confirm_exit"),
	)
	if errors.Is(err, ui.ErrInterrupted) {
		return "", interactive.ErrInterrupted
	}
	return input, err
}

// terminalConfirmer adapts the selection widget to command confirmation policy.
type terminalConfirmer struct {
	translator *i18n.I18n
	promptFn   func(prompt string, translator *i18n.I18n) (ui.ConfirmDecision, error)
}

func (c terminalConfirmer) ConfirmCommand(ctx context.Context, readOnly bool) (interactive.Decision, error) {
	if err := ctx.Err(); err != nil {
		return interactive.DecisionSkip, err
	}

	decision, err := c.ask(c.translator.T("executor.execute_prompt"))
	if err != nil {
		return decision, err
	}
	if decision != interactive.DecisionApprove {
		return decision, nil
	}

	if !readOnly {
		decision, err = c.ask(c.translator.T("executor.modify_warning"))
		if err != nil {
			return decision, err
		}
		if decision != interactive.DecisionApprove {
			return decision, nil
		}
		return interactive.DecisionApprove, nil
	}
	return decision, nil
}

func (c terminalConfirmer) ask(prompt string) (interactive.Decision, error) {
	promptFn := c.promptFn
	if promptFn == nil {
		promptFn = ui.PromptCommandConfirm
	}
	result, err := promptFn(prompt, c.translator)
	if err != nil {
		if errors.Is(err, ui.ErrInterrupted) {
			return interactive.DecisionSkip, interactive.ErrInterrupted
		}
		return interactive.DecisionSkip, err
	}
	switch result {
	case ui.ConfirmApprove:
		return interactive.DecisionApprove, nil
	case ui.ConfirmRejectRemaining:
		return interactive.DecisionRejectRemaining, nil
	default:
		return interactive.DecisionSkip, nil
	}
}

// terminalQuestionPrompter adapts PromptSelect + PromptEditor for ask_user.
type terminalQuestionPrompter struct {
	translator *i18n.I18n
	selectFn   func(prompt, keyHint, confirmExitHint string, options []string) (int, error)
	editorFn   func(prompt, keyHint, confirmExitHint string) (string, error)
}

func (p terminalQuestionPrompter) AskUser(ctx context.Context, req tools.AskUserArgs) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}

	labels := make([]string, 0, len(req.Options)+1)
	for _, opt := range req.Options {
		label := sanitizeSingleLine(opt.Label)
		desc := sanitizeSingleLine(opt.Description)
		if desc != "" {
			labels = append(labels, fmt.Sprintf("%s - %s", label, desc))
		} else {
			labels = append(labels, label)
		}
	}
	labels = append(labels, p.translator.T("ask_user.other_option"))

	selectFn := p.selectFn
	if selectFn == nil {
		selectFn = ui.PromptSelect
	}
	editorFn := p.editorFn
	if editorFn == nil {
		editorFn = ui.PromptCancelableEditor
	}
	question := ui.SanitizeTerminalOutput(req.Question)
	selectKeyHint := p.translator.T("ask_user.key_hint")
	customPrompt := p.translator.T("ask_user.custom_prompt")
	customKeyHint := p.translator.T("ask_user.custom_key_hint")
	confirmExitHint := p.translator.T("interactive.ctrl_c_confirm_exit")

	for {
		idx, err := selectFn(question, selectKeyHint, confirmExitHint, labels)
		if err != nil {
			if errors.Is(err, ui.ErrInterrupted) {
				return "", interactive.ErrInterrupted
			}
			return "", err
		}
		if idx >= 0 && idx < len(req.Options) {
			return req.Options[idx].Label, nil
		}

		for {
			answer, err := editorFn(customPrompt, customKeyHint, confirmExitHint)
			if err != nil {
				if errors.Is(err, ui.ErrCanceled) {
					break
				}
				if errors.Is(err, ui.ErrInterrupted) {
					return "", interactive.ErrInterrupted
				}
				return "", err
			}
			if trimmed := strings.TrimSpace(answer); trimmed != "" {
				return trimmed, nil
			}
		}
	}
}

func sanitizeSingleLine(text string) string {
	clean := ui.SanitizeTerminalOutput(text)
	var parts []string
	for _, line := range strings.FieldsFunc(clean, func(r rune) bool {
		return r == '\r' || r == '\n'
	}) {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			parts = append(parts, trimmed)
		}
	}
	return strings.Join(parts, " ")
}
