package runtime

import (
	"context"

	"easycode/internal/domain"
	"easycode/internal/protocol"
	"easycode/internal/session"
)

func (tr *turnRun) commitInitialInputs(ctx context.Context, inputs []domain.UserInput) inputCommitResult {
	turn, emit := tr.id, tr.op.emit
	r := tr.op.session
	source := r.sessionStartSource
	if source == "" || ctx.Err() != nil {
		return tr.commitInputs(ctx, inputs)
	}
	selection := r.selectSessionStart(source)
	target := domain.SessionStartTarget{Source: source, TurnID: turn}
	resolve := resolveInputCommit(tr.control, turn, inputs)
	if len(selection.declarations) == 0 {
		r.sessionStartSource = ""
		if selection.skip != "" {
			if err := r.publishSessionStart(emit, protocol.SessionStartPayload{Target: target, State: protocol.SessionStartSkipped, Code: selection.skip}); err != nil {
				resolve(protocol.InputReturned, protocol.InputReasonFailed)
				return inputCommitResult{err: err}
			}
		}
		return tr.commitInputs(ctx, inputs)
	}
	plain, err := tr.op.prepareInputCommit(turn, 0, inputs)
	if err != nil {
		resolve(protocol.InputReturned, protocol.InputReasonPreflight)
		return inputCommitResult{preflightRejected: true, err: err}
	}
	if err := plain.discard(); err != nil {
		resolve(protocol.InputReturned, protocol.InputReasonFailed)
		return inputCommitResult{err: r.sessionStartFailure()}
	}
	if err := r.drainHookWork(ctx); err != nil {
		resolve(protocol.InputReturned, protocol.InputReasonFailed)
		return inputCommitResult{err: err}
	}
	attempt, err := r.runSessionStart(ctx, target, selection, emit)
	if attempt.admitted {
		r.sessionStartSource = ""
	}
	if err == nil && attempt.state == session.SessionStartApplied {
		var commit preparedInputCommit
		commit, err = tr.op.prepareSessionStartInputs(turn, inputs, plain.events, attempt)
		switch {
		case err == nil:
			return tr.commitPreparedInputs(ctx, inputs, resolve, commit, &attempt)
		case sessionStartBudgetRejection(err):
			attempt.skip(domain.HookFeedbackBudgetExceeded)
			err = nil
		default:
			err = r.sessionStartFailure()
		}
	}
	if err == nil {
		err = r.closeSessionStart(ctx, emit, attempt)
	}
	if err != nil {
		reason := protocol.InputReasonFailed
		if ctx.Err() != nil {
			reason = protocol.InputReasonCancelled
		}
		resolve(protocol.InputReturned, reason)
		return inputCommitResult{err: err}
	}
	return tr.commitInputs(ctx, inputs)
}

func (op *operation) prepareSessionStartInputs(turn domain.TurnID, inputs []domain.UserInput, events []protocol.Event, attempt sessionStartAttempt) (commit preparedInputCommit, resultErr error) {
	r := op.session
	a, err := inputAssociation(turn, 0, inputs)
	if err != nil {
		return commit, err
	}
	prepared, err := r.providerOperations.sessionStart.PrepareSessionStartInputs(attempt.candidate, a, inputs)
	if err != nil {
		return commit, err
	}
	commit.change = prepared
	commit.previewAsync = prepared.PreviewAsync
	defer func() {
		if resultErr != nil {
			if err := commit.discard(); err != nil {
				resultErr = r.sessionStartFailure()
			}
		}
	}()
	envelope, err := prepared.Envelope()
	if err != nil {
		return commit, err
	}
	input, err := prepared.InputEnvelope()
	if err != nil {
		return commit, err
	}
	closeDraft, err := attempt.closeDraft(envelope)
	if err != nil {
		return commit, err
	}
	inputDrafts, err := inputCommitDrafts(a, input)
	if err != nil {
		return commit, err
	}
	commit.drafts = append([]session.RecordDraft{closeDraft}, inputDrafts...)
	if err := session.ValidateDraftBatchSize(commit.drafts); err != nil {
		return commit, err
	}
	view, footprint, err := prepared.Preview()
	if err != nil {
		return commit, err
	}
	sampling, _, err := op.planHistory(view, footprint)
	if err != nil {
		return commit, err
	}
	if err := prepared.CheckRequest(sampling); err != nil {
		return commit, err
	}
	commit.events, commit.revision = events, view.Revision()
	return commit, nil
}
