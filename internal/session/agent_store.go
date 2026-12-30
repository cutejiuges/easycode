package session

import (
	"context"
	"errors"
	"io/fs"
	"path"
	"time"

	"easycode/internal/domain"
)

func NewAgentOriginDraft(o AgentOrigin) (RecordDraft, error) {
	if err := o.Validate(); err != nil {
		return RecordDraft{}, err
	}
	return encodeDraft(EventAgentCreated, o.Parent.ThreadID, "", o)
}

// CheckThreadSpace 排除另一命名空间已发布的同名日志。只检查目录项，不读内容。
func (r *Repository) CheckThreadSpace(id domain.ThreadID, agent bool) error {
	root, err := r.openedRoot()
	if err != nil {
		return err
	}
	rel, err := journalRelativePath(id)
	if err != nil {
		return err
	}
	if !agent {
		rel = path.Join("subagents", rel)
	}
	return root.requireAbsent(rel)
}

func (root *secureRoot) requireAbsent(rel string) error {
	dir, err := root.openDirectory(context.Background(), path.Dir(rel), directoryExisting)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return errors.Join(requireAbsentAt(dir, path.Base(rel)), dir.Close())
}

// OpenAgent 仅为父线程本地核验打开指定私有日志。
func (r *Repository) OpenAgent(ctx context.Context, link domain.AgentLink) (*JournalLease, error) {
	if err := link.Validate(); err != nil {
		return nil, err
	}
	if err := r.CheckThreadSpace(link.Child, true); err != nil {
		return nil, err
	}
	return r.openAt(ctx, link.Child, true)
}

// PublishAgent 完整接管已发布起点，发布不明时保留目标和父缺口。
func (r *Repository) PublishAgent(ctx context.Context, o AgentOrigin, abort func()) (writer *JournalWriter, state Publication, err error) {
	draft, err := NewAgentOriginDraft(o)
	if err != nil {
		return nil, NotPublished, err
	}
	child := o.Link.Child
	id := Identity{SessionID: o.Parent.SessionID, ThreadID: child}
	if err = r.CheckThreadSpace(child, true); err != nil {
		return nil, PublicationUncertain, err
	}
	if err = r.root.requireAbsent(path.Join("artifacts", string(child))); err != nil {
		return nil, PublicationUncertain, err
	}
	stage, loaded, err := r.stageAt(ctx, child, directoryCreateAgent, abort, func(s *JournalStage) error {
		_, data, err := encodeJournalBatch(id, 1, []RecordDraft{draft}, time.Now)
		if err != nil {
			return err
		}
		s.expected = &journalWitness{bytes: int64(len(data)), digest: domain.ContentFingerprint(data)}
		return writeStagedBytes(ctx, s.lease.file, data)
	})
	if err != nil {
		if IsStageCleanupFailure(err) {
			state = PublicationUncertain
		}
		return nil, state, err
	}
	defer func() {
		if state == PublicationUncertain {
			abort()
		}
		if closeErr := stage.closeWithFailure(abort); closeErr != nil {
			state = PublicationUncertain
			err = errors.Join(err, closeErr)
		}
	}()
	if err = stage.Sync(ctx); err != nil {
		return nil, NotPublished, err
	}
	if err = ctx.Err(); err != nil {
		return nil, NotPublished, err
	}
	state, err = stage.Publish()
	if err != nil {
		if errors.Is(err, fs.ErrExist) {
			state = PublicationUncertain
		}
		return nil, state, err
	}
	if err = r.CheckThreadSpace(child, true); err != nil {
		return nil, PublicationUncertain, err
	}
	if err = r.root.requireAbsent(path.Join("artifacts", string(child))); err != nil {
		return nil, PublicationUncertain, err
	}
	lease, err := stage.TakeLease()
	if err != nil {
		return nil, PublicationUncertain, err
	}
	writer, err = startLeasedWriter(lease, id, loaded.NextSequence, abort)
	if err != nil {
		abort()
		return nil, PublicationUncertain, errors.Join(err, lease.Close())
	}
	return writer, Published, nil
}
