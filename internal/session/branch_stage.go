package session

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"time"

	"easycode/internal/domain"
)

var errBranchSourceUnsafe = errors.New("session branch source is unsafe")
var errBranchSourceEmpty = errors.New("session branch source has no committed user input")
var errStageCleanup = errors.New("session journal staging cleanup failed")

// IsBranchSourceUnsafe 报告源提交边界无法证明，当前源不得继续写入。
func IsBranchSourceUnsafe(err error) bool { return errors.Is(err, errBranchSourceUnsafe) }

// IsBranchSourceEmpty 报告源缺少可派生的已提交用户输入。
func IsBranchSourceEmpty(err error) bool { return errors.Is(err, errBranchSourceEmpty) }

// IsStageCleanupFailure 报告暂存资源的清理未能确认成功。
func IsStageCleanupFailure(err error) bool { return errors.Is(err, errStageCleanup) }

// Publication 描述同一次会话创建的持久发布结局。
type Publication uint8

const (
	NotPublished Publication = iota
	Published
	PublicationUncertain
)

// JournalStage 由宿主的一次交接 worker 独占，直至交出目标租约或完成清理。
type JournalStage struct {
	root        *secureRoot
	expected    *journalWitness
	directory   *os.File
	lease       *JournalLease
	relative    string
	name        string
	stagingName string
	synced      bool
	attempted   bool
	publication Publication
	closeErr    error
}

// PrepareBranch 按活动源的绑定和创建目录核验已确认前缀，并在私有暂存中建立完整的目标记录。
func (repository *Repository) PrepareBranch(ctx context.Context, source *JournalWriter, target domain.ThreadID, title domain.SessionTitle, active RootJournalConfig) (*JournalStage, LoadResult, error) {
	if !active.Provider.Valid() || active.ProviderWire != active.Provider.Wire() || active.Model == "" ||
		!active.ServiceID.Valid() || active.CreationCWD == "" {
		return nil, LoadResult{}, fmt.Errorf("invalid source session binding")
	}
	return repository.prepareBranch(ctx, source, target, title, branchSelection{sourceConfig: &active}, "")
}

// PrepareHistoricalBranch 依据已验证的历史切点准备分支，并核对整个源提交范围。
func (repository *Repository) PrepareHistoricalBranch(ctx context.Context, source *JournalWriter, target domain.ThreadID, title domain.SessionTitle, cut HistoricalCut) (*JournalStage, LoadResult, error) {
	if source == nil || cut.tip.source != source {
		return nil, LoadResult{}, errHistoricalCutStale
	}
	return repository.prepareBranch(ctx, source, target, title, cut.branchSelection, "")
}

// PrepareTransfer 在宿主消费本次授权后，核验最新提交见证并暂存独立的跨服务分支。
func (repository *Repository) PrepareTransfer(ctx context.Context, source *JournalWriter, target domain.ThreadID, tip TransferTip, service domain.ServiceID) (*JournalStage, LoadResult, error) {
	if source == nil || tip.source != source {
		return nil, LoadResult{}, errHistoricalCutStale
	}
	if !service.Valid() {
		return nil, LoadResult{}, fmt.Errorf("invalid target service")
	}
	return repository.prepareBranch(ctx, source, target, "", tip.selection(), service)
}

func (repository *Repository) prepareBranch(ctx context.Context, source *JournalWriter, target domain.ThreadID, title domain.SessionTitle, selection branchSelection, destination domain.ServiceID) (_ *JournalStage, _ LoadResult, resultErr error) {
	if err := contextError(ctx); err != nil {
		return nil, LoadResult{}, err
	}
	if source == nil || !target.Valid() || target == source.identity.ThreadID {
		return nil, LoadResult{}, fmt.Errorf("session branch identity is invalid")
	}
	if title != "" && title.Validate() != nil {
		return nil, LoadResult{}, fmt.Errorf("session branch title is invalid")
	}
	return repository.stageJournal(ctx, target, func(stage *JournalStage) error {
		return stage.writeBranch(ctx, source, title, selection, destination)
	})
}

func (repository *Repository) stageJournal(ctx context.Context, target domain.ThreadID, write func(*JournalStage) error) (*JournalStage, LoadResult, error) {
	if err := repository.CheckThreadSpace(target, false); err != nil {
		return nil, LoadResult{}, err
	}
	return repository.stageAt(ctx, target, directoryCreate, nil, write)
}

