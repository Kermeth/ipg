package session

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"ipg/internal/apperr"
)

func TestRunExecutesAndReturnsToIdle(t *testing.T) {
	q := NewQueue(nil)
	if q.State() != StateIdle || q.Busy() {
		t.Fatal("a fresh queue should be idle")
	}

	ran := false
	err := q.Run(context.Background(), func(context.Context) error {
		ran = true
		if !q.Busy() {
			t.Error("queue should report busy while running")
		}
		return nil
	})
	if err != nil || !ran {
		t.Fatalf("Run: %v ran=%v", err, ran)
	}
	if q.State() != StateIdle || q.Busy() {
		t.Fatal("queue did not return to idle")
	}
}

// KoboldCpp generates sequentially, so a second submission cannot be usefully queued.
// Refusing beats accepting: pressing enter twice must not buy two narrations of the same
// moment, minutes apart.
func TestSecondJobIsRefusedNotQueued(t *testing.T) {
	q := NewQueue(nil)
	release := make(chan struct{})
	started := make(chan struct{})

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		_ = q.Run(context.Background(), func(context.Context) error {
			close(started)
			<-release
			return nil
		})
	}()

	<-started
	err := q.Run(context.Background(), func(context.Context) error {
		t.Error("the second job should never have run")
		return nil
	})
	if apperr.CodeOf(err) != apperr.CodeBusy {
		t.Fatalf("code %s (err %v)", apperr.CodeOf(err), err)
	}

	close(release)
	wg.Wait()

	// Once finished, the queue accepts work again.
	if err := q.Run(context.Background(), func(context.Context) error { return nil }); err != nil {
		t.Fatalf("queue stayed locked: %v", err)
	}
}

func TestAbortCancelsTheRunningJob(t *testing.T) {
	q := NewQueue(nil)
	started := make(chan struct{})
	done := make(chan error, 1)

	go func() {
		done <- q.Run(context.Background(), func(runCtx context.Context) error {
			close(started)
			<-runCtx.Done()
			return runCtx.Err()
		})
	}()

	<-started
	q.Abort()

	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected cancellation, got %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Abort did not cancel the job")
	}

	if q.Busy() {
		t.Error("queue still busy after abort")
	}
}

func TestAbortWhenIdleIsSafe(t *testing.T) {
	q := NewQueue(nil)
	q.Abort() // must not panic
	if q.State() != StateIdle {
		t.Fatal("state changed")
	}
}

// The UI mirrors these transitions, so they must arrive in order and only on change.
func TestStateTransitionsAreReported(t *testing.T) {
	var mu sync.Mutex
	var seen []State
	q := NewQueue(func(s State) {
		mu.Lock()
		seen = append(seen, s)
		mu.Unlock()
	})

	err := q.Run(context.Background(), func(context.Context) error {
		q.Streaming()
		q.Streaming() // repeated calls must not emit twice
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	mu.Lock()
	defer mu.Unlock()
	want := []State{StateThinking, StateNarrating, StateIdle}
	if len(seen) != len(want) {
		t.Fatalf("states %v, want %v", seen, want)
	}
	for i := range want {
		if seen[i] != want[i] {
			t.Fatalf("states %v, want %v", seen, want)
		}
	}
}

// A job that fails still releases the queue, or the campaign would be stuck forever.
func TestQueueReleasesAfterFailure(t *testing.T) {
	q := NewQueue(nil)
	boom := errors.New("model exploded")

	if err := q.Run(context.Background(), func(context.Context) error { return boom }); !errors.Is(err, boom) {
		t.Fatalf("got %v", err)
	}
	if q.Busy() || q.State() != StateIdle {
		t.Fatal("queue did not release after a failed job")
	}
}

// A panic in a job would otherwise leave the queue permanently busy. Document the current
// behaviour: the panic propagates, which crashes loudly rather than deadlocking silently.
func TestPanicPropagates(t *testing.T) {
	q := NewQueue(nil)
	defer func() {
		if recover() == nil {
			t.Error("panic should propagate")
		}
	}()
	_ = q.Run(context.Background(), func(context.Context) error {
		panic("boom")
	})
}
