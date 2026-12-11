package interactive

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/llaoj/aist/internal/llm"
	sessionpkg "github.com/llaoj/aist/internal/session"
	"github.com/llaoj/aist/internal/tools"
)

type fakeShellExecutor struct {
	requests []ShellCommandRequest
	result   ShellCommandResult
	err      error
}

func (f *fakeShellExecutor) Execute(_ context.Context, req ShellCommandRequest) (ShellCommandResult, error) {
	f.requests = append(f.requests, req)
	result := f.result
	if result.Target == "" {
		result.Target = req.Target.String()
	}
	if result.Command == "" {
		result.Command = req.Command
	}
	if result.Output == "" {
		result.Output = "output for " + req.Target.String()
	}
	return result, f.err
}

type fakeConfirmer struct {
	readOnlyFlags []bool
	decisions     []Decision
}

func (f *fakeConfirmer) ConfirmCommand(_ context.Context, readOnly bool) (Decision, error) {
	f.readOnlyFlags = append(f.readOnlyFlags, readOnly)
	if len(f.decisions) == 0 {
		return DecisionApprove, nil
	}
	decision := f.decisions[0]
	f.decisions = f.decisions[1:]
	return decision, nil
}

func shellCall(id, target, command, commandType string) llm.ToolCall {
	readOnly := "false"
	if commandType == "query" {
		readOnly = "true"
	}
	return llm.ToolCall{
		ID:   id,
		Type: "function",
		Function: llm.FunctionCall{
			Name: tools.ToolShellExecute,
			Arguments: `{"reason":"check",` +
				`"command":"` + command + `","read_only":` + readOnly + `,"target":"` + target + `"}`,
		},
	}
}
func newShellSession(confirmer CommandConfirmer, executor ShellCommandExecutor, calls ...llm.ToolCall) *Session {
	return NewSession(SessionOptions{
		LLM: &scriptedModel{responses: []*llm.CompletionResponse{
			{ToolCalls: calls},
			{Content: "done"},
		}},
		Mode:                 ModeInteractive,
		PromptSet:            staticPrompts{},
		CommandConfirmer:     confirmer,
		ShellCommandExecutor: executor,
	})
}

func lastToolStatus(t *testing.T, s *Session, callID string) sessionpkg.ToolOutcome {
	t.Helper()
	for _, message := range s.sessionManager.DisplayMessages() {
		if message.Role == sessionpkg.RoleTool && message.ToolCallID == callID {
			return message.ToolOutcome
		}
	}
	t.Fatalf("tool status for %s not found", callID)
	return ""
}

func TestShellTargetIsExecutedAndTagged(t *testing.T) {
	confirmer := &fakeConfirmer{}
	executor := &fakeShellExecutor{result: ShellCommandResult{Output: "disk ok"}}
	session := newShellSession(confirmer, executor, shellCall("call-1", "web1", "df -h", "query"))

	if err := session.handleUserTurn("check web1 disk"); err != nil {
		t.Fatalf("handleUserTurn: %v", err)
	}
	if len(executor.requests) != 1 || executor.requests[0].Target.Host() != "web1" {
		t.Fatalf("requests = %+v", executor.requests)
	}
	if len(confirmer.readOnlyFlags) != 1 || !confirmer.readOnlyFlags[0] {
		t.Fatalf("confirmations = %+v", confirmer.readOnlyFlags)
	}
	result := findToolResult(t, ToLLMMessages(session.sessionManager.DisplayMessages()), "call-1")
	for _, want := range []string{"Status: success\nTarget: web1\nExit Code: 0\nCommand: df -h\n\n[Output]\ndisk ok"} {
		if !strings.Contains(result, want) {
			t.Fatalf("result = %q, want %q", result, want)
		}
	}
	if status := lastToolStatus(t, session, "call-1"); status != sessionpkg.ToolOutcomeSuccess {
		t.Fatalf("tool status = %q", status)
	}
}

