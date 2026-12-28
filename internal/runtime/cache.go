package runtime

import (
	"fmt"

	contextplan "easycode/internal/context"
	"easycode/internal/domain"
	"easycode/internal/protocol"
	"easycode/internal/provider"
)

type cacheDiagnostics struct {
	snapshot    protocol.CacheSnapshotPayload
	previous    contextplan.CacheSources
	priorNative string
	priorPolicy string
}

func (runtime *Runtime) cacheSnapshotForPlan(plan contextplan.ContextPlan) (protocol.CacheSnapshotPayload, error) {
	sources, err := contextplan.NewCacheSources(plan)
	if err != nil {
		return protocol.CacheSnapshotPayload{}, err
	}
	policy, err := protocol.NewCachePolicyPayload(runtime.cachePolicy)
	if err != nil {
		return protocol.CacheSnapshotPayload{}, err
	}
	baseline, reason := "fresh", "first_request"
	if runtime.restoredCacheBaseline {
		baseline = "restored_baseline"
		reason = "restored_baseline"
	}
	snapshot := protocol.CacheSnapshotPayload{Scope: "process", Baseline: baseline, Activity: "idle", Family: runtime.conversation.Family(), Wire: runtime.providerWire, Model: protocol.CacheModelIdentity(runtime.profile.Model()), Policy: policy, ChangeReason: reason}
	copyCacheSources(&snapshot, sources)
	return snapshot, snapshot.Validate()
}
func copyCacheSources(snapshot *protocol.CacheSnapshotPayload, sources contextplan.CacheSources) {
	snapshot.ContentFingerprint = sources.ContentFingerprint
	snapshot.StableFingerprint = sources.StableFingerprint
	snapshot.Sources = make([]protocol.CacheSourcePayload, len(sources.Sources))
	for i, s := range sources.Sources {
		snapshot.Sources[i] = protocol.CacheSourcePayload{Kind: string(s.Kind), Present: s.Present, Revision: s.Revision, Fingerprint: s.Fingerprint}
	}
}
func (runtime *Runtime) freezeCacheSources(plan contextplan.ContextPlan) (contextplan.CacheSources, error) {
	if runtime.cache.snapshot.Scope == "" {
		snapshot, err := runtime.cacheSnapshotForPlan(plan)
		if err != nil {
			return contextplan.CacheSources{}, err
		}
		runtime.cache.snapshot = snapshot
	}
	return contextplan.NewCacheSources(plan)
}
func (runtime *Runtime) sampleObservation(sources contextplan.CacheSources, sample *provider.PreparedSample, usage domain.SampleUsage) (protocol.CacheObservationPayload, error) {
	receipt, err := sample.Receipt()
	if err != nil {
		return protocol.CacheObservationPayload{}, err
	}
	return runtime.cacheObservation(sources, receipt, usage, domain.RequestSample, "")
}
func (runtime *Runtime) cacheObservation(sources contextplan.CacheSources, receipt domain.RequestReceipt, usage domain.SampleUsage, purpose domain.RequestPurpose, id domain.CompactionID) (protocol.CacheObservationPayload, error) {
	if err := receipt.Validate(); err != nil {
		return protocol.CacheObservationPayload{}, err
	}
	if receipt.Family != runtime.conversation.Family() || receipt.Purpose != purpose || receipt.Policy != runtime.cachePolicy {
		return protocol.CacheObservationPayload{}, fmt.Errorf("request receipt does not match frozen operation")
	}
	if err := sources.Validate(); err != nil {
		return protocol.CacheObservationPayload{}, err
	}
	payload, err := protocol.NewUsagePayload(usage)
	if err != nil {
		return protocol.CacheObservationPayload{}, err
	}
	read, known := usage.CacheRead().Value()
	o := protocol.CacheObservationPayload{Purpose: purpose, CompactionID: id, Usage: payload, ReadObserved: known && read > 0, RequestFingerprint: receipt.RequestFingerprint, NativeFingerprint: receipt.NativeFingerprint, Transport: receipt.Transport, Mode: receipt.Mode, Relation: receipt.Relation, Reason: receipt.Reason, Fallback: receipt.Fallback, Markers: receipt.Markers}
	if ratio, ok := domain.CacheReadRatio(usage); ok {
		o.ReadRatio = &ratio
	}
	return o, nil
}

func (runtime *Runtime) commitSampleObservation(sources contextplan.CacheSources, observation protocol.CacheObservationPayload) {
	// 收据必须在 finalize 前读取；此处只接收已验证的值，不接触已解析对象。
	receipt := domain.RequestReceipt{Reason: observation.Reason, Relation: observation.Relation, NativeFingerprint: observation.NativeFingerprint}
	change := contextplan.CompareCacheSources(runtime.cache.previous, sources, runtime.cache.priorNative, receipt, runtime.restoredCacheBaseline && runtime.cache.previous.ContentFingerprint == "")
	snapshot := runtime.cache.snapshot
	snapshot.ChangeReason = change.Reason
	snapshot.ChangedSource = string(change.Source)
	snapshot.PolicyChanged = runtime.cache.priorPolicy != "" && runtime.cache.priorPolicy != snapshot.Policy.Fingerprint
	snapshot.UnexplainedReadDrop = false
	if previous := snapshot.LastSample; previous != nil && (change.Reason == "unchanged" || change.Reason == "history_appended") && !snapshot.PolicyChanged {
		old, oldKnown := previous.Usage.CacheRead.Value, previous.Usage.CacheRead.State == domain.UsageMetricKnown
		now, nowKnown := observation.Usage.CacheRead.Value, observation.Usage.CacheRead.State == domain.UsageMetricKnown
		snapshot.UnexplainedReadDrop = oldKnown && nowKnown && old != nil && now != nil && *old > 0 && *now == 0
	}
	snapshot.LastSample = &observation
	snapshot.LastFailure = ""
	copyCacheSources(&snapshot, sources)
	runtime.cache.snapshot = snapshot
	runtime.cache.previous = sources
	runtime.cache.priorNative = observation.NativeFingerprint
	runtime.cache.priorPolicy = snapshot.Policy.Fingerprint
}
func (state *agentLoopRunState) queryCache(request loopCommandRequest) {
	payload := state.cacheSnapshot
	if state.cacheSnapshotErr != nil {
		state.reject(request, protocol.ControlErrorInvalidCommand, true)
		return
	}
	payload.Activity = state.contextActivity()
	event, err := protocol.NewCacheSnapshot(state.loop.runtime.sessionID, state.loop.runtime.threadID, payload)
	state.publishContextQuery(request, event, err)
}

// publishTurnUsage 在普通终态和 Stop 放行后共用已经验证的回合合计。
func (op *operation) publishTurnUsage(usage domain.SampleUsage) {
	runtime := op.session
	payload, _ := protocol.NewUsagePayload(usage)
	runtime.cache.snapshot.LastTurn = &payload
	op.publishCacheSnapshot()
}

func (op *operation) publishCacheSnapshot() {
	runtime := op.session
	if op.publish != nil {
		op.publish(runtimePublication{cacheOnly: true, cacheSnapshot: runtime.cache.snapshot})
	}
}
