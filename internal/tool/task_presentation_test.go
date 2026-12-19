package tool

import (
	"strings"
	"testing"
)

func TestTaskDetailsPreserveFacadeAndFrozenResult(t *testing.T) {
	for _, test := range []struct {
		decode func([]byte) (TaskInput, error)
		raw    string
	}{
		{DecodeTodoWriteInput, `{"todos":[{"content":"检查内容","activeForm":"正在检查","status":"in_progress"}]}`},
		{DecodeUpdatePlanInput, `{"explanation":"保留说明\n\t继续","plan":[{"step":"检查内容","status":"in_progress"}]}`},
		{DecodeUpdatePlanInput, `{"plan":[]}`},
		{DecodeTodoWriteInput, `{"todos":[]}`},
		{DecodeUpdatePlanInput, `{"plan":[{"step":"Read","status":"pending"}]}`},
	} {
		t.Run(test.raw, func(t *testing.T) {
			input, err := test.decode([]byte(test.raw))
			requireNoError(t, err)
			text, err := TaskInputText(input)
			if err != nil || text != test.raw || strings.Contains(text, `"profile"`) {
				t.Fatalf("facade detail changed: %s, %v", text, err)
			}
			ready, _ := NewTaskReadyCall("detail-call", input)
			id, _ := ParseInvocationID("01890f3e-7bcd-7abc-8abc-0123456789ac")
			inv, _ := NewTaskInvocation(id, ready)
			success, err := NewTaskInvocationResult(inv)
			requireNoError(t, err)
			text, err = TaskResultText(success)
			want := `{"status":"success","code":"ok","preview":"` + success.Preview().Text() + `","update":` + string(input.Update().CanonicalJSON()) + `}`
			if err != nil || text != want || strings.Contains(text, `"profile"`) {
				t.Fatalf("successful detail lost full update: %s, %v", text, err)
			}
			failure := newTaskErrorResult(inv, ResultError, "result_budget_exceeded", "Task not updated")
			text, err = TaskResultText(failure)
			if err != nil || text != `{"status":"error","code":"result_budget_exceeded","preview":"Task not updated"}` || strings.Contains(text, "检查内容") {
				t.Fatalf("failed detail claims candidate applied: %s, %v", text, err)
			}
		})
	}
	if _, err := TaskInputText(TaskInput{}); err == nil {
		t.Fatal("zero input detail accepted")
	}
	if _, err := TaskResultText(InvocationResult{}); err == nil {
		t.Fatal("zero result detail accepted")
	}
}