func TestShellInvalidTargetIsRejectedBeforeExecution(t *testing.T) {
	confirmer := &fakeConfirmer{}
	executor := &fakeShellExecutor{}
	session := newShellSession(confirmer, executor, shellCall("call-2", "-oProxyCommand=evil", "df -h", "query"))

	if err := session.handleUserTurn("check disk"); err != nil {
		t.Fatalf("handleUserTurn: %v", err)
	}
	if len(executor.requests) != 0 || len(confirmer.readOnlyFlags) != 0 {
		t.Fatalf("unexpected execution/confirmation: %+v %+v", executor.requests, confirmer.readOnlyFlags)
	}
	result := findToolResult(t, ToLLMMessages(session.sessionManager.DisplayMessages()), "call-2")
	if !strings.Contains(result, "Invalid target") {
		t.Fatalf("result = %q", result)
	}
	if status := lastToolStatus(t, session, "call-2"); status != sessionpkg.ToolOutcomeSkipped {
		t.Fatalf("tool status = %q", status)
	}
}

func TestQueryCommandsRequireConfirmation(t *testing.T) {
	confirmer := &fakeConfirmer{}
	executor := &fakeShellExecutor{}
	session := newShellSession(confirmer, executor,
		shellCall("q1", "web1", "df -h", "query"),
		shellCall("q2", "web2", "free -m", "query"),
		shellCall("m1", "web1", "systemctl restart nginx", "modify"),
	)

	if err := session.handleUserTurn("check both hosts and restart nginx"); err != nil {
		t.Fatalf("handleUserTurn: %v", err)
	}
	if len(executor.requests) != 3 {
		t.Fatalf("executions = %+v", executor.requests)
	}
	if len(confirmer.readOnlyFlags) != 3 {
		t.Fatalf("confirmations = %+v", confirmer.readOnlyFlags)
	}

	wantReadOnly := []bool{true, true, false}
	for i, want := range wantReadOnly {
		if confirmer.readOnlyFlags[i] != want {
			t.Fatalf("confirmation %d = %v, want %v", i, confirmer.readOnlyFlags[i], want)
		}
	}
}

func TestQueryCommandSkipContinuesToNextQuery(t *testing.T) {
	confirmer := &fakeConfirmer{decisions: []Decision{DecisionSkip, DecisionApprove}}
	executor := &fakeShellExecutor{}
	session := newShellSession(confirmer, executor,
		shellCall("q1", "web1", "df -h", "query"),
		shellCall("q2", "web2", "free -m", "query"),
	)

	if err := session.handleUserTurn("check both hosts"); err != nil {
		t.Fatalf("handleUserTurn: %v", err)
	}
	if len(executor.requests) != 1 || executor.requests[0].Target.Host() != "web2" {
		t.Fatalf("executions = %+v", executor.requests)
	}
	if len(confirmer.readOnlyFlags) != 2 {
		t.Fatalf("confirmations = %+v", confirmer.readOnlyFlags)
	}
}

func TestShellNonZeroExitCodeSucceedsAndRecordsExitCode(t *testing.T) {
	confirmer := &fakeConfirmer{}
	renderer := &outputRecordingRenderer{}
	executor := &fakeShellExecutor{result: ShellCommandResult{ExitCode: 1, Output: "---"}}
	session := NewSession(SessionOptions{
		LLM: &scriptedModel{responses: []*llm.CompletionResponse{
			{ToolCalls: []llm.ToolCall{shellCall("call-grep", "web1", "grep missing /etc/hosts", "query")}},
			{Content: "done"},
		}},
		Mode:                 ModeInteractive,
		PromptSet:            staticPrompts{},
		CommandConfirmer:     confirmer,
		ShellCommandExecutor: executor,
		Renderer:             renderer,
	})

	if err := session.handleUserTurn("search hosts"); err != nil {
		t.Fatalf("handleUserTurn: %v", err)
	}
	if status := lastToolStatus(t, session, "call-grep"); status != sessionpkg.ToolOutcomeSuccess {
		t.Fatalf("tool status = %q, want %q", status, sessionpkg.ToolOutcomeSuccess)
	}
	if renderer.finishedExitCode != 1 || renderer.finishedErr != nil {
		t.Fatalf("finished = (%d, %v), want (1, nil)", renderer.finishedExitCode, renderer.finishedErr)
	}
	result := findToolResult(t, ToLLMMessages(session.sessionManager.DisplayMessages()), "call-grep")
	if !strings.Contains(result, "Exit Code: 1") || strings.Contains(result, "Error:") {
		t.Fatalf("tool result = %q", result)
	}
}

