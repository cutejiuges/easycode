package provider

import (
	"bytes"
	"context"
	"errors"
	"strings"

	"easycode/internal/domain"
)

// AgentProjector 对有效终结采样返回原始正文。空正文表示无可交付结论，引用错误单独返回。
type AgentProjector interface {
	ProjectAgentAnswer(domain.AssistantSampleReference) (string, error)
}

// ProjectAgentAnswer 核对引用后才交给本族选择可见正文，保留原始空白和换行。
func ProjectAgentAnswer[E nativeWindowEntry[E]](history *NativeHistory[E], ref domain.AssistantSampleReference, answer func(E) string) (string, error) {
	entry, ok := LatestNativeAssistantSample(history, ref)
	if !ok {
		return "", errors.New("invalid subagent sample reference")
	}
	text := answer(entry)
	if strings.TrimSpace(text) == "" {
		return "", nil
	}
	return text, nil
}

type storedAgent[E nativeReplayEntry[E]] struct {
	history NativeHistory[E]
	answer  func(E) string
}

func (s *storedAgent[E]) ProjectAgentAnswer(ref domain.AssistantSampleReference) (string, error) {
	return ProjectAgentAnswer(&s.history, ref, s.answer)
}

// RestoreAgentHistory 只读核验字面任务，再复用本族原生回放。仅有私有起点时没有输入可校验。
func RestoreAgentHistory[E nativeReplayEntry[E], C any](
	ctx context.Context, model string, records []RestoreRecord, prompt string,
	rules NativeSequenceRules[E, C], codec NativeReplayCodec[E, C],
	user func(domain.InputAssociation, []domain.UserInput) (E, error), answer func(E) string,
) (AgentProjector, error) {
	s := &storedAgent[E]{answer: answer}
	if len(records) == 0 {
		return s, nil
	}
	if err := checkAgentInput(records[0], prompt, user, codec.Encode); err != nil {
		return nil, err
	}
	if _, err := RestoreNativeHistory(ctx, model, records, &s.history, rules, codec); err != nil {
		return nil, err
	}
	return s, nil
}

// checkAgentInput 按本族原生编码逐字核对子线程的唯一输入，排除附件、扩展和隐式上下文。
func checkAgentInput[T nativeReplayEntry[T]](record RestoreRecord, prompt string, user func(domain.InputAssociation, []domain.UserInput) (T, error), encode func(T) (NativeCommitEnvelope, error)) error {
	a, ok := record.Association()
	if !ok || len(a.IDs()) != 1 {
		return errors.New("missing subagent input")
	}
	input, err := domain.NewUserInput(a.IDs()[0], prompt)
	if err != nil {
		return err
	}
	entry, err := user(a, []domain.UserInput{input})
	if err != nil {
		return err
	}
	expected, err := encode(entry)
	if err != nil {
		return err
	}
	actual, err := record.Envelope()
	if err != nil || !bytes.Equal(expected.Payload(), actual.Payload()) {
		return errors.New("subagent input mismatch")
	}
	return nil
}
