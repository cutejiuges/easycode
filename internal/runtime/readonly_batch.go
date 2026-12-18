package runtime

import (
	"context"
	"errors"
	"sync"

	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/tool"
)

func (tg *toolTurnState) executeReadBatch(ctx context.Context, turnID domain.TurnID, invocations []tool.Invocation) ([]tool.InvocationResult, error) {
	runtime := tg.session
	type job struct{ index int }
	results := make([]tool.InvocationResult, len(invocations))
	materials := make([]tool.ReadonlyMaterial, len(invocations))
	captures := make([]tool.TextOutputCapture, len(invocations))
	savingReasons := make([]string, len(invocations))
	defer func() {
		for _, capture := range captures {
			if capture != nil {
				_ = capture.Close()
			}
		}
	}()
	started := make([]bool, len(invocations))
	persistCount := len(invocations)
	var admissionErr error
	startedCount := 0
	for index, invocation := range invocations {
		if tg.resultBudget.BodyExhausted() {
			results[index] = tool.NewInvocationErrorResult(invocation, tool.ResultError, "result_budget_exceeded", "Tool not executed: turn result budget exhausted")
			continue
		}
		admitted, err := tg.admitToolExecution(ctx, turnID, invocation)
		if err != nil {
			persistCount = index
			admissionErr = err
			break
		}
		if !admitted {
			for next := index; next < len(invocations); next++ {
				results[next] = tool.NewInvocationErrorResult(invocations[next], tool.ResultCancelled, "cancelled", "Tool cancelled")
			}
			break
		}
		started[index] = true
		if invocation.Capability() == tool.CapabilityGlob || invocation.Capability() == tool.CapabilityGrep {
			savingReasons[index] = "storage_unavailable"
			if runtime.textOutputStore != nil {
				capture, err := runtime.textOutputStore.StartTextCapture(ctx, invocation.InvocationID(), invocation.Capability())
				if err == nil {
					captures[index] = capture
				} else if errors.Is(err, tool.ArtifactQuotaExceeded) {
					savingReasons[index] = "quota_exceeded"
				}
			}
		}
		startedCount++
	}
	jobs := make(chan job)
	var workers sync.WaitGroup
	workerCount := startedCount
	if workerCount > maxParallelReadWorkers {
		workerCount = maxParallelReadWorkers
	}
	for range workerCount {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for current := range jobs {
				invocation := invocations[current.index]
				material, err := tg.executeInvocation(ctx, invocation, captures[current.index])
				if err != nil {
					result := tool.NewInvocationErrorResult(invocation, tool.ResultError, "invalid_tool_result", "Tool failed: executor returned an invalid result")
					material, _ = tool.NewReadonlyResultMaterial(result)
				}
				materials[current.index] = material
			}
		}()
	}
	for index := range invocations {
		if started[index] {
			jobs <- job{index: index}
		}
	}
	close(jobs)
	workers.Wait()
	for index := 0; index < persistCount; index++ {
		result := results[index]
		observation := tool.UnavailableReadObservation()
		if started[index] {
			allowance, budgetErr := tg.resultAllowance(invocations[index].Capability())
			if budgetErr != nil {
				return nil, budgetErr
			}
			var err error
			saving, _ := tool.NewArtifactSaving(tool.ArtifactNotNeeded, "", tool.ArtifactDescriptor{})
			needed := materials[index].SearchSavingNeeded(allowance)
			if captures[index] != nil {
				saving = captures[index].Finish(materials[index].SearchComplete(), needed)
			} else if needed {
				saving, _ = tool.NewArtifactSaving(tool.ArtifactUnavailable, savingReasons[index], tool.ArtifactDescriptor{})
			}
			result, observation, err = materials[index].Finalize(allowance, saving)
			if err != nil || result.Validate() != nil || result.InvocationID() != invocations[index].InvocationID() || result.ProviderCallID() != invocations[index].ProviderCallID() || result.Capability() != invocations[index].Capability() {
				result = tool.NewInvocationErrorResult(invocations[index], tool.ResultError, "invalid_tool_result", "Tool failed: executor returned an invalid result")
				observation = tool.UnavailableReadObservation()
			}
		}
		if result.Validate() != nil {
			return nil, fault.New(fault.CodeStreamProtocol, "tool result slot is invalid")
		}
		if err := tg.persistToolResult(ctx, turnID, &result); err != nil {
			return nil, err
		}
		results[index] = result
		runtime.readObservations.stage(result, observation)
	}
	if admissionErr != nil {
		return nil, admissionErr
	}
	return results, nil
}

func (tg *toolTurnState) executeInvocation(ctx context.Context, invocation tool.Invocation, capture tool.TextOutputCapture) (tool.ReadonlyMaterial, error) {
	runtime := tg.session
	switch invocation.Capability() {
	case tool.CapabilitySkill:
		v, _ := invocation.Skill()
		return tool.NewSkillMaterial(runtime.tools.Skill.Execute(ctx, v, append([]domain.SkillAttachment(nil), tg.skills...)))
	case tool.CapabilityReadArtifact:
		v, _ := invocation.ReadArtifact()
		return tool.NewArtifactMaterial(runtime.tools.ReadArtifact.Execute(ctx, v))
	case tool.CapabilityRead:
		v, _ := invocation.Read()
		return tool.NewReadMaterial(runtime.tools.Read.Execute(ctx, v))
	case tool.CapabilityGlob:
		v, _ := invocation.Glob()
		return tool.NewSearchMaterial(runtime.tools.Glob.Execute(ctx, v, capture))
	case tool.CapabilityGrep:
		v, _ := invocation.Grep()
		return tool.NewSearchMaterial(runtime.tools.Grep.Execute(ctx, v, capture))
	default:
		return tool.ReadonlyMaterial{}, errors.New("invalid readonly capability")
	}
}
