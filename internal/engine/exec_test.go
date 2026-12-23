package engine

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	msb "github.com/superradcompany/microsandbox/sdk/go"
)

func execEvents(events ...msb.ExecEvent) func(context.Context) (*msb.ExecEvent, error) {
	return func(context.Context) (*msb.ExecEvent, error) {
		if len(events) == 0 {
			return &msb.ExecEvent{Kind: msb.ExecEventDone}, nil
		}
		event := &events[0]
		events = events[1:]
		return event, nil
	}
}

func TestEarlyStdinClose(t *testing.T) {
	for _, code := range []int{0, 17} {
		events := []msb.ExecEvent{
			{Kind: msb.ExecEventStdinError},
			{Kind: msb.ExecEventStdout, Data: []byte("first line\n")},
			{Kind: msb.ExecEventExited, ExitCode: code},
		}
		var out strings.Builder
		err := receive(context.Background(), execEvents(events...), &out, nil)
		if out.String() != "first line\n" || !errors.Is(err, result(code, nil)) {
			t.Fatalf("exit %d: output %q, error %v", code, out.String(), err)
		}
	}
}

func TestRequiredInput(t *testing.T) {
	transfer := make(chan error, 1)
	close(transfer)
	exit := msb.ExecEvent{Kind: msb.ExecEventExited}
	recv := execEvents(msb.ExecEvent{Kind: msb.ExecEventStdinError}, exit)
	if err := receive(context.Background(), recv, io.Discard, transfer); err == nil {
		t.Fatal("ignored SDK stdin error")
	}
	transfer = make(chan error, 1)
	transfer <- io.ErrUnexpectedEOF
	if err := receive(context.Background(), execEvents(exit), io.Discard, transfer); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("expected local copy error, got %v", err)
	}
}
