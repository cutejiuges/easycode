package main

import (
	"context"
	"fmt"
	"io"
	"strings"

	"easycode/internal/app"
	"easycode/internal/config"
	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/provider"
)

const probeUsage = "Usage: easycode provider probe [--config PATH] [--profile NAME]\n"
const probeHelp = probeUsage + `
Send one minimal text request to the configured model. This online check may incur charges.
Output is capped at %d tokens for both OpenAI Responses and Anthropic Messages.
A lower explicit max_output_tokens takes precedence. The network limit is 60 seconds.
Tools, reasoning and prompt caching are untested. No chat session is created.

Omit --config to use ` + config.DefaultPathDisplay + `.
` + profileHelp + `
Exit codes: 0 completed, 1 check or output failed, 2 invalid arguments.
`

func runProvider(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	help := func(args []string) bool { return len(args) == 1 && (args[0] == "--help" || args[0] == "-h") }
	if help(args) || len(args) > 0 && args[0] == "probe" && help(args[1:]) {
		return writeCLIText(ctx, stdout, fmt.Sprintf(probeHelp, provider.MaxProbeOutputTokens), 0)
	}
	if len(args) == 0 || args[0] != "probe" {
		return writeCLIText(ctx, stderr, probeUsage, 2)
	}
	selection, ok := diagnosticSelection(args[1:])
	if !ok {
		return writeCLIText(ctx, stderr, probeUsage, 2)
	}
	report, err := app.RunProviderProbe(ctx, selection, func(ctx context.Context, notice app.ProbeNotice) bool {
		return writeCLIText(ctx, stderr, formatProbeNotice(notice), 0) == 0
	})
	if err != nil {
		failure := fault.Project(err)
		return writeCLIText(ctx, stderr, fmt.Sprintf("error: %s: %s\nRun easycode doctor with the same file and profile selection.\n", failure.Code, failure.Message), 1)
	}
	if !report.Announced {
		return 1
	}
	return deliverProbe(ctx, report, stdout, stderr)
}

func probeTarget(family domain.ProviderFamily) string {
	if family == domain.ProviderAnthropic {
		return "Anthropic / Messages"
	}
	return "OpenAI / Responses"
}

func formatProbeNotice(n app.ProbeNotice) string {
	var b strings.Builder
	source := "the default config"
	if n.Explicit {
		source = "the explicit config"
	} else if !n.FileLoaded {
		source = "the environment (default config missing)"
	}
	fmt.Fprintf(&b, "Checking %s using %s.\n", probeTarget(n.Family), source)
	if n.Selection != config.ProfileSingle {
		fmt.Fprintf(&b, "Profile selected by %s. API key source: %s. Single-target overrides do not apply.\n", n.Selection, n.APIKey)
	}
	for _, field := range []struct {
		name   string
		source config.FieldSource
	}{
		{"Provider", n.Provider}, {"Base URL", n.BaseURL}, {"API key", n.APIKey}, {"Model", n.Model},
	} {
		switch field.source {
		case config.SourceEnvironment:
			fmt.Fprintf(&b, "%s supplied by environment.\n", field.name)
		case config.SourceOverride:
			fmt.Fprintf(&b, "%s overridden by environment.\n", field.name)
		}
	}
	fmt.Fprintf(&b, "One minimal generation may incur charges (up to %d output tokens).\n", n.Limit)
	return b.String()
}

func deliverProbe(ctx context.Context, report app.ProbeReport, stdout, stderr io.Writer) int {
	var b strings.Builder
	r := report.Result
	fmt.Fprintf(&b, "Provider        %s\nConfigured      %s\n", probeTarget(report.Family), report.Configured)
	if r.Upgrade != "" {
		upgrade := "Upgrade failed"
		switch {
		case r.Upgrade == provider.ProbeOK:
			upgrade = "Upgraded"
		case r.Upgrade == provider.ProbeProtocol:
			upgrade = "Invalid upgrade response"
		case r.UpgradeStatus >= 300:
			upgrade = "Upgrade rejected"
		default:
			upgrade += " (" + string(r.Upgrade) + ")"
		}
		if r.UpgradeStatus != 0 {
			upgrade += fmt.Sprintf(" (HTTP %d)", r.UpgradeStatus)
		}
		fmt.Fprintf(&b, "WebSocket       %s\n", upgrade)
	}
	transport := "Generation not started"
	switch r.Transport {
	case domain.TransportWebSocket:
		transport = "WebSocket"
	case domain.TransportHTTP:
		transport = "HTTP/SSE"
	}
	fmt.Fprintf(&b, "Transport       %s\n", transport)
	switch r.Fallback {
	case domain.FallbackHandshake:
		b.WriteString("Warning         HTTP/SSE fallback after upgrade rejection\n")
	case domain.FallbackConnect:
		b.WriteString("Warning         HTTP/SSE fallback after connection failure\n")
	}
	if r.HTTPStatus != 0 {
		fmt.Fprintf(&b, "HTTP response   %d\n", r.HTTPStatus)
	}
	if r.DeliveryUnknown {
		b.WriteString("Delivery        Unknown. The request may have reached the service.\n")
	}
	message, hint := probeDiagnosis(report)
	if r.Outcome != provider.ProbeOK {
		fmt.Fprintf(&b, "Stage           %s\n", r.Stage)
		if r.Stage == provider.ProbeStream {
			if r.Started {
				b.WriteString("Native start    Observed\n")
			} else {
				b.WriteString("Native start    Not observed\n")
			}
		}
	}
	fmt.Fprintf(&b, "Result          %s\n", message)
	if r.Outcome == provider.ProbeOK {
		b.WriteString("Not tested      Tools, reasoning, prompt caching\n")
	}
	if report.CleanupFailed {
		b.WriteString("Cleanup         Local cleanup failed\n")
		if hint == "" {
			hint = "Check local resources before starting another request."
		}
	}
	if writeCLIText(ctx, stdout, b.String(), 0) != 0 {
		return 1
	}
	if hint != "" {
		return writeCLIText(ctx, stderr, hint+"\n", 1)
	}
	return 0
}

