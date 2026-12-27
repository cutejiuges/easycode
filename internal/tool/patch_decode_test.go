package tool

import (
	"strings"
	"testing"

	"easycode/internal/domain"
)

func TestFileErrorsRequireCompleteEvidence(t *testing.T) {
	const begin = "*** Begin Patch\n"
	const update = "*** Update File: x\n"
	const end = "\n*** End Patch"
	for _, tc := range []struct {
		body string
		want RejectionReason
	}{
		{update + "@@ locate\n-old\n+new", reasonContext},
		{update + "@@\n+new", reasonBase},
		{update + "@@\n-old\n+old", reasonSame},
		{"*** Add File: ./x\n+new", reasonPath},
		{"*** Add File: ./../x\n+new", ""},
		{"*** Add File: C:/x\n+new", ""},
		{"*** Add File: x\n", ""},
		{update + "@@ locate\n+new\n*** Add File: y\n+data", ""},
		{update + "@@ locate\n " + strings.Repeat("x", MaxPatchInputBytes/2) + "\n+new", ""},
		{update + "@@\n context", ""},
		{update + "@@\n-a\n+b\n@@\n-a\n+b", ""},
	} {
		_, err := decodePatch("id", []byte(begin+tc.body+end))
		p, ok := err.(fileProblem)
		if err == nil || ok != (tc.want != "") || p.reason != tc.want {
			t.Fatalf("unexpected classification for %d bytes: %v", len(tc.body), err)
		}
	}
	add := begin + "*** Add File: x\n+*** End Patch\n+\n++字 " + end
	call, err := decodePatch("id", []byte(add))
	if err != nil || call.WriteInput().Content() != "*** End Patch\n\n+字 \n" {
		t.Fatal("lost add bytes", err)
	}
	for _, s := range []string{add + "\n\n", add + "\r", strings.TrimSuffix(add, end), add + "\n" + add} {
		if _, err := decodePatch("id", []byte(s)); err == nil || IsCorrectable(err) {
			t.Fatal("invalid add became executable or correctable")
		}
	}
	for _, input := range []string{`{"file_path":"x","new_string":"data"}`, `{"file_path":"x","old_string":null,"new_string":"data"}`, `{"file_path":"x","old_string":"","new_string":"data","replace_all":null}`} {
		if _, err := decodeEdit("id", []byte(input)); err == nil || IsCorrectable(err) {
			t.Fatal("invalid edit enabled creation")
		}
	}
	id, _ := GenerateInvocationID()
	inv, err := NewInvocation(id, call)
	if err != nil || ValidateNativeCallInput(inv, domain.ProviderOpenAI, "Write", "id", WireStructured, []byte(`{"file_path":"x","content":"*** End Patch\n\n+字 \n"}`)) == nil {
		t.Fatal("creation source changed", err)
	}
}
