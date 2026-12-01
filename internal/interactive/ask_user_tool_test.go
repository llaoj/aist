package interactive

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/llaoj/aist/internal/i18n"
	"github.com/llaoj/aist/internal/llm"
	sessionpkg "github.com/llaoj/aist/internal/session"
	"github.com/llaoj/aist/internal/tools"
)

type fakeQuestionPrompter struct {
	requests []tools.AskUserArgs
	answer   string
	err      error
}

func (f *fakeQuestionPrompter) AskUser(_ context.Context, req tools.AskUserArgs) (string, error) {
	f.requests = append(f.requests, req)
	return f.answer, f.err
}

func TestAskUserReturnsAnswerAndReplaysCleanly(t *testing.T) {
	model := &recordingScriptedModel{
		responses: []*llm.CompletionResponse{
			{ToolCalls: []llm.ToolCall{{
				ID:   "ask-1",
				Type: "function",
				Function: llm.FunctionCall{
					Name:      tools.ToolAskUser,
					Arguments: `{"question":"优先处理哪个方案？","options":[{"label":"重启 nginx","description":"最快恢复"},{"label":"先查日志"}]}`,
				},
			}}},
			{Content: "好的，按你的选择先查日志。", Model: "p/m"},
		},
	}
	prompter := &fakeQuestionPrompter{answer: "先查日志"}
	manager := sessionpkg.NewManager(sessionpkg.ManagerOptions{
		Settings: sessionpkg.Settings{CompactionEnabled: false},
	})
	_, _ = manager.Create(context.Background())

	sess := NewSession(SessionOptions{
		LLM:                  model,
		SessionManager:       manager,
		Translator:           i18n.New("zh"),
		Mode:                 ModeInteractive,
		PromptSet:            staticPrompts{},
		UserQuestionPrompter: prompter,
		Renderer:             &turnRecorder{},
	})

	if err := sess.handleUserTurn("网站 502 了"); err != nil {
		t.Fatalf("handleUserTurn: %v", err)
	}
	if len(prompter.requests) != 1 || prompter.requests[0].Question != "优先处理哪个方案？" {
		t.Fatalf("prompter requests = %+v", prompter.requests)
	}
	result := findToolResult(t, ToLLMMessages(manager.DisplayMessages()), "ask-1")
	if !strings.Contains(result, "Question: 优先处理哪个方案？") || !strings.Contains(result, "Answer: 先查日志") {
		t.Fatalf("tool result = %q", result)
	}

	replayRec := &historyRecorder{}
	replayed := NewSession(SessionOptions{
		LLM:            model,
		SessionManager: manager,
		Translator:     i18n.New("zh"),
		Mode:           ModeInteractive,
		Renderer:       replayRec,
	})
	replayed.ReplayHistory()
	if len(replayRec.tools) != 1 || replayRec.tools[0] != "询问: 优先处理哪个方案？ -> 先查日志" {
		t.Fatalf("replayed tool summaries = %+v", replayRec.tools)
	}
}

func TestAskUserInvalidArgsAndInterrupt(t *testing.T) {
	t.Run("invalid args fail without prompting", func(t *testing.T) {
		model := &recordingScriptedModel{
			responses: []*llm.CompletionResponse{
				{ToolCalls: []llm.ToolCall{{
					ID:   "ask-bad",
					Type: "function",
					Function: llm.FunctionCall{
						Name:      tools.ToolAskUser,
						Arguments: `{"question":"only one","options":[{"label":"a"}]}`,
					},
				}}},
				{Content: "done"},
			},
		}
		prompter := &fakeQuestionPrompter{answer: "should-not-run"}
		sess := NewSession(SessionOptions{
			LLM:                  model,
			Mode:                 ModeInteractive,
			PromptSet:            staticPrompts{},
			UserQuestionPrompter: prompter,
		})
		if err := sess.handleUserTurn("test"); err != nil {
			t.Fatalf("handleUserTurn: %v", err)
		}
		if len(prompter.requests) != 0 {
			t.Fatalf("prompter called %d times, want 0", len(prompter.requests))
		}
		if status := lastToolStatus(t, sess, "ask-bad"); status != sessionpkg.ToolOutcomeFailed {
			t.Fatalf("status = %q, want failed", status)
		}
	})

	t.Run("interrupt exits cleanly", func(t *testing.T) {
		model := &recordingScriptedModel{
			responses: []*llm.CompletionResponse{
				{ToolCalls: []llm.ToolCall{{
					ID:   "ask-int",
					Type: "function",
					Function: llm.FunctionCall{
						Name:      tools.ToolAskUser,
						Arguments: `{"question":"choose","options":[{"label":"A"},{"label":"B"}]}`,
					},
				}}},
			},
		}
		prompter := &fakeQuestionPrompter{err: ErrInterrupted}
		sess := NewSession(SessionOptions{
			LLM:                  model,
			Mode:                 ModeInteractive,
			PromptSet:            staticPrompts{},
			UserQuestionPrompter: prompter,
		})
		if err := sess.handleUserTurn("test"); !errors.Is(err, ErrInterrupted) {
			t.Fatalf("err = %v, want ErrInterrupted", err)
		}
	})
}
