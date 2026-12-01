package app

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/fatih/color"
	"github.com/llaoj/aist/internal/executor"
	"github.com/llaoj/aist/internal/fileedit"
	"github.com/llaoj/aist/internal/i18n"
	"github.com/llaoj/aist/internal/interactive"
	"github.com/llaoj/aist/internal/memory"
	"github.com/llaoj/aist/internal/target"
	"github.com/llaoj/aist/internal/tools"
	"github.com/llaoj/aist/internal/ui"
)

func captureOutput(t *testing.T, fn func()) string {
	t.Helper()

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	oldStdout := os.Stdout
	oldColorOutput := color.Output
	os.Stdout = w
	color.Output = w

	fn()

	_ = w.Close()
	os.Stdout = oldStdout
	color.Output = oldColorOutput

	var buf bytes.Buffer
	if _, err := io.Copy(&buf, r); err != nil {
		t.Fatalf("read captured output: %v", err)
	}
	_ = r.Close()
	return buf.String()
}

func TestTerminalRendererRegionsHaveSingleBlankLine(t *testing.T) {
	renderer := terminalRenderer{translator: i18n.New("en")}

	out := captureOutput(t, func() {
		renderer.RenderWelcome("dev")
		renderer.RenderUserMessage("hello")
		renderer.RenderAssistantMessage("line one\n\nline two\n\n\nline three")
		renderer.RenderShellCommand("1/1", tools.ShellCommand{
			Target:      "local",
			CommandLine: "uptime",
			Reason:      "check load",
			ReadOnly:    true,
			ReadOnlySet: true,
		})
		renderer.RenderExecutionOutputHeader("local")
		renderer.RenderExecutionOutput("output")
		renderer.RenderExecutionFinished(0, nil)
	})

	if strings.Contains(out, "\n\n\n") {
		t.Fatalf("regions produced more than one blank line:\n%q", out)
	}
	for _, want := range []string{
		"User:\nhello\n",
		"AI:\nline one\nline two\nline three\n",
		"Read-only command:\n1/1. check load\n[local] $ uptime\n",
		"Execution output:\noutput\n\n✓ Execution successful\n",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in output:\n%s", want, out)
		}
	}
}

func TestMemoryNotifierEndsRegionInGreen(t *testing.T) {
	oldNoColor := color.NoColor
	color.NoColor = false
	defer func() { color.NoColor = oldNoColor }()

	notifier := memoryNotifier{translator: i18n.New("en")}
	out := captureOutput(t, func() {
		notifier.MemoryChanged(context.Background(), memory.ChangeResult{
			Entry:     memory.Entry{Name: "hosts", Summary: "aliases"},
			Operation: memory.ChangeOperationAppend,
		})
	})

	plain := ansi.Strip(out)
	if !strings.HasSuffix(plain, "\n\n") || strings.HasSuffix(plain, "\n\n\n") {
		t.Fatalf("memory notification must end with exactly one blank line: %q", out)
	}
	if !strings.Contains(plain, "✓ Updated Memory: hosts — aliases") {
		t.Fatalf("missing memory notification: %q", out)
	}
	if !strings.Contains(out, "\x1b[32m") {
		t.Fatalf("memory notification is not green: %q", out)
	}
}

func TestRenderFileChangeHighlightsHeaderInRed(t *testing.T) {
	oldNoColor := color.NoColor
	color.NoColor = false
	defer func() { color.NoColor = oldNoColor }()

	tgt, err := target.New("web1")
	if err != nil {
		t.Fatalf("target.New: %v", err)
	}
	renderer := terminalRenderer{translator: i18n.New("zh")}
	out := captureOutput(t, func() {
		renderer.RenderFileChange(&fileedit.Change{
			Target:  tgt,
			Path:    "/etc/nginx/nginx.conf",
			Reason:  "调大限流阈值",
			UseSudo: true,
			Diff:    "--- web1:/etc/nginx/nginx.conf\n+++ web1:/etc/nginx/nginx.conf\n-rate=1r/s\n+rate=20r/s\n",
		})
	})

	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	if len(lines) < 3 {
		t.Fatalf("unexpected lines: %q", out)
	}
	for i, wantPlain := range []string{
		"文件修改:",
		"原因: 调大限流阈值",
		"目标: [web1] /etc/nginx/nginx.conf (sudo)",
	} {
		if gotPlain := ansi.Strip(lines[i]); gotPlain != wantPlain {
			t.Fatalf("line %d plain = %q, want %q", i, gotPlain, wantPlain)
		}
		if !strings.Contains(lines[i], "\x1b[31m") {
			t.Fatalf("line %d is not colored red: %q", i, lines[i])
		}
	}
}

