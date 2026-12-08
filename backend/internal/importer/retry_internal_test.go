package importer

// Ticket #17: transient errors are retried with bounded backoff, deterministic ones are not.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var errFlaky = errors.New("flaky")

func isFlaky(err error) bool { return errors.Is(err, errFlaky) }

func TestRetry_TriesAgainOnTransientErrorsUpToTheBound(t *testing.T) {
	policy := RetryPolicy{Attempts: 3, Backoff: time.Millisecond}

	t.Run("succeeds once the error goes away", func(t *testing.T) {
		calls := 0
		err := retry(context.Background(), policy, isFlaky, func() error {
			calls++
			if calls < 3 {
				return errFlaky
			}
			return nil
		})
		require.NoError(t, err)
		assert.Equal(t, 3, calls)
	})
	t.Run("gives up after the bound and returns the last error", func(t *testing.T) {
		calls := 0
		err := retry(context.Background(), policy, isFlaky, func() error { calls++; return errFlaky })
		require.ErrorIs(t, err, errFlaky)
		assert.Equal(t, 3, calls)
	})
	t.Run("never retries a deterministic error", func(t *testing.T) {
		calls := 0
		err := retry(context.Background(), policy, isFlaky, func() error { calls++; return errors.New("bad row") })
		require.Error(t, err)
		assert.Equal(t, 1, calls)
	})
	t.Run("the zero policy tries once", func(t *testing.T) {
		calls := 0
		_ = retry(context.Background(), RetryPolicy{}, isFlaky, func() error { calls++; return errFlaky })
		assert.Equal(t, 1, calls)
	})
	t.Run("stops waiting when the context is cancelled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		calls := 0
		err := retry(ctx, RetryPolicy{Attempts: 5, Backoff: time.Hour}, isFlaky, func() error { calls++; return errFlaky })
		require.ErrorIs(t, err, context.Canceled)
		assert.Equal(t, 1, calls)
	})
}

func TestIsTransientDB(t *testing.T) {
	cases := map[string]struct {
		err  error
		want bool
	}{
		"connection failure":    {&pgconn.PgError{Code: "08006"}, true},
		"serialization failure": {&pgconn.PgError{Code: "40001"}, true},
		"deadlock":              {&pgconn.PgError{Code: "40P01"}, true},
		"too many connections":  {&pgconn.PgError{Code: "53300"}, true},
		"server shutting down":  {&pgconn.PgError{Code: "57P01"}, true},
		"unexpected EOF":        {fmt.Errorf("wrapped: %w", io.ErrUnexpectedEOF), true},
		"unique violation":      {&pgconn.PgError{Code: "23505"}, false},
		"syntax error":          {&pgconn.PgError{Code: "42601"}, false},
		"plain error":           {errors.New("boom"), false},
		"nil":                   {nil, false},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) { assert.Equal(t, c.want, isTransientDB(c.err)) })
	}
}

func TestIsTransientClone(t *testing.T) {
	cases := map[string]bool{
		"fatal: unable to access 'https://x/': Could not resolve host: x":             true,
		"fatal: unable to access 'https://x/': Connection timed out after 5000 ms":    true,
		"error: RPC failed; curl 56 GnuTLS recv error\nfatal: early EOF":              true,
		"fatal: unable to access 'https://x/': The requested URL returned error: 503": true,
		"fatal: repository 'https://x/' not found":                                    false,
		"fatal: Remote branch nope not found in upstream origin":                      false,
		"fatal: '/no/such/path' does not appear to be a git repository":               false,
		"fatal: unable to access 'https://x/': The requested URL returned error: 404": false,
		"fatal: Authentication failed for 'https://x/'":                               false,
	}
	for out, want := range cases {
		t.Run(out, func(t *testing.T) {
			assert.Equal(t, want, isTransientClone(fmt.Errorf("git clone: %w: %s", errors.New("exit status 128"), out)))
		})
	}
}