func (repository *Repository) stageAt(ctx context.Context, target domain.ThreadID, access directoryAccess, abort func(), write func(*JournalStage) error) (_ *JournalStage, _ LoadResult, resultErr error) {
	root, err := repository.openedRoot()
	if err != nil {
		return nil, LoadResult{}, err
	}
	relative, err := journalRelativePath(target)
	if err != nil {
		return nil, LoadResult{}, err
	}
	if access == directoryCreateAgent {
		relative = path.Join("subagents", relative)
	}
	directory, err := root.openDirectory(ctx, path.Dir(relative), access)
	if err != nil {
		return nil, LoadResult{}, err
	}
	stage := &JournalStage{root: root, directory: directory, relative: relative, name: path.Base(relative)}
	defer func() {
		if resultErr != nil {
			resultErr = errors.Join(resultErr, stage.closeWithFailure(abort))
		}
	}()

	if err := stage.createFile(ctx, target, abort); err != nil {
		return nil, LoadResult{}, err
	}
	stage.lease.agent = access == directoryCreateAgent
	if err := write(stage); err != nil {
		return nil, LoadResult{}, err
	}
	loaded, err := NewLoader().Load(ctx, stage.lease)
	if err != nil {
		return nil, LoadResult{}, err
	}
	if loaded.NeedsRepair() {
		return nil, LoadResult{}, fmt.Errorf("staged journal is incomplete")
	}
	if w := stage.expected; w != nil && (w.bytes != loaded.committedBytes || w.digest != loaded.completeDigest) {
		return nil, LoadResult{}, fmt.Errorf("staged journal does not match approved content")
	}
	return stage, loaded, nil
}

func (stage *JournalStage) createFile(ctx context.Context, thread domain.ThreadID, abort func()) error {
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return fmt.Errorf("generate journal staging name: %w", err)
	}
	stage.stagingName = ".journal-stage-" + hex.EncodeToString(random[:]) + ".tmp"
	file, err := stage.root.openJournal(ctx, stage.directory, stage.stagingName, os.O_CREATE|os.O_EXCL|os.O_RDWR|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	if err = checkJournalEntry(stage.directory, stage.stagingName, file); err == nil {
		stage.lease, err = acquireJournalLease(file, thread)
	}
	if err != nil {
		// 暂存名已创建，但未能确认独占所有权，不能按该名字删除，也不能报告清理成功。
		if abort != nil {
			abort()
		}
		return errors.Join(errStageCleanup, err, file.Close())
	}
	return nil
}

func (stage *JournalStage) writeBranch(ctx context.Context, source *JournalWriter, title domain.SessionTitle, selection branchSelection, destination domain.ServiceID) error {
	file, target, err := stage.lease.beginIO()
	if err != nil {
		return err
	}
	defer stage.lease.endIO()
	cut, err := source.branchPrefix(ctx, file, selection)
	if err != nil {
		return err
	}
	if cut.lastSequence == 0 {
		return errBranchSourceEmpty
	}
	loaded, err := loadJournal(ctx, file, cut.identity.ThreadID)
	if err != nil {
		return checkCopyValidationFailure(ctx, source, file, cut, err)
	}
	if loaded.NeedsRepair() {
		return checkCopyValidationFailure(ctx, source, file, cut, fmt.Errorf("copied source journal has an incomplete tail"))
	}
	if loaded.committedBytes != cut.bytes || loaded.completeDigest != cut.digest {
		return fmt.Errorf("journal staging bytes do not match the source copy")
	}
	if loaded.Identity != cut.identity || loaded.NextSequence != cut.lastSequence+1 {
		return source.MarkBranchSourceUnsafe(fmt.Errorf("session branch source cut is inconsistent"))
	}
	metadata, err := NewReplayPlanner().PlanMetadata(ctx, loaded)
	if err != nil {
		// 暂存副本已与源逐字节核对。只按回放自身的结果分类，迟到的取消不能抹去已确认的损坏。
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return err
		}
		return source.MarkBranchSourceUnsafe(err)
	}
	// 普通分支没有审阅见证，必须在写入目标标记前核对活动源的绑定。历史切点与携史已核验整份源摘要。
	if active := selection.sourceConfig; active != nil && (active.CreationCWD != metadata.SessionMetadata.CreationCWD ||
		!active.MatchesProvider(metadata.SessionMetadata, metadata.ServiceID)) {
		return source.MarkBranchSourceUnsafe(fmt.Errorf("session branch source binding changed"))
	}
	if !metadata.hasCommittedInput {
		return errBranchSourceEmpty
	}
	if title == "" {
		title = defaultBranchTitle(metadata.Title)
	}
	payload := ThreadForkedPayload{
		SourceSequence: cut.lastSequence, SourceSHA256: cut.digest, Title: title,
		ServiceID: metadata.ServiceID, ServiceTransition: SameService,
	}
	if destination != "" {
		if destination == metadata.ServiceID {
			return fmt.Errorf("transfer requires a different service")
		}
		payload.ServiceID, payload.ServiceTransition = destination, AuthorizedTransfer
	}
	draft, err := NewThreadForkedDraft(cut.identity.ThreadID, payload)
	if err != nil {
		return err
	}
	return writeStagedBatch(ctx, file, Identity{SessionID: cut.identity.SessionID, ThreadID: target}, loaded.NextSequence, []RecordDraft{draft})
}

