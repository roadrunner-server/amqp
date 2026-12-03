package tests

import (
	"encoding/json"
	"net/http"
	"net/url"
	"testing"
	"time"

	"tests/helpers"

	amqp "github.com/rabbitmq/amqp091-go"
	"github.com/stretchr/testify/require"
)

const (
	streamQueue = "test-stream-queue"
	mgmtAPI     = "http://127.0.0.1:15672/api"
)

// withChannel runs fn on a short-lived broker channel.
func withChannel(t *testing.T, fn func(ch *amqp.Channel)) {
	t.Helper()

	conn, err := amqp.Dial("amqp://guest:guest@127.0.0.1:5672/")
	require.NoError(t, err)
	defer func() { _ = conn.Close() }()

	ch, err := conn.Channel()
	require.NoError(t, err)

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
		withChannel(t, func(ch *amqp.Channel) { _, _ = ch.QueueDelete(streamQueue, false, false, false) })
	})
}

func publishToStream(t *testing.T, n int) {
	t.Helper()

	for range n {
		publishRaw(t, "", streamQueue, amqp.Publishing{Timestamp: time.Now(), Body: []byte("stream")})
	}
}

// closeAllConnections force-closes every broker connection through the management API.
func closeAllConnections(t *testing.T) {
	t.Helper()

	var conns []struct {
		Name string `json:"name"`
	}
	require.Eventually(t, func() bool {
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, mgmtAPI+"/connections", nil)
		req.SetBasicAuth("guest", "guest")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return false
		}
		defer func() { _ = resp.Body.Close() }()

		return json.NewDecoder(resp.Body).Decode(&conns) == nil && len(conns) > 0
	}, 30*time.Second, 500*time.Millisecond)

	for _, c := range conns {
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodDelete, mgmtAPI+"/connections/"+url.PathEscape(c.Name), nil)
		req.SetBasicAuth("guest", "guest")
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		_ = resp.Body.Close()
	}
}

// TestStreamConsumerArgs checks that consumer_args reach basic.consume. Messages published before the
// consumer starts are delivered only with a non-default x-stream-offset; the default ("next") skips them.
func TestStreamConsumerArgs(t *testing.T) {
	for _, offset := range []string{"first", "10m"} {
		t.Run(offset, func(t *testing.T) {
			t.Setenv("RR_TEST_STREAM_OFFSET", offset)
			resetStream(t)
			publishToStream(t, 3)

			rr, _ := boot(t, "configs/.rr-amqp-stream.yaml", initAddr)

			rr.WaitLog(t, "job was processed successfully", 3)

			helpers.DestroyPipelines(initAddr, "test-stream")(t)
		})
	}
}

// TestStreamConsumerArgsRedial checks that the consumer re-subscribes with consumer_args after a redial,
// so a time-based offset replays the stream instead of skipping to "next".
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
}
