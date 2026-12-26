package protocol

import (
	"crypto/sha256"
	"errors"
	"strings"
	"unicode/utf8"

	"easycode/internal/codec"
)

// 草稿只限制展示开销，原生调用和整轮额度仍由各自所属层检查。
const (
	MaxPatchDrafts            = 64
	MaxPatchDraftInputBytes   = 1 << 20
	MaxPatchDraftPathBytes    = 4096
	MaxPatchDraftLineBytes    = 640
	MaxPatchDraftLinesPerKind = 3
	MaxPatchDraftPayloadBytes = 64 << 10
)

// PatchDraftStage 描述单项参数的接收状态，收齐仍须等待采样提交。
type PatchDraftStage string

const (
	PatchDraftGenerating PatchDraftStage = "generating"
	PatchDraftCollected  PatchDraftStage = "collected"
)

// PatchDraftLineKind 仅区分拟删除和拟增加的片段。
type PatchDraftLineKind string

const (
	PatchDraftRemove PatchDraftLineKind = "remove"
	PatchDraftAdd    PatchDraftLineKind = "add"
)

// PatchDraftLine 保留原始文字，间隔标志表示前后片段不相邻。
type PatchDraftLine struct {
	Kind      PatchDraftLineKind `json:"kind"`
	Text      string             `json:"text"`
	GapBefore bool               `json:"gap_before"`
}

// PatchDraftUpdatedPayload 是可整体替换的只读展示，不具有工具调用身份。
type PatchDraftUpdatedPayload struct {
	SampleIndex   uint32           `json:"sample_index"`
	DraftIndex    uint32           `json:"draft_index"`
	ReceivedBytes int              `json:"received_bytes"`
	Stage         PatchDraftStage  `json:"stage"`
	Path          string           `json:"path"`
	Lines         []PatchDraftLine `json:"lines"`
	Truncated     bool             `json:"truncated"`
}

// ValidPatchDraftPath 只检查可展示的相对路径，不解析工作区或授予文件权限。
func ValidPatchDraftPath(path string) bool {
	if len(path) >= 2 && path[1] == ':' && (path[0] >= 'A' && path[0] <= 'Z' || path[0] >= 'a' && path[0] <= 'z') {
		return false
	}
	return len(path) <= MaxPatchDraftPathBytes && utf8.ValidString(path) && validApprovalPath(path)
}

// Validate 检查完整快照。路径与六个行前缀合计最多 7936 字节。
func (p PatchDraftUpdatedPayload) Validate() error {
	if p.DraftIndex >= MaxPatchDrafts || p.ReceivedBytes < 0 || p.ReceivedBytes > MaxPatchDraftInputBytes ||
		p.Stage != PatchDraftGenerating && p.Stage != PatchDraftCollected ||
		p.ReceivedBytes == 0 && (p.Stage == PatchDraftCollected || p.Path != "") {
		return errors.New("invalid patch draft progress")
	}
	if p.Lines == nil || len(p.Lines) > 2*MaxPatchDraftLinesPerKind {
		return errors.New("invalid patch draft lines")
	}
	if p.Path == "" {
		if len(p.Lines) != 0 || p.Truncated {
			return errors.New("patch draft has no target")
		}
		return nil
	}
	if !ValidPatchDraftPath(p.Path) {
		return errors.New("invalid patch draft path")
	}
	var added, removed int
	for i, line := range p.Lines {
		if len(line.Text) > MaxPatchDraftLineBytes || !utf8.ValidString(line.Text) ||
			strings.ContainsAny(line.Text, "\n\x00") || line.GapBefore && (i == 0 || !p.Truncated) {
			return errors.New("invalid patch draft fragment")
		}
		switch line.Kind {
		case PatchDraftAdd:
			added++
		case PatchDraftRemove:
			removed++
		default:
			return errors.New("invalid patch draft direction")
		}
	}
	if added > MaxPatchDraftLinesPerKind || removed > MaxPatchDraftLinesPerKind {
		return errors.New("too many patch draft fragments")
	}
	return nil
}

// NewPatchDraftUpdated 构造当前快照，调用方仍可独立使用原行数组。
func NewPatchDraftUpdated(p PatchDraftUpdatedPayload) (Event, error) {
	if err := p.Validate(); err != nil {
		return Event{}, err
	}
	event, err := newEventWithPayload(EventPatchDraftUpdated, p)
	if err != nil || len(event.Payload) > MaxPatchDraftPayloadBytes {
		return Event{}, errors.New("invalid patch draft encoding")
	}
	return event, nil
}