func TestShellFailureReportsToolStatus(t *testing.T) {
	confirmer := &fakeConfirmer{}
	executor := &fakeShellExecutor{result: ShellCommandResult{ExitCode: 255}, err: errors.New("ssh target unreachable: web1")}
	session := newShellSession(confirmer, executor, shellCall("call-3", "web1", "false", "query"))

	if err := session.handleUserTurn("run false"); err != nil {
		t.Fatalf("handleUserTurn: %v", err)
	}
	if status := lastToolStatus(t, session, "call-3"); status != sessionpkg.ToolOutcomeFailed {
		t.Fatalf("tool status = %q", status)
	}
	result := findToolResult(t, ToLLMMessages(session.sessionManager.DisplayMessages()), "call-3")
	want := "Status: failed\nTarget: web1\nError: ssh target unreachable: web1\nCommand: false\n\n[Output]\noutput for web1"
	if result != want {
		t.Fatalf("tool result = %q, want %q", result, want)
	}
}

type outputRecordingRenderer struct {
	noopRenderer
	outputs          []string
	finishedExitCode int
	finishedErr      error
}

func (r *outputRecordingRenderer) RenderExecutionOutput(text string) {
	r.outputs = append(r.outputs, text)
}

func (r *outputRecordingRenderer) RenderExecutionFinished(exitCode int, err error) {
	r.finishedExitCode = exitCode
	r.finishedErr = err
}

func TestStreamedPTYOutputIsNotRenderedTwice(t *testing.T) {
	renderer := &outputRecordingRenderer{}
	executor := &fakeShellExecutor{result: ShellCommandResult{
		Output:         "[sudo] password for ops:\nok\n",
		OutputStreamed: true,
	}}
	session := NewSession(SessionOptions{
		LLM: &scriptedModel{responses: []*llm.CompletionResponse{
			{ToolCalls: []llm.ToolCall{shellCall("call-pty", "local", "sudo rm /usr/local/bin/atomcode", "modify")}},
			{Content: "done"},
		}},
		Mode:                 ModeInteractive,
		PromptSet:            staticPrompts{},
		CommandConfirmer:     &fakeConfirmer{},
		ShellCommandExecutor: executor,
		Renderer:             renderer,
	})

	if err := session.handleUserTurn("remove atomcode"); err != nil {
		t.Fatalf("handleUserTurn: %v", err)
	}
	if len(renderer.outputs) != 0 {
		t.Fatalf("streamed output rendered again: %q", renderer.outputs)
	}
	result := findToolResult(t, ToLLMMessages(session.sessionManager.DisplayMessages()), "call-pty")
	if !strings.Contains(result, "sudo rm /usr/local/bin/atomcode") || !strings.Contains(result, "ok") {
		t.Fatalf("tool result = %q", result)
	}
}

func TestFullScreenTUICommandsAreBlockedBeforeConfirmation(t *testing.T) {
	confirmer := &fakeConfirmer{}
	executor := &fakeShellExecutor{}
	session := newShellSession(confirmer, executor,
		shellCall("tui-edit", "web1", "sudo vim /etc/nginx/nginx.conf", "modify"),
		shellCall("tui-pager", "local", "journalctl -u nginx | less", "query"),
	)

	if err := session.handleUserTurn("edit config and inspect logs"); err != nil {
		t.Fatalf("handleUserTurn: %v", err)
	}
	if len(confirmer.readOnlyFlags) != 0 || len(executor.requests) != 0 {
		t.Fatalf("TUI commands must not reach confirmer or executor: %+v %+v", confirmer.readOnlyFlags, executor.requests)
	}

	messages := ToLLMMessages(session.sessionManager.DisplayMessages())
	editResult := findToolResult(t, messages, "tui-edit")
	if !strings.Contains(editResult, "file_edit") || !strings.Contains(editResult, "sudo=true") {
		t.Fatalf("edit result = %q", editResult)
	}
	pagerResult := findToolResult(t, messages, "tui-pager")
	if !strings.Contains(pagerResult, "--no-pager") {
		t.Fatalf("pager result = %q", pagerResult)
	}
	if status := lastToolStatus(t, session, "tui-edit"); status != sessionpkg.ToolOutcomeSkipped {
		t.Fatalf("tui-edit status = %q", status)
	}
	if status := lastToolStatus(t, session, "tui-pager"); status != sessionpkg.ToolOutcomeSkipped {
		t.Fatalf("tui-pager status = %q", status)
	}
}

