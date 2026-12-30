package app

import (
	"errors"

	"easycode/internal/domain"
	"easycode/internal/protocol"
	"easycode/internal/provider"
	"easycode/internal/session"
	"easycode/internal/tool"
)

type transcriptNode struct {
	thinking   *inlineReasoning
	prompt     protocol.TranscriptPrompt
	compaction *compactionTranscript
	imported   *domain.ContextSummary
	cursor     protocol.TranscriptCursor
	item       domain.TranscriptItem
	tool       *session.ToolHistoryEntry
}

type transcriptCallKey struct {
	sequence uint64
	call     tool.ProviderCallID
}

type transcriptAppend struct {
	nodes   []transcriptNode
	inputs  map[domain.InputID]struct{}
	samples map[domain.TurnID]uint32
}

// joinTranscript 只连接新投影与其 ready 事实，历史索引只用于按身份查找。
func (q *transcriptQueries) joinTranscript(view domain.TranscriptView, start uint64, sequences []uint64, entries []*session.ToolHistoryEntry, rejected map[uint64]*session.ToolBatchRejectedPayload) (transcriptAppend, error) {
	if view.Provider != q.family || view.Validate() != nil {
		return transcriptAppend{}, errors.New("invalid native transcript projection")
	}
	last := q.lastSequence
	for _, seq := range sequences {
		if seq <= last {
			return transcriptAppend{}, errors.New("invalid native transcript sequence")
		}
		last = seq
	}
	anchors := make(map[transcriptCallKey]*session.ToolHistoryEntry, len(entries))
	for _, entry := range entries {
		key := transcriptCallKey{entry.NativeSequence, entry.Invocation.ProviderCallID()}
		if entry.Invocation.Validate() != nil || entry.Sequence <= entry.NativeSequence || !entry.TurnID.Valid() {
			return transcriptAppend{}, errors.New("invalid transcript tool fact")
		}
		if _, exists := anchors[key]; exists {
			return transcriptAppend{}, errors.New("duplicate transcript tool fact")
		}
		anchors[key] = entry
	}
	suffix := transcriptAppend{
		nodes:   make([]transcriptNode, 0, len(view.Items)),
		inputs:  make(map[domain.InputID]struct{}),
		samples: make(map[domain.TurnID]uint32),
	}
	var previousEntry uint64
	var callIndex, sampleIndex uint32
	var callTurn domain.TurnID
	for _, item := range view.Items {
		if item.Position.Entry < start || item.Position.Entry-start >= uint64(len(sequences)) {
			return transcriptAppend{}, errors.New("transcript native entry is missing")
		}
		if item.Position.Entry != previousEntry {
			previousEntry, callIndex = item.Position.Entry, 0
		}
		sequence := sequences[item.Position.Entry-start]
		node := transcriptNode{cursor: protocol.TranscriptCursor{Sequence: sequence, Item: item.Position.Item}, item: item}
		switch item.Kind {
		case domain.TranscriptUser:
			if _, exists := q.inputs[item.InputID]; exists {
				return transcriptAppend{}, errors.New("duplicate transcript input")
			}
			suffix.inputs[item.InputID] = struct{}{}
		case domain.TranscriptAgentReport:
			suffix.samples[item.TurnID] = item.Agent.SampleIndex
		case domain.TranscriptAsyncHookContext:
			suffix.samples[item.TurnID] = item.Async.Delivery.SampleIndex
		case domain.TranscriptHook:
			sample, _ := item.HookSource.Identity.Target.AssistantSample()
			suffix.samples[item.TurnID] = sample.SampleIndex + 1
		case domain.TranscriptCall:
			key := transcriptCallKey{sequence, tool.ProviderCallID(item.CallID)}
			entry := anchors[key]
			group := rejected[sequence]
			if (entry == nil) == (group == nil) {
				return transcriptAppend{}, errors.New("transcript call anchor is missing or duplicated")
			}
			if callIndex == 0 {
				next, updated := suffix.samples[item.TurnID]
				if !updated {
					next = q.samples[item.TurnID]
				}
				sampleIndex, callTurn = next, item.TurnID
				suffix.samples[item.TurnID] = next + 1
			}
			if group != nil {
				if group.Provider != view.Provider || item.TurnID != callTurn || group.SampleIndex != sampleIndex || int(callIndex) >= len(group.Calls) {
					return transcriptAppend{}, errors.New("invalid rejected call position")
				}
				call := group.Calls[callIndex]
				if call.ID != key.call || call.Name != item.CallName || call.Index != callIndex {
					return transcriptAppend{}, errors.New("invalid rejected call identity")
				}
				node.item = domain.TranscriptItem{Position: item.Position, TurnID: item.TurnID, Kind: domain.TranscriptNotRun, Text: "Not run · " + call.Name + " · " + call.Preview}
				if err := node.item.Validate(); err != nil {
					return transcriptAppend{}, err
				}
				callIndex++
				if int(callIndex) == len(group.Calls) {
					delete(rejected, sequence)
				}
				break
			}
			if entry.SampleIndex != sampleIndex {
				return transcriptAppend{}, errors.New("transcript sample order mismatch")
			}
			if item.TurnID != callTurn || entry.TurnID != callTurn || entry.CallIndex != callIndex {
				return transcriptAppend{}, errors.New("transcript call order mismatch")
			}
			facade := q.facades[item.CallName]
			if v, ok := entry.Invocation.MCP(); ok {
				if v.Input().Definition().Identity().ModelName() != item.CallName {
					return transcriptAppend{}, errors.New("transcript MCP identity mismatch")
				}
			} else if !facade.MatchesInvocation(entry.Invocation) {
				return transcriptAppend{}, errors.New("transcript call capability mismatch")
			}
			callIndex++
			delete(anchors, key)
			node.tool = entry
		}
		suffix.nodes = append(suffix.nodes, node)
	}
	if len(anchors) != 0 || len(rejected) != 0 {
		return transcriptAppend{}, errors.New("tool fact has no native transcript anchor")
	}
	return suffix, nil
}

