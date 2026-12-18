package runtime

import (
	"context"

	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/protocol"
)

func (s *ChatSession) HookEntries() []domain.HookListEntry { return s.runtime.HookEntries() }
func (s *ChatSession) ResolveHookTrust(ctx context.Context, turn domain.TurnID, request protocol.HookTrustRequestedPayload, decision protocol.HookTrustDecision) error {
	response, err := protocol.NewHookTrustResponse(s.runtime.sessionID, s.runtime.threadID, turn, request, decision)
	if err != nil {
		return err
	}
	command, err := protocol.NewResolveHookTrustCommand(s.requestID("host-hook-trust"), response)
	if err != nil {
		return err
	}
	result, err := s.loop.Submit(ctx, command)
	if err != nil {
		return err
	}
	if result.Status() != protocol.CommandStatusAccepted {
		return fault.New(fault.CodeInvalidInput, "hook trust response rejected")
	}
	return nil
}

// MarkHookExit 仅标记主动退出；清理与结束事件仍由控制所有者按序完成。
func (s *ChatSession) MarkHookExit() {
	if s.Live() {
		s.runtime.retireHooks("exit")
	}
}
