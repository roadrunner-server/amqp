package amqpjobs

import (
	"sync"
	"testing"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
	"github.com/stretchr/testify/require"
)

func TestListenerCountTracksActiveGoroutines(t *testing.T) {
	d := testDriver(t)

	deliv1 := make(chan amqp.Delivery)
	deliv2 := make(chan amqp.Delivery)
	close1 := sync.OnceFunc(func() { close(deliv1) })
	close2 := sync.OnceFunc(func() { close(deliv2) })
	t.Cleanup(func() {
		close1()
		close2()
		require.Eventually(t, func() bool {
			return d.listeners.Load() == 0
		}, time.Second, time.Millisecond)
	})

	d.listener(deliv1)
	require.Equal(t, int32(1), d.listeners.Load())

	d.listener(deliv2)
	require.Equal(t, int32(2), d.listeners.Load())

	close1()
	require.Eventually(t, func() bool {
		return d.listeners.Load() == 1
	}, time.Second, time.Millisecond, "closing one listener must leave the second listener counted")

	require.Never(t, func() bool {
		return d.listeners.Load() == 0
	}, 20*time.Millisecond, time.Millisecond)

	close2()
	require.Eventually(t, func() bool {
		return d.listeners.Load() == 0
	}, time.Second, time.Millisecond)
}

func TestShouldRestoreConsumer(t *testing.T) {
	cases := []struct {
		name         string
		consuming    bool
		stopped      uint64
		exitListener bool
		want         bool
	}{
		{
			name:         "active consumer after listener exited",
			consuming:    true,
			exitListener: true,
			want:         true,
		},
		{
			name:      "active consumer with running listener",
			consuming: true,
			want:      true,
		},
		{
			name:      "paused consumer",
			consuming: false,
			want:      false,
		},
		{
			name:      "never started publish-only driver",
			consuming: false,
			want:      false,
		},
		{
			name:      "stopped driver must not restore consumer",
			consuming: true,
			stopped:   1,
			want:      false,
		},
		{
			name:      "stopped paused driver must not restore consumer",
			consuming: false,
			stopped:   1,
			want:      false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := testDriver(t)
			d.consuming.Store(tc.consuming)
			d.stopped.Store(tc.stopped)

			if tc.exitListener {
				deliv := make(chan amqp.Delivery)
				d.listener(deliv)
				close(deliv)
				require.Eventually(t, func() bool {
					return d.listeners.Load() == 0
				}, time.Second, time.Millisecond)
			}

			require.Equal(t, tc.want, d.shouldRestoreConsumer())
		})
	}
}
