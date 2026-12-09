package retryUtils

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestUntilSucceedsAfterFailures(t *testing.T) {
	calls := 0
	var waits []time.Duration
	err := Until(context.Background(), Policy{Limit: time.Minute, FirstDelay: time.Millisecond, MaxDelay: 4 * time.Millisecond},
		func() error {
			calls++
			if calls < 5 {
				return errors.New("not yet")
			}
			return nil
		},
		func(attempt int, err error, wait time.Duration) { waits = append(waits, wait) })
	if err != nil || calls != 5 {
		t.Fatalf("expected success on the 5th attempt, got %d calls and error %v", calls, err)
	}
	// The wait doubles after each failure, up to the maximum
	want := []time.Duration{1, 2, 4, 4}
	for i, w := range want {
		if waits[i] != w*time.Millisecond {
			t.Fatalf("waits %v, want multiples %v of a millisecond", waits, want)
		}
	}
}

func TestUntilSucceedsAtOnce(t *testing.T) {
	calls := 0
	if err := Until(context.Background(), Policy{FirstDelay: time.Hour, MaxDelay: time.Hour}, func() error { calls++; return nil }, nil); err != nil || calls != 1 {
		t.Fatalf("expected a single call and no error, got %d calls and %v", calls, err)
	}
}

func TestUntilGivesUpAtTheLimit(t *testing.T) {
	failure := errors.New("database is down")
	calls := 0
	started := time.Now()
	err := Until(context.Background(), Policy{Limit: 60 * time.Millisecond, FirstDelay: 10 * time.Millisecond, MaxDelay: 20 * time.Millisecond},
		func() error { calls++; return failure }, nil)
	if !errors.Is(err, failure) {
		t.Fatalf("the error must wrap the last failure, got %v", err)
	}
	if calls < 2 || time.Since(started) > 2*time.Second {
		t.Fatalf("expected several attempts within the limit, got %d calls in %v", calls, time.Since(started))
	}
}

func TestUntilStopsWhenTheContextIsDone(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	calls := 0
	err := Until(ctx, Policy{FirstDelay: time.Hour, MaxDelay: time.Hour},
		func() error { calls++; return errors.New("down") },
		func(attempt int, err error, wait time.Duration) { cancel() }) // e.g. the service is told to stop while it waits
	if !errors.Is(err, context.Canceled) || calls != 1 {
		t.Fatalf("expected to stop with the context's error after 1 call, got %v after %d calls", err, calls)
	}

	// Already stopped: the operation is not even tried
	calls = 0
	if err := Until(ctx, Policy{FirstDelay: time.Millisecond, MaxDelay: time.Millisecond}, func() error { calls++; return nil }, nil); !errors.Is(err, context.Canceled) || calls != 0 {
		t.Fatalf("expected the context's error without calling, got %v after %d calls", err, calls)
	}
}

// With no limit (what the service uses for the database) it keeps trying through any number of failures
func TestUntilWithoutALimitKeepsTrying(t *testing.T) {
	calls := 0
	err := Until(context.Background(), Policy{Limit: 0, FirstDelay: time.Microsecond, MaxDelay: time.Microsecond},
		func() error {
			calls++
			if calls < 200 {
				return errors.New("no internet yet")
			}
			return nil
		}, nil)
	if err != nil || calls != 200 {
		t.Fatalf("expected success on the 200th attempt, got %d calls and error %v", calls, err)
	}
}