func writeStagedBatch(ctx context.Context, file *os.File, id Identity, seq uint64, drafts []RecordDraft) error {
	if err := contextError(ctx); err != nil {
		return err
	}
	_, data, err := encodeJournalBatch(id, seq, drafts, time.Now)
	if err != nil {
		return err
	}
	return writeStagedBytes(ctx, file, data)
}

func writeStagedBytes(ctx context.Context, file *os.File, data []byte) error {
	if err := contextError(ctx); err != nil {
		return err
	}
	n, err := file.Write(data)
	if err != nil {
		return fmt.Errorf("write staged journal: %w", err)
	}
	if n != len(data) {
		return fmt.Errorf("write staged journal: %w", io.ErrShortWrite)
	}
	return nil
}

func checkCopyValidationFailure(ctx context.Context, source *JournalWriter, file *os.File, cut branchCut, cause error) error {
	if err := contextError(ctx); err != nil {
		return err
	}
	// 已匹配审阅见证或明确为暂存文件的 I/O 失败时，即使重读成功也不能归因于源。
	var pathErr *os.PathError
	if cut.matchedTip || errors.As(cause, &pathErr) {
		return cause
	}
	// 只有暂存读取出的完整字节与源复制值一致时，语法错误才归属于源。
	witness := journalWitness{bytes: cut.bytes, digest: cut.digest}
	if err := witness.verify(file); err != nil {
		return errors.Join(cause, err)
	}
	if err := contextError(ctx); err != nil {
		return err
	}
	return source.MarkBranchSourceUnsafe(cause)
}

// journalWitness 绑定已知原始字节。路由和文件身份检查不能识别同一文件的等长改写。
type journalWitness struct {
	bytes  int64
	digest string
}

func (w journalWitness) verify(file *os.File) error {
	info, err := file.Stat()
	if err != nil {
		return fmt.Errorf("inspect staged journal: %w", err)
	}
	if info.Size() != w.bytes {
		return fmt.Errorf("staged journal length changed")
	}
	digest := sha256.New()
	count, err := io.Copy(digest, io.NewSectionReader(file, 0, w.bytes))
	if err != nil {
		return fmt.Errorf("verify staged journal: %w", err)
	}
	if count != w.bytes || hex.EncodeToString(digest.Sum(nil)) != w.digest {
		return fmt.Errorf("staged journal content changed")
	}
	return nil
}

func (stage *JournalStage) verifyPublication(name string, file *os.File) error {
	if err := stage.root.checkJournalRoute(stage.relative, stage.directory, name, file); err != nil {
		return err
	}
	if stage.expected != nil {
		return stage.expected.verify(file)
	}
	return nil
}

func defaultBranchTitle(source domain.SessionTitle) domain.SessionTitle {
	if source != "" {
		if title, err := domain.ParseSessionTitle(string(source) + " (Branch)"); err == nil {
			return title
		}
	}
	return domain.SessionTitle("Conversation (Branch)")
}

// Sync 在接纳发布前同步完整候选文件，接纳仍由调用者持有。
func (stage *JournalStage) Sync(ctx context.Context) error {
	if err := contextError(ctx); err != nil {
		return err
	}
	if stage == nil || stage.lease == nil || stage.attempted {
		return fmt.Errorf("journal stage is unavailable for sync")
	}
	file, _, err := stage.lease.beginIO()
	if err != nil {
		return err
	}
	defer stage.lease.endIO()
	if err := stage.root.syncJournalFile(file); err != nil {
		return fmt.Errorf("sync staged journal: %w", err)
	}
	if stage.expected != nil {
		if err := stage.verifyPublication(stage.stagingName, file); err != nil {
			return err
		}
	}
	stage.synced = true
	return contextError(ctx)
}

