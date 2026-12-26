package app

import (
	"context"
	"errors"
	"sync"

	"easycode/internal/config"
	"easycode/internal/fault"
	chatRuntime "easycode/internal/runtime"
	"easycode/internal/session"
	"easycode/internal/tui"
)

type pickerExecution struct {
	publication session.Publication
	result      tui.PickerResult
	resources   *chatResources
	recovery    *recoveryAttempt
	draft       tui.RewindDraft
}

type pickerExecutor func(context.Context, context.Context, tui.PickerRequest, resumeTarget) pickerExecution
type creationAdmission func(session.Identity, *config.Config) bool
type pickerCreationExecutor func(context.Context, context.Context, tui.PickerRequest, *chatResources, creationSelection, creationAdmission) pickerExecution
type pickerRewindExecutor func(context.Context, tui.PickerRequest, *chatResources) (tui.PickerResult, map[tui.RewindSelection]rewindCandidate)

// pickerOwner 串行处理终端请求，只有 worker 持有和关闭活动实例与待接管候选。
type pickerOwner struct {
	mu           sync.Mutex
	pending      *tui.PickerRequest
	cancelResume *tui.PickerRequest
	stopRun      context.CancelFunc
	activeCancel context.CancelFunc
	activeDone   <-chan struct{}
	parentDone   <-chan struct{}
	generation   uint64
	latest       tui.PickerRequest
	offered      *pickerCandidate
	accepted     bool
	rewindReady  bool
	modelStage   modelPreparationStage
	operations   *pickerOperations
	stopping     bool
	wake         chan struct{}
	results      chan tui.PickerResult
	done         chan struct{}
	load         func(context.Context) (catalogSnapshot, error)
	cwd          string
	execute      pickerExecutor
	create       pickerCreationExecutor
	rewind       pickerRewindExecutor
	initial      *chatResources
	startup      *config.Config
	profiles     config.Profiles
	pickerConfig tui.PickerConfig
	finalErr     error
	lastCreation creationReport
}

type creationReport struct {
	requestID uint64
	notice    CreationNotice
}

func (report creationReport) applyTo(result *tui.PickerResult) {
	if report.requestID != result.Request.ID {
		return
	}
	result.CreatedSessionID = report.notice.target.SessionID
	result.CreatedThreadID = report.notice.target.ThreadID
	result.CreationPublication = report.notice.publication
}

type pickerCandidate struct {
	retireSource func()
	execution    pickerExecution
	cancel       context.CancelFunc
	permit       *chatRuntime.ResumePermit
	selection    *modelPreparation
}

func newPickerOwner(operations *pickerOperations, startup *config.Config) *pickerOwner {
	o := &pickerOwner{wake: make(chan struct{}, 1), results: make(chan tui.PickerResult, 1), done: make(chan struct{})}
	if operations != nil {
		o.startup = startup
		o.operations = operations
		o.load, o.cwd, o.execute = operations.loadCatalog, operations.cwd, operations.execute
	}
	return o
}

func (o *pickerOwner) signal() {
	select {
	case o.wake <- struct{}{}:
	default:
	}
}

// finishRequestLocked 在交付最终回执前撤销取消资格，只保留请求号拒绝重放。
func (o *pickerOwner) finishRequestLocked(id uint64) {
	if o.latest.ID == id {
		o.latest = tui.PickerRequest{ID: id}
		o.activeCancel, o.activeDone = nil, nil
		o.rewindReady, o.modelStage = false, 0
	}
}