func (q *transcriptQueries) bindTranscript(projector provider.TranscriptProjector, catalog tool.CatalogSnapshot, commits []session.NativeCommitRecord, facts []session.ToolHistoryEntry, compactions []compactionTranscript) error {
	if projector == nil || catalog.Validate() != nil {
		return errors.New("transcript projector is required")
	}
	rejected := make(map[uint64]*session.ToolBatchRejectedPayload)
	sequences := make([]uint64, len(commits))
	for i, commit := range commits {
		sequences[i] = commit.Sequence
		if commit.Role == domain.NativeCommitSample && commit.Rejected != nil {
			rejected[commit.Sequence] = commit.Rejected
		}
	}
	view, end, err := projector.ProjectTranscriptFrom(0)
	if err != nil {
		return err
	}
	if end != uint64(len(sequences)) {
		return errors.New("transcript native commit count mismatch")
	}
	q.family = view.Provider
	q.facades = make(map[string]tool.Facade)
	for _, facade := range catalog.Facades() {
		if facade.Family() == q.family {
			q.facades[facade.Name()] = facade
		}
	}
	entries, err := q.prepareTranscriptTools(facts)
	if err != nil {
		return err
	}
	initial, err := q.joinTranscript(view, 0, sequences, entries, rejected)
	if err != nil {
		return err
	}
	if len(sequences) != 0 {
		q.lastSequence = sequences[len(sequences)-1]
	}
	q.compactionIDs = make(map[domain.CompactionID]struct{}, len(compactions))
	for _, boundary := range compactions {
		q.compactionIDs[boundary.id] = struct{}{}
		q.lastSequence = max(q.lastSequence, boundary.sequence)
	}
	q.projector, q.nativeOrdinal = projector, end
	q.inputs, q.samples = initial.inputs, initial.samples
	for _, entry := range entries {
		q.tools[entry.Invocation.InvocationID()] = entry
		if entry.Settlement != nil && entry.Origin.ThreadID == q.thread {
			q.agentFinishes = append(q.agentFinishes, entry.Invocation.InvocationID())
		}
		if entry.Finished != nil && entry.Origin.ThreadID == q.thread {
			q.finished = append(q.finished, entry.Invocation.InvocationID())
			q.firstLive = len(q.finished)
		}
	}
	nodes := mergeCompactionTranscript(initial.nodes, compactions)
	if len(q.nodes.restored) > 0 {
		nodes = append(q.nodes.restored, nodes...)
	}
	q.nodes.restored = nodes
	q.mainNodes.restored, err = indexTranscript(q.thread, &q.changes, q.nodes.restored, 0, false, protocol.TranscriptPrompt{})
	return err
}

// NativeCommitted 由唯一 Runtime owner 在 finalize 后发布一个原生提交与对应 ready 批次。
func (q *transcriptQueries) NativeCommitted(sequence uint64, ready []session.ToolHistoryEntry) error {
	return q.nativeBatchCommitted([]uint64{sequence}, ready, nil)
}

// StopFeedbackCommitted 一次发布一或两个已原子 finalize 的原生位置。
func (q *transcriptQueries) StopFeedbackCommitted(sequences []uint64) error {
	return q.nativeBatchCommitted(sequences, nil, nil)
}

// NativeBatchCommitted 将已原子提交的上下文和适用的真实输入位置一次发布。
func (q *transcriptQueries) NativeBatchCommitted(sequences []uint64) error {
	return q.nativeBatchCommitted(sequences, nil, nil)
}

// RejectedBatchCommitted 一次接纳相邻的采样和原生反馈，不生成执行或结果锚点。
func (q *transcriptQueries) RejectedBatchCommitted(sample, output uint64, p session.ToolBatchRejectedPayload) error {
	return q.nativeBatchCommitted([]uint64{sample, output}, nil, map[uint64]*session.ToolBatchRejectedPayload{sample: &p})
}

