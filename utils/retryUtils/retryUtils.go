// Package retryUtils retries an operation that can fail for a while, such as connecting to a database that is still starting.
package retryUtils

import (
	"context"
	"fmt"
	"time"
)

// Policy says how long to keep trying and how long to wait between the attempts.
type Policy struct {
	Limit      time.Duration // How long to keep trying, counted from the first attempt; 0 means until the context is done
	FirstDelay time.Duration // The wait after the first failure
	MaxDelay   time.Duration // The wait doubles after each failure, up to this
}

// Until calls the operation until it succeeds. It gives up when the policy's limit has passed, with the last error,
// or when the context is done, with the context's error. After every failure onFailure (which can be nil) is told the
// number of the attempt, the error, and how long it will wait before trying again.
func Until(ctx context.Context, policy Policy, operation func() error, onFailure func(attempt int, err error, wait time.Duration)) error {
	started := time.Now()
	delay := policy.FirstDelay

	for attempt := 1; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}

		err := operation()
		if err == nil {
			return nil
		}

		if policy.Limit > 0 && time.Since(started)+delay > policy.Limit {
			return fmt.Errorf("gave up after %d attempts in %s: %w", attempt, time.Since(started).Round(time.Second), err)
		}
		if onFailure != nil {
			onFailure(attempt, err, delay)
		}

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(delay):
		}

		delay *= 2
		if delay > policy.MaxDelay {
			delay = policy.MaxDelay
		}
	}
}
