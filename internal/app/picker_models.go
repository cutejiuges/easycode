package app

import (
	"context"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"unicode"

	"easycode/internal/config"
	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/protocol"
	"easycode/internal/session"
	"easycode/internal/tui"
)

// modelPreparation 只归交接 worker 持有。界面只回传上次准备号，不接触凭据或日志见证。
type modelPreparation struct {
	id        uint64
	source    *chatResources
	target    *config.Config
	serviceID domain.ServiceID
	view      tui.ModelSelection
	transfer  *historyTransfer
	stage     modelPreparationStage
	summary   *summaryTransfer
	observed  bool
}

type modelPreparationStage uint8

const (
	modelSelected modelPreparationStage = iota + 1
	modelAwaitingCost
	modelReviewing
	modelConsumed
)

type historyTransfer struct {
	tip    session.TransferTip
	thread domain.ThreadID
}

func (s *pickerRun) activeTarget() *config.Config {
	if s.current != nil {
		return s.current.target
	}
	return s.owner.startup
}

func modelDirectory(profiles config.Profiles) []tui.ModelProfile {
	entries := profiles.Entries()
	rows := make([]tui.ModelProfile, len(entries))
	for i, entry := range entries {
		rows[i] = modelRow(entry)
	}
	return rows
}

func modelRow(entry config.ProfileEntry) tui.ModelProfile {
	row := tui.ModelProfile{
		Name: entry.Name, Default: entry.Default, Provider: string(entry.Family),
		Model: protocol.StatusModelIdentity(entry.Model), Effort: entry.Effort,
		Window: "not configured", Transport: string(entry.Transport),
	}
	if entry.Window > 0 {
		row.Window = strconv.FormatUint(entry.Window, 10)
	}
	if row.Effort == "" {
		row.Effort = "not set"
	}
	if row.Transport == "" {
		row.Transport = "not set"
	}
	return row
}

func profilePickerConfig(cfg *config.Config, view tui.PickerConfig) tui.PickerConfig {
	view.Profile, view.ProfileSource, view.ExplicitConfig = cfg.ProfileName, string(cfg.ProfileSource), cfg.Explicit
	view.Family, view.Wire, view.Model = cfg.Provider.Family, cfg.Provider.Family.Wire(), cfg.Provider.Model
	return view
}

// modelOrigin 只向本机确认页交付可辨认的来源和短标识。服务比较始终使用完整标识。
func modelOrigin(p config.Provider, id domain.ServiceID) (string, error) {
	u, err := url.Parse(p.BaseURL)
	if err != nil || !id.Valid() || len(u.Host) > 256 || strings.IndexFunc(u.Host, func(r rune) bool {
		return !unicode.IsPrint(r) || unicode.IsSpace(r) || unicode.Is(unicode.Cf, r)
	}) >= 0 {
		return "", fault.New(fault.CodeInvalidConfiguration, "service origin cannot be displayed safely")
	}
	// 仅重建来源。转义非 ASCII 主机名和 IPv6 区域分隔符，不把租户路径交给终端。
	origin := url.URL{Scheme: u.Scheme, Host: u.Host}
	return origin.String() + " [" + string(id[:12]) + "]", nil
}

func (s *pickerRun) selectModel(request tui.PickerRequest) (*modelPreparation, error) {
	source := s.current
	if source.target.ProfileName == "" || request.Profile == source.target.ProfileName {
		return nil, fault.New(fault.CodeInvalidInput, "choose a different named profile")
	}
	target, err := s.owner.profiles.Prepare(request.Profile)
	if err != nil {
		return nil, err
	}
	p := target.Provider
	current := source.target.Provider
	from, to := source.binding.serviceID, p.ServiceID()
	origin, err := modelOrigin(p, to)
	if err != nil {
		return nil, err
	}
	sourceOrigin, err := modelOrigin(current, from)
	if err != nil {
		return nil, err
	}
	if from != to && origin == sourceOrigin {
		return nil, fault.New(fault.CodeInvalidConfiguration, "service identifiers cannot be distinguished")
	}
	inference, err := target.InferenceSettings()
	if err != nil {
		return nil, err
	}
	row := modelRow(config.ProfileEntry{Name: target.ProfileName, Family: p.Family, Model: p.Model,
		Effort: string(inference.Effort()), Window: target.ContextBudget.Window(), Transport: target.CachePolicy().Transport()})
	hasHistory := source.creationCWD == s.owner.cwd && source.transcriptQueries.hasCommittedInput()
	view := tui.ModelSelection{MaySummarize: hasHistory && current.Family != p.Family, Target: row, Origin: origin, SourceOrigin: sourceOrigin, Wire: p.Family.Wire(),
		MayTransfer: from != to && current.Family == p.Family && source.binding.wire == p.Family.Wire() && current.Model == p.Model &&
			hasHistory}
	return &modelPreparation{stage: modelSelected, id: request.ID, source: source, target: &target, serviceID: to, view: view}, nil
}

func (q *transcriptQueries) hasCommittedInput() bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	return !q.invalid && !q.closed && len(q.inputs) > 0
}

