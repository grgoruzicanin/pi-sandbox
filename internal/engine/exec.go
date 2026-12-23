package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	msb "github.com/superradcompany/microsandbox/sdk/go"
	"golang.org/x/term"
)

type Exit int

func (e Exit) ExitCode() int { return int(e) }
func (e Exit) Error() string { return fmt.Sprintf("guest exited with status %d", e) }

func result(code int, err error) error {
	if err != nil {
		return err
	}
	if code != 0 {
		return Exit(code)
	}
	return nil
}

// Both Attach and ExecStream hold an attached exec session; the native
// lifecycle timer does not count even a completely silent session as idle.
func (m *Machine) Session(args []string) error {
	if term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stdout.Fd())) {
		return result(m.vm.Attach(context.Background(), args[0], args[1:]...))
	}
	return m.stream(os.Stdin, os.Stdout, args, false)
}

// Run requires any supplied input (an installation archive) to transfer fully.
func (m *Machine) Run(in io.Reader, out io.Writer, args ...string) error {
	return m.stream(in, out, args, true)
}

func (m *Machine) stream(in io.Reader, out io.Writer, args []string, requireInput bool, opts ...msb.ExecOption) error {
	ctx := context.Background()
	if in != nil {
		opts = append(opts, msb.WithExecStdinPipe())
	}
	h, err := m.vm.ExecStream(ctx, args[0], args[1:], opts...)
	if err != nil {
		return err
	}
	defer h.Close()
	var transfer <-chan error
	if in != nil {
		sink := h.TakeStdin()
		if sink == nil {
			return errors.New("missing guest stdin")
		}
		sent := make(chan error, 1)
		if requireInput {
			transfer = sent
		}
		go func() {
			_, err := io.Copy(sink, in)
			sent <- errors.Join(err, sink.Close())
		}()
	}
	return receive(ctx, h.Recv, out, transfer)
}

func receive(ctx context.Context, recv func(context.Context) (*msb.ExecEvent, error), out io.Writer, transfer <-chan error) error {
	for {
		event, err := recv(ctx)
		if err != nil {
			return err
		}
		switch event.Kind {
		case msb.ExecEventStdout:
			_, err = out.Write(event.Data)
		case msb.ExecEventStderr:
			_, err = os.Stderr.Write(event.Data)
		case msb.ExecEventFailed:
			return fmt.Errorf("guest execution failed: %v", event.Failure)
		case msb.ExecEventStdinError:
			// A session may close stdin before producing output or exiting.
			if transfer != nil {
				return fmt.Errorf("guest stdin transfer failed: %v", event.Failure)
			}
		case msb.ExecEventExited:
			if event.ExitCode == 0 && transfer != nil {
				return <-transfer
			}
			return result(event.ExitCode, nil)
		case msb.ExecEventDone:
			return errors.New("guest execution ended without exit status")
		}
		if err != nil {
			return err
		}
	}
}
