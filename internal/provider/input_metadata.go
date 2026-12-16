package provider

import (
	"fmt"
	"slices"

	"easycode/internal/codec"
	"easycode/internal/domain"
)

// InputMetadata 是两家原生存储共用的关联元数据，不属于模型 wire。
type InputMetadata struct {
	Skills      []InputSkillMetadata      `json:"skills,omitempty"`
	TurnID      domain.TurnID             `json:"turn_id"`
	Placement   domain.InputPlacement     `json:"placement"`
	SampleIndex uint32                    `json:"target_sample_index"`
	InputIDs    []domain.InputID          `json:"input_ids"`
	Files       []InputFileMetadata       `json:"files"`
	Prompt      []domain.PromptAttachment `json:"prompt_contexts"`
}

// NewInputMetadata 将已校验关联复制为纯存储字段。
func NewInputMetadata(a domain.InputAssociation) (InputMetadata, error) {
	if err := a.Validate(); err != nil {
		return InputMetadata{}, err
	}
	return InputMetadata{TurnID: a.TurnID(), Placement: a.Placement(), SampleIndex: a.SampleIndex(), InputIDs: a.IDs(), Files: make([]InputFileMetadata, 0), Prompt: make([]domain.PromptAttachment, 0)}, nil
}

// EncodeUserInputMessages 将有序的冻结原文、技能、文件和提示词检查上下文交给原生消息编码器。
func EncodeUserInputMessages[M any](a domain.InputAssociation, inputs []domain.UserInput, encode func([]string) M) (InputMetadata, []M, error) {
	metadata, err := NewInputMetadata(a)
	if err != nil {
		return InputMetadata{}, nil, err
	}
	if err := ValidateUserInputs(a, inputs); err != nil {
		return InputMetadata{}, nil, err
	}
	messages := make([]M, len(inputs))
	for i, input := range inputs {
		skill, hasSkill := input.SkillAttachment()
		if hasSkill {
			metadata.Skills = append(metadata.Skills, InputSkillMetadata{InputID: input.ID(), Attachment: skill})
		}
		files := input.FileAttachments()
		if files.Len() > 0 {
			metadata.Files = append(metadata.Files, InputFileMetadata{InputID: input.ID(), Attachments: files})
		}
		prompt := input.PromptAttachments()
		metadata.Prompt = append(metadata.Prompt, prompt...)
		blocks, err := inputTextBlocks(input.Text(), skill, hasSkill, files, prompt)
		if err != nil {
			return InputMetadata{}, nil, err
		}
		messages[i] = encode(blocks)
	}
	return metadata, messages, nil
}

// Association 严格校验并返回独立领域关联。
func (m InputMetadata) Association() (domain.InputAssociation, error) {
	if m.Files == nil {
		return domain.InputAssociation{}, fmt.Errorf("input files metadata is required")
	}
	previous := -1
	for _, group := range m.Files {
		index := slices.Index(m.InputIDs, group.InputID)
		if index <= previous || group.Attachments.Len() == 0 || group.Attachments.Validate() != nil {
			return domain.InputAssociation{}, fmt.Errorf("invalid input file metadata")
		}
		previous = index
	}
	seen := make(map[domain.InputID]bool)
	for _, v := range m.Skills {
		if !slices.Contains(m.InputIDs, v.InputID) || seen[v.InputID] || v.Attachment.Validate() != nil {
			return domain.InputAssociation{}, fmt.Errorf("invalid input skill metadata")
		}
		seen[v.InputID] = true
	}
	a, err := domain.NewInputAssociation(m.TurnID, m.Placement, m.SampleIndex, m.InputIDs)
	if err != nil || m.Prompt == nil {
		return domain.InputAssociation{}, fmt.Errorf("invalid prompt context metadata")
	}
	proofs := make([]domain.PromptReceipt, len(m.Prompt))
	for i, attachment := range m.Prompt {
		if _, err := domain.NewHookFeedbackCandidate(attachment.Text); err != nil {
			return domain.InputAssociation{}, err
		}
		proofs[i] = attachment.Receipt()
	}
	return a.WithPromptReceipts(proofs)
}

// InputFileMetadata 关联同一输入的完整有序文件集合，不保存推理策略。
type InputFileMetadata struct {
	InputID     domain.InputID         `json:"input_id"`
	Attachments domain.FileAttachments `json:"attachments"`
}

// NewInputFileMetadata 创建非空的输入关联，并复制文件集合。
func NewInputFileMetadata(id domain.InputID, attachments domain.FileAttachments) (InputFileMetadata, error) {
	v := InputFileMetadata{InputID: id, Attachments: attachments.Clone()}
	return v, v.Validate()
}
func (v InputFileMetadata) Validate() error {
	if !v.InputID.Valid() || v.Attachments.Len() == 0 || v.Attachments.Validate() != nil {
		return fmt.Errorf("invalid input file metadata")
	}
	return nil
}

// DecodeInputFileMetadata 严格校验关联项的全部当前字段。
func DecodeInputFileMetadata(data []byte) (InputFileMetadata, error) {
	type fields InputFileMetadata
	var value fields
	if len(data) > domain.MaxFileAttachmentsBytes+4096 || codec.DecodeObject(data, &value, "input_id", "attachments") != nil {
		return InputFileMetadata{}, fmt.Errorf("invalid input file metadata encoding")
	}
	v := InputFileMetadata(value)
	return v, v.Validate()
}
func (v *InputFileMetadata) UnmarshalJSON(data []byte) error {
	value, err := DecodeInputFileMetadata(data)
	if err == nil {
		*v = value
	}
	return err
}

