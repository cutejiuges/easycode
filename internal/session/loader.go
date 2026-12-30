package session

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"

	"easycode/internal/domain"
)

// RepairKind 区分允许自动截断的两种尾部损坏。
type RepairKind string

const (
	RepairNone            RepairKind = ""
	RepairHalfLine        RepairKind = "truncated_half_line"
	RepairIncompleteBatch RepairKind = "truncated_incomplete_batch"
)

// RepairReport 只报告结构信息，不回显被截断的 payload。
type RepairReport struct {
	Repaired      bool       `json:"repaired"`
	Kind          RepairKind `json:"kind,omitempty"`
	TruncatedFrom int64      `json:"truncated_from,omitempty"`
	RemovedBytes  int64      `json:"removed_bytes,omitempty"`
}

// LoadResult 是完成只读结构校验后的 journal 快照。
type LoadResult struct {
	agent          bool
	Identity       Identity
	Records        []Record
	NextSequence   uint64
	Repair         RepairReport
	repair         *repairTicket
	committedBytes int64
	completeDigest string
	historical     *historicalSnapshot
}

// Loader 负责有界结构加载，不解释 turn 或 Provider 语义。
type Loader struct{}

// NewLoader 创建无外部副作用的 Loader。
func NewLoader() *Loader {
	return &Loader{}
}

// Load 借用 lease 的同一 handle 完整校验 journal，并返回待修复尾部；调用方完成语义验证后显式调用 Repair。
func (loader *Loader) Load(ctx context.Context, lease *JournalLease) (LoadResult, error) {
	if err := contextError(ctx); err != nil {
		return LoadResult{}, err
	}
	if loader == nil {
		return LoadResult{}, fmt.Errorf("session loader is required")
	}
	file, threadID, err := lease.beginIO()
	if err != nil {
		return LoadResult{}, err
	}
	defer lease.endIO()
	result, err := loadJournal(ctx, file, threadID)
	if err != nil {
		return LoadResult{}, err
	}
	if lease.agent != (len(result.Records) > 0 && result.Records[0].EventKind == EventAgentCreated) {
		return LoadResult{}, replayCorrupt("journal namespace mismatch")
	}
	result.agent = lease.agent
	if result.repair != nil {
		result.repair.lease = lease
	}
	lease.mu.Lock()
	lease.repair = result.repair
	lease.committedBytes = result.committedBytes
	lease.mu.Unlock()
	return result, nil
}

func loadJournal(ctx context.Context, file *os.File, expectedThreadID domain.ThreadID) (LoadResult, error) {
	info, err := file.Stat()
	if err != nil {
		return LoadResult{}, fmt.Errorf("inspect session journal: %w", err)
	}
	return loadJournalRange(ctx, io.NewSectionReader(file, 0, info.Size()), info.Size(), expectedThreadID, nil)
}