// DecodePatchDraftUpdated 也用于没有控制项包装的宿主入口。
func DecodePatchDraftUpdated(event Event) (PatchDraftUpdatedPayload, error) {
	if event.Kind != EventPatchDraftUpdated || event.validateHeader() != nil || event.validateTurnScope() != nil {
		return PatchDraftUpdatedPayload{}, errors.New("invalid patch draft event")
	}
	return decodePatchDraftPayload(event.Payload)
}

func decodePatchDraftPayload(data []byte) (PatchDraftUpdatedPayload, error) {
	// 根对象及七个字段值，每行另计一个对象和三个字段值。
	const maxValues = 1 + 7 + 2*MaxPatchDraftLinesPerKind*4
	var p PatchDraftUpdatedPayload
	if codec.UnmarshalBoundedRecord(data, &p, MaxPatchDraftPayloadBytes, 3, maxValues) != nil || p.Validate() != nil {
		return PatchDraftUpdatedPayload{}, errors.New("invalid patch draft payload")
	}
	return p, nil
}

// BindPatchDraftSample 仅接受无宿主身份的首段投影，保留原始时间和已解码的值。
func BindPatchDraftSample(event Event, index uint32) (Event, PatchDraftUpdatedPayload, error) {
	p, err := DecodePatchDraftUpdated(event)
	if err != nil || event.SessionID != "" || p.SampleIndex != 0 {
		return Event{}, PatchDraftUpdatedPayload{}, errors.New("invalid unscoped patch draft")
	}
	if index == 0 {
		return event, p, nil
	}
	p.SampleIndex = index
	bound, err := NewPatchDraftUpdated(p)
	bound.Timestamp = event.Timestamp
	return bound, p, err
}

type patchDraftPosition struct {
	received                                 int
	target, lines                            [sha256.Size]byte
	visible, withdrawn, truncated, collected bool
}

// PatchDraftStreamState 仅保留本采样已见前缀的位置和摘要，按展示序号访问。
type PatchDraftStreamState struct {
	sample    uint32
	positions []patchDraftPosition
}

// Accept 核对序号、目标及等量更新。错误不推进任何已有位置。
func (s *PatchDraftStreamState) Accept(p PatchDraftUpdatedPayload) error {
	if err := p.Validate(); err != nil {
		return err
	}
	at := int(p.DraftIndex)
	if at > len(s.positions) || s.Pending() && s.sample != p.SampleIndex {
		return errors.New("patch draft is out of order")
	}
	next := patchDraftPosition{
		received: p.ReceivedBytes, collected: p.Stage == PatchDraftCollected,
		visible: p.Path != "", truncated: p.Truncated,
	}
	if next.visible {
		next.target = sha256.Sum256([]byte(p.Path))
	}
	if len(p.Lines) != 0 {
		data, err := codec.MarshalStable(p.Lines)
		if err != nil {
			return errors.New("invalid patch draft fragments")
		}
		next.lines = sha256.Sum256(data)
	}
	if at == len(s.positions) {
		if next.collected {
			return errors.New("patch draft started with collection")
		}
		s.sample = p.SampleIndex
		s.positions = append(s.positions, next)
		return nil
	}
	prev := s.positions[at]
	if prev.collected || next.received < prev.received {
		return errors.New("patch draft progress is out of order")
	}
	if next.visible && (prev.withdrawn || prev.visible && prev.target != next.target) {
		return errors.New("patch draft target changed")
	}
	retract := prev.visible && !next.visible
	next.withdrawn = prev.withdrawn || retract
	if next.received == prev.received {
		// 完成帧可只确认阶段，或首次确认无换行的尾行非法而撤下内容。
		if next.collected {
			prev.collected = true
			if prev != next {
				return errors.New("patch draft collection changed content")
			}
		} else if !retract {
			return errors.New("patch draft made no progress")
		}
	}
	s.positions[at] = next
	return nil
}

// Pending 在首份进度到达后保持为真，直到宿主按真实结论释放该采样。
func (s *PatchDraftStreamState) Pending() bool { return len(s.positions) != 0 }

// Complete 仅用于校验生产方的成功终态，取消中的宿主可能只收到前缀。
func (s *PatchDraftStreamState) Complete() error {
	for _, pos := range s.positions {
		if !pos.collected {
			return errors.New("patch draft was not collected")
		}
	}
	return nil
}
