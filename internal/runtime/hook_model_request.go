package runtime

import (
	"context"
	"errors"
	"time"

	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/provider"
)

// modelAttempt 由发起上层调用的回合持有，底层重连和分包不重新分配身份。
type modelAttempt struct {
	owner       *Runtime
	observation domain.HookObservation
	start       time.Time
	elapsed     int64
	sent        bool
	settled     bool
}

func (op *operation) beginModelAttempt(ctx context.Context, o domain.HookObservation, estimate domain.TokenEstimate) *modelAttempt {
	r := op.session
	events := []domain.HookEvent{domain.HookPreModelRequest, domain.HookPostModelRequest}
	if o.Kind == "sampling" {
		events = append(events, domain.HookStopFailure)
	}
	if ctx.Err() != nil || !r.observationEnabled(events...) {
		return nil
	}
	identity, err := domain.GenerateInputID()
	if err != nil {
		return nil
	}
	o.Event = domain.HookPreModelRequest
	o.Attempt = 1
	o.RequestID = string(identity)
	o.Provider, o.Model = op.profile.Family(), op.profile.Model()
	if tokens, ok := estimate.Tokens(); ok {
		o.Estimate = &tokens
	}
	r.observe(ctx, o)
	return &modelAttempt{owner: r, observation: o, start: time.Now()}
}

func (a *modelAttempt) enter(ctx context.Context) error {
	if err := a.admit(ctx); err != nil {
		a.fail(ctx, "cancelled")
		return err
	}
	return nil
}

// admit 只判定上层调用准入，便于分支摘要在持久结算后才派发失败观察。
func (a *modelAttempt) admit(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if a != nil {
		a.sent = true
	}
	return nil
}

func (a *modelAttempt) endNetwork() {
	if a != nil {
		a.elapsed = time.Since(a.start).Milliseconds()
	}
}

func (a *modelAttempt) complete(ctx context.Context, usage domain.SampleUsage) {
	if a == nil || a.settled {
		return
	}
	a.settled = true
	o := a.observation
	fields := usage.Fields()
	o.Event, o.Status, o.Duration, o.Sent, o.Usage = domain.HookPostModelRequest, "completed", &a.elapsed, &a.sent, &fields
	a.owner.observe(ctx, o)
}

func (a *modelAttempt) fail(ctx context.Context, kind string) {
	if kind == "cancelled" {
		ctx = context.WithoutCancel(ctx)
	}
	a.observeFailure(ctx, kind)
}

func (a *modelAttempt) observeFailure(ctx context.Context, kind string) {
	if a == nil || a.settled {
		return
	}
	a.settled = true
	o := a.observation
	o.Event, o.Status, o.Duration, o.Sent, o.ErrorType = domain.HookPostModelRequest, "failed", &a.elapsed, &a.sent, kind
	if kind == "cancelled" {
		o.Status, o.ErrorType = "cancelled", ""
	}
	a.owner.observe(ctx, o)
	if o.Kind == "sampling" && (kind == "provider_error" || kind == "stream_error") {
		a.owner.observe(ctx, domain.HookObservation{Event: domain.HookStopFailure, TurnID: o.TurnID, RequestID: o.RequestID, Attempt: o.Attempt, Sample: o.Sample, ErrorType: kind})
	}
}

func (a *modelAttempt) sampleFailed(ctx context.Context, err error, terminal provider.StreamEvent) {
	if a == nil {
		return
	}
	if terminal.Kind() == provider.StreamEventCancelled || errors.Is(err, context.Canceled) {
		a.fail(ctx, "cancelled")
		return
	}
	if stream, ok := provider.SamplingFailureOrigin(err); ok {
		if stream {
			a.fail(ctx, "stream_error")
		} else {
			a.fail(ctx, "provider_error")
		}
		return
	}
	var cause *fault.Error
	if terminal.Kind() == provider.StreamEventFailed && errors.As(err, &cause) && cause.Code == fault.CodeProviderRequest {
		a.fail(ctx, "provider_error")
		return
	}
	if errors.Is(err, errSampleStreamClosed) {
		a.fail(ctx, "stream_error")
		return
	}
	a.fail(ctx, "local_error")
}

var errSampleStreamClosed = errors.New("provider stream closed before terminal")