type strictValidatingModel struct {
	t         *testing.T
	responses []*llm.CompletionResponse
	index     int
}

func (m *strictValidatingModel) Call(_ context.Context, req llm.CompletionRequest) (*llm.CompletionResponse, error) {
	assertValidWireToolPairing(m.t, req.Messages)
	if m.index >= len(m.responses) {
		return &llm.CompletionResponse{Content: "ok"}, nil
	}
	resp := m.responses[m.index]
	m.index++
	return resp, nil
}

func TestRejectRemainingPersistsAllBatchResultsAndKeepsSubsequentTurnsValid(t *testing.T) {
	confirmer := &fakeConfirmer{decisions: []Decision{DecisionApprove, DecisionRejectRemaining}}
	executor := &fakeShellExecutor{}
	recorder := &turnRecorder{}
	model := &strictValidatingModel{
		t: t,
		responses: []*llm.CompletionResponse{
			{ToolCalls: []llm.ToolCall{
				shellCall("call-1", "local", "netstat -anv", "query"),
				shellCall("call-2", "local", "sudo lsof -nP", "query"),
				shellCall("call-3", "local", "ps aux", "query"),
			}},
			{Content: "根据已经拿到的监听列表，请确认应用名称。"},
			{Content: "已定位到 Now加速。"},
		},
	}
	session := NewSession(SessionOptions{
		LLM:                  model,
		Mode:                 ModeInteractive,
		PromptSet:            staticPrompts{},
		CommandConfirmer:     confirmer,
		ShellCommandExecutor: executor,
		Renderer:             recorder,
	})

	if err := session.handleUserTurn("排查代理端口"); err != nil {
		t.Fatalf("turn 1: %v", err)
	}
	if !recorder.hasNotice("add more details") {
		t.Fatalf("reject hint not rendered: %v", recorder.notices)
	}
	if recorder.turnCompletions != 0 {
		t.Fatalf("turn completions = %d, want 0", recorder.turnCompletions)
	}
	if status := lastToolStatus(t, session, "call-2"); status != sessionpkg.ToolOutcomeRejected {
		t.Fatalf("call-2 status = %q", status)
	}
	if status := lastToolStatus(t, session, "call-3"); status != sessionpkg.ToolOutcomeRejected {
		t.Fatalf("call-3 status = %q", status)
	}

	if err := session.handleUserTurn("Clash 没开，不能用 sudo"); err != nil {
		t.Fatalf("turn 2: %v", err)
	}
	if err := session.handleUserTurn("Now加速"); err != nil {
		t.Fatalf("turn 3: %v", err)
	}
	if model.index != 3 {
		t.Fatalf("model calls = %d, want 3", model.index)
	}
}

func TestLegacySessionWithMissingToolResultsSelfHealsAcrossMultipleTurns(t *testing.T) {
	ctx := context.Background()
	manager := sessionpkg.NewManager(sessionpkg.ManagerOptions{
		Settings: sessionpkg.Settings{CompactionEnabled: false},
	})
	if _, err := manager.Create(ctx); err != nil {
		t.Fatalf("Create: %v", err)
	}
	_, _ = manager.AppendUser(ctx, "initial question")
	_, _ = manager.AppendAssistant(ctx, "", []sessionpkg.ToolCall{
		{ID: "legacy-1", Type: "function", Function: sessionpkg.FunctionCall{Name: tools.ToolShellExecute, Arguments: `{"command":"id","target":"local"}`}},
		{ID: "legacy-2", Type: "function", Function: sessionpkg.FunctionCall{Name: tools.ToolShellExecute, Arguments: `{"command":"whoami","target":"local"}`}},
	}, nil, "p/m")
	_, _ = manager.AppendToolResult(ctx, "legacy-1", "rejected", sessionpkg.ToolOutcomeRejected)

	model := &strictValidatingModel{
		t: t,
		responses: []*llm.CompletionResponse{
			{Content: "first follow-up reply"},
			{Content: "second follow-up reply"},
		},
	}
	session := NewSession(SessionOptions{
		LLM:            model,
		SessionManager: manager,
		Mode:           ModeInteractive,
		PromptSet:      staticPrompts{},
	})

	if err := session.handleUserTurn("first intervention"); err != nil {
		t.Fatalf("first intervention: %v", err)
	}
	if err := session.handleUserTurn("second intervention"); err != nil {
		t.Fatalf("second intervention: %v", err)
	}
}

