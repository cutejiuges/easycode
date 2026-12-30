package runtime

import (
	"context"
	"errors"
	"sync"

	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/tool"
)

// readJob 的输入由提交者冻结，每个 worker 只写自己的材料。捕获器始终由提交者关闭。
type readJob struct {
	invocation   tool.Invocation
	capture      tool.TextOutputCapture
	savingReason string
	material     tool.ReadonlyMaterial
	materialErr  error
}

func (tg *toolGroup) executeReadBatch(ctx context.Context, turnID domain.TurnID, calls []*toolExecutionCall) (err error) {
	runtime := tg.session
	// 批次内完成的命令也不能为已开始的读取恢复覆盖资格。
	allowObservation := !runtime.commands.busy()
	jobs := make([]readJob, 0, len(calls))
	defer func() {
		// 子任务不能等到存储关闭才发现归还失败。先封锁父交付，再归还余下的捕获器。
		failed := false
		for _, job := range jobs {
			if job.capture == nil {
				continue
			}
			if closeErr := job.capture.Close(); closeErr != nil && runtime.agent != nil && !failed {
				runtime.blockExecution()
				failed = true
			}
		}
		if failed {
			err = errors.Join(err, AgentCleanupError{})
		}
	}()
	var admissionErr error
	exhausted := tg.resultBudget.BodyExhausted()
	for _, call := range calls {
		if exhausted {
			break
		}
		inv := call.original
		admitted, err := tg.admitToolExecution(ctx, turnID, inv)
		if admitted {
			jobs = append(jobs, readJob{invocation: inv})
		}
		if err != nil || !admitted {
			admissionErr = err
			break
		}
		if inv.Capability() == tool.CapabilityGlob || inv.Capability() == tool.CapabilityGrep {
			job := &jobs[len(jobs)-1]
			job.savingReason = "storage_unavailable"
			if runtime.textOutputStore != nil {
				capture, err := runtime.textOutputStore.StartTextCapture(ctx, inv.InvocationID(), inv.Capability())
				if err == nil {
					job.capture = capture
				} else if errors.Is(err, tool.ArtifactQuotaExceeded) {
					job.savingReason = "quota_exceeded"
				}
			}
		}
	}
	if err := runtime.requireExecution(); err != nil {
		if admissionErr == nil {
			admissionErr = err
		}
		dispatchReads(cancelledDispatch(ctx), runtime.tools, tg.skills, jobs)
		return admissionErr
	}
	if runtime.agent != nil && runtime.agent.slot.Blocked() {
		ctx = cancelledDispatch(ctx)
	}
	dispatchReads(ctx, runtime.tools, tg.skills, jobs)
	// 等待 worker 或发布捕获文件期间可能丧失执行资格。归还仍由本批次负责。
	for index, call := range calls {
		if err := runtime.requireExecution(); err != nil {
			return errors.Join(admissionErr, err)
		}
		inv := call.original
		var result tool.InvocationResult
		observation := tool.UnavailableReadObservation()
		switch {
		case index < len(jobs):
			allowance, err := tg.resultAllowance(inv)
			if err != nil {
				return err
			}
			result, observation = jobs[index].finalize(allowance)
		case admissionErr != nil:
			return admissionErr
		case exhausted:
			result = tool.NewInvocationErrorResult(inv, tool.ResultError, "result_budget_exceeded", "Tool not executed: turn result budget exhausted")
		default:
			result = tool.NewInvocationErrorResult(inv, tool.ResultCancelled, "cancelled", "Tool cancelled")
		}
		if err := runtime.requireExecution(); err != nil {
			return errors.Join(admissionErr, err)
		}
		if result.Validate() != nil {
			return fault.New(fault.CodeStreamProtocol, "tool result slot is invalid")
		}
		if err := tg.persistToolResult(ctx, turnID, &result); err != nil {
			return errors.Join(admissionErr, err)
		}
		if allowObservation {
			tg.stage(result, observation)
		}
	}
	return admissionErr
}

func dispatchReads(ctx context.Context, tools tool.Components, skills []domain.SkillAttachment, jobs []readJob) {
	if len(jobs) == 0 {
		return
	}
	queue := make(chan *readJob)
	var workers sync.WaitGroup
	for range min(len(jobs), maxParallelReadWorkers) {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for job := range queue {
				job.material, job.materialErr = executeInvocation(ctx, tools, skills, job.invocation, job.capture)
			}
		}()
	}
	for i := range jobs {
		queue <- &jobs[i]
	}
	close(queue)
	workers.Wait()
}

func (job *readJob) finalize(allowance int) (tool.InvocationResult, tool.ReadObservation) {
	inv := job.invocation
	invalid := func() (tool.InvocationResult, tool.ReadObservation) {
		return tool.NewInvocationErrorResult(inv, tool.ResultError, "invalid_tool_result", "Tool failed: executor returned an invalid result"), tool.UnavailableReadObservation()
	}
	// 候选尚未渲染，先证明它来自当前位置。失败时由批次关闭捕获器，不发布原文。
	if job.materialErr != nil || job.material.ValidateInput(inv) != nil {
		return invalid()
	}
	saving, _ := tool.NewArtifactSaving(tool.ArtifactNotNeeded, "", tool.ArtifactDescriptor{})
	needed := job.material.SearchSavingNeeded(allowance)
	if job.capture != nil {
		saving = job.capture.Finish(job.material.SearchComplete(), needed)
	} else if needed {
		saving, _ = tool.NewArtifactSaving(tool.ArtifactUnavailable, job.savingReason, tool.ArtifactDescriptor{})
	}
	result, observation, err := job.material.Finalize(allowance, saving)
	if err != nil || tool.ValidateFrozenResult(result) != nil {
		return invalid()
	}
	return result, observation
}

func executeInvocation(ctx context.Context, tools tool.Components, skills []domain.SkillAttachment, invocation tool.Invocation, capture tool.TextOutputCapture) (tool.ReadonlyMaterial, error) {
	switch invocation.Capability() {
	case tool.CapabilitySkill:
		v, _ := invocation.Skill()
		return tool.NewSkillMaterial(tools.Skill.Execute(ctx, v, append([]domain.SkillAttachment(nil), skills...)))
	case tool.CapabilityReadArtifact:
		v, _ := invocation.ReadArtifact()
		return tool.NewArtifactMaterial(tools.ReadArtifact.Execute(ctx, v))
	case tool.CapabilityRead:
		v, _ := invocation.Read()
		return tool.NewReadMaterial(tools.Read.Execute(ctx, v))
	case tool.CapabilityGlob:
		v, _ := invocation.Glob()
		return tool.NewSearchMaterial(tools.Glob.Execute(ctx, v, capture))
	case tool.CapabilityGrep:
		v, _ := invocation.Grep()
		return tool.NewSearchMaterial(tools.Grep.Execute(ctx, v, capture))
	default:
		return tool.ReadonlyMaterial{}, errors.New("invalid readonly capability")
	}
}
