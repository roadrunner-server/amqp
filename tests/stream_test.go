package tests

import (
	"encoding/json/v2"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"tests/helpers"

	amqp "github.com/rabbitmq/amqp091-go"
	apiJobs "github.com/roadrunner-server/api-plugins/v6/jobs"
	"github.com/stretchr/testify/require"
)

const (
	streamQueue    = "test-stream-queue"
	streamExchange = "test-stream-exchange"
	mgmtAPI        = "http://127.0.0.1:15672/api"
)

// withChannel runs fn on a short-lived broker channel.
func withChannel(t *testing.T, fn func(ch *amqp.Channel)) {
	t.Helper()

	conn, err := amqp.Dial("amqp://guest:guest@127.0.0.1:5672/")
	require.NoError(t, err)
	defer func() { _ = conn.Close() }()

	ch, err := conn.Channel()
	require.NoError(t, err)
	defer func() { _ = ch.Close() }()

	fn(ch)
}

// resetStream recreates the stream queue so offset "first" sees only this test's messages.
func resetStream(t *testing.T) {
	t.Helper()

	withChannel(t, func(ch *amqp.Channel) {
		_, err := ch.QueueDelete(streamQueue, false, false, false)
		require.NoError(t, err)
		_, err = ch.QueueDeclare(streamQueue, true, false, false, false, amqp.Table{"x-queue-type": "stream"})
		require.NoError(t, err)
	})

	t.Cleanup(func() {
		withChannel(t, func(ch *amqp.Channel) {
			_, _ = ch.QueueDelete(streamQueue, false, false, false)
			_ = ch.ExchangeDelete(streamExchange, false, false)
		})
	})
}

func publishToStream(t *testing.T, n int) {
	t.Helper()

	withChannel(t, func(ch *amqp.Channel) {
		require.NoError(t, ch.Confirm(false))

		for i := range n {
			dc, err := ch.PublishWithDeferredConfirmWithContext(
				t.Context(),
				"",
				streamQueue,
				false,
				false,
				amqp.Publishing{
					Headers:   amqp.Table{apiJobs.RRID: fmt.Sprintf("stream-%d", i)},
					Timestamp: time.Now(),
					Body:      []byte("stream"),
				},
			)
			require.NoError(t, err)

			ok, err := dc.WaitContext(t.Context())
			require.NoError(t, err)
			require.True(t, ok)
		}
	})
}

// closeAllConnections force-closes every broker connection through the management API.
func closeAllConnections(t *testing.T) {
	t.Helper()

	client := &http.Client{Timeout: 5 * time.Second}
	var conns []struct {
		Name string `json:"name"`
	}
	require.Eventually(t, func() bool {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, mgmtAPI+"/connections", nil)
		if err != nil {
			return false
		}
		req.SetBasicAuth("guest", "guest")

		resp, err := client.Do(req)
		if err != nil {
			return false
		}
		defer func() { _ = resp.Body.Close() }()

		if resp.StatusCode != http.StatusOK {
			return false
		}

		conns = nil
		return json.UnmarshalRead(resp.Body, &conns) == nil && len(conns) > 0
	}, 30*time.Second, 500*time.Millisecond)

	for _, c := range conns {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodDelete, mgmtAPI+"/connections/"+url.PathEscape(c.Name), nil)
		require.NoError(t, err)
		req.SetBasicAuth("guest", "guest")

		resp, err := client.Do(req)
		require.NoError(t, err)
		_ = resp.Body.Close()
		require.Contains(t, []int{http.StatusNoContent, http.StatusNotFound}, resp.StatusCode)
	}
}

func writeIntStreamConfig(t *testing.T, offset int) string {
	t.Helper()

	raw, err := os.ReadFile("configs/.rr-amqp-stream.yaml")
	require.NoError(t, err)

	const placeholder = "x-stream-offset: ${RR_TEST_STREAM_OFFSET}"
	content := string(raw)
	require.Contains(t, content, placeholder)

	updated := strings.Replace(content, placeholder, fmt.Sprintf("x-stream-offset: %d", offset), 1)
	f, err := os.CreateTemp(t.TempDir(), "rr-amqp-stream-*.yaml")
	require.NoError(t, err)

	_, err = f.WriteString(updated)
	require.NoError(t, err)
	require.NoError(t, f.Close())

	return f.Name()
}

// TestStreamConsumerArgs checks that consumer_args reach basic.consume. See https://www.rabbitmq.com/docs/streams#consuming.
func TestStreamConsumerArgs(t *testing.T) {
	cases := []struct {
		name       string
		envOffset  string
		useInt     bool
		intOffset  int
		wantCount  int
		wantSkipID string
	}{
		{
			name:      "first string offset",
			envOffset: "first",
			wantCount: 3,
		},
		{
			name:      "interval string offset",
			envOffset: "10m",
			wantCount: 3,
		},
		{
			name:       "integer offset skips first message",
			useInt:     true,
			intOffset:  1,
			wantCount:  2,
			wantSkipID: "stream-0",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfgPath := "configs/.rr-amqp-stream.yaml"
			if tc.useInt {
				cfgPath = writeIntStreamConfig(t, tc.intOffset)
			} else {
				t.Setenv("RR_TEST_STREAM_OFFSET", tc.envOffset)
			}

			resetStream(t)
			publishToStream(t, 3)

			rr, _ := boot(t, cfgPath, initAddr)

			rr.WaitLog(t, "job was processed successfully", tc.wantCount)

			helpers.DestroyPipelines(initAddr, "test-stream")(t)
			rr.RequireLogCount(t, "job was processed successfully", tc.wantCount)

			if tc.wantSkipID != "" {
				require.Zero(t, rr.Logs.FilterMessage("job was processed successfully").FilterAttr("ID", tc.wantSkipID).Len())
			}
		})
	}
}

// TestStreamConsumerArgsResume checks that the consumer re-subscribes with consumer_args on Resume. See https://www.rabbitmq.com/docs/streams#consuming.
func TestStreamConsumerArgsResume(t *testing.T) {
	t.Setenv("RR_TEST_STREAM_OFFSET", "10m")
	resetStream(t)
	publishToStream(t, 3)

	rr, _ := boot(t, "configs/.rr-amqp-stream.yaml", initAddr)
	rr.WaitLog(t, "job was processed successfully", 3)

	helpers.PausePipelines(initAddr, "test-stream")(t)
	rr.WaitLog(t, "pipeline was paused", 1)

	helpers.ResumePipes(initAddr, "test-stream")(t)
	rr.WaitLog(t, "pipeline was resumed", 1)
	rr.WaitLog(t, "job was processed successfully", 6)

	helpers.DestroyPipelines(initAddr, "test-stream")(t)
	rr.RequireLogCount(t, "job was processed successfully", 6)
}

// TestStreamConsumerArgsRedial checks that the consumer re-subscribes with consumer_args after a redial. See https://www.rabbitmq.com/docs/streams#consuming.
func TestStreamConsumerArgsRedial(t *testing.T) {
	t.Setenv("RR_TEST_STREAM_OFFSET", "10m")
	resetStream(t)
	publishToStream(t, 3)

	rr, _ := boot(t, "configs/.rr-amqp-stream.yaml", initAddr)
	rr.WaitLog(t, "job was processed successfully", 3)

	closeAllConnections(t)

	rr.WaitLog(t, "connection was successfully restored", 1)
	rr.WaitLog(t, "job was processed successfully", 6)

	helpers.DestroyPipelines(initAddr, "test-stream")(t)
	rr.RequireLogCount(t, "job was processed successfully", 6)
}