// reviewTransfer 在交接许可内重新读取完整已提交范围，仅保留本次授权必需的见证。
func (s *pickerRun) reviewTransfer(ctx context.Context, request tui.PickerRequest) error {
	plan, _, err := s.current.branchSnapshot(ctx, s.owner.cwd, (*session.JournalWriter).ReadTransferSnapshot)
	if err != nil {
		return err
	}
	tip, err := plan.TransferTip()
	if err != nil {
		return fault.New(fault.CodeInvalidInput, "session requires a complete committed input")
	}
	thread, err := domain.GenerateThreadID()
	if err != nil {
		return fault.New(fault.CodeSessionWrite, "session identity could not be generated")
	}
	s.model.stage = modelReviewing
	s.model.transfer = &historyTransfer{tip: tip, thread: thread}
	s.model.id = request.ID
	s.model.view.SourceSeq = tip.Sequence()
	s.model.view.TargetThread = thread
	return nil
}

func (s *pickerRun) presentModel(ctx, operation context.Context, generation uint64, request tui.PickerRequest) bool {
	var err error
	var review tui.SummaryReview
	switch request.Operation {
	case tui.PickerSelectModel:
		s.model, err = s.selectModel(request)
	case tui.PickerReviewTransfer:
		err = s.reviewTransfer(operation, request)
	case tui.PickerReviewSummary:
		review, err = s.reviewSummary(operation, request)
	case tui.PickerGenerateSummary:
		review, err = s.generateSummary(ctx, operation, request)
		if ctx.Err() != nil || errors.Is(err, errSummaryShutdown) {
			if ctx.Err() == nil {
				s.owner.finalErr = err
			}
			return false
		}
	}
	if err != nil {
		result := tui.PickerResult{Request: request, Error: pickerFailure(err)}
		if session.IsBranchSourceUnsafe(err) {
			result.Fatal = true
			s.owner.finalErr = errors.New("source session history is invalid")
			s.publish(ctx, result)
			return false
		}
		return s.returnToSource(ctx, result)
	}
	o := s.owner
	o.mu.Lock()
	valid := o.currentOperation(generation)
	if valid {
		o.modelStage = s.model.stage
	}
	o.mu.Unlock()
	if valid {
		s.publish(operation, tui.PickerResult{Request: request, Selection: s.model.view, Summary: review})
	}
	return true
}

// modelStepLocked 只接受最新一次已准备页面允许的后继。提交后立即撤销上一步资格。
func (o *pickerOwner) modelStepLocked(r tui.PickerRequest) bool {
	if o.modelStage == 0 || o.latest.ID != r.ModelSelectionID || o.latest.Source != r.Source {
		return false
	}
	switch o.modelStage {
	case modelSelected:
		return r.Operation == tui.PickerFresh || r.Operation == tui.PickerReviewTransfer || r.Operation == tui.PickerReviewSummary
	case modelAwaitingCost:
		return r.Operation == tui.PickerGenerateSummary
	case modelReviewing:
		return r.Operation == tui.PickerBranch
	}
	return false
}

func validModelRequest(r tui.PickerRequest) bool {
	if r.Operation == tui.PickerSelectModel {
		return r.Source.Valid() && config.ValidProfileName(r.Profile) && r.ModelSelectionID == 0
	}
	if r.Profile != "" {
		return false
	}
	if r.ModelSelectionID == 0 {
		return !r.Operation.ModelStep()
	}
	return r.Source.Valid() && r.Title == "" && r.BrowseID == 0 &&
		(r.Operation.ModelStep() || r.Operation.CreatesJournal())
}

func (s *pickerRun) validModelStep(r tui.PickerRequest) bool {
	m := s.model
	if m == nil || m.id != r.ModelSelectionID || m.source != s.current {
		return false
	}
	switch r.Operation {
	case tui.PickerFresh:
		return m.stage == modelSelected
	case tui.PickerReviewTransfer, tui.PickerReviewSummary:
		eligible := r.Operation == tui.PickerReviewTransfer && m.view.MayTransfer || r.Operation == tui.PickerReviewSummary && m.view.MaySummarize
		return m.stage == modelSelected && eligible && s.current.creationCWD == s.owner.cwd && s.current.transcriptQueries.hasCommittedInput()
	case tui.PickerGenerateSummary:
		return m.stage == modelAwaitingCost && m.summary != nil
	case tui.PickerBranch:
		if m.stage != modelReviewing {
			return false
		}
		if m.summary != nil {
			return m.summary.thread == m.view.TargetThread && m.summary.fork.Tip.Sequence() == m.view.SourceSeq
		}
		return m.transfer != nil && m.transfer.thread == m.view.TargetThread && m.transfer.tip.Sequence() == m.view.SourceSeq
	}
	return false
}

func (r *chatResources) matchesTarget(cfg *config.Config) bool {
	return r.target == cfg && r.binding.serviceID == cfg.Provider.ServiceID()
}

// matchesSelection 在接管临界区只比较宿主的实例身份和已冻结的有界值。
func (c *pickerCandidate) matchesSelection() bool {
	if c.selection == nil {
		return true
	}
	m := c.selection
	r := c.execution.resources
	return r != nil && r.target == m.target && r.binding.serviceID == m.serviceID &&
		c.execution.result.Request.ModelSelectionID == m.id &&
		r.identity.ThreadID == c.execution.result.CreatedThreadID &&
		r.identity.SessionID == c.execution.result.CreatedSessionID
}
