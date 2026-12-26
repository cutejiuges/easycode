package app

import (
	"context"
	"time"

	"easycode/internal/config"
	"easycode/internal/domain"
	"easycode/internal/provider"
)

// ProbeNotice 仅暴露来源和已确认的策略，不持有配置原值。
type ProbeNotice struct {
	Family                           domain.ProviderFamily
	Explicit, FileLoaded             bool
	Provider, BaseURL, APIKey, Model config.FieldSource
	Limit                            uint64
}

// ProbeReport 将最终清理与生成结论分开，未交付提示时不得输出生成报告。
type ProbeReport struct {
	Announced     bool
	Family        domain.ProviderFamily
	Configured    domain.OpenAITransportMode
	Limit         uint64
	Result        provider.ProbeResult
	CleanupFailed bool
}

// RunProviderProbe 持有专用实例。配置或构造失败时返回首错，提示完成后才启动网络期限。
func RunProviderProbe(ctx context.Context, path string, announce func(context.Context, ProbeNotice) bool) (report ProbeReport, err error) {
	target, inspection, err := config.LoadProvider(path)
	if err != nil {
		return report, err
	}
	binding, err := bindProvider(target.Family)
	if err != nil {
		return report, err
	}
	instance, err := binding.open(target, inspection.Settings)
	if err != nil {
		return report, err
	}
	defer func() { report.CleanupFailed = instance.Close() != nil }()

	report.Family = target.Family
	report.Configured = inspection.Settings.Cache.Transport()
	report.Limit = provider.ProbeLimit(inspection.Settings.Inference)
	if ctx.Err() != nil {
		return report, nil
	}
	report.Announced = announce(ctx, ProbeNotice{
		Family: target.Family, Explicit: inspection.Explicit, FileLoaded: inspection.FileLoaded,
		Provider: inspection.Provider, BaseURL: inspection.BaseURL, APIKey: inspection.APIKey, Model: inspection.Model,
		Limit: report.Limit,
	})
	if !report.Announced || ctx.Err() != nil {
		report.Result = provider.ProbeNotStarted(ctx)
		return report, nil
	}
	run, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	report.Result = instance.Probe(run)
	return report, nil
}
