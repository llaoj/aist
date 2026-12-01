package interactive

import (
	"context"
	"strings"

	"github.com/llaoj/aist/internal/llm"
	"github.com/llaoj/aist/internal/tools"
)

func (s *Session) handleAskUser(ctx context.Context, call llm.ToolCall) error {
	args, parseErr := tools.ParseAskUserArgs(call.Function.Arguments)
	if parseErr != nil {
		s.appendToolReport(ctx, call.ID, tools.ToolOutcomeFailed, "",
			resultField("Error", "invalid ask_user arguments: "+parseErr.Error()),
			resultField("Detail", "Provide a non-empty question and 2 to 5 options with non-empty labels."),
		)
		return nil
	}
	if s.userQuestionPrompter == nil {
		s.appendToolReport(ctx, call.ID, tools.ToolOutcomeSkipped, "",
			resultField("Question", args.Question),
			resultField("Detail", "User prompting is unavailable."),
		)
		return nil
	}

	answer, err := s.userQuestionPrompter.AskUser(ctx, args)
	if err != nil {
		return err
	}

	s.autoToolCalls = 0
	answer = strings.TrimSpace(answer)
	s.appendToolReport(ctx, call.ID, tools.ToolOutcomeSuccess, "",
		resultField("Question", args.Question),
		resultField("Answer", answer),
	)
	return nil
}
