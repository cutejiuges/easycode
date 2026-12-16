package app

import (
	"context"
	"fmt"

	"easycode/internal/domain"
	"easycode/internal/provider"
	"easycode/internal/session"
)

// includeThreadUsage 仅控制统计归属。预览不累计，祖先和本线程的证据都要核验。
func includeThreadUsage(total *domain.ThreadUsage, branch *session.BranchMetadata, sequence uint64) bool {
	return total != nil && (branch == nil || sequence > branch.SourceSequence)
}

// validateSampleUsageEvidence 在 repair 或 writer 接管前核对采样证据并累计已确认的用量。
func validateSampleUsageEvidence(ctx context.Context, validator provider.SampleUsageValidator, plan session.ReplayPlan, total *domain.ThreadUsage) error {
	index := 0
	for _, native := range plan.NativeCommits {
		if err := ctx.Err(); err != nil {
			return err
		}
		if native.Role != domain.NativeCommitSample {
			continue
		}
		if index >= len(plan.SampleUsages) {
			return fmt.Errorf("sample usage is missing")
		}
		usage := plan.SampleUsages[index]
		if usage.Sequence != native.Sequence+1 || usage.TurnID != native.TurnID {
			return fmt.Errorf("sample usage association is invalid")
		}
		envelope, err := provider.NewNativeCommitEnvelope(native.Commit.Provider, native.Commit.Wire, native.Commit.Payload)
		if err != nil {
			return err
		}
		if err := validator.ValidateSampleUsage(envelope, usage.Usage); err != nil {
			return err
		}
		if includeThreadUsage(total, plan.Branch, usage.Sequence) {
			total.Samples.Add(usage.Usage)
		}
		index++
	}
	if index != len(plan.SampleUsages) {
		return fmt.Errorf("sample usage has no native facts")
	}
	return ctx.Err()
}
