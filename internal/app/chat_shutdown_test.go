package app

import (
	"context"
	"errors"
	"testing"
	"time"

	contextplan "easycode/internal/context"
	"easycode/internal/domain"
	"easycode/internal/provider"
	"easycode/internal/provider/openai"
	chatRuntime "easycode/internal/runtime"
	"easycode/internal/session"
)

// 复用真实恢复与预检，只替换摘要流。已取消的流仍要靠关闭连接解除阻塞。
type blockedSummaryStream struct {
	*openai.Conversation
	entered, release chan struct{}
	watchdog         <-chan struct{}
}

func (c *blockedSummaryStream) RunForkSummary(ctx context.Context, _ domain.CompactionID, _ provider.CompactionPreview) (provider.ForkSummaryResult, error) {
	close(c.entered)
	<-ctx.Done()
	select {
	case <-c.release:
	case <-c.watchdog:
	}
	return provider.ForkSummaryResult{}, provider.CompactionNetworkError(ctx)
}

func TestShutdownUnblocksForkSummaryWithoutResultConsumer(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	root, _, thread := installPreviewFixture(t, readAppTestFile(t, "../session/testdata/current/question_openai_complete.jsonl"))
	service := mustOpenSessionService(t, root)
	defer service.close()
	lease, err := service.repository.Open(ctx, thread)
	requireNoError(t, err)
	loaded, err := service.load(ctx, lease)
	requireNoError(t, err)
	writer, err := session.StartJournalWriter(lease, loaded.Identity, loaded.NextSequence)
	requireNoError(t, err)
	defer writer.Close(context.Background())
	loaded, err = writer.ReadTransferSnapshot(ctx)
	requireNoError(t, err)
	owner := &orderedProviderResource{Provider: fixtureProvider(t)}
	binding := testSessionProvider(owner, "responses")
	history, plan, err := service.restore(ctx, binding, "gpt-test", thread, loaded)
	requireNoError(t, err)
	tip, err := plan.TransferTip()
	requireNoError(t, err)
	stream := &blockedSummaryStream{history.conversation.(*openai.Conversation), make(chan struct{}), make(chan struct{}), ctx.Done()}
	source, err := stream.ForkSummarySource()
	requireNoError(t, err)
	bound, err := chatRuntime.BindConversation(stream, domain.DefaultCachePolicy(), contextplan.AutoCompactionPolicy{})
	requireNoError(t, err)
	r, err := chatRuntime.New(bound, chatRuntime.Config{
		SessionID: loaded.Identity.SessionID, ThreadID: thread, Journal: writer, ProviderWire: "responses",
		InitialTaskProgress: history.tasks, ContextProfile: mustAppContextProfile(t), ProjectInstructions: mustEmptyAppProjectInstructions(t),
		ToolBinding: mustAppToolBinding(t), ContextPlanner: contextplan.NewPlanner(), ContextBudget: contextplan.DisabledBudget(),
	})
	requireNoError(t, err)
	resources := &chatResources{provider: owner, writer: writer, session: chatRuntime.NewChatSession(r)}
	owner.force = func() {
		if competing, err := service.repository.Open(ctx, thread); !session.IsJournalBusy(err) {
			if competing != nil {
				_ = competing.Close()
			}
			t.Error("writer lease released while stream still active", err)
		}
		close(stream.release)
	}
	chat := mustStartTUIControlSession(t, ctx, resources)
	stop, expire := context.WithCancel(ctx)
	expire()
	defer resources.close(stop)
	permit, err := chat.ReserveHandoff(ctx, chatRuntime.HandoffBranch)
	requireNoError(t, err)
	run, err := permit.StartForkSummary(ctx, chatRuntime.ForkSummaryRequest{
		PreparationID: 1, Tip: tip, Source: source, TargetFamily: domain.ProviderAnthropic, TargetModel: "target", TargetProfile: "selected", TargetService: plan.ServiceID,
	})
	requireNoError(t, err)
	select {
	case <-stream.entered:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	// 在关闭确认之前不读取进度、候选或会话输出。
	if err := resources.close(stop); !errors.Is(err, context.Canceled) || owner.closeCalls.Load() != 1 || permit.Valid() {
		t.Fatal("shutdown did not escalate exactly once", err)
	}
	select {
	case result := <-run.Done:
		if result.Err == nil || result.Summary.Text() != "" {
			t.Fatal("closed source returned a candidate")
		}
	default:
		t.Fatal("shutdown did not join the summary owner")
	}
	reopened, err := service.repository.Open(ctx, thread)
	requireNoError(t, err)
	defer reopened.Close()
	after, err := service.load(ctx, reopened)
	requireNoError(t, err)
	sealed, err := service.plan(ctx, after)
	if err != nil || sealed.HasRecoveryWork() || len(sealed.ForkSummaries) != 1 || sealed.ForkSummaries[0].Finished.Outcome != session.ForkSummaryCancelled {
		t.Fatal("shutdown left an open or duplicated generation", err)
	}
}