func TestTerminalConfirmerOmitsCommandLineInPrompt(t *testing.T) {
	var prompts []string
	confirmer := terminalConfirmer{
		translator: i18n.New("zh"),
		promptFn: func(prompt string, _ *i18n.I18n) (ui.ConfirmDecision, error) {
			prompts = append(prompts, prompt)
			return ui.ConfirmApprove, nil
		},
	}

	decision, err := confirmer.ConfirmCommand(context.Background(), false)
	if err != nil {
		t.Fatalf("ConfirmCommand: %v", err)
	}
	if decision != interactive.DecisionApprove {
		t.Fatalf("decision = %v, want %v", decision, interactive.DecisionApprove)
	}
	if len(prompts) != 2 {
		t.Fatalf("prompts = %q, want 2 prompts", prompts)
	}
	if prompts[0] != "是否执行此命令?" {
		t.Fatalf("first prompt = %q, want %q", prompts[0], "是否执行此命令?")
	}
	if prompts[1] != "警告: 该命令将修改服务器状态，是否确定执行?" {
		t.Fatalf("second prompt = %q, want %q", prompts[1], "警告: 该命令将修改服务器状态，是否确定执行?")
	}
}

func TestTerminalRendererExecutionFinishedLocalized(t *testing.T) {
	oldNoColor := color.NoColor
	color.NoColor = false
	defer func() { color.NoColor = oldNoColor }()

	cases := []struct {
		lang      string
		exitCode  int
		err       error
		wantText  string
		wantColor string
	}{
		{lang: "zh", exitCode: 0, wantText: "✓ 执行成功", wantColor: "\x1b[32m"},
		{lang: "zh", exitCode: 1, wantText: "✓ 执行成功 (退出码: 1)", wantColor: "\x1b[32m"},
		{lang: "zh", exitCode: 124, err: &executor.TimeoutError{Timeout: 30 * time.Minute}, wantText: "✗ 执行失败: 命令执行超时 (30m0s)，已终止执行", wantColor: "\x1b[31m"},
		{lang: "zh", exitCode: 137, err: &executor.StuckExitError{Grace: 5 * time.Second}, wantText: "✗ 执行失败: 命令输出结束后 5s 内未退出，已终止执行", wantColor: "\x1b[31m"},
		{lang: "zh", exitCode: 255, err: &executor.SSHUnreachableError{Host: "198.51.100.48"}, wantText: "✗ 执行失败: SSH 连接失败，请使用 `ssh 198.51.100.48` 检查连接配置", wantColor: "\x1b[31m"},
		{lang: "zh", exitCode: 0, err: context.Canceled, wantText: "✗ 执行失败: 命令已取消", wantColor: "\x1b[31m"},
		{lang: "en", exitCode: 0, wantText: "✓ Execution successful", wantColor: "\x1b[32m"},
		{lang: "en", exitCode: 1, wantText: "✓ Execution successful (exit code: 1)", wantColor: "\x1b[32m"},
		{lang: "en", exitCode: 124, err: &executor.TimeoutError{Timeout: 30 * time.Minute}, wantText: "✗ Execution failed: command timed out after 30m0s and was terminated", wantColor: "\x1b[31m"},
		{lang: "en", exitCode: 137, err: &executor.StuckExitError{Grace: 5 * time.Second}, wantText: "✗ Execution failed: command did not exit within 5s after its output ended and was terminated", wantColor: "\x1b[31m"},
		{lang: "en", exitCode: 255, err: &executor.SSHUnreachableError{Host: "198.51.100.48"}, wantText: "✗ Execution failed: SSH connection failed; verify access with `ssh 198.51.100.48`", wantColor: "\x1b[31m"},
		{lang: "en", exitCode: 0, err: errors.New("fork/exec failed"), wantText: "✗ Execution failed: fork/exec failed", wantColor: "\x1b[31m"},
	}

	for _, tc := range cases {
		renderer := terminalRenderer{translator: i18n.New(tc.lang)}
		out := captureOutput(t, func() {
			renderer.RenderExecutionFinished(tc.exitCode, tc.err)
		})
		plain := ansi.Strip(out)
		if strings.TrimSpace(plain) != tc.wantText {
			t.Fatalf("lang=%s code=%d err=%v: got %q, want %q", tc.lang, tc.exitCode, tc.err, strings.TrimSpace(plain), tc.wantText)
		}
		if !strings.Contains(out, tc.wantColor) {
			t.Fatalf("lang=%s code=%d err=%v: missing ANSI color %q in %q", tc.lang, tc.exitCode, tc.err, tc.wantColor, out)
		}
	}
}

