package app

import (
	"context"
	"crypto/sha256"
	"errors"
	"sort"
	"strings"
	"unicode/utf8"

	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/protocol"
	"easycode/internal/session"
	"easycode/internal/tui"
)

type rewindCandidate struct {
	cut      session.HistoricalCut
	textHash [sha256.Size]byte
	hasSkill bool
}

var errRewindPromptUnavailable = errors.New("historical prompt is unavailable; reopen rewind")

// branchSnapshot 在源交接许可内共用原生恢复校验，读取方式决定是否需要回溯索引。
func (source *chatResources) branchSnapshot(ctx context.Context, cwd string,
	read func(*session.JournalWriter, context.Context) (session.LoadResult, error),
) (session.ReplayPlan, assembledSession, error) {
	var empty session.ReplayPlan
	var unavailable assembledSession
	if source.creationCWD != cwd {
		return empty, unavailable, fault.Wrap(fault.CodeSessionIncompatible, "session working directory is incompatible", errResumeDirectory)
	}
	writer, ok := source.writer.(*session.JournalWriter)
	if !ok {
		return empty, unavailable, fault.New(fault.CodeSessionWrite, "source session journal is unavailable")
	}
	if err := source.roots.layout.Check(ctx); err != nil {
		return empty, unavailable, fault.Wrap(fault.CodeInvalidConfiguration, "session workspace or storage is unavailable", err)
	}
	loaded, err := read(writer, ctx)
	if err != nil {
		if session.IsBranchSourceUnsafe(err) {
			return empty, unavailable, fault.Wrap(fault.CodeSessionCorruption, "source session committed history is unavailable", err)
		}
		return empty, unavailable, fault.Wrap(fault.CodeInvalidInput, "session history is unavailable", err)
	}
	service := *source.service
	service.expectedResumeCWD = cwd
	restored, replay, err := service.restore(ctx, source.binding, source.target.Provider.Model, source.identity.ThreadID, loaded)
	if err != nil {
		// 已排除合法的跨目录启动。这里复验的是活动源本身，绑定失配表明已确认的实录发生了变化。
		switch fault.Project(err).Code {
		case fault.CodeSessionCorruption, fault.CodeSessionIncompatible:
			err = fault.Wrap(fault.CodeSessionCorruption, "source session committed history is invalid", writer.MarkBranchSourceUnsafe(err))
		}
		return empty, unavailable, err
	}
	if loaded.Identity != source.identity {
		err := writer.MarkBranchSourceUnsafe(errors.New("session branch requires a closed source journal"))
		return empty, unavailable, fault.Wrap(fault.CodeSessionCorruption, "source session committed history is invalid", err)
	}
	if replay.HasRecoveryWork() {
		return empty, unavailable, fault.New(fault.CodeSessionBusy, "session has unsettled work")
	}
	return replay, restored, nil
}

func newRewindPickerExecutor(cwd string) pickerRewindExecutor {
	return func(ctx context.Context, request tui.PickerRequest, source *chatResources) (tui.PickerResult, map[tui.RewindSelection]rewindCandidate) {
		result := tui.PickerResult{Request: request}
		replay, restored, err := source.branchSnapshot(ctx, cwd, (*session.JournalWriter).ReadHistorySnapshot)
		if err != nil {
			result.Error = pickerFailure(err)
			result.Fatal = session.IsBranchSourceUnsafe(err)
			return result, nil
		}
		entries, candidates, more, err := rewindEntries(ctx, replay, restored.history)
		if err != nil {
			result.Error = pickerFailure(fault.Wrap(fault.CodeInvalidInput, "session rewind prompts are unavailable", err))
			return result, nil
		}
		result.RewindEntries, result.HasMore = entries, more
		if replay.HasBlockedHookCuts() {
			result.Warning = "Some turns hidden because a hook was still running at the cut"
		}
		if replay.HasBlockedAgentCuts() {
			if result.Warning != "" {
				result.Warning += ". "
			}
			result.Warning += "Some turns hidden because a background agent had not settled at the cut"
		}
		if replay.HasBlockedCommandCuts() {
			if result.Warning != "" {
				result.Warning += ". "
			}
			result.Warning += "Some turns hidden because a background command had not settled at the cut"
		}
		return result, candidates
	}
}

func rewindEntries(ctx context.Context, replay session.ReplayPlan, history domain.SemanticHistoryView) ([]tui.RewindEntry, map[tui.RewindSelection]rewindCandidate, bool, error) {
	cuts, more := replay.HistoricalCuts()
	if len(cuts) == 0 {
		return nil, nil, false, nil
	}
	positions := make(map[tui.RewindSelection]int, len(cuts))
	entries := make([]tui.RewindEntry, len(cuts))
	candidates := make(map[tui.RewindSelection]rewindCandidate, len(cuts))
	for index, cut := range cuts {
		identity := tui.RewindSelection{TurnID: cut.TurnID(), InputID: cut.InputID()}
		positions[identity] = index
	}
	for _, turn := range history.Turns {
		if err := ctx.Err(); err != nil {
			return nil, nil, false, err
		}
		for _, message := range turn.Messages {
			if message.Role != domain.SemanticUser {
				continue
			}
			identity := tui.RewindSelection{TurnID: turn.TurnID, InputID: message.InputID}
			index, ok := positions[identity]
			if !ok {
				continue
			}
			if _, duplicate := candidates[identity]; duplicate || domain.ValidateUserText(message.Text) != nil {
				return nil, nil, false, errRewindPromptUnavailable
			}
			cut := cuts[index]
			entries[index] = tui.RewindEntry{
				RewindSelection: identity, Number: cut.Number(), Summary: rewindPreview(message.Text), HasMultipleInputs: cut.HasMultipleInputs(),
			}
			candidates[identity] = rewindCandidate{cut: cut, textHash: sha256.Sum256([]byte(message.Text)), hasSkill: message.HasSkill}
		}
	}
	if len(candidates) != len(cuts) {
		return nil, nil, false, errRewindPromptUnavailable
	}
	return entries, candidates, more, nil
}

func rewindPreview(text string) string {
	const limit = 512
	if len(text) > limit {
		end := limit
		for !utf8.RuneStart(text[end]) {
			end--
		}
		text = text[:end]
	}
	return strings.Clone(text)
}

func (q *transcriptQueries) rewindDraft(ctx context.Context, selection tui.RewindSelection, candidate rewindCandidate) (tui.RewindDraft, error) {
	ctx, done, err := q.begin(ctx)
	if err != nil {
		return tui.RewindDraft{}, err
	}
	defer done()
	cursor := protocol.TranscriptCursor{Sequence: candidate.cut.InputSequence()}
	q.mu.Lock()
	index := sort.Search(q.nodes.len(), func(i int) bool { return !q.nodes.at(i).cursor.Before(cursor) })
	var item domain.TranscriptItem
	if index < q.nodes.len() && q.nodes.at(index).cursor == cursor {
		item = q.nodes.at(index).item
	}
	q.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return tui.RewindDraft{}, err
	}
	if item.Kind != domain.TranscriptUser || item.TurnID != selection.TurnID || item.InputID != selection.InputID ||
		item.HasSkill != candidate.hasSkill || sha256.Sum256([]byte(item.Text)) != candidate.textHash {
		return tui.RewindDraft{}, errRewindPromptUnavailable
	}
	return tui.RewindDraft{Text: item.Text, HasSkill: item.HasSkill}, nil
}