func loadJournalRange(ctx context.Context, source io.Reader, originalSize int64, expectedThreadID domain.ThreadID, turnStarts map[uint64]int64) (LoadResult, error) {
	digest := sha256.New()
	// 全量发现时短日志占多数。读取范围由同一租约确定，避免为每个短文件分配整块缓冲。
	reader := bufio.NewReaderSize(source, int(min(originalSize, 64<<10)))
	committed := make([]Record, 0)
	currentBatch := make([]Record, 0)
	var identity Identity
	var threads map[domain.ThreadID]struct{}
	expectedSequence := uint64(1)
	offset := int64(0)
	batchOffset := int64(0)
	batchBytes := 0

	for {
		if err := contextError(ctx); err != nil {
			return LoadResult{}, err
		}
		lineOffset := offset
		line, terminated, readErr := readBoundedLine(reader)
		if readErr != nil && !errors.Is(readErr, io.EOF) {
			return LoadResult{}, corrupt(readErr)
		}
		if errors.Is(readErr, io.EOF) && len(line) == 0 {
			break
		}
		consumed := len(line)
		if terminated {
			consumed++
		}
		offset += int64(consumed)

		if !terminated {
			truncateAt := lineOffset
			if len(currentBatch) > 0 {
				truncateAt = batchOffset
			}
			_, _ = digest.Write(line)
			ticket := &repairTicket{size: originalSize, offset: truncateAt, kind: RepairHalfLine, inputs: collectTornInputAssociations(currentBatch)}
			copy(ticket.digest[:], digest.Sum(nil))
			return finishJournalLoad(identity, committed, expectedThreadID, truncateAt, ticket)
		}

		record, decodeErr := DecodeRecord(line)
		if decodeErr != nil {
			return LoadResult{}, corrupt(decodeErr)
		}
		if record.Sequence != expectedSequence {
			return LoadResult{}, corrupt(fmt.Errorf("session sequence is not continuous"))
		}
		if turnStarts != nil && record.EventKind == EventTurnStarted && record.ThreadID == expectedThreadID {
			turnStarts[record.Sequence] = lineOffset
		}
		if identity.SessionID == "" {
			identity = Identity{SessionID: record.SessionID, ThreadID: record.ThreadID}
		} else if record.SessionID != identity.SessionID {
			return LoadResult{}, corrupt(fmt.Errorf("session identity changed"))
		}
		if record.EventKind == EventThreadSummaryForked {
			origin, err := DecodeThreadSummaryForkedPayload(record)
			if err != nil {
				return LoadResult{}, corrupt(err)
			}
			// 即使父文件不可见，也不能在后代段回到已知的父或真实根。
			threads = map[domain.ThreadID]struct{}{record.ThreadID: {}, record.ParentThreadID: {}, origin.RootThreadID: {}}
		} else if record.EventKind == EventThreadForked {
			payload, err := DecodeThreadForkedPayload(record)
			if err != nil || len(currentBatch) != 0 || len(committed) == 0 || record.ParentThreadID != identity.ThreadID ||
				payload.SourceSHA256 != hex.EncodeToString(digest.Sum(nil)) {
				return LoadResult{}, corrupt(fmt.Errorf("thread fork does not match committed prefix"))
			}
			if threads == nil {
				threads = map[domain.ThreadID]struct{}{identity.ThreadID: {}}
			}
			if _, seen := threads[record.ThreadID]; seen {
				return LoadResult{}, corrupt(fmt.Errorf("thread fork identity is repeated"))
			}
			threads[record.ThreadID] = struct{}{}
			identity.ThreadID = record.ThreadID
		} else if record.ThreadID != identity.ThreadID {
			return LoadResult{}, corrupt(fmt.Errorf("session thread identity changed without a fork record"))
		}

		if len(currentBatch) == 0 {
			if record.BatchIndex != 0 || record.BatchID != record.Sequence {
				return LoadResult{}, corrupt(fmt.Errorf("session batch does not start at its first sequence"))
			}
			batchOffset = lineOffset
			batchBytes = 0
		} else {
			first := currentBatch[0]
			if record.BatchID != first.BatchID || record.BatchSize != first.BatchSize ||
				record.BatchIndex != uint32(len(currentBatch)) {
				return LoadResult{}, corrupt(fmt.Errorf("session batch boundary is invalid"))
			}
			if err := validateSessionStartBatchPrefix(first, record); err != nil {
				return LoadResult{}, corrupt(err)
			}
		}
		batchBytes += consumed
		if batchBytes > MaxBatchBytes {
			return LoadResult{}, corrupt(fmt.Errorf("session batch exceeds size limit"))
		}
		currentBatch = append(currentBatch, record)
		// 标记只绑定先前已消费的完整行，不能把缓冲预读的字节计算进去。
		_, _ = digest.Write(line)
		_, _ = digest.Write([]byte{'\n'})
		expectedSequence++
		if uint32(len(currentBatch)) == record.BatchSize {
			committed = append(committed, currentBatch...)
			currentBatch = currentBatch[:0]
			batchBytes = 0
		}
	}

	if len(currentBatch) > 0 {
		ticket := &repairTicket{size: originalSize, offset: batchOffset, kind: RepairIncompleteBatch, inputs: collectTornInputAssociations(currentBatch)}
		copy(ticket.digest[:], digest.Sum(nil))
		return finishJournalLoad(identity, committed, expectedThreadID, batchOffset, ticket)
	}
	result, err := finishJournalLoad(identity, committed, expectedThreadID, offset, nil)
	if err != nil {
		return LoadResult{}, err
	}
	result.completeDigest = hex.EncodeToString(digest.Sum(nil))
	return result, nil
}

func finishJournalLoad(identity Identity, records []Record, expected domain.ThreadID, committedBytes int64, ticket *repairTicket) (LoadResult, error) {
	if identity.ThreadID != "" && identity.ThreadID != expected {
		return LoadResult{}, corrupt(fmt.Errorf("session thread does not match journal identity"))
	}
	result := finalLoadResult(identity, records, expected, RepairReport{})
	result.committedBytes = committedBytes
	result.repair = ticket
	return result, nil
}

// readBoundedLine 返回的行仅在下次读取前有效。解码和摘要都在本轮完成，
// 只有跨缓冲区的行需要保存分片。
func readBoundedLine(reader *bufio.Reader) ([]byte, bool, error) {
	var line bytes.Buffer
	for {
		fragment, err := reader.ReadSlice('\n')
		if line.Len()+len(fragment) > MaxRecordBytes+1 {
			return nil, false, fmt.Errorf("session record exceeds size limit")
		}
		if err == nil {
			fragment = fragment[:len(fragment)-1]
			if line.Len() == 0 {
				return fragment, true, nil
			}
		}
		line.Write(fragment)
		switch {
		case err == nil:
			return line.Bytes(), true, nil
		case errors.Is(err, bufio.ErrBufferFull):
			continue
		case errors.Is(err, io.EOF):
			return line.Bytes(), false, io.EOF
		default:
			return nil, false, err
		}
	}
}

func finalLoadResult(
	identity Identity,
	records []Record,
	expectedThreadID domain.ThreadID,
	repair RepairReport,
) LoadResult {
	nextSequence := uint64(1)
	if len(records) > 0 {
		nextSequence = records[len(records)-1].Sequence + 1
	}
	if identity.ThreadID == "" {
		identity.ThreadID = expectedThreadID
	}
	return LoadResult{
		Identity: identity, Records: cloneRecords(records), NextSequence: nextSequence, Repair: repair,
	}
}

func corrupt(cause error) error {
	return fmt.Errorf("session journal is corrupted: %w", cause)
}
