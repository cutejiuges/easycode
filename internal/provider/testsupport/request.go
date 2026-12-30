package testsupport

import (
	"testing"

	"easycode/internal/codec"
	contextplan "easycode/internal/context"
	"easycode/internal/domain"
	"easycode/internal/provider"
	"easycode/internal/tool"
)

// BareSamplingInput 仅检查选定推理设置，给需要自己绑定目录的测试使用。
func BareSamplingInput(t *testing.T, settings domain.InferenceSettings) provider.TurnInput {
	t.Helper()
	input, err := provider.NewSamplingInput(settings)
	if err != nil {
		t.Fatalf("create sampling input: %v", err)
	}
	return input
}

// DefaultSamplingInput 每次绑定独立的完整目录，不参与工作模式拒绝测试。
func DefaultSamplingInput(t *testing.T, settings domain.InferenceSettings) provider.TurnInput {
	t.Helper()
	input, err := BareSamplingInput(t, settings).WithToolCatalog(ToolCatalog(t))
	if err != nil {
		t.Fatalf("bind default tool catalog: %v", err)
	}
	return input
}

// RequestInput 为固定请求样本绑定真实目录、默认推理设置和可选项目快照。
func RequestInput(t *testing.T, family domain.ProviderFamily, catalog tool.CatalogSnapshot, project *domain.ProjectInstructionsSnapshot) provider.TurnInput {
	t.Helper()
	settings, err := domain.DefaultInferenceSettings(family)
	if err != nil {
		t.Fatal(err)
	}
	input, err := BareSamplingInput(t, settings).WithToolCatalog(catalog)
	if err != nil {
		t.Fatal(err)
	}
	if project != nil {
		input, err = input.WithProjectInstructions(*project)
		if err != nil {
			t.Fatal(err)
		}
	}
	return input
}

// CompactionInput 只用于应成功的摘要准备，拒绝用例直接调用生产构造器。
func CompactionInput(t *testing.T, input provider.TurnInput, instructions string, tokens uint64) provider.CompactionInput {
	t.Helper()
	compact, err := provider.NewCompactionInput(input, instructions, tokens)
	if err != nil {
		t.Fatalf("create compaction input: %v", err)
	}
	return compact
}

// RequestConversation 只在测试中补充真实请求字节入口，不改变生产 Provider 接口。
type RequestConversation interface {
	provider.Conversation
	TestRequest(provider.TurnInput) (codec.CanonicalJSON, error)
}

// RestoredRequest 对照实际请求、指纹与窗口；调用方继续核对各自的固定 native fixture。
func RestoredRequest(t *testing.T, live, restored RequestConversation, input provider.TurnInput) codec.CanonicalJSON {
	t.Helper()
	before, err := live.TestRequest(input)
	if err != nil {
		t.Fatal(err)
	}
	after, err := restored.TestRequest(input)
	if err != nil || !before.Equal(after) {
		t.Fatal("restore changed canonical request or fingerprint", err)
	}
	first, err := contextplan.NewSegment("request", contextplan.StabilityTurnStable, "current", before)
	if err != nil {
		t.Fatal(err)
	}
	second, err := contextplan.NewSegment("request", contextplan.StabilityTurnStable, "current", after)
	if err != nil || first.Fingerprint() != second.Fingerprint() {
		t.Fatal("restore changed cache segment fingerprint", err)
	}
	if Footprint(t, live) != Footprint(t, restored) {
		t.Fatal("restore changed context footprint")
	}
	return before
}

// Footprint 仅返回已成功投影的窗口，避免将两个失败得到的空窗口判为相等。
func Footprint(t *testing.T, c provider.Conversation) domain.NativeHistoryFootprint {
	t.Helper()
	_, fp, err := c.ProjectContextWindow()
	if err != nil {
		t.Fatalf("project context window: %v", err)
	}
	return fp
}

// PrepareUserInput 经真实接纳入口准备一批普通单条输入，由调用者提交或丢弃。
func PrepareUserInput(t *testing.T, c provider.UserInputPreparer, id domain.InputID, text string) *provider.PreparedUserInputs {
	t.Helper()
	user, err := domain.NewUserInput(id, text)
	if err != nil {
		t.Fatal(err)
	}
	a := InputAssociation(t, domain.TurnID(id), domain.InputInitial, 0, []domain.InputID{id})
	prepared, err := c.PrepareUserInputs(a, []domain.UserInput{user})
	if err != nil {
		t.Fatal(err)
	}
	return prepared
}

// CheckSkillRequestSources 验证用户同文输入、冻结技能与项目规则不会被挪入执行指令或去重。
func CheckSkillRequestSources(t *testing.T, live, restored FileConversation, input provider.TurnInput, project domain.ProjectInstructionsSnapshot) codec.CanonicalJSON {
	t.Helper()
	input, err := input.WithProjectInstructions(project)
	if err != nil {
		t.Fatal(err)
	}
	want := contextplan.WorkModeInstructions(domain.WorkModeDefault)
	for _, c := range []FileConversation{live, restored} {
		prepared := PrepareUserInput(t, c, "01900000-0000-7000-8000-000000000012", want)
		if err := prepared.Finalize(); err != nil {
			t.Fatal(err)
		}
	}
	body := RestoredRequest(t, live, restored, input)
	var wire struct {
		Instructions, System string
		Input, Messages      []struct {
			Role    string
			Content []struct{ Text string }
		}
	}
	if err := codec.Unmarshal(body.Bytes(), &wire); err != nil {
		t.Fatal(err)
	}
	// 固定样本有一条用户消息和一次模型输出，Responses 另保留独立的推理项。
	instruction, items, count := wire.Instructions, wire.Input, 6
	if live.Family() == domain.ProviderAnthropic {
		instruction, items, count = wire.System, wire.Messages, 5
	}
	if instruction != want || len(items) != count {
		t.Fatalf("unexpected execution instructions or native item count %d", len(items))
	}
	last := items[len(items)-1]
	if items[0].Role != "user" || len(items[0].Content) != 1 || items[0].Content[0].Text != project.RenderedText() ||
		items[1].Role != "user" || len(items[1].Content) != 1 || items[1].Content[0].Text != input.SkillCatalog().RenderedText() ||
		items[2].Role != "user" || len(items[2].Content) != 2 || items[2].Content[1].Text != "Frozen skill instructions" ||
		last.Role != "user" || len(last.Content) != 1 || last.Content[0].Text != want {
		t.Fatal("project, skill or native user input changed position")
	}
	return body
}
