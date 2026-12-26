package session

import (
	"fmt"
	"time"

	"easycode/internal/codec"
	"easycode/internal/domain"
)

// ServiceTransition 区分继承服务与本次明确授权的跨服务派生。
type ServiceTransition string

const (
	SameService        ServiceTransition = "same_service"
	AuthorizedTransfer ServiceTransition = "authorized_transfer"
)

// ThreadForkedPayload 绑定源提交、完整前缀、子线程初始标题与有效服务。
type ThreadForkedPayload struct {
	SourceSequence    uint64              `json:"source_seq"`
	SourceSHA256      string              `json:"source_sha256"`
	Title             domain.SessionTitle `json:"title"`
	ServiceID         domain.ServiceID    `json:"service_id"`
	ServiceTransition ServiceTransition   `json:"service_transition"`
}

// BranchMetadata 描述已验证的当前线程创建事实，不读取父线程。
type BranchMetadata struct {
	ParentThreadID domain.ThreadID
	CreatedAt      time.Time
	// SourceSequence 是本文件复制来的最后序号。独立摘要起点没有复制段，值为零。
	SourceSequence uint64
}

// NewThreadForkedDraft 创建子线程的单条归属转换事实草稿。
func NewThreadForkedDraft(parent domain.ThreadID, payload ThreadForkedPayload) (RecordDraft, error) {
	if !parent.Valid() {
		return RecordDraft{}, fmt.Errorf("thread fork parent identity is invalid")
	}
	if err := payload.Validate(); err != nil {
		return RecordDraft{}, err
	}
	return encodeDraft(EventThreadForked, parent, "", payload)
}

// Validate 校验切点、规范前缀摘要和初始标题。
func (payload ThreadForkedPayload) Validate() error {
	if payload.SourceSequence == 0 || payload.Title.Validate() != nil || !domain.ValidFingerprint(payload.SourceSHA256) {
		return fmt.Errorf("thread fork payload is invalid")
	}
	if !payload.ServiceID.Valid() || payload.ServiceTransition != SameService && payload.ServiceTransition != AuthorizedTransfer {
		return fmt.Errorf("thread fork service binding is invalid")
	}
	return nil
}

// DecodeThreadForkedPayload 校验当前分支事实的外层和完整必填字段。
func DecodeThreadForkedPayload(record Record) (ThreadForkedPayload, error) {
	if record.EventKind != EventThreadForked || validateThreadForkedEnvelope(record) != nil {
		return ThreadForkedPayload{}, fmt.Errorf("thread fork record envelope is invalid")
	}
	payload, err := decodeThreadForkedPayload(record.Payload)
	if err != nil || payload.SourceSequence != record.Sequence-1 {
		return ThreadForkedPayload{}, fmt.Errorf("thread fork source sequence or payload is invalid")
	}
	return payload, nil
}

func decodeThreadForkedPayload(data []byte) (ThreadForkedPayload, error) {
	var payload ThreadForkedPayload
	if err := codec.UnmarshalRecord(data, &payload); err != nil {
		return ThreadForkedPayload{}, fmt.Errorf("thread fork payload is invalid")
	}
	return payload, payload.Validate()
}

func validateThreadForkedEnvelope(record Record) error {
	if record.Sequence < 2 || record.BatchID != record.Sequence || record.BatchIndex != 0 || record.BatchSize != 1 ||
		record.TurnID != "" || !record.ParentThreadID.Valid() || !record.ThreadID.Valid() || record.ParentThreadID == record.ThreadID {
		return fmt.Errorf("thread fork record envelope is invalid")
	}
	return nil
}