func (o *pickerOwner) Submit(r tui.PickerRequest) bool {
	if r.ID == 0 || r.Operation < tui.PickerList || r.Operation > tui.PickerGenerateSummary || !validModelRequest(r) ||
		!validPickerSelection(r) || (r.Source != "" && !r.Source.Valid()) ||
		(!r.Operation.CreatesJournal() && r.Title != "") {
		return false
	}
	if r.Operation.CreatesJournal() &&
		(o.create == nil || r.Source == "" || (r.Title != "" && r.Title.Validate() != nil)) {
		return false
	}
	if r.Operation == tui.PickerRewind && (o.rewind == nil || r.Source == "") {
		return false
	}
	var emptySelection tui.RewindSelection
	historical := r.BrowseID != 0
	if historical {
		if r.Operation != tui.PickerBranch || r.Title != "" || !r.RewindSelection.TurnID.Valid() || !r.RewindSelection.InputID.Valid() {
			return false
		}
	} else if r.RewindSelection != emptySelection {
		return false
	}
	o.mu.Lock()
	if o.stopping || o.offered != nil || o.accepted || o.cancelResume != nil ||
		r.ID <= o.latest.ID || signalClosed(o.parentDone) {
		o.mu.Unlock()
		return false
	}
	if historical {
		if !o.rewindReady || o.latest.Operation != tui.PickerRewind || r.BrowseID != o.latest.ID || r.Source != o.latest.Source {
			o.mu.Unlock()
			return false
		}
	} else if r.ModelSelectionID != 0 {
		if !o.modelStepLocked(r) {
			o.mu.Unlock()
			return false
		}
	} else if o.latest.Operation.PreparesJournal() {
		o.mu.Unlock()
		return false
	}
	o.latest = r
	o.generation++
	o.pending = &r
	o.rewindReady, o.modelStage = false, 0
	cancel := o.activeCancel
	o.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	o.signal()
	return true
}

func (o *pickerOwner) Results() <-chan tui.PickerResult { return o.results }

// CancelPending 只废弃当前列表或预览请求，保留聊天内恢复许可。
func (o *pickerOwner) CancelPending() {
	o.mu.Lock()
	op := o.latest.Operation
	if o.cancelResume != nil || (op != tui.PickerList && op != tui.PickerRefresh && op != tui.PickerPreview) {
		o.mu.Unlock()
		return
	}
	o.generation++
	o.pending = nil
	cancel := o.activeCancel
	o.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	o.signal()
}

func (o *pickerOwner) CancelResume(r tui.PickerRequest) {
	o.mu.Lock()
	if o.stopping || o.accepted || o.cancelResume != nil || r != o.latest {
		o.mu.Unlock()
		return
	}
	o.generation++
	o.pending = nil
	o.cancelResume = &r
	cancel := o.activeCancel
	o.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	o.signal()
}

// Accept 固定候选并禁止取消回退，资源转移与关闭由 worker 完成。
func (o *pickerOwner) Accept(id uint64) bool {
	o.mu.Lock()
	candidate := o.offered
	if o.stopping || o.accepted || o.cancelResume != nil || candidate == nil ||
		candidate.execution.result.Request.ID != id || signalClosed(o.activeDone) || signalClosed(o.parentDone) {
		o.mu.Unlock()
		return false
	}
	if !candidate.matchesSelection() || !chatLive(candidate.execution.resources) || (candidate.permit != nil && !candidate.permit.AcceptHandoff()) {
		o.mu.Unlock()
		return false
	}
	o.accepted = true
	retire := candidate.retireSource
	o.mu.Unlock()
	if retire != nil {
		retire()
	}
	o.signal()
	return true
}

