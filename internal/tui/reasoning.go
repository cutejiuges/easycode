package tui

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"easycode/internal/domain"
	"easycode/internal/protocol"
)

// reasoningKey 区分临时作用域与 durable cursor，绝不按正文匹配。
type reasoningKey struct {
	turn          domain.TurnID
	sample, block uint32
	live          bool
}
type transcriptDetailItem struct {
	protocol.TranscriptListItem
	temporary reasoningKey
}

func detailItems(items []protocol.TranscriptListItem) []transcriptDetailItem {
	result := make([]transcriptDetailItem, len(items))
	for i, item := range items {
		result[i].TranscriptListItem = item
	}
	return result
}

func (b *transcriptBrowser) cursorIndex(cursor protocol.TranscriptCursor) int {
	return slices.IndexFunc(b.items, func(row transcriptDetailItem) bool { return row.Cursor == cursor })
}

type reasoningPreview struct {
	key           reasoningKey
	cursor        protocol.TranscriptCursor
	source        domain.ReasoningSource
	text          string
	offset, total uint64
	availability  domain.ReasoningAvailability
	touched       uint64
}

// activeReasoning 持有一个 sample 共用的显示预算；严格校验状态独立于淘汰。
type activeReasoning struct {
	stream      protocol.ReasoningStreamState
	sample      uint32
	items       []reasoningPreview
	tick        uint64
	status      string
	failed      bool
	notice      string
	disposition protocol.SampleDisposition
}

