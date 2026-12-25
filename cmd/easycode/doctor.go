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
)

const doctorUsage = "Usage: easycode doctor [--config PATH]\n"
const doctorHelp = doctorUsage + `
Check local configuration and build support offline. No connection or authentication test.
Omit --config to use ` + config.DefaultPathDisplay + `. Non-empty EASYCODE_* settings override file values.
Exit codes: 0 valid local configuration, 1 check or output failed, 2 invalid arguments.
`

func runDoctor(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		return writeCLIText(ctx, stdout, doctorHelp, 0)
	}
	path, ok := doctorPath(args)
	if !ok {
		return writeCLIText(ctx, stderr, doctorUsage, 2)
	}
	report, err := app.RunDoctor(path)
	if writeCLIText(ctx, stdout, formatDoctor(report), 0) != 0 {
		return 1
	}
	if err != nil {
		failure := fault.Project(err)
		return writeCLIText(ctx, stderr, fmt.Sprintf("error: %s: %s\n%s\n", failure.Code, failure.Message, doctorHint(report.Configuration.Stage)), 1)
	}
	return 0
}

func doctorPath(args []string) (string, bool) {
	var path string
	switch {
	case len(args) == 0:
		return "", true
	case len(args) == 1 && strings.HasPrefix(args[0], "--config="):
		path = strings.TrimPrefix(args[0], "--config=")
	case len(args) == 2 && args[0] == "--config" && !strings.HasPrefix(args[1], "-"):
		path = args[1]
	default:
		return "", false
	}
	return path, strings.TrimSpace(path) != ""
}

func doctorHint(stage config.CheckStage) string {
	switch stage {
	case config.CheckFile:
		return "Check the file path and secure open support. Use a readable regular file."
	case config.CheckStructure:
		return "Check JSON syntax, field names and value types."
	case config.CheckConstraints, config.CheckBudget:
		return "Check file policies, output limits, context window and token reserves."
	case config.CheckPermissions:
		return "Restrict access to the file or supply the key through EASYCODE_API_KEY only."
	case config.CheckInference:
		return "Check inference options and token reserves for the selected provider."
	case config.CheckCache:
		return "Check cache and transport options for the selected provider."
	default:
		return "Check the selected file and non-empty environment overrides."
	}
}

func formatDoctor(report app.DoctorReport) string {
	var b strings.Builder
	b.WriteString("Offline checks only. No network request. Authentication, model and service capabilities not tested.\n")
	r := report.Configuration
	selection := "default"
	if r.Explicit {
		selection = "explicit"
	}
	file := "loaded"
	switch r.Stage {
	case config.CheckFile:
		file = "access failed"
	case config.CheckStructure:
		file = "structure failed"
	case config.CheckConstraints:
		file = "constraints failed"
	case config.CheckPermissions:
		file = "permissions failed"
	default:
		if !r.FileLoaded {
			file = "missing"
		}
	}
	fmt.Fprintf(&b, "Configuration    %s file %s\n", selection, file)
	field := func(label string, step config.CheckStage, src config.FieldSource, passed string) {
		state := "not checked"
		if r.Stage == step {
			state = "failed"
		} else if r.Passed(step) {
			state = passed
		}
		if src != "" {
			state += " (" + string(src) + ")"
		}
		fmt.Fprintf(&b, "%-16s %s\n", label, state)
	}
	field("Provider", config.CheckProvider, r.Provider, string(r.Family)+" / "+r.Family.Wire())
	field("Base URL", config.CheckBaseURL, r.BaseURL, "configured")
	field("API key", config.CheckAPIKey, r.APIKey, "present")
	field("Model", config.CheckModel, r.Model, "configured")
	formatPolicies(&b, r)
	b.WriteString("Build support only. Permissions and execution not tested.\n")
	support := func(name string, included bool) {
		state := "unsupported"
		if included {
			state = "supported"
		}
		fmt.Fprintf(&b, "%-16s %s\n", name, state)
	}
	support("Secure open", report.SecureOpen)
	support("Session storage", report.SessionStorage)
	support("Workspace files", report.Workspace)
	support("Command sandbox", report.CommandSandbox)
	support("Hook process", report.HookProcess)
	return b.String()
}

func formatPolicies(b *strings.Builder, r config.Inspection) {
	unchecked := func(label string, step config.CheckStage) bool {
		if r.Passed(step) {
			return false
		}
		state := "not checked"
		if r.Stage == step {
			state = "failed"
		}
		fmt.Fprintf(b, "%-16s %s\n", label, state)
		return true
	}
	if !unchecked("Transport/cache", config.CheckCache) {
		cache := r.Settings.Cache
		if r.Family == domain.ProviderOpenAI {
			fmt.Fprintf(b, "Transport        %s (not tested)\nPrompt cache key %s\n", cache.Transport(), cache.Key())
		} else {
			fmt.Fprintf(b, "Transport        http_sse (not tested)\nPrompt cache     %s\n", cache.Anthropic())
		}
	}
	if !unchecked("Inference/output", config.CheckInference) {
		formatInference(b, r.Settings.Inference)
	}
	if unchecked("Context/compact", config.CheckBudget) {
		return
	}
	if limit, enabled := r.Budget.EffectiveInputLimit(); enabled {
		fmt.Fprintf(b, "Context window   %d\nReserved output  %d\nSafety margin    %d\nInput limit      %d\n", r.Budget.Window(), r.Budget.ReservedOutput(), r.Budget.SafetyMargin(), limit)
	} else {
		b.WriteString("Context window   not configured\n")
	}
	fmt.Fprintf(b, "Summary output   %d\n", r.SummaryOutput)
	auto := r.Settings.AutoCompaction
	if threshold, enabled := auto.Threshold(); enabled {
		fmt.Fprintf(b, "Auto compaction  threshold %d\n", threshold)
	} else {
		fmt.Fprintf(b, "Auto compaction  %s\n", auto.UnavailableReason())
	}
}

func formatInference(b *strings.Builder, inference domain.InferenceSettings) {
	option := func(s string) string {
		if s == "" {
			return "not sent"
		}
		return s
	}
	if inference.Family() == domain.ProviderAnthropic {
		t := inference.Thinking()
		fmt.Fprintf(b, "Thinking         %s", option(string(t.Mode())))
		if t.BudgetTokens() > 0 {
			fmt.Fprintf(b, " (budget %d)", t.BudgetTokens())
		}
		if t.Display() != "" {
			fmt.Fprintf(b, " (display %s)", t.Display())
		}
		fmt.Fprintf(b, "\nEffort           %s\n", option(string(inference.AnthropicEffort())))
	} else {
		fmt.Fprintf(b, "Effort           %s\nReasoning summary %s\n", option(string(inference.OpenAIEffort())), option(string(inference.Summary())))
	}
	if cap, explicit := inference.ExplicitOutput(); explicit {
		fmt.Fprintf(b, "Output limit     %d (explicit)\n", cap)
	} else if cap := inference.MaxOutputTokens(); cap > 0 {
		fmt.Fprintf(b, "Output limit     %d (default)\n", cap)
	} else {
		b.WriteString("Output limit     not sent\n")
	}
}