func (o *pickerOwner) Stop() {
	o.mu.Lock()
	o.stopping = true
	o.pending = nil
	cancel := o.stopRun
	o.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (o *pickerOwner) Start(ctx context.Context) {
	// 停止时同时唤醒请求、结果投递和空闲等待，不能依赖终端继续消费。
	runCtx, cancel := context.WithCancel(ctx)
	done := ctx.Done()
	o.mu.Lock()
	if o.stopRun != nil {
		o.mu.Unlock()
		cancel()
		return
	}
	o.parentDone = done
	o.stopRun = cancel
	o.mu.Unlock()
	go o.run(runCtx)
}

func (o *pickerOwner) Wait() error { <-o.done; return o.finalErr }

func closePickerResources(resources *chatResources) error {
	ctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	return resources.close(ctx)
}

type pickerRun struct {
	owner     *pickerOwner
	current   *chatResources
	candidate *pickerCandidate
	permit    *chatRuntime.ResumePermit
	recovery  *recoveryAttempt
	discovery pickerDiscovery
	rewind    map[tui.RewindSelection]rewindCandidate
	model     *modelPreparation
}

func (o *pickerOwner) run(ctx context.Context) {
	defer close(o.done)
	defer close(o.results)
	state := pickerRun{owner: o, current: o.initial}
	if state.current != nil && state.current.runtime != nil {
		state.current.runtime.ActivateHooks()
	}
	o.initial = nil
	if state.current != nil {
		o.startup = nil
	}
	defer func() {
		o.Stop()
		o.mu.Lock()
		o.finishRequestLocked(o.latest.ID)
		o.cancelResume = nil
		o.mu.Unlock()
		o.finalErr = errors.Join(o.finalErr, state.discardCandidate(), closePickerResources(state.current))
	}()
	for {
		o.mu.Lock()
		stopping, accepted := o.stopping, o.accepted
		generation, request, cancelled := o.generation, o.pending, o.cancelResume
		o.pending = nil
		o.mu.Unlock()
		// 交接外由活动界面投影控制流关闭，例如显示标题写入失败。
		handoff := state.permit != nil || state.model != nil || request != nil || cancelled != nil
		switch {
		case stopping || ctx.Err() != nil:
			return
		case handoff && !chatLive(state.current):
			o.finalErr = errors.New("active session ended during terminal interaction")
			return
		case accepted:
			if !state.activate(ctx) {
				return
			}
		case cancelled != nil:
			if !state.returnToSource(ctx, pickerCancellation(*cancelled)) {
				return
			}
		case state.candidate != nil && !chatLive(state.candidate.execution.resources):
			if !state.returnToSource(ctx, tui.PickerResult{Request: state.candidate.execution.result.Request, Error: "Target session ended before handoff"}) {
				return
			}
		case request != nil:
			if !state.serve(ctx, generation, *request) {
				return
			}
		default:
			select {
			case <-ctx.Done():
				return
			case <-state.sourceHandoffDone():
			case <-state.candidateDone():
			case <-o.wake:
			}
		}
	}
}

func (s *pickerRun) sourceHandoffDone() <-chan struct{} {
	if s.permit == nil && s.model == nil {
		return nil
	}
	return chatDone(s.current)
}

func (s *pickerRun) candidateDone() <-chan struct{} {
	if s.candidate == nil {
		return nil
	}
	return chatDone(s.candidate.execution.resources)
}

func chatDone(resources *chatResources) <-chan struct{} {
	if resources == nil || resources.session == nil {
		return nil
	}
	return resources.session.Done()
}

func chatLive(resources *chatResources) bool {
	return resources == nil || resources.session == nil || resources.session.Live()
}

func (s *pickerRun) discardCandidate() error {
	if s.candidate == nil {
		return nil
	}
	candidate := s.candidate
	s.candidate = nil
	candidate.cancel()
	return closePickerResources(candidate.execution.resources)
}

func pickerHandoffIntent(op tui.PickerOperation) chatRuntime.HandoffIntent {
	switch op {
	case tui.PickerBranch, tui.PickerRewind, tui.PickerReviewTransfer, tui.PickerReviewSummary, tui.PickerGenerateSummary:
		return chatRuntime.HandoffBranch
	case tui.PickerFresh:
		return chatRuntime.HandoffFresh
	default:
		return chatRuntime.HandoffResume
	}
}

// prepareHandoff 在进入审阅或直接创建时申请许可。延续审阅的请求只能使用原许可，
// 不能在许可失效后重新申请并沿用旧决定。纯模型浏览不进入此路径。
func (s *pickerRun) prepareHandoff(ctx context.Context, request tui.PickerRequest) error {
	intent := pickerHandoffIntent(request.Operation)
	var reserve bool
	switch request.Operation {
	case tui.PickerOpen, tui.PickerRewind, tui.PickerReviewTransfer, tui.PickerReviewSummary, tui.PickerFresh:
		reserve = true
	case tui.PickerBranch:
		reserve = request.ModelSelectionID == 0 && request.BrowseID == 0
	}
	if reserve {
		permit, err := s.current.session.ReserveHandoff(ctx, intent)
		if err != nil {
			return err
		}
		s.permit = permit
	}
	if s.permit.Matches(s.current.session, intent) {
		return nil
	}
	if request.ModelSelectionID != 0 {
		return fault.New(fault.CodeInvalidInput, "model selection expired. Select again.")
	}
	if request.BrowseID != 0 {
		return fault.New(fault.CodeInvalidInput, "historical branch selection expired. Reopen rewind.")
	}
	return fault.New(fault.CodeSessionBusy, "session handoff is no longer active")
}

func (s *pickerRun) serve(ctx context.Context, generation uint64, request tui.PickerRequest) bool {
	o := s.owner
	operation, cancel, admitted := o.admit(ctx, generation)
	if !admitted {
		return true
	}
	offered := false
	defer func() {
		if !offered {
			cancel()
		}
	}()
	if request.Source.Valid() {
		if s.current == nil || request.Source != s.current.identity.ThreadID {
			if request.Operation.PreparesJournal() {
				return s.returnToSource(ctx, tui.PickerResult{Request: request, Error: "Current session changed before session preparation"})
			}
			return true
		}
		if request.Operation == tui.PickerSelectModel {
			return s.presentModel(ctx, operation, generation, request)
		}
		if request.ModelSelectionID != 0 && !s.validModelStep(request) {
			return s.returnToSource(ctx, tui.PickerResult{Request: request, Error: "Model selection expired or unavailable. Select again."})
		}
		err := s.prepareHandoff(operation, request)
		if operation.Err() != nil {
			return true
		}
		if err != nil {
			return s.returnToSource(ctx, tui.PickerResult{Request: request, Error: pickerFailure(err)})
		}
		if request.ThreadID == request.Source {
			return s.returnToSource(ctx, tui.PickerResult{Request: request, Error: "This session is already active"})
		}
	} else if s.current != nil {
		return true
	}

	if request.Operation.ModelStep() {
		return s.presentModel(ctx, operation, generation, request)
	}
	if request.Operation == tui.PickerRewind {
		return s.browseRewind(ctx, operation, generation, request)
	}
	if request.Operation == tui.PickerOpen {
		s.discovery = pickerDiscovery{}
	}
	if request.Operation == tui.PickerList || request.Operation == tui.PickerRefresh || request.Operation == tui.PickerOpen && request.ThreadID == "" {
		return s.browseSessions(ctx, operation, generation, request)
	}
	var selectedCWD string
	if request.Operation == tui.PickerPreview || request.Operation == tui.PickerResume {
		row, ok := s.discovery.selected(request)
		if !ok {
			result := tui.PickerResult{Request: request, Error: "Session selection expired. Refresh to retry."}
			if request.Operation == tui.PickerResume && s.current != nil {
				return s.returnToSource(ctx, result)
			}
			s.publish(operation, result)
			return true
		}
		selectedCWD = row.CreationCWD
	}
	lifetime, closeLifetime := context.WithCancel(ctx)
	var execution pickerExecution
	if request.Operation.CreatesJournal() {
		execution = s.executeCreation(operation, lifetime, generation, request)
	} else {
		execution = o.execute(operation, lifetime, request, resumeTarget{s.activeTarget(), selectedCWD})
	}
	s.recovery = execution.recovery
	if execution.resources == nil {
		closeLifetime()
	} else {
		execution.resources.cancelLifetime = closeLifetime
	}
	if execution.resources != nil && execution.result.Error == "" && !execution.result.Fatal {
		execution.result.Stage = tui.PickerPrepared
		candidate := &pickerCandidate{execution: execution, cancel: cancel, permit: s.permit, selection: s.model}
		if s.current != nil && s.current.operations != nil {
			candidate.retireSource = s.current.operations.stop
		}
		o.mu.Lock()
		offered = o.currentOperation(generation)
		if offered {
			o.offered = candidate
			s.candidate = candidate
		}
		o.mu.Unlock()
		if offered {
			s.publish(operation, execution.result)
			return true
		}
	}
	if err := closePickerResources(execution.resources); err != nil {
		o.finalErr = err
		return false
	}
	if execution.result.Fatal {
		o.finalErr = errors.New("session picker cleanup or recovery failed")
		if execution.recovery != nil {
			o.finalErr = errors.Join(o.finalErr, execution.recovery.cleanupErr)
		}
		s.publish(ctx, execution.result)
		return false
	}
	o.mu.Lock()
	valid := o.currentOperation(generation)
	o.mu.Unlock()
	if !valid {
		return true
	}
	if request.Source.Valid() && (request.Operation.CreatesJournal() || request.Operation == tui.PickerResume ||
		(request.Operation == tui.PickerOpen && request.ThreadID.Valid())) {
		return s.returnToSource(ctx, execution.result)
	}
	s.publish(operation, execution.result)
	return true
}

func (s *pickerRun) browseRewind(ctx, operation context.Context, generation uint64, request tui.PickerRequest) bool {
	o := s.owner
	result, candidates := o.rewind(operation, request, s.current)
	if result.Request != request {
		return s.returnToSource(ctx, tui.PickerResult{Request: request, Error: "Historical branch selection expired; reopen rewind"})
	}
	if result.Fatal {
		o.finalErr = errors.New("source session history is invalid")
		s.publish(ctx, result)
		return false
	}
	o.mu.Lock()
	current := o.currentOperation(generation)
	if current {
		o.rewindReady = len(candidates) != 0
	}
	o.mu.Unlock()
	if current {
		s.rewind = candidates
		s.publish(operation, result)
	}
	return true
}

func (s *pickerRun) executeCreation(
	ctx, lifetime context.Context,
	generation uint64,
	request tui.PickerRequest,
) pickerExecution {
	o := s.owner
	source := s.current
	permit := s.permit
	selection := creationSelection{target: source.target}
	if s.model != nil {
		selection.target = s.model.target
		selection.transfer, selection.summary = s.model.transfer, s.model.summary
		s.model.stage = modelConsumed
	}
	if request.BrowseID != 0 {
		chosen, ok := s.rewind[request.RewindSelection]
		if !ok {
			return pickerExecution{result: tui.PickerResult{Request: request, Error: "Historical branch selection expired; reopen rewind"}}
		}
		selection.rewind = &chosen
		s.rewind = nil
	}
	intent := pickerHandoffIntent(request.Operation)
	var admitted session.Identity
	execution := o.create(ctx, lifetime, request, source, selection, func(target session.Identity, prepared *config.Config) bool {
		o.mu.Lock()
		defer o.mu.Unlock()
		sameSession := target.SessionID == source.identity.SessionID
		if !o.currentOperation(generation) || o.latest != request ||
			prepared != selection.target || !permit.Matches(source.session, intent) || admitted.ThreadID != "" ||
			(selection.transfer != nil && target.ThreadID != selection.transfer.thread) ||
			(selection.summary != nil && target.ThreadID != selection.summary.thread) ||
			(s.model != nil && (s.model.source != source || s.model.target != selection.target || s.model.id != request.ModelSelectionID)) ||
			!target.ThreadID.Valid() || !target.SessionID.Valid() || target.ThreadID == request.Source ||
			sameSession != (intent == chatRuntime.HandoffBranch) {
			return false
		}
		admitted = target
		return true
	})
	// 发布事实取自持有租约的创建路径，候选及首屏不参与确定发布结果。
	result := &execution.result
	if execution.publication != session.NotPublished && admitted.ThreadID.Valid() {
		publication := tui.CreationPublished
		if execution.publication == session.PublicationUncertain {
			publication = tui.CreationPublicationUncertain
		}
		o.lastCreation = creationReport{
			requestID: request.ID,
			notice:    CreationNotice{target: admitted, publication: publication, operation: request.Operation},
		}
	}
	target := execution.resources
	if result.Request != request || (execution.publication != session.NotPublished && !admitted.ThreadID.Valid()) ||
		(target != nil && (execution.publication != session.Published || target.identity != admitted || !target.matchesTarget(selection.target) ||
			intent == chatRuntime.HandoffFresh && (target.title != request.Title || target.resumed || len(target.history.Turns) != 0))) {
		*result = tui.PickerResult{Request: request, Error: "Created session did not match its request", Fatal: result.Fatal}
	}
	o.lastCreation.applyTo(result)
	return execution
}

func pickerCancellation(request tui.PickerRequest) tui.PickerResult {
	message := "Resume cancelled"
	switch request.Operation {
	case tui.PickerFresh:
		message = "New session cancelled"
	case tui.PickerSelectModel:
		message = "Model selection cancelled"
	case tui.PickerReviewSummary, tui.PickerGenerateSummary:
		message = "Summary transfer cancelled"
	case tui.PickerReviewTransfer:
		message = "History transfer cancelled"
	case tui.PickerBranch:
		message = "Session branch cancelled"
	case tui.PickerRewind:
		message = "Rewind cancelled"
	}
	return tui.PickerResult{Request: request, Error: message}
}

func (s *pickerRun) returnToSource(ctx context.Context, result tui.PickerResult) bool {
	o := s.owner
	o.mu.Lock()
	if o.accepted {
		o.mu.Unlock()
		return true
	}
	o.offered = nil
	o.mu.Unlock()
	if err := s.discardCandidate(); err != nil {
		o.finalErr = err
		return false
	}
	if !chatLive(s.current) {
		o.finalErr = errors.New("active session ended during resume")
		return false
	}
	if s.permit != nil {
		if err := s.permit.Release(context.Background()); err != nil {
			o.finalErr = err
			return false
		}
		s.permit = nil
	}
	s.rewind = nil
	observed := s.model != nil && s.model.observed
	s.model = nil
	if s.current != nil {
		s.discovery = pickerDiscovery{}
	}
	if !chatLive(s.current) {
		o.finalErr = errors.New("active session ended during resume")
		return false
	}
	o.mu.Lock()
	if o.cancelResume != nil {
		result = pickerCancellation(*o.cancelResume)
		o.cancelResume = nil
	}
	o.finishRequestLocked(result.Request.ID)
	o.mu.Unlock()
	if result.Request.Operation.CreatesJournal() {
		o.lastCreation.applyTo(&result)
	} else if s.recovery != nil {
		if s.recovery.uncertain {
			result.Error += ". Target recovery durability is uncertain."
		}
		if s.recovery.committed || s.recovery.artifacts.Durable {
			result.Error += " Completed target recovery changes were retained."
		}
		if s.recovery.artifacts.Changed && !s.recovery.artifacts.Durable {
			result.Error += " Target artifact maintenance may have made changes."
		}
	}
	s.recovery = nil
	result.Stage = tui.PickerCancelled
	result.SummaryObserved = observed
	s.publish(ctx, result)
	return true
}

func (s *pickerRun) activate(ctx context.Context) bool {
	o := s.owner
	candidate := s.candidate
	candidate.cancel()
	s.permit = nil
	source := s.current
	s.discovery = pickerDiscovery{}
	s.current = nil
	if err := closePickerResources(source); err != nil {
		o.finalErr = err
		return false
	}
	o.mu.Lock()
	if o.stopping || signalClosed(o.parentDone) {
		o.mu.Unlock()
		return false
	}
	if !chatLive(candidate.execution.resources) {
		o.mu.Unlock()
		o.finalErr = errors.New("target session ended during handoff")
		return false
	}
	s.current = candidate.execution.resources
	s.model = nil
	o.startup = nil
	if s.current != nil && s.current.runtime != nil {
		s.current.runtime.ActivateHooks()
	}
	s.candidate = nil
	s.recovery = nil
	o.offered = nil
	o.accepted = false
	result := candidate.execution.result
	o.finishRequestLocked(result.Request.ID)
	o.mu.Unlock()
	if s.current != nil && s.current.target != nil {
		view := profilePickerConfig(s.current.target, o.pickerConfig)
		result.ActivatedConfig = &view
	}
	result.Stage = tui.PickerActivated
	result.RewindDraft = candidate.execution.draft
	s.publish(ctx, result)
	return true
}

func (s *pickerRun) publish(ctx context.Context, result tui.PickerResult) {
	select {
	case s.owner.results <- result:
	case <-ctx.Done():
	}
}

func (o *pickerOwner) currentOperation(generation uint64) bool {
	return !o.stopping && o.pending == nil && generation == o.generation &&
		!signalClosed(o.parentDone) && !signalClosed(o.activeDone)
}

// admit 将取消函数的所有权交给 owner；run 的唯一退出清理会调用 Stop。
func (o *pickerOwner) admit(ctx context.Context, generation uint64) (context.Context, context.CancelFunc, bool) {
	opCtx, cancel := context.WithCancel(ctx)
	done := opCtx.Done()
	o.mu.Lock()
	admitted := !o.stopping && o.pending == nil && generation == o.generation &&
		!signalClosed(o.parentDone) && !signalClosed(done)
	if admitted {
		o.activeCancel = cancel
		o.activeDone = done
	}
	o.mu.Unlock()
	if !admitted {
		cancel()
		return nil, nil, false
	}
	return opCtx, cancel, true
}

func signalClosed(done <-chan struct{}) bool {
	select {
	case <-done:
		return true
	default:
		return false
	}
}

func pickerFailure(err error) string {
	failure := fault.Project(primaryFailure(err))
	return string(failure.Code) + ": " + failure.Message
}