func (m *transcriptState) selectedReasoning() reasoningKey {
	b := &m.browser
	if m.detailOpen && b.selected >= 0 && b.selected < len(b.items) {
		return b.items[b.selected].temporary
	}
	return reasoningKey{}
}
func (a *activeReasoning) find(key reasoningKey) *reasoningPreview {
	for i := range a.items {
		if a.items[i].key == key {
			return &a.items[i]
		}
	}
	return nil
}
func (a *activeReasoning) limit(selected reasoningKey) {
	for len(a.items) > 50 {
		victim := -1
		for i, item := range a.items {
			if item.key == selected {
				continue
			}
			if victim < 0 || item.touched < a.items[victim].touched {
				victim = i
			}
		}
		if victim < 0 {
			break
		}
		a.items = append(a.items[:victim:victim], a.items[victim+1:]...)
	}
	total := 0
	for _, item := range a.items {
		total += len(item.text)
	}
	for total > protocol.MaxReasoningPreviewBytes {
		victim := -1
		for i, item := range a.items {
			if item.key == selected || item.text == "" {
				continue
			}
			if victim < 0 || item.touched < a.items[victim].touched {
				victim = i
			}
		}
		if victim < 0 {
			for i, item := range a.items {
				if item.text != "" {
					victim = i
					break
				}
			}
		}
		if victim < 0 {
			break
		}
		item := &a.items[victim]
		drop := min(len(item.text), total-protocol.MaxReasoningPreviewBytes)
		for drop < len(item.text) && !utf8.RuneStart(item.text[drop]) {
			drop++
		}
		item.text = strings.Clone(item.text[drop:])
		item.offset += uint64(drop)
		total -= drop
	}
}
func (m *transcriptState) acceptReasoning(event protocol.Event, activeTurnID domain.TurnID) error {
	payload, err := protocol.DecodeAssistantReasoning(event)
	if err != nil {
		return err
	}
	if event.TurnID != activeTurnID {
		return fmt.Errorf("reasoning turn mismatch")
	}
	a := &m.reasoning
	if payload.SampleIndex != a.sample {
		return fmt.Errorf("reasoning sample is stale or unknown")
	}
	if err := a.stream.Accept(payload); err != nil {
		return err
	}
	key := reasoningKey{event.TurnID, payload.SampleIndex, payload.Block, true}
	a.tick++
	if payload.Stage == protocol.ReasoningStarted {
		a.items = append(a.items, reasoningPreview{key: key, source: payload.Source, touched: a.tick, availability: domain.ReasoningUnavailable})
	}
	item := a.find(key)
	if item != nil {
		item.touched = a.tick
		switch payload.Stage {
		case protocol.ReasoningDelta:
			item.text += payload.Delta.Text
			item.total = payload.Delta.Offset + uint64(len(payload.Delta.Text))
			item.availability = domain.ReasoningReadable
		case protocol.ReasoningCompleted:
			c := payload.Completion
			item.text = c.Text
			item.offset = c.Offset
			item.total = c.TotalBytes
			item.availability = c.Availability
		}
	}
	a.limit(m.selectedReasoning())
	a.status = "Thinking · Ctrl+O to inspect"
	all := a.stream.Complete() == nil
	if all {
		a.status = "Reasoning complete · waiting to save · Ctrl+O"
	}
	m.assistantItem = -1
	m.mergeLiveReasoning()
	return nil
}
func (m *transcriptState) mergeLiveReasoning() {
	b := &m.browser
	if !m.detailOpen {
		return
	}
	selected := m.selectedReasoning()
	var selectedCursor protocol.TranscriptCursor
	if b.selected >= 0 && b.selected < len(b.items) {
		selectedCursor = b.items[b.selected].Cursor
	}
	if b.detail && b.selected >= 0 && b.selected < len(b.items) && m.reasoningPreviewForItem(b.items[b.selected]) != nil {
		m.prepareLiveReasoningPage()
		return
	}
	if b.detail || b.canPageUp {
		return
	}
	if b.preferLive {
		selectedCursor = protocol.TranscriptCursor{}
		b.selected = 0
		b.preferLive = false
	}
	kept := b.items[:0]
	for _, item := range b.items {
		if !item.temporary.live {
			kept = append(kept, item)
		}
	}
	b.items = kept
	live := make([]transcriptDetailItem, 0, len(m.reasoning.items))
	for i := len(m.reasoning.items) - 1; i >= 0; i-- {
		item := m.reasoning.items[i]
		if item.cursor.Valid() {
			if b.cursorIndex(item.cursor) >= 0 {
				continue
			}
			live = append(live, transcriptDetailItem{TranscriptListItem: protocol.TranscriptListItem{Cursor: item.cursor, Kind: domain.TranscriptReasoning, TurnID: item.key.turn, Reasoning: &protocol.ReasoningSummaryPayload{Source: item.source, Availability: item.availability, TotalBytes: item.total}}})
			continue
		}
		live = append(live, transcriptDetailItem{TranscriptListItem: protocol.TranscriptListItem{Kind: domain.TranscriptReasoning, TurnID: item.key.turn, Reasoning: &protocol.ReasoningSummaryPayload{Source: item.source, Availability: item.availability, TotalBytes: item.total}}, temporary: item.key})
	}
	b.items = append(live, b.items...)
	for i, item := range b.items {
		if selected.live && item.temporary == selected || !selected.live && selectedCursor.Valid() && item.Cursor == selectedCursor {
			b.selected = i
			break
		}
	}
}
func (m *transcriptState) prepareLiveReasoningPage() {
	b := &m.browser
	var item *reasoningPreview
	if b.selected >= 0 && b.selected < len(b.items) {
		item = m.reasoningPreviewForItem(b.items[b.selected])
	}
	if item == nil {
		b.page = nil
		b.errorText = "Live excerpt no longer retained"
		return
	}
	b.offset = item.offset
	// Text 共享同一不可变字符串，不额外复制活动正文或放进查询缓存。
	b.page = &cachedTranscriptPage{body: protocol.TranscriptBodyPage{Text: item.text, Offset: item.offset, NextOffset: item.offset + uint64(len(item.text)), TotalBytes: item.total}}
	b.errorText = ""
	if item.cursor.Valid() && m.reasoning.disposition == protocol.SampleDurable {
		b.errorText = "Saved · display refresh failed · cached excerpt"
	}
	if item.availability == domain.ReasoningUnavailable {
		b.page = nil
		b.errorText = "Reasoning text unavailable"
	}
}
func (m *transcriptState) commitReasoning(payload protocol.TranscriptCommittedPayload) (*detailRead, error) {
	if payload.Origin != protocol.TranscriptCommitSample {
		return nil, nil
	}
	if payload.Sample.SampleIndex != m.reasoning.sample {
		return nil, fmt.Errorf("reasoning commit sample is stale or unknown")
	}
	if err := m.reasoning.stream.Commit(*payload.Sample); err != nil {
		return nil, err
	}
	m.reasoning.sample++
	b := &m.browser
	selected := m.selectedReasoning()
	outsidePage := m.upgradeReasoning(*payload.Sample, payload.Sequence)
	// 最新页可能已覆盖提交序号，却不含刚绑定的条目。正文返回时再定位，进行中的列表翻页自行交付。
	if outsidePage && b.listPinned && payload.Sequence <= b.observedThrough && (b.detail || !b.loading) {
		b.listDirty = true
	}
	m.reasoning.items = nil
	m.reasoning.status = ""
	if selected.live && b.detail && b.selected < len(b.items) && b.items[b.selected].Cursor.Valid() {
		if b.page != nil {
			return m.requestTranscriptPage(b.detailKey(false)), nil
		}
		return m.loadTranscriptDetail(), nil
	}
	return nil, nil
}
func (m *transcriptState) resolveReasoning(payload protocol.TurnFailedPayload) error {
	if payload.Resolution != nil {
		if payload.Resolution.SampleIndex != m.reasoning.sample {
			return fmt.Errorf("reasoning failure sample is stale or unknown")
		}
		observed := m.reasoning.stream.Pending()
		m.reasoning.disposition = payload.Resolution.Disposition
		if err := m.reasoning.stream.Resolve(*payload.Resolution); err != nil {
			return err
		}
		if !observed {
			m.reasoning.status = ""
			m.reasoning.failed = false
			return nil
		}
		switch payload.Resolution.Disposition {
		case protocol.SampleNotCommitted:
			m.reasoning.status = "Reasoning not saved · Ctrl+O to inspect"
		case protocol.SampleUncertain:
			m.reasoning.status = "Reasoning save status uncertain · Ctrl+O to inspect"
		case protocol.SampleDurable:
			m.upgradeReasoning(*payload.Resolution.Committed.Sample, payload.Resolution.Committed.Sequence)
			m.reasoning.status = "Reasoning saved · display refresh failed · Ctrl+O"
		}
		m.reasoning.failed = true
	} else if err := m.reasoning.stream.Complete(); err != nil {
		return err
	}
	return nil
}
func (m Model) reasoningStatus() string {
	if m.turnStop != nil || len(m.history.toolActivities) > 0 || m.compactionMessage() != "" {
		return ""
	}
	return m.history.reasoning.status
}