func TestPrepareShellCommandRejectsMissingReadOnlyAndEmptyCommand(t *testing.T) {
	model := &recordingScriptedModel{
		responses: []*llm.CompletionResponse{
			{ToolCalls: []llm.ToolCall{
				{
					ID:   "call-missing-ro",
					Type: "function",
					Function: llm.FunctionCall{
						Name:      tools.ToolShellExecute,
						Arguments: `{"reason":"bad slip","target":"10.206.99.44","command":"query"}`,
					},
				},
				{
					ID:   "call-empty-cmd",
					Type: "function",
					Function: llm.FunctionCall{
						Name:      tools.ToolShellExecute,
						Arguments: `{"reason":"empty","command":"   ","read_only":true}`,
					},
				},
			}},
			{Content: "Retried cleanly."},
		},
	}
	confirmer := &fakeConfirmer{}
	executor := &fakeShellExecutor{}
	sess := NewSession(SessionOptions{
		LLM:                  model,
		Mode:                 ModeInteractive,
		PromptSet:            staticPrompts{},
		CommandConfirmer:     confirmer,
		ShellCommandExecutor: executor,
	})

	if err := sess.handleUserTurn("check mds"); err != nil {
		t.Fatalf("handleUserTurn: %v", err)
	}
	if len(confirmer.readOnlyFlags) != 0 {
		t.Fatalf("confirmer called %d times, want 0 for malformed tool calls", len(confirmer.readOnlyFlags))
	}
	if len(executor.requests) != 0 {
		t.Fatalf("executor called %d times, want 0", len(executor.requests))
	}
	if status := lastToolStatus(t, sess, "call-missing-ro"); status != sessionpkg.ToolOutcomeFailed {
		t.Fatalf("call-missing-ro status = %q, want failed", status)
	}
	if status := lastToolStatus(t, sess, "call-empty-cmd"); status != sessionpkg.ToolOutcomeFailed {
		t.Fatalf("call-empty-cmd status = %q, want failed", status)
	}
}

func TestShellStepLabelCountsAcrossBatches(t *testing.T) {
	recorder := &historyRecorder{}
	sess := NewSession(SessionOptions{
		LLM: &scriptedModel{responses: []*llm.CompletionResponse{
			{ToolCalls: []llm.ToolCall{
				shellCall("step-1", "web1", "df -h", "query"),
				shellCall("step-2", "web1", "free -m", "query"),
			}},
			{ToolCalls: []llm.ToolCall{shellCall("step-3", "web1", "uptime", "query")}},
			{Content: "done"},
		}},
		Mode:                 ModeInteractive,
		PromptSet:            staticPrompts{},
		Renderer:             recorder,
		CommandConfirmer:     &fakeConfirmer{},
		ShellCommandExecutor: &fakeShellExecutor{result: ShellCommandResult{Output: "ok"}},
	})
	if err := sess.handleUserTurn("check"); err != nil {
		t.Fatalf("handleUserTurn: %v", err)
	}
	want := []string{"1/2", "2/2", "3/3"}
	if len(recorder.shells) != len(want) {
		t.Fatalf("shells = %+v, want %d", recorder.shells, len(want))
	}
	for i, label := range want {
		if recorder.shells[i].stepLabel != label {
			t.Fatalf("shell[%d] stepLabel = %q, want %q", i, recorder.shells[i].stepLabel, label)
		}
	}
}