// Publish 执行已接纳的唯一发布，返回实际持久结果，不因后来取消而中断。
func (stage *JournalStage) Publish() (Publication, error) {
	if stage == nil || stage.lease == nil || !stage.synced {
		return NotPublished, fmt.Errorf("journal stage is unavailable for publication")
	}
	if stage.attempted {
		return stage.publication, fmt.Errorf("journal publication was already attempted")
	}
	stage.attempted = true
	file, _, err := stage.lease.beginIO()
	if err != nil {
		return NotPublished, err
	}
	defer stage.lease.endIO()
	callSecurePathHook(stage.root.publicationHooks().beforeJournalPublish, stage.relative)
	if err := stage.verifyPublication(stage.stagingName, file); err != nil {
		return NotPublished, err
	}
	if err := renameJournalNoReplace(stage.directory, stage.stagingName, stage.name); err != nil {
		if !errors.Is(err, fs.ErrExist) && checkJournalEntry(stage.directory, stage.stagingName, file) != nil {
			stage.publication = PublicationUncertain
		}
		return stage.publication, fmt.Errorf("publish session journal: %w", err)
	}
	stage.publication = PublicationUncertain
	callSecurePathHook(stage.root.publicationHooks().afterJournalRename, stage.relative)
	if err := stage.root.checkJournalRoute(stage.relative, stage.directory, stage.name, file); err != nil {
		return stage.publication, err
	}
	if err := stage.root.syncJournalDirectory(stage.directory); err != nil {
		return stage.publication, fmt.Errorf("sync session journal directory: %w", err)
	}
	if err := stage.verifyPublication(stage.name, file); err != nil {
		return stage.publication, err
	}
	stage.publication = Published
	return stage.publication, nil
}

// TakeLease 将已确认发布的原目标句柄交给宿主继续装配。
func (stage *JournalStage) TakeLease() (*JournalLease, error) {
	if stage == nil || stage.lease == nil || stage.publication != Published {
		return nil, fmt.Errorf("journal publication is not confirmed")
	}
	lease := stage.lease
	stage.lease = nil
	return lease, nil
}

// Close 只清理本尝试拥有且仍在暂存名下的文件，不删除正式条目。
func (stage *JournalStage) Close() error {
	return stage.closeWithFailure(nil)
}

// closeWithFailure 在第一次清理失败时立即封锁同批交付，剩余句柄仍由原所有者逐一释放。
func (stage *JournalStage) closeWithFailure(abort func()) error {
	if stage == nil {
		return nil
	}
	if stage.directory == nil {
		return stage.closeErr
	}
	record := func(err error) {
		if err == nil {
			return
		}
		if stage.closeErr == nil {
			if abort != nil {
				abort()
			}
			stage.closeErr = errStageCleanup
		}
		stage.closeErr = errors.Join(stage.closeErr, err)
	}
	if stage.lease != nil {
		record(stage.discardStage())
		record(stage.lease.Close())
		stage.lease = nil
	}
	record(stage.directory.Close())
	stage.directory = nil
	return stage.closeErr
}

func (stage *JournalStage) discardStage() error {
	file, _, err := stage.lease.beginIO()
	if err != nil {
		return err
	}
	defer stage.lease.endIO()
	if err := checkJournalEntry(stage.directory, stage.stagingName, file); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	if err := unlinkJournalStage(stage.directory, stage.stagingName); err != nil {
		return err
	}
	return stage.directory.Sync()
}

// ConfirmJournalDurability 在原目标租约下重新确认正式日志，早于修复和续写。
func (repository *Repository) ConfirmJournalDurability(ctx context.Context, lease *JournalLease) (resultErr error) {
	if err := contextError(ctx); err != nil {
		return err
	}
	root, err := repository.openedRoot()
	if err != nil {
		return err
	}
	file, thread, err := lease.beginIO()
	if err != nil {
		return err
	}
	defer lease.endIO()
	relative, err := journalRelativePath(thread)
	if err != nil {
		return err
	}
	if lease.agent {
		relative = path.Join("subagents", relative)
	}
	directory, err := root.openDirectory(ctx, path.Dir(relative), directoryExisting)
	if err != nil {
		return err
	}
	defer func() { resultErr = errors.Join(resultErr, directory.Close()) }()
	name := path.Base(relative)
	if err := root.checkJournalRoute(relative, directory, name, file); err != nil {
		return err
	}
	if err := root.syncJournalFile(file); err != nil {
		return fmt.Errorf("sync restored session journal: %w", err)
	}
	if err := root.checkJournalRoute(relative, directory, name, file); err != nil {
		return err
	}
	if err := contextError(ctx); err != nil {
		return err
	}
	if err := root.syncJournalDirectory(directory); err != nil {
		return fmt.Errorf("sync restored journal directory: %w", err)
	}
	return errors.Join(root.checkJournalRoute(relative, directory, name, file), contextError(ctx))
}