// upgradeReasoning 按提交绑定升级临时行，报告是否有游标不在已安装的正式行中。
func (m *transcriptState) upgradeReasoning(sample protocol.SampleCommitPayload, sequence uint64) (outsidePage bool) {
	b := &m.browser
	for i := range m.reasoning.items {
		preview := &m.reasoning.items[i]
		if preview.key.sample != sample.SampleIndex {
			continue
		}
		for _, binding := range sample.Bindings {
			if binding.Block == preview.key.block {
				preview.cursor = protocol.TranscriptCursor{Sequence: sequence, Item: uint64(binding.Item)}
				break
			}
		}
	}
	// 列表可能先于事件拿到正式行。倒序移除对应临时行，保留正式顺序和当前选择。
	for i := len(b.items) - 1; i >= 0; i-- {
		item := &b.items[i]
		if !item.temporary.live || item.temporary.sample != sample.SampleIndex {
			continue
		}
		for _, binding := range sample.Bindings {
			if item.temporary.block != binding.Block {
				continue
			}
			cursor := protocol.TranscriptCursor{Sequence: sequence, Item: uint64(binding.Item)}
			if existing := b.cursorIndex(cursor); existing >= 0 {
				if b.selected == i {
					b.selected = existing
				}
				if b.selected > i {
					b.selected--
				}
				b.items = slices.Delete(b.items, i, i+1)
				break
			}
			outsidePage = true
			item.Cursor = cursor
			total := uint64(0)
			if preview := m.reasoning.find(item.temporary); preview != nil {
				total = preview.total
			}
			item.Reasoning = &protocol.ReasoningSummaryPayload{Source: binding.Source, Availability: binding.Availability, TotalBytes: total}
			item.temporary = reasoningKey{}
			break
		}
	}
	return outsidePage
}

// reasoningPreviewForItem 将失败快照按真实 cursor 或临时键查找，不匹配正文。
func (m *transcriptState) reasoningPreviewForItem(item transcriptDetailItem) *reasoningPreview {
	if item.temporary.live {
		return m.reasoning.find(item.temporary)
	}
	if item.Cursor.Valid() {
		for i := range m.reasoning.items {
			if m.reasoning.items[i].cursor == item.Cursor {
				return &m.reasoning.items[i]
			}
		}
	}
	return nil
}
func reasoningSourceLabel(source domain.ReasoningSource) string {
	switch source {
	case domain.ReasoningAnthropicThinking:
		return "Anthropic thinking"
	case domain.ReasoningOpenAISummary:
		return "OpenAI summary"
	default:
		return "Reasoning"
	}
}
