package testsupport

import (
	"bytes"
	"testing"

	"easycode/internal/codec"
	contextplan "easycode/internal/context"
	"easycode/internal/domain"
	"easycode/internal/provider"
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
	if err != nil || !bytes.Equal(before.Bytes(), after.Bytes()) {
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
