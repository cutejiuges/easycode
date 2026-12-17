package codec

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"
)

func TestCountArrayElementsBeforeTypedAllocation(t *testing.T) {
	for _, test := range []struct {
		input       string
		limit, want int
		valid       bool
	}{
		{`[]`, 0, 0, true}, {`[{"x":[1,2]},"[,]",null]`, 3, 3, true}, {`[1,2]`, 1, 0, false}, {`{}`, 3, 0, false}, {`[1,`, 3, 0, false}, {`[1] {}`, 3, 0, false}, {`[1]`, -1, 0, false},
	} {
		got, err := CountArrayElements([]byte(test.input), test.limit)
		if (err == nil) != test.valid || err == nil && got != test.want {
			t.Fatalf("input %s: count=%d err=%v", test.input, got, err)
		}
	}
}

// cancelArrayRead 在单个元素尚未读全时取消，第二次读取会掩盖取消。
type cancelArrayRead struct {
	cancel context.CancelFunc
	calls  int
}

func (r *cancelArrayRead) Read(buf []byte) (int, error) {
	r.calls++
	if r.calls > 1 {
		return 0, io.ErrUnexpectedEOF
	}
	r.cancel()
	return copy(buf, `"a":`), nil
}

func TestReadArrayDistinguishesFramingAndInputErrors(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var got []string
	accept := func(raw json.RawMessage) error { got = append(got, string(raw)); return nil }
	if err := ReadArray(ctx, iotest.DataErrReader(strings.NewReader(`[{"x":[1]}, null] `)), accept); err != nil || strings.Join(got, ",") != `{"x":[1]},null` {
		t.Fatal(got, err)
	}
	if err := ReadArray(ctx, strings.NewReader("[]"), accept); err != nil || len(got) != 2 {
		t.Fatal(got, err)
	}
	for _, data := range []string{"", "{}", "[1", "[1,]", "[}", "[] false", "[] !"} {
		if err := ReadArray(ctx, strings.NewReader(data), accept); !IsInvalidArray(err) {
			t.Fatalf("%q: %v", data, err)
		}
	}
	for _, data := range []string{"[1", "[1]"} {
		got = nil
		input := iotest.DataErrReader(io.MultiReader(strings.NewReader(data), iotest.ErrReader(io.ErrUnexpectedEOF)))
		if err := ReadArray(ctx, input, accept); !errors.Is(err, io.ErrUnexpectedEOF) || IsInvalidArray(err) || len(got) != 0 {
			t.Fatal(got, err)
		}
	}
	mid, stop := context.WithCancel(ctx)
	defer stop()
	source := &cancelArrayRead{cancel: stop}
	if err := ReadArray(mid, io.MultiReader(strings.NewReader("[{"), source), accept); !errors.Is(err, context.Canceled) || source.calls != 1 {
		t.Fatal(source.calls, err)
	}
	rejected := errors.New("rejected")
	if err := ReadArray(ctx, strings.NewReader("[1,2]"), func(json.RawMessage) error { return rejected }); err != rejected {
		t.Fatal(err)
	}
	calls := 0
	err := ReadArray(ctx, strings.NewReader("[1,2]"), func(json.RawMessage) error { calls++; cancel(); return nil })
	if !errors.Is(err, context.Canceled) || calls != 1 {
		t.Fatal(calls, err)
	}
}