func TestTerminalRendererSanitizesControlSequencesAcrossAllOutputs(t *testing.T) {
	renderer := terminalRenderer{translator: i18n.New("zh")}
	out := captureOutput(t, func() {
		renderer.RenderUserMessage("\x1b[?3h用户提问\x1b[8;40;120t")
		renderer.RenderExecutionOutput("\x1b[?3l\x1b[32m正常日志\x1b[0m\x1bc")
		renderer.RenderAssistantMessage("**结论**：\x1b[8;50;132t一切正常\x1b]0;hijack\x07")
		renderer.RenderToolSummary("询问: \x1b[?3h检查哪台\x1b]0;hijack\x07 -> web1")
	})

	for _, forbidden := range []string{"\x1b[?3h", "\x1b[?3l", "\x1b[8;", "\x1bc", "\x1b]0;"} {
		if strings.Contains(out, forbidden) {
			t.Fatalf("rendered output leaked dangerous control sequence %q: %q", forbidden, out)
		}
	}
	for _, want := range []string{"用户提问", "\x1b[32m正常日志\x1b[0m", "结论", "一切正常", "[工具] 询问: 检查哪台 -> web1"} {
		if !strings.Contains(out, want) {
			t.Fatalf("rendered output missing %q: %q", want, out)
		}
	}
}

func TestTerminalQuestionPrompterSelectAndCustomInput(t *testing.T) {
	req := tools.AskUserArgs{
		Question: "选择排查目标",
		Options: []tools.AskUserOption{
			{Label: "web1", Description: "502 最多"},
			{Label: "web2"},
		},
	}

	t.Run("picks preset option", func(t *testing.T) {
		var gotOptions []string
		prompter := terminalQuestionPrompter{
			translator: i18n.New("zh"),
			selectFn: func(prompt, keyHint, confirmExitHint string, options []string) (int, error) {
				gotOptions = options
				return 0, nil
			},
		}
		answer, err := prompter.AskUser(context.Background(), req)
		if err != nil {
			t.Fatalf("AskUser: %v", err)
		}
		if answer != "web1" {
			t.Fatalf("answer = %q, want web1", answer)
		}
		if len(gotOptions) != 3 || gotOptions[0] != "web1 - 502 最多" || gotOptions[1] != "web2" || gotOptions[2] != "其他（自行输入）" {
			t.Fatalf("options = %+v", gotOptions)
		}
	})

	t.Run("sanitizes option control sequences and collapses newlines", func(t *testing.T) {
		var gotOptions []string
		prompter := terminalQuestionPrompter{
			translator: i18n.New("zh"),
			selectFn: func(prompt, keyHint, confirmExitHint string, options []string) (int, error) {
				gotOptions = options
				return 0, nil
			},
		}
		dirtyReq := tools.AskUserArgs{
			Question: "选择\x1b[?3h目标",
			Options: []tools.AskUserOption{
				{Label: "web1\x1b]0;hijack\x07\n主机", Description: "502 最多\r\n  优先排查"},
				{Label: "web2"},
			},
		}
		if _, err := prompter.AskUser(context.Background(), dirtyReq); err != nil {
			t.Fatalf("AskUser: %v", err)
		}
		if gotOptions[0] != "web1 主机 - 502 最多 优先排查" {
			t.Fatalf("sanitized option = %q, want %q", gotOptions[0], "web1 主机 - 502 最多 优先排查")
		}
	})

	t.Run("esc in custom editor returns to options with hint", func(t *testing.T) {
		selectChoices := []int{2, 1}
		var gotKeyHint string
		prompter := terminalQuestionPrompter{
			translator: i18n.New("zh"),
			selectFn: func(string, string, string, []string) (int, error) {
				next := selectChoices[0]
				selectChoices = selectChoices[1:]
				return next, nil
			},
			editorFn: func(_ string, keyHint string, _ string) (string, error) {
				gotKeyHint = keyHint
				return "", ui.ErrCanceled
			},
		}
		answer, err := prompter.AskUser(context.Background(), req)
		if err != nil {
			t.Fatalf("AskUser back to options: %v", err)
		}
		if answer != "web2" {
			t.Fatalf("answer = %q, want web2", answer)
		}
		if gotKeyHint != "Enter 提交 · Esc 返回选项 · Ctrl+C 退出" {
			t.Fatalf("custom keyHint = %q", gotKeyHint)
		}
	})

	t.Run("picks custom other option and skips blank input", func(t *testing.T) {
		inputs := []string{"   ", "  只看 web3  "}
		prompter := terminalQuestionPrompter{
			translator: i18n.New("zh"),
			selectFn: func(string, string, string, []string) (int, error) {
				return 2, nil
			},
			editorFn: func(string, string, string) (string, error) {
				next := inputs[0]
				inputs = inputs[1:]
				return next, nil
			},
		}
		answer, err := prompter.AskUser(context.Background(), req)
		if err != nil {
			t.Fatalf("AskUser custom: %v", err)
		}
		if answer != "只看 web3" {
			t.Fatalf("answer = %q, want 只看 web3", answer)
		}
	})

	t.Run("maps ui.ErrInterrupted to interactive.ErrInterrupted", func(t *testing.T) {
		prompter := terminalQuestionPrompter{
			translator: i18n.New("zh"),
			selectFn: func(string, string, string, []string) (int, error) {
				return 0, ui.ErrInterrupted
			},
		}
		if _, err := prompter.AskUser(context.Background(), req); !errors.Is(err, interactive.ErrInterrupted) {
			t.Fatalf("err = %v, want interactive.ErrInterrupted", err)
		}
	})
}

