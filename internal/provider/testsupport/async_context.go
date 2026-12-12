package testsupport

import (
	"bytes"
	"reflect"
	"strconv"
	"testing"

	"easycode/internal/domain"
	"easycode/internal/provider"
)

func promptRun(t *testing.T, ordinal int) domain.AsyncHookItem {
	t.Helper()
	scope, _ := domain.ParseHookScope(domain.HookUserPromptSubmit, "")
	d, err := domain.NewHookCommand(domain.HookReference{Source: domain.HookSourceUser, Event: domain.HookUserPromptSubmit, ID: "background-" + strconv.Itoa(ordinal), Async: true, Revision: domain.HookDigest(nil), Feedback: domain.HookFeedbackModel, TimeoutSeconds: 5}, scope, "true")
	if err != nil {
		t.Fatal(err)
	}
	target, _ := domain.NewUserPromptSubmitHookTarget(domain.PromptSubmitTarget{TurnID: StopTurn, InputID: "01900000-0000-7000-8000-000000000002"})
	const activation = "01900000-0000-7000-8000-000000000004"
	id, err := domain.NewIndependentHookIdentity(target, d.Reference, activation, ordinal)
	if err != nil {
		t.Fatal(err)
	}
	return domain.AsyncHookItem{RunID: id.RunID, Sequence: uint64(1 + ordinal), Reference: d.Reference, ActivationID: activation, Text: "asynchronous context"}
}

// CheckAsyncContext 在两家同一 checkpoint 后分别验证工具后交付与候选采样续轮。
func CheckAsyncContext(t *testing.T, c CheckpointConversation, records []provider.RestoreRecord, sampling provider.TurnInput, sample *provider.PreparedSample) {
	t.Helper()
	user := FileInput(t, true)
	prompt, err := domain.NewUserPromptSubmitHookDeclaration(domain.HookSourceUser, domain.HookFeedbackModel, domain.HookDigest(nil), "attach", "true", 5)
	if err != nil {
		t.Fatal(err)
	}
	attachment := domain.PromptAttachment{InputID: user.ID(), Reference: prompt.Reference, Text: "accepted prompt context"}
	item := promptRun(t, 1)
	index, placement := uint32(1), domain.AsyncAfterTools
	if sample != nil {
		index, placement = 2, domain.AsyncContinuation
	}
	value, err := domain.NewAsyncHookContext(StopTurn, index, placement, []domain.AsyncHookItem{item})
	if err != nil {
		t.Fatal(err)
	}
	var candidate *provider.PreparedAsyncContext
	var steering provider.RestoreRecord
	var finalized func() bool
	if sample == nil {
		spent, _ := domain.NewAsyncHookContext(StopTurn, index, placement, []domain.AsyncHookItem{promptRun(t, 0)})
		if _, err := c.(provider.AsyncContextPreparer).PrepareAsyncContext(spent); err == nil {
			t.Fatal("checkpoint allowed a consumed hook to run twice")
		}
		standalone, err := c.(provider.AsyncContextPreparer).PrepareAsyncContext(value)
		if err != nil || standalone.CheckRequest(sampling) != nil || standalone.Discard() != nil {
			t.Fatal("tool continuation without steering failed", err)
		}
		user, err = user.WithPromptAttachments([]domain.PromptAttachment{attachment})
		if err != nil {
			t.Fatal(err)
		}
		a, _ := domain.NewInputAssociation(StopTurn, domain.InputSteering, index, []domain.InputID{user.ID()})
		forged := attachment.Receipt()
		forged.Digest = domain.HookDigest(nil)
		mismatched, _ := a.WithPromptReceipts([]domain.PromptReceipt{forged})
		if _, err := c.(provider.UserInputPreparer).PrepareUserInputs(mismatched, []domain.UserInput{user}); err == nil {
			t.Fatal("prepared attachment disagrees with the supplied decision")
		}
		prepared, err := c.(provider.UserInputPreparer).PrepareUserInputs(a, []domain.UserInput{user})
		if err != nil {
			t.Fatal(err)
		}
		envelope, _ := prepared.Envelope()
		a, _ = prepared.Association()
		steering, _ = provider.NewInputRestoreRecord(a, envelope)
		finalized = prepared.Finalized
		candidate, err = prepared.PreviewAsync(value)
		if err != nil {
			t.Fatal(err)
		}
	} else {
		envelope, _ := sample.Envelope()
		record, _ := provider.NewSampleRestoreRecord(StopTurn, envelope)
		records = append(records, record)
		finalized = sample.Finalized
		candidate, err = sample.PreviewAsync(value)
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := candidate.CheckRequest(sampling); err != nil || finalized() {
		t.Fatal("preview changed original candidate", err)
	}
	envelope, _ := candidate.Envelope()
	commit, err := provider.NewAsyncRestoreRecord(value.Delivery, envelope)
	if err != nil {
		t.Fatal(err)
	}
	records = append(records, commit)
	if sample == nil {
		records = append(records, steering)
	}
	if err := candidate.Finalize(); err != nil || !finalized() || candidate.CheckRequest(sampling) == nil {
		t.Fatal("combined finalize lost original owner", err)
	}
	recovered, err := c.TestRestore(t, records)
	if err != nil {
		t.Fatal(err)
	}
	body := RestoredRequest(t, c, recovered, sampling).Bytes()
	first, _ := c.(NativeConversation).TestEvidence(sampling)
	again, _ := recovered.(NativeConversation).TestEvidence(sampling)
	if first.NativeFingerprint() == "" || first.NativeFingerprint() != again.NativeFingerprint() || !reflect.DeepEqual(c.ProjectHistory(), recovered.ProjectHistory()) ||
		bytes.Count(body, []byte(item.Text)) != 1 || bytes.Contains(body, []byte(item.RunID)) {
		t.Fatal("async context order, disclosure or cache evidence changed on restore")
	}
	if sample == nil {
		previous := -1
		for _, part := range []string{item.Text, "$qa:demo", "Frozen skill instructions", "# Attached workspace file", attachment.Text} {
			next := bytes.Index(body, []byte(part))
			if next <= previous {
				t.Fatal("input block missing or out of order", part)
			}
			previous = next
		}
	} else {
		value.Delivery.Receipts[0].Digest = domain.HookDigest(nil)
		records[len(records)-1], _ = provider.NewAsyncRestoreRecord(value.Delivery, envelope)
		if _, err := c.TestRestore(t, records); err == nil {
			t.Fatal("mismatched async evidence restored")
		}
	}
}
