package amqpjobs

import (
	"crypto/tls"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	amqp "github.com/rabbitmq/amqp091-go"
	"github.com/roadrunner-server/errors"
	"github.com/stretchr/testify/require"
)

func TestConfigInitDefault(t *testing.T) {
	c := &config{
		QueueConfig: &queueConfig{RoutingKey: "test-rk"},
	}
	require.NoError(t, c.InitDefault())

	require.Equal(t, 10, c.Prefetch)
	require.Equal(t, int64(10), c.Priority)
	require.Equal(t, 60, c.RedialTimeout)

	require.Equal(t, "direct", c.ExchangeConfig.Type)
	require.Equal(t, "amqp.default", c.ExchangeConfig.Name)
	require.True(t, strings.HasPrefix(c.QueueConfig.ConsumerID, "roadrunner-"),
		"expected a consumer ID with the roadrunner- prefix, got %q", c.QueueConfig.ConsumerID)
}

func TestConfigInitDefaultFanout(t *testing.T) {
	c := &config{
		ExchangeConfig: &exchangeConfig{Type: "fanout"},
	}
	require.NoError(t, c.InitDefault())
	require.Equal(t, "fanout", c.ExchangeConfig.Type)
	require.NotNil(t, c.QueueConfig)
}

func TestConfigInitDefaultErrors(t *testing.T) {
	t.Run("missing routing key for non-fanout exchange", func(t *testing.T) {
		err := (&config{ExchangeConfig: &exchangeConfig{Type: "direct"}}).InitDefault()
		require.ErrorContains(t, err, "empty routing key")
	})

	t.Run("missing exchange and queue", func(t *testing.T) {
		err := (&config{}).InitDefault()
		require.ErrorContains(t, err, "exchange or queue configuration is required")
	})

	t.Run("invalid exchange type", func(t *testing.T) {
		err := (&config{
			ExchangeConfig: &exchangeConfig{Type: "invalid"},
			QueueConfig:    &queueConfig{RoutingKey: "test-rk"},
		}).InitDefault()
		require.ErrorContains(t, err, `invalid exchange type "invalid"`)
	})
}

func TestConfigValidateTLS(t *testing.T) {
	// validateTLS checks file paths without parsing file contents.
	certDir := t.TempDir()
	realKey := filepath.Join(certDir, "client-key.pem")
	realCert := filepath.Join(certDir, "client.pem")
	realCA := filepath.Join(certDir, "rootCA.pem")
	for _, f := range []string{realKey, realCert, realCA} {
		require.NoError(t, os.WriteFile(f, []byte("pem"), 0o600))
	}
	op := errors.Op("test_validate_tls")

	t.Run("missing key file", func(t *testing.T) {
		err := (&config{TLS: &TLS{Key: "/does/not/exist/key.pem", Cert: realCert}}).validateTLS(op)
		require.Error(t, err)
		require.Contains(t, err.Error(), "key file")
		require.Contains(t, err.Error(), "does not exist")
	})

	t.Run("missing cert file", func(t *testing.T) {
		err := (&config{TLS: &TLS{Key: realKey, Cert: "/does/not/exist/cert.pem"}}).validateTLS(op)
		require.Error(t, err)
		require.Contains(t, err.Error(), "cert file")
		require.Contains(t, err.Error(), "does not exist")
	})

	t.Run("missing root ca file", func(t *testing.T) {
		err := (&config{TLS: &TLS{Key: realKey, Cert: realCert, RootCA: "/does/not/exist/ca.pem"}}).validateTLS(op)
		require.Error(t, err)
		require.Contains(t, err.Error(), "root ca")
		require.Contains(t, err.Error(), "does not exist")
	})

	t.Run("valid files map the auth type", func(t *testing.T) {
		c := &config{TLS: &TLS{
			Key:      realKey,
			Cert:     realCert,
			RootCA:   realCA,
			AuthType: RequireAndVerifyClientCert,
		}}
		require.NoError(t, c.validateTLS(op))
		require.Equal(t, tls.RequireAndVerifyClientCert, c.TLS.auth)
	})
}

func TestConfigInitDefaultConsumerArgs(t *testing.T) {
	cases := []struct {
		name string
		args map[string]any
		want map[string]any
	}{
		{
			name: "nil consumer args",
			args: nil,
			want: nil,
		},
		{
			name: "string and bool values",
			args: map[string]any{
				"x-stream-offset":           "first",
				"x-stream-interval":         "10m",
				"x-cancel-on-ha-failover":   true,
				"x-stream-match-unfiltered": true,
			},
			want: map[string]any{
				"x-stream-offset":           "first",
				"x-stream-interval":         "10m",
				"x-cancel-on-ha-failover":   true,
				"x-stream-match-unfiltered": true,
			},
		},
		{
			name: "32-bit boundary int values stay int",
			args: map[string]any{
				"zero": 0,
				"min":  math.MinInt32,
				"max":  math.MaxInt32,
			},
			want: map[string]any{
				"zero": 0,
				"min":  math.MinInt32,
				"max":  math.MaxInt32,
			},
		},
		{
			name: "out-of-int32-range int values promote to int64",
			args: map[string]any{
				"above_max_int32": int(math.MaxInt32) + 1,
				"below_min_int32": int(math.MinInt32) - 1,
				"stream_offset":   5_000_000_000,
			},
			want: map[string]any{
				"above_max_int32": int64(math.MaxInt32) + 1,
				"below_min_int32": int64(math.MinInt32) - 1,
				"stream_offset":   int64(5_000_000_000),
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := &config{
				QueueConfig: &queueConfig{
					RoutingKey:   "test-rk",
					ConsumerArgs: tc.args,
				},
			}
			require.NoError(t, c.InitDefault())
			require.Equal(t, tc.want, c.QueueConfig.ConsumerArgs)
			if tc.want != nil {
				for k, wantVal := range tc.want {
					require.IsType(t, wantVal, c.QueueConfig.ConsumerArgs[k])
				}
				require.NoError(t, amqp.Table(c.QueueConfig.ConsumerArgs).Validate())
			}
		})
	}
}