func TestFormatUpgradeHintAndWelcomeBanner(t *testing.T) {
	zh := i18n.New("zh")
	if got := formatUpgradeHint(zh, "v0.7.10", "v0.7.12", "https://aistrun.cc/"); got != "发现新版本 v0.7.12，运行以下命令升级:\ncurl -fL -# https://aistrun.cc/run.sh | sh" {
		t.Fatalf("zh upgrade hint = %q", got)
	}
	en := i18n.New("en")
	if got := formatUpgradeHint(en, "v0.7.10", "v0.7.12", "https://aistrun.cc"); got != "New version v0.7.12 available, run to upgrade:\ncurl -fL -# https://aistrun.cc/run.sh | sh" {
		t.Fatalf("en upgrade hint = %q", got)
	}
	for _, tc := range []struct {
		name   string
		client string
		server string
		url    string
	}{
		{"equal", "v0.7.12", "v0.7.12", "https://aistrun.cc"},
		{"older server", "v0.7.12", "v0.7.11", "https://aistrun.cc"},
		{"dev build", "unknown", "v0.7.12", "https://aistrun.cc"},
		{"empty server url", "v0.7.10", "v0.7.12", ""},
	} {
		if got := formatUpgradeHint(zh, tc.client, tc.server, tc.url); got != "" {
			t.Fatalf("%s: expected empty hint, got %q", tc.name, got)
		}
	}

	oldNoColor := color.NoColor
	color.NoColor = false
	defer func() { color.NoColor = oldNoColor }()

	hint := formatUpgradeHint(zh, "v0.7.10", "v0.7.12", "https://aistrun.cc")
	withHint := captureOutput(t, func() {
		(terminalRenderer{translator: zh, upgradeHint: hint}).RenderWelcome("v0.7.10")
	})
	if !strings.Contains(withHint, "---\n\n\x1b[33m") {
		t.Fatalf("expected upgrade hint as a separate yellow block after banner, got %q", withHint)
	}
	for _, line := range strings.Split(hint, "\n") {
		if !strings.Contains(withHint, "\x1b[33m"+line) {
			t.Fatalf("expected yellow upgrade hint line %q in welcome banner, got %q", line, withHint)
		}
	}
	plainWithHint := ansi.Strip(withHint)
	if !strings.HasSuffix(plainWithHint, "\n\n") || strings.Contains(plainWithHint, "\n\n\n") {
		t.Fatalf("welcome banner with hint must have single blank lines around regions: %q", withHint)
	}

	withoutHint := captureOutput(t, func() {
		(terminalRenderer{translator: zh}).RenderWelcome("v0.7.12")
	})
	if strings.Contains(withoutHint, "run.sh") {
		t.Fatalf("unexpected upgrade hint when empty: %q", withoutHint)
	}
}