// 只选择有限的本地文案。服务端的文本和错误详情不跨越传输边界。
func probeDiagnosis(report app.ProbeReport) (message, hint string) {
	const upgradeHint = "Check the API path and WebSocket support on the service and proxy."
	r := report.Result
	switch r.Outcome {
	case provider.ProbeOK:
		return "Basic text generation completed", ""
	case provider.ProbeAuth:
		if report.Selection != config.ProfileSingle {
			if report.APIKey == config.SourceReference {
				return "Authentication rejected", "Check the dedicated environment reference in the selected profile."
			}
			return "Authentication rejected", "Check the inline API key in the selected profile."
		}
		return "Authentication rejected", "Check the API key source and any environment override."
	case provider.ProbeDenied:
		if r.Stage == provider.ProbeUpgrade {
			return "Access denied", "Check WebSocket upgrade permissions on the service and proxy."
		}
		return "Access denied", "Check service permissions for the selected model."
	case provider.ProbeProxyAuth:
		return "Proxy authentication required", "Check proxy credentials and proxy settings."
	case provider.ProbeNotFound:
		return "Target not found", "Check both the API path prefix and the selected model."
	case provider.ProbeMethod:
		return "Method rejected", "Check the endpoint and supported HTTP method."
	case provider.ProbeRedirect:
		return "Redirect rejected", "Configure the final service address directly."
	case provider.ProbeLimited:
		return "Request limited", "Check service rate limits and available quota."
	case provider.ProbeService:
		return "Service error", "Check service availability and gateway status."
	case provider.ProbeRejected:
		if r.Stage == provider.ProbeUpgrade {
			return "Upgrade rejected", upgradeHint
		}
		return "Request rejected", "Check the selected model and supported request parameters."
	case provider.ProbeProviderError:
		return "Provider reported a failure", "Check model support and the service logs."
	case provider.ProbeTLS:
		return "TLS connection failed", "Check certificate trust and TLS settings on the proxy and service."
	case provider.ProbeConnection:
		return "Connection failed", "Check the service address, network and proxy settings."
	case provider.ProbeProtocol:
		if r.Stage == provider.ProbeUpgrade {
			return "Invalid upgrade response", upgradeHint
		}
		return "Invalid protocol response", "Check the configured protocol and streaming support on the gateway."
	case provider.ProbeInterrupted:
		if r.Started {
			return "Stream ended after the native start, before completion", "Check gateway timeouts and interrupted streams."
		}
		return "Stream ended before a native start event", "Check the API protocol and streaming support on the gateway."
	case provider.ProbeIncomplete:
		switch r.Reason {
		case provider.ProbeOutputLimit:
			message = fmt.Sprintf("Generation hit the output limit (%d tokens)", report.Limit)
			if report.Limit < provider.MaxProbeOutputTokens {
				return message, "Check max_output_tokens. Your configuration lowers the probe limit."
			}
			return message, fmt.Sprintf("The probe is capped at %d tokens. Check whether default reasoning leaves room for a text answer.", provider.MaxProbeOutputTokens)
		case provider.ProbeRestricted:
			return "Generation restricted by the service", "Check service restrictions for this model."
		default:
			return "Generation ended without complete final text", "Check model support for final assistant text."
		}
	case provider.ProbeTimeout:
		return "Operation timed out", "Check network latency and gateway timeouts."
	case provider.ProbeCancelled:
		return "Operation cancelled", "Check the interruption before making another request."
	default:
		if r.Transport == "" && r.Upgrade == "" {
			return "Request preparation failed", "Check the selected configuration with easycode doctor."
		}
		return "Request failed", "Check the connection and service logs before making another request."
	}
}
