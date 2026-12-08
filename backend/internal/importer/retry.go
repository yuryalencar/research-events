package importer

import (
	"context"
	"database/sql/driver"
	"errors"
	"io"
	"net"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

// RetryPolicy bounds how often a transient failure is retried. The zero value
// means one attempt, so code that does not opt in behaves as before.
type RetryPolicy struct {
	Attempts int           // total tries, first one included
	Backoff  time.Duration // wait before the second try; doubles after each failure
}

// DefaultRetry is what the CLI uses: three tries, waiting 2s then 4s.
func DefaultRetry() RetryPolicy { return RetryPolicy{Attempts: 3, Backoff: 2 * time.Second} }

// retry runs fn until it succeeds, fails with an error transient says is not worth
// retrying, or the attempts are used up. It returns fn's last error.
// A deterministic error (a bad row, a constraint violation) would fail the same way
// again, so retrying it only wastes time.
func retry(ctx context.Context, p RetryPolicy, transient func(error) bool, fn func() error) error {
	attempts := max(p.Attempts, 1)
	delay := p.Backoff
	var err error
	for i := 0; i < attempts; i++ {
		if i > 0 {
			if sleepErr := sleep(ctx, delay); sleepErr != nil {
				return sleepErr
			}
			delay *= 2
		}
		if err = fn(); err == nil || !transient(err) {
			return err
		}
	}
	return err
}

// retryDB runs a database call under the policy and returns its value.
func retryDB[T any](ctx context.Context, p RetryPolicy, fn func() (T, error)) (T, error) {
	var out T
	err := retry(ctx, p, isTransientDB, func() error {
		var e error
		out, e = fn()
		return e
	})
	return out, err
}

// isTransientDB recognises database failures that usually pass by themselves: lost or
// refused connections, restarts, deadlocks, serialization failures, connection limits.
func isTransientDB(err error) bool {
	if err == nil {
		return false
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch {
		case strings.HasPrefix(pgErr.Code, "08"), // connection exception
			strings.HasPrefix(pgErr.Code, "57P"),         // admin shutdown, crash shutdown, cannot connect now
			pgErr.Code == "40001", pgErr.Code == "40P01", // serialization failure, deadlock
			pgErr.Code == "53300", pgErr.Code == "55P03": // too many connections, lock not available
			return true
		}
		return false
	}
	var netErr net.Error
	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, driver.ErrBadConn) ||
		errors.As(err, &netErr)
}

// transientCloneMarkers are fragments of git's own messages for network trouble.
var transientCloneMarkers = []string{
	"could not resolve host", "connection timed out", "connection reset", "connection refused",
	"operation timed out", "early eof", "rpc failed", "the remote end hung up", "tls connection",
	"returned error: 5", "returned error: 429", "temporary failure", "signal: killed", // killed by the clone timeout

}

// isTransientClone says whether a failed git clone is worth another try. git has no
// error codes for this, so it reads the message; anything it does not recognise
// (missing repository or branch, authentication, bad path) is treated as deterministic.
func isTransientClone(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	for _, m := range transientCloneMarkers {
		if strings.Contains(msg, m) {
			return true
		}
	}
	return false
}