func (q *transcriptQueries) nativeBatchCommitted(batch []uint64, ready []session.ToolHistoryEntry, rejected map[uint64]*session.ToolBatchRejectedPayload) error {
	q.mu.Lock()
	unavailable := q.closed || q.invalid
	q.mu.Unlock()
	if unavailable || len(batch) == 0 {
		return errors.New("invalid transcript facts")
	}

	// 只有 Runtime owner 写入关联索引，其他消费者在锁内读取已发布的条目。
	start := q.nativeOrdinal
	view, end, err := q.projector.ProjectTranscriptFrom(start)
	if err != nil {
		return err
	}
	if end < start || end-start != uint64(len(batch)) {
		return errors.New("transcript native commit count mismatch")
	}
	entries, err := q.prepareTranscriptTools(ready)
	if err != nil {
		return err
	}
	suffix, err := q.joinTranscript(view, start, batch, entries, rejected)
	if err != nil {
		return err
	}
	changes := q.changes
	var prompt protocol.TranscriptPrompt
	if n := q.nodes.len(); n > 0 {
		prompt = q.nodes.at(n - 1).prompt
	}
	mainIndices, err := indexTranscript(q.thread, &changes, suffix.nodes, q.nodes.len(), true, prompt)
	if err != nil {
		return err
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed || q.invalid {
		return errors.New("invalid transcript facts")
	}
	for _, entry := range entries {
		q.tools[entry.Invocation.InvocationID()] = entry
	}
	for id := range suffix.inputs {
		q.inputs[id] = struct{}{}
	}
	for turn, next := range suffix.samples {
		q.samples[turn] = next
	}
	q.changes = changes
	q.nodes.append(suffix.nodes)
	q.mainNodes.append(mainIndices)
	q.nativeOrdinal, q.lastSequence = end, batch[len(batch)-1]
	return nil
}

// prepareTranscriptTools 独立持有事实并保留 journal 给出的顺序。
func (q *transcriptQueries) prepareTranscriptTools(facts []session.ToolHistoryEntry) ([]*session.ToolHistoryEntry, error) {
	entries := make([]*session.ToolHistoryEntry, 0, len(facts))
	seen := make(map[tool.InvocationID]struct{}, len(facts))
	for _, entry := range facts {
		id := entry.Invocation.InvocationID()
		if _, duplicate := seen[id]; duplicate || q.tools[id] != nil {
			return nil, errors.New("duplicate transcript invocation")
		}
		seen[id] = struct{}{}
		entry.Invocation = entry.Invocation.Clone()
		if entry.PreHooks != nil {
			hooks := entry.PreHooks.Clone()
			entry.PreHooks = &hooks
		}
		entry.Hooks = append([]session.HookHistoryEntry(nil), entry.Hooks...)
		if entry.PostHooks != nil {
			hooks := entry.PostHooks.Clone()
			entry.PostHooks = &hooks
		}
		entries = append(entries, &entry)
	}
	return entries, nil
}

// inlineReasoning 只引用通过领域校验的公开正文。查询时才在锁外读取有界范围。
type inlineReasoning struct {
	cursor protocol.TranscriptCursor
	body   *domain.ReasoningBody
	more   bool
}

// 每次采样最多附着一个摘要。优先关联其后的首个可见项，末尾的思考跟随最后一项。
func bindThinking(nodes []transcriptNode) {
	var current *inlineReasoning
	var host *transcriptNode
	for i := range nodes {
		n := &nodes[i]
		switch n.item.Kind {
		case domain.TranscriptReasoning:
			if b := n.item.Reasoning; b != nil && b.Availability() == domain.ReasoningReadable {
				current = &inlineReasoning{n.cursor, b, current != nil}
			}
		case domain.TranscriptCall, domain.TranscriptAssistant, domain.TranscriptNotRun:
			if host == nil || current == nil || host.cursor.Before(current.cursor) {
				host = n
			}
		}
	}
	if host != nil {
		host.thinking = current
	}
}

// indexTranscript 在一次遍历中保留主线位置与最近本地回合的工具位置。
func indexTranscript(thread domain.ThreadID, changes *turnChangeIndex, nodes []transcriptNode, start int, live bool, prompt protocol.TranscriptPrompt) ([]int, error) {
	result := make([]int, 0, len(nodes))
	first := 0
	for index := range nodes {
		node := &nodes[index]
		if index+1 == len(nodes) || nodes[index+1].cursor.Sequence != node.cursor.Sequence {
			bindThinking(nodes[first : index+1])
			first = index + 1
		}
		if node.compaction != nil || node.imported != nil {
			prompt = protocol.TranscriptPrompt{}
		}
		if node.item.Kind == domain.TranscriptUser {
			prompt = protocol.TranscriptPrompt{Cursor: node.cursor, InputID: node.item.InputID, TurnID: node.item.TurnID, Text: tool.ActivityText(node.item.Text, 256)}
		}
		node.prompt = prompt
		if err := changes.observe(thread, node, start+index, live); err != nil {
			return nil, err
		}
		if node.item.Kind != domain.TranscriptReasoning && node.item.Kind != domain.TranscriptSessionStartContext && node.item.Kind != domain.TranscriptPromptContext && node.item.Kind != domain.TranscriptAgentReport && node.item.Kind != domain.TranscriptAsyncHookContext {
			result = append(result, start+index)
		}
	}
	return result, nil
}