// DecodeInputMetadata 只接受必需 files 和 prompt_contexts 数组的唯一当前结构，不修复或选择历史 reader。
func DecodeInputMetadata(data []byte) (InputMetadata, error) {
	type fields InputMetadata
	var value fields
	if len(data) > MaxNativeCommitBytes || codec.UnmarshalRecord(data, &value) != nil {
		return InputMetadata{}, fmt.Errorf("invalid input metadata encoding")
	}
	m := InputMetadata(value)
	_, err := m.Association()
	return m, err
}
func (m *InputMetadata) UnmarshalJSON(data []byte) error {
	value, err := DecodeInputMetadata(data)
	if err == nil {
		*m = value
	}
	return err
}

// FileAttachments 返回独立集合，缺少关联表示该输入没有文件。
func (m InputMetadata) FileAttachments(id domain.InputID) domain.FileAttachments {
	for _, group := range m.Files {
		if group.InputID == id {
			return group.Attachments.Clone()
		}
	}
	return domain.FileAttachments{}
}

// Clone 复制关联集合并保留非法 nil 状态，使校验不能静默修复旧结构。
func (m InputMetadata) Clone() InputMetadata {
	m.InputIDs = slices.Clone(m.InputIDs)
	m.Skills = slices.Clone(m.Skills)
	m.Prompt = slices.Clone(m.Prompt)
	if m.Files != nil {
		files := make([]InputFileMetadata, len(m.Files))
		for i, group := range m.Files {
			files[i] = InputFileMetadata{group.InputID, group.Attachments.Clone()}
		}
		m.Files = files
	}
	return m
}

// TextBlocks 校验原文关联后派生预期块，仅供核对，不替换已存的 Provider-native 文本。
func (m InputMetadata) TextBlocks(id domain.InputID, text string) ([]string, error) {
	if m.Files == nil || !slices.Contains(m.InputIDs, id) {
		return nil, fmt.Errorf("invalid input metadata association")
	}
	files := m.FileAttachments(id)
	input, err := domain.NewUserInput(id, text)
	if err != nil {
		return nil, err
	}
	skill, hasSkill := m.Skill(id)
	if hasSkill {
		input, err = input.WithSkillAttachment(skill)
		if err != nil {
			return nil, err
		}
	}
	if input, err = input.WithFileAttachments(files); err != nil {
		return nil, err
	}
	prompt := m.PromptAttachments(id)
	if _, err = input.WithPromptAttachments(prompt); err != nil {
		return nil, err
	}
	return inputTextBlocks(text, skill, hasSkill, files, prompt)
}

// PromptAttachments 只返回本条输入已交付的检查正文，保持声明顺序。
func (m InputMetadata) PromptAttachments(id domain.InputID) []domain.PromptAttachment {
	var result []domain.PromptAttachment
	for _, a := range m.Prompt {
		if a.InputID == id {
			result = append(result, a)
		}
	}
	return result
}

func inputTextBlocks(text string, skill domain.SkillAttachment, hasSkill bool, files domain.FileAttachments, prompt []domain.PromptAttachment) ([]string, error) {
	blocks := make([]string, 1, 2+files.Len()+len(prompt))
	blocks[0] = text
	if hasSkill {
		blocks = append(blocks, skill.Content)
	}
	for _, attachment := range files.Items() {
		rendered, err := attachment.RenderedText()
		if err != nil {
			return nil, err
		}
		blocks = append(blocks, rendered)
	}
	for _, a := range prompt {
		blocks = append(blocks, a.ModelText())
	}
	return blocks, nil
}

// Matches 校验原生元数据与 Session 回放关联一致。
func (m InputMetadata) Matches(a domain.InputAssociation) bool {
	actual, err := m.Association()
	return err == nil && a.Validate() == nil && slices.Equal(actual.PromptReceipts(), a.PromptReceipts()) && m.TurnID == a.TurnID() && m.Placement == a.Placement() && m.SampleIndex == a.SampleIndex() && slices.Equal(m.InputIDs, a.IDs())
}

// ValidateUserInputs 检查关联顺序、身份和正文完全一致。
func ValidateUserInputs(a domain.InputAssociation, inputs []domain.UserInput) error {
	if err := a.Validate(); err != nil {
		return err
	}
	ids := a.IDs()
	if len(ids) != len(inputs) {
		return fmt.Errorf("input count does not match association")
	}
	for i, input := range inputs {
		if input.Validate() != nil || input.ID() != ids[i] {
			return fmt.Errorf("input does not match association")
		}
	}
	if proofs := a.PromptReceipts(); len(proofs) > 0 && !slices.Equal(proofs, inputPromptReceipts(inputs)) {
		return fmt.Errorf("prompt attachments do not match committed evidence")
	}
	return nil
}

func inputPromptReceipts(inputs []domain.UserInput) []domain.PromptReceipt {
	var proofs []domain.PromptReceipt
	for _, input := range inputs {
		for _, attachment := range input.PromptAttachments() {
			proofs = append(proofs, attachment.Receipt())
		}
	}
	return proofs
}

// InputSkillMetadata 关联原生用户消息中的独立技能文本块。
type InputSkillMetadata struct {
	InputID    domain.InputID         `json:"input_id"`
	Attachment domain.SkillAttachment `json:"attachment"`
}

// Skill 返回对应输入的冻结附件副本。
func (m InputMetadata) Skill(id domain.InputID) (domain.SkillAttachment, bool) {
	for _, v := range m.Skills {
		if v.InputID == id {
			return v.Attachment, true
		}
	}
	return domain.SkillAttachment{}, false
}
