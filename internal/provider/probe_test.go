package provider

import (
	"context"
	"strings"
	"testing"

	"easycode/internal/provider/transport"
)

func TestProbeConsumptionBoundary(t *testing.T) {
	if (ProbeResult{}).Outcome == ProbeOK {
		t.Fatal("empty result accepted")
	}
	for _, test := range []struct {
		name     string
		count    int
		data     string
		want     ProbeOutcome
		accepted int
	}{
		{"no-start", 0, "", ProbeInterrupted, 0},
		{"started", 1, "x", ProbeInterrupted, 1},
		{"events", maxProbeEvents + 1, "x", ProbeProtocol, maxProbeEvents},
		{"bytes", 3, strings.Repeat("x", maxProbeBytes/2), ProbeProtocol, 2},
		{"before", 1, "x", ProbeCancelled, 1},
		{"after", 1, "x", ProbeOK, 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			messages := make(chan transport.SSEMessage, test.count)
			for range test.count {
				messages <- transport.SSEMessage{Event: &transport.SSEEvent{Data: test.data}}
			}
			if test.name != "after" {
				close(messages)
			}
			calls := 0
			exchange := ProbeExchange(func(transport.SSEEvent) ProbeReduction {
				calls++
				reduction := ProbeReduction{Started: true}
				if test.name == "before" {
					cancel()
				}
				if test.name == "before" || test.name == "after" {
					reduction.Outcome = ProbeOK
				}
				return reduction
			})
			stopped := false
			result := exchange.consume(ctx, func() {
				stopped = true
				if test.name == "after" {
					cancel()
					messages <- transport.SSEMessage{}
					close(messages)
				}
			}, messages, ProbeResult{})
			if calls != test.accepted || !stopped || len(messages) != 0 || result.Outcome != test.want || result.Started != (calls > 0) {
				t.Fatalf("accepted=%d result=%+v", calls, result)
			}
		})
	}
}
