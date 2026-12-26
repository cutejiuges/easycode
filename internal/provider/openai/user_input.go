package openai

import (
	"fmt"

	"easycode/internal/codec"
	"easycode/internal/domain"
	"easycode/internal/provider"
)

var _ provider.UserInputPreparer = (*Conversation)(nil)

// PrepareUserInputs 纯内存冻结有序输入及同一版本历史的预检快照。
func (conversation *Conversation) PrepareUserInputs(a domain.InputAssociation, inputs []domain.UserInput) (*provider.PreparedUserInputs, error) {
	if conversation == nil {
		return nil, fmt.Errorf("conversation is active")
	}
	return conversation.inputPreparation().PrepareInputs(a, inputs)
}

func (conversation *Conversation) inputPreparation() provider.NativeInputPreparation[nativeHistoryEntry] {
	return provider.NativeInputPreparation[nativeHistoryEntry]{
		History: &conversation.history, Operations: &conversation.operations,
		UserEntry: userInputEntry, Async: asyncHookEntry, Feedback: stopFeedbackEntry, SessionStart: sessionStartEntry, Encode: encodeNativeCommit,
		Validate: func(window nativeWindowSnapshot) error {
			return provider.ValidateNativeWindow(window, nativeSequenceRules())
		},
		Footprint: historyFootprint, Project: projectHistory,
		CheckRequest: func(entries []nativeHistoryEntry, input provider.TurnInput) error {
			_, err := conversation.compileSamplingWindow(entries, input)
			return err
		},
	}
}

type samplingRequestPlan struct {
	request responsesRequest
	purpose domain.RequestPurpose
}

func (plan samplingRequestPlan) body() (codec.CanonicalJSON, error) {
	return codec.MarshalCanonical(plan.request, maxResponsesRequestBytes)
}

// 摘要和导入后的首次请求只能完整发送。握手回退使用逻辑请求，WebSocket 的
// response.create 包装稍长，两者必须在启动实际操作前各自通过编码上限。
func (plan samplingRequestPlan) preflightFull(websocket bool) (codec.CanonicalJSON, error) {
	body, err := plan.body()
	if err == nil && websocket {
		_, err = plan.websocketBody("", 0)
	}
	return body, err
}

func (conversation *Conversation) compileSamplingWindow(entries []nativeHistoryEntry, input provider.TurnInput) (codec.CanonicalJSON, error) {
	plan, err := conversation.planWindowSamplingRequest(input, func() []nativeHistoryEntry { return entries })
	if err != nil {
		return codec.CanonicalJSON{}, err
	}
	return plan.body()
}

func (conversation *Conversation) planSamplingRequest(window nativeWindowSnapshot, input provider.TurnInput) (samplingRequestPlan, error) {
	return conversation.planWindowSamplingRequest(input, func() []nativeHistoryEntry { return window.RequestEntries() })
}

func (conversation *Conversation) planWindowSamplingRequest(input provider.TurnInput, activeWindow func() []nativeHistoryEntry) (samplingRequestPlan, error) {
	return planWindowSamplingRequest(conversation.provider.config.Model, conversation.threadID, conversation.provider.config.CachePolicy, input, activeWindow)
}

func planWindowSamplingRequest(model string, threadID domain.ThreadID, cache domain.CachePolicy, input provider.TurnInput, activeWindow func() []nativeHistoryEntry) (samplingRequestPlan, error) {
	sources, err := provider.ReadSamplingSources(input, domain.ProviderOpenAI, activeWindow)
	if err != nil {
		return samplingRequestPlan{}, err
	}
	project := sources.Instructions != nil && sources.Instructions.HasDocuments()
	request := buildResponsesRequest(model, sources.History, sources.Instructions, sources.Tools)
	request.Instructions = sources.ModeInstructions()
	request.applyInference(sources.Inference)
	if sources.Skills.HasEntries() {
		index := 0
		if project {
			index = 1
		}
		items := append([]NativeItem(nil), request.Input[:index]...)
		items = append(items, NewUserItem(sources.Skills.RenderedText()))
		request.Input = append(items, request.Input[index:]...)
	}
	if cache.Key() == domain.OpenAICacheThread {
		request.PromptCacheKey, err = domain.ThreadCacheKey(threadID)
		if err != nil {
			return samplingRequestPlan{}, err
		}
	}
	return samplingRequestPlan{request: request, purpose: domain.RequestSample}, nil
}

// EncodeUserInputs 不读取会话状态，仅验证用户消息的可表示性。
func (conversation *Conversation) EncodeUserInputs(a domain.InputAssociation, inputs []domain.UserInput) (provider.NativeCommitEnvelope, error) {
	entry, err := userInputEntry(a, inputs)
	if err != nil {
		return provider.NativeCommitEnvelope{}, err
	}
	return encodeNativeCommit(entry)
}

func userInputEntry(a domain.InputAssociation, inputs []domain.UserInput) (nativeHistoryEntry, error) {
	metadata, messages, err := provider.EncodeUserInputMessages(a, inputs, func(blocks []string) NativeItem {
		content := make([]ContentPart, len(blocks))
		for i, text := range blocks {
			content[i] = ContentPart{Type: "input_text", Text: text}
		}
		return NativeItem{Type: "message", Role: "user", Content: content}
	})
	if err != nil {
		return nativeHistoryEntry{}, err
	}
	return nativeHistoryEntry{Kind: nativeHistoryUserInputs, TurnID: a.TurnID(), InputMetadata: &metadata, UserInputs: messages}, nil
}

func checkImportedRequest(source provider.HistorySource, input provider.TurnInput, cache domain.CachePolicy, entries []nativeHistoryEntry) error {
	plan, err := planWindowSamplingRequest(source.Model, source.ThreadID, cache, input, func() []nativeHistoryEntry { return entries })
	if err != nil {
		return err
	}
	_, err = plan.preflightFull(cache.Transport() == domain.OpenAIWebSocketAuto)
	return err
}
