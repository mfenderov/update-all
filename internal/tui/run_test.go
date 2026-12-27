package tui

import (
	"context"
	"testing"

	"github.com/mfenderov/update-all/v2/internal/updater"
)

func TestRunSectionBridgeStreams(t *testing.T) {
	sec := updater.Section{
		ID:    "fake",
		Label: "fake",
		Run: func(ctx context.Context, emit updater.Emit) updater.Result {
			emit("first line")
			emit("second line")
			return updater.Result{Status: updater.StatusOK}
		},
	}

	events := make(chan runMsg, 10)
	runSectionBridge(context.Background(), 3, sec, events)

	var lines []lineMsg
	var done *doneMsg
	for i := 0; i < 3; i++ {
		select {
		case msg := <-events:
			switch m := msg.(type) {
			case lineMsg:
				lines = append(lines, m)
			case doneMsg:
				copy := m
				done = &copy
			default:
				t.Fatalf("unexpected bridge message %T", msg)
			}
		default:
			t.Fatal("bridge channel empty before 3 messages were collected")
		}
	}
	if len(lines) != 2 {
		t.Fatalf("got %d line msgs, want 2", len(lines))
	}
	if lines[0].index != 3 || lines[0].line != "first line" {
		t.Errorf("lines[0] = %+v, want index 3 'first line'", lines[0])
	}
	if lines[1].index != 3 || lines[1].line != "second line" {
		t.Errorf("lines[1] = %+v, want index 3 'second line'", lines[1])
	}
	if done == nil {
		t.Fatal("no done msg received")
	}
	if done.index != 3 {
		t.Errorf("done.index = %d, want 3", done.index)
	}
	if done.result.Status != updater.StatusOK {
		t.Errorf("done.result = %+v, want OK", done.result)
	}

	// Cancellation: a section that honours ctx reports Failed/cancelled.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	cancelledSec := updater.Section{
		ID:    "fake-cancelled",
		Label: "fake-cancelled",
		Run: func(ctx context.Context, emit updater.Emit) updater.Result {
			if ctx.Err() != nil {
				return updater.Result{Status: updater.StatusFailed, Note: "cancelled"}
			}
			return updater.Result{Status: updater.StatusOK}
		},
	}
	events2 := make(chan runMsg, 10)
	runSectionBridge(ctx, 0, cancelledSec, events2)
	select {
	case msg := <-events2:
		dm, ok := msg.(doneMsg)
		if !ok {
			t.Fatalf("cancellation bridge msg = %T, want doneMsg", msg)
		}
		if dm.result.Status != updater.StatusFailed || dm.result.Note != "cancelled" {
			t.Errorf("cancellation result = %+v, want Failed/cancelled", dm.result)
		}
	default:
		t.Fatal("cancellation bridge produced no message")
	}
}
