package provider

import (
	"bytes"
	"fmt"
	"strings"

	"easycode/internal/codec"
	"easycode/internal/domain"
)

// ImportedSummaryCodec 复用目标的原生用户消息构造、请求编译与体量估算。
type ImportedSummaryCodec[M, E any] struct {
	Family       domain.ProviderFamily
	User         func(string) M
	Text         func(M) string
	Entry        func(M) E
	Footprint    func([]E, uint64) (domain.NativeHistoryFootprint, error)
	CheckRequest func(HistorySource, TurnInput, domain.CachePolicy, []E) error
}

// EncodeImportedSummary 编码唯一的原生参考消息，不产生普通提交或输入身份。
func (c ImportedSummaryCodec[M, E]) EncodeImportedSummary(summary domain.ContextSummary) (NativeCommitEnvelope, error) {
	if summary.Text() == "" || !c.Family.Valid() {
		return NativeCommitEnvelope{}, fmt.Errorf("imported summary is invalid")
	}
	payload, err := codec.MarshalStable(c.User(WrapContextSummary(summary)))
	if err != nil {
		return NativeCommitEnvelope{}, fmt.Errorf("cannot encode imported summary")
	}
	return NewNativeCommitEnvelope(c.Family, c.Family.Wire(), payload)
}

// ReadImportedSummary 提取已完整验证的原始正文，供本地独立历史详情使用。
func (c ImportedSummaryCodec[M, E]) ReadImportedSummary(envelope NativeCommitEnvelope, digest string) (domain.ContextSummary, error) {
	_, summary, err := c.DecodeImported(envelope, digest)
	return summary, err
}

// DecodeImported 保留已存储的原生对象。逐字节核对唯一编码，拒绝服务端消息允许携带的扩展和附加块。
func (c ImportedSummaryCodec[M, E]) DecodeImported(envelope NativeCommitEnvelope, digest string) (E, domain.ContextSummary, error) {
	var item M
	var zero E
	if !c.Family.Valid() || envelope.Family() != c.Family || envelope.Wire() != c.Family.Wire() || codec.UnmarshalRecord(envelope.payload, &item) != nil {
		return zero, domain.ContextSummary{}, fmt.Errorf("imported summary encoding is invalid")
	}
	text, prefix := strings.CutPrefix(c.Text(item), summaryPrefix)
	text, suffix := strings.CutSuffix(text, summarySuffix)
	summary, err := domain.NewContextSummary(text)
	if !prefix || !suffix || err != nil || SummarySHA256(summary) != digest {
		return zero, domain.ContextSummary{}, fmt.Errorf("imported summary does not match approved text")
	}
	expected, err := c.EncodeImportedSummary(summary)
	if err != nil || !bytes.Equal(envelope.payload, expected.payload) {
		return zero, domain.ContextSummary{}, fmt.Errorf("imported summary native message is invalid")
	}
	return c.Entry(item), summary, nil
}

// PreviewImportedSummary 只在临时原生请求和体量中加入最短输入，初始视图没有虚构的回合或修订。
func (c ImportedSummaryCodec[M, E]) PreviewImportedSummary(source HistorySource, input TurnInput, cache domain.CachePolicy, summary domain.ContextSummary) (domain.ActiveContextView, domain.NativeHistoryFootprint, error) {
	if source.Validate() != nil || source.Family != c.Family || source.Wire != c.Family.Wire() || cache.ValidateFamily(c.Family) != nil || summary.Text() == "" {
		return domain.ActiveContextView{}, domain.NativeHistoryFootprint{}, fmt.Errorf("imported summary preview is invalid")
	}
	entries := []E{c.Entry(c.User(WrapContextSummary(summary))), c.Entry(c.User("x"))}
	if err := c.CheckRequest(source, input, cache, entries); err != nil {
		return domain.ActiveContextView{}, domain.NativeHistoryFootprint{}, err
	}
	view, err := domain.NewActiveContextView(domain.SemanticHistoryView{Provider: c.Family, Turns: []domain.SemanticTurn{}}, summary, 1)
	if err != nil {
		return domain.ActiveContextView{}, domain.NativeHistoryFootprint{}, err
	}
	footprint, err := c.Footprint(entries, view.Revision())
	return view, footprint, err
}
