package session

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"easycode/internal/domain"
)

// RootJournalConfig 只包含可以进入 Session metadata 的非敏感恢复字段。
type RootJournalConfig struct {
	Provider     domain.ProviderFamily
	ProviderWire string
	Model        string
	ServiceID    domain.ServiceID
	CreationCWD  string
	CreatedAt    time.Time
}

// MatchesProvider 按根的协议与模型、当前线程的有效服务核对绑定。跨服务分支不能沿用根服务。
func (config RootJournalConfig) MatchesProvider(root SessionMetaPayload, service domain.ServiceID) bool {
	return config.Provider == root.Provider && config.ProviderWire == root.ProviderWire &&
		config.Model == root.Model && config.ServiceID == service
}

// GenerateRootIdentity 生成彼此独立的 UUIDv7 Session 与 root Thread 标识。
func GenerateRootIdentity() (Identity, error) {
	sessionID, err := domain.GenerateSessionID()
	if err != nil {
		return Identity{}, err
	}
	threadID, err := domain.GenerateThreadID()
	if err != nil {
		return Identity{}, err
	}
	return Identity{SessionID: sessionID, ThreadID: threadID}, nil
}

// NormalizeCreationCWD 将创建目录规范化为绝对路径，但不解析 symlink 或改变进程目录。
func NormalizeCreationCWD(value string) (string, error) {
	if strings.TrimSpace(value) == "" {
		return "", fmt.Errorf("session creation cwd is required")
	}
	absolute, err := filepath.Abs(value)
	if err != nil {
		return "", fmt.Errorf("resolve session creation cwd: %w", err)
	}
	return filepath.Clean(absolute), nil
}

// CreateRootJournal 创建 journal 并 durable 写入唯一的初始 metadata batch。
func CreateRootJournal(
	ctx context.Context,
	repository *Repository,
	identity Identity,
	config RootJournalConfig,
) (*JournalWriter, []Record, error) {
	if repository == nil {
		return nil, nil, fmt.Errorf("session repository is required")
	}
	drafts, err := rootJournalDrafts(identity, config)
	if err != nil {
		return nil, nil, err
	}
	lease, err := repository.Create(ctx, identity.ThreadID)
	if err != nil {
		return nil, nil, err
	}
	writer, err := StartJournalWriter(lease, identity, 1)
	if err != nil {
		return nil, nil, errors.Join(err, lease.Close())
	}
	records, err := writer.AppendBatch(ctx, drafts)
	if err != nil {
		closeErr := writer.Close(context.Background())
		return nil, nil, errors.Join(err, closeErr)
	}
	return writer, records, nil
}

func rootJournalDrafts(identity Identity, config RootJournalConfig) ([]RecordDraft, error) {
	if !identity.SessionID.Valid() || !identity.ThreadID.Valid() {
		return nil, fmt.Errorf("root session identity is invalid")
	}
	if !config.Provider.Valid() || strings.TrimSpace(config.ProviderWire) == "" || strings.TrimSpace(config.Model) == "" {
		return nil, fmt.Errorf("root session provider metadata is invalid")
	}
	creationCWD, err := NormalizeCreationCWD(config.CreationCWD)
	if err != nil {
		return nil, err
	}
	createdAt := config.CreatedAt.UTC()
	if config.CreatedAt.IsZero() {
		createdAt = time.Now().UTC()
	}
	sessionDraft, err := NewSessionMetaDraft(SessionMetaPayload{
		RootThreadID: identity.ThreadID, CreatedAt: createdAt,
		Provider: config.Provider, ProviderWire: config.ProviderWire,
		Model: config.Model, ServiceID: config.ServiceID, CreationCWD: creationCWD,
	})
	if err != nil {
		return nil, err
	}
	threadDraft, err := NewThreadMetaDraft(ThreadMetaPayload{Root: true})
	if err != nil {
		return nil, err
	}
	return []RecordDraft{sessionDraft, threadDraft}, nil
}

// PrepareRoot 在私有日志内写完根元数据和可选标题，发布前校验实际可回放的初态。
func (repository *Repository) PrepareRoot(ctx context.Context, id Identity, config RootJournalConfig, title domain.SessionTitle) (*JournalStage, LoadResult, error) {
	if err := contextError(ctx); err != nil {
		return nil, LoadResult{}, err
	}
	drafts, err := rootJournalDrafts(id, config)
	if err != nil {
		return nil, LoadResult{}, err
	}
	stage, loaded, err := repository.stageJournal(ctx, id.ThreadID, func(stage *JournalStage) error {
		file, _, err := stage.lease.beginIO()
		if err != nil {
			return err
		}
		defer stage.lease.endIO()
		if err := writeStagedBatch(ctx, file, id, 1, drafts); err != nil || title == "" {
			return err
		}
		name, err := NewSessionTitleUpdatedDraft(title)
		if err != nil {
			return err
		}
		return writeStagedBatch(ctx, file, id, 3, []RecordDraft{name})
	})
	if err != nil {
		return nil, LoadResult{}, err
	}
	meta, err := NewReplayPlanner().PlanMetadata(ctx, loaded)
	if err == nil && (!loaded.InitialRoot() || meta.Identity != id || meta.Title != title ||
		!bytes.Equal(loaded.Records[0].Payload, drafts[0].PayloadBytes())) {
		err = fmt.Errorf("staged root journal does not match the requested session")
	}
	if err != nil {
		return nil, LoadResult{}, errors.Join(err, stage.Close())
	}
	return stage, loaded, nil
}

// InitialRoot 根据已通过回放校验的提交前缀识别空白根，未提交的可修复尾部不参与判断。
func (loaded LoadResult) InitialRoot() bool {
	return len(loaded.Records) >= 2 && loaded.Records[0].EventKind == EventSessionMeta &&
		(len(loaded.Records) == 2 || len(loaded.Records) == 3 && loaded.Records[2].EventKind == EventSessionTitleUpdated)
}
