package amqpjobs

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"testing"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
	"github.com/roadrunner-server/api-plugins/v6/jobs"
	"github.com/stretchr/testify/require"
	jprop "go.opentelemetry.io/contrib/propagators/jaeger"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/noop"
)

type fakeQueue struct {
	items chan jobs.Job
}

func (q *fakeQueue) Insert(item jobs.Job) { q.items <- item }
func (*fakeQueue) Remove(string) []jobs.Job {
	return nil
}
func (q *fakeQueue) ExtractMin() jobs.Job { return <-q.items }
func (q *fakeQueue) Len() uint64          { return uint64(len(q.items)) }

type fakeMessage struct {
	id       string
	name     string
	pipeline string
	payload  []byte
	headers  map[string][]string
	priority int64
}

func (m *fakeMessage) ID() string                   { return m.id }
func (m *fakeMessage) GroupID() string              { return m.pipeline }
func (m *fakeMessage) Priority() int64              { return m.priority }
func (m *fakeMessage) Name() string                 { return m.name }
func (m *fakeMessage) Payload() []byte              { return m.payload }
func (*fakeMessage) Delay() int64                   { return 0 }
func (*fakeMessage) AutoAck() bool                  { return false }
func (m *fakeMessage) UpdatePriority(p int64)       { m.priority = p }
func (m *fakeMessage) Headers() map[string][]string { return m.headers }
func (*fakeMessage) Offset() int64                  { return 0 }
func (*fakeMessage) Partition() int32               { return 0 }
func (*fakeMessage) Topic() string                  { return "" }
func (*fakeMessage) Metadata() string               { return "" }

func newTraceTestDriver(t *testing.T, tp trace.TracerProvider) (*Driver, *fakeQueue) {
	t.Helper()

	q := &fakeQueue{items: make(chan jobs.Job, 4)}
	drv := &Driver{
		log:         slog.New(slog.NewTextHandler(io.Discard, nil)),
		pq:          q,
		tracer:      tp,
		prop:        propagation.NewCompositeTextMapPropagator(propagation.TraceContext{}, propagation.Baggage{}, jprop.Jaeger{}),
		publishChan: make(chan *amqp.Channel, 1),
	}

	cfg := &config{QueueConfig: &queueConfig{Name: "mail-queue", RoutingKey: "rk"}}
	require.NoError(t, cfg.InitDefault())
	drv.config.Store(cfg)

	var pipe jobs.Pipeline = &testPipeline{name: "mail"}
	drv.pipeline.Store(&pipe)

	return drv, q
}

func consumeSingleDelivery(t *testing.T, drv *Driver, q *fakeQueue, msg amqp.Delivery) jobs.Job {
	t.Helper()

	deliv := make(chan amqp.Delivery, 1)
	drv.listener(deliv)
	deliv <- msg
	close(deliv)

	var item jobs.Job
	select {
	case item = <-q.items:
	case <-time.After(5 * time.Second):
		require.FailNow(t, "timed out waiting for listener item")
	}

	require.Eventually(t, func() bool {
		return drv.listeners.Load() == 0
	}, time.Second, time.Millisecond)

	return item
}

func TestTracePropagationListenerActiveOTEL(t *testing.T) {
	const (
		traceID             = "120f8a404939b97f421a85987290fcd2"
		staleProducerSpanID = "54c68ba15d8bc32d"
		externalSpanID      = "ad7acdb5412c20d6"
	)

	packedRollingHeaders, err := pack("job-packed", &Item{
		Job:     "mail.login",
		Payload: []byte(`{"ok":true}`),
		headers: map[string][]string{
			"traceparent": {"00-" + traceID + "-" + staleProducerSpanID + "-01"},
			"Traceparent": {"00-" + traceID + "-" + externalSpanID + "-01"},
			"tracestate":  {"vendor=value"},
			"baggage":     {"user=alice"},
			"x-custom":    {"keep"},
		},
		Options: &Options{Pipeline: "mail", Priority: 1},
	})
	require.NoError(t, err)

	tests := []struct {
		name             string
		delivHeaders     amqp.Table
		packedDelivery   bool
		wantParentSpanID string
		extraWant        map[string][]string
	}{
		{
			name: "lowercase traceparent, tracestate, and baggage in delivery table",
			delivHeaders: amqp.Table{
				"traceparent": "00-" + traceID + "-" + externalSpanID + "-01",
				"tracestate":  "vendor=value",
				"baggage":     "user=alice",
				"x-custom":    "keep",
			},
			wantParentSpanID: externalSpanID,
			extraWant: map[string][]string{
				"tracestate": {"vendor=value"},
				"baggage":    {"user=alice"},
				"x-custom":   {"keep"},
			},
		},
		{
			name: "canonical Traceparent in delivery table",
			delivHeaders: amqp.Table{
				"Traceparent": "00-" + traceID + "-" + externalSpanID + "-01",
			},
			wantParentSpanID: externalSpanID,
		},
		{
			name: "rolling upgrade with stale lowercase and newer canonical Traceparent",
			delivHeaders: amqp.Table{
				"traceparent": "00-" + traceID + "-" + staleProducerSpanID + "-01",
				"Traceparent": "00-" + traceID + "-" + externalSpanID + "-01",
			},
			wantParentSpanID: externalSpanID,
		},
		{
			name:         "nil delivery headers start root span",
			delivHeaders: nil,
		},
		{
			name:         "packed rr_headers with null JSON allocates headers map",
			delivHeaders: amqp.Table{jobs.RRHeaders: []byte("null")},
		},
		{
			name:             "packed rr_headers rolling upgrade normalizes to lowercase",
			delivHeaders:     packedRollingHeaders,
			packedDelivery:   true,
			wantParentSpanID: externalSpanID,
			extraWant: map[string][]string{
				"tracestate": {"vendor=value"},
				"baggage":    {"user=alice"},
				"x-custom":   {"keep"},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			exp := tracetest.NewInMemoryExporter()
			tp := sdktrace.NewTracerProvider(sdktrace.WithSyncer(exp))
			t.Cleanup(func() { _ = tp.Shutdown(context.Background()) })

			drv, q := newTraceTestDriver(t, tp)
			item := consumeSingleDelivery(t, drv, q, amqp.Delivery{
				Headers: tc.delivHeaders,
				Body:    []byte(`{"ok":true}`),
			})

			spans := exp.GetSpans()
			require.Len(t, spans, 1)
			sp := spans[0]
			require.Equal(t, "amqp_listener", sp.Name)

			if tc.wantParentSpanID != "" {
				require.Equal(t, traceID, sp.SpanContext.TraceID().String())
				require.Equal(t, tc.wantParentSpanID, sp.Parent.SpanID().String())
			} else {
				require.False(t, sp.Parent.IsValid())
			}

			wantTraceparent := []string{fmt.Sprintf("00-%s-%s-01", sp.SpanContext.TraceID().String(), sp.SpanContext.SpanID().String())}
			wantUber := []string{fmt.Sprintf("%s:%s:0:1", sp.SpanContext.TraceID().String(), sp.SpanContext.SpanID().String())}

			gotHeaders := item.Headers()
			require.NotContains(t, gotHeaders, "Traceparent")
			require.NotContains(t, gotHeaders, "Tracestate")
			require.NotContains(t, gotHeaders, "Baggage")
			require.NotContains(t, gotHeaders, "Uber-Trace-Id")

			if tc.packedDelivery {
				require.Equal(t, wantTraceparent, gotHeaders["traceparent"])
				require.Equal(t, wantUber, gotHeaders["uber-trace-id"])
				for k, v := range tc.extraWant {
					require.Equal(t, v, gotHeaders[k])
				}
			} else {
				expected := map[string][]string{
					"traceparent":   wantTraceparent,
					"uber-trace-id": wantUber,
				}
				maps.Copy(expected, tc.extraWant)
				require.Equal(t, expected, gotHeaders)
			}

			ctxJSON, err := item.Context()
			require.NoError(t, err)

			var parsed struct {
				Headers map[string][]string `json:"headers"`
			}
			require.NoError(t, json.Unmarshal(ctxJSON, &parsed))
			require.Equal(t, gotHeaders, parsed.Headers)
		})
	}
}

func TestTracePropagationPushStartsDriverSpan(t *testing.T) {
	const (
		incomingTraceID = "120f8a404939b97f421a85987290fcd2"
		producerSpanID  = "54c68ba15d8bc32d"
	)

	exp := tracetest.NewInMemoryExporter()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSyncer(exp))
	t.Cleanup(func() { _ = tp.Shutdown(context.Background()) })

	drv, _ := newTraceTestDriver(t, tp)

	parentCtx := drv.prop.Extract(t.Context(), headerCarrier(map[string][]string{
		"traceparent": {"00-" + incomingTraceID + "-" + producerSpanID + "-01"},
	}))
	ctx, cancel := context.WithCancel(parentCtx)
	cancel()

	err := drv.Push(ctx, &fakeMessage{
		id:       "job-1",
		name:     "mail.login",
		pipeline: "mail",
		payload:  []byte(`{"ok":true}`),
	})
	require.ErrorContains(t, err, context.Canceled.Error())

	spans := exp.GetSpans()
	require.Len(t, spans, 1)
	require.Equal(t, "amqp_push", spans[0].Name)
	require.Equal(t, incomingTraceID, spans[0].SpanContext.TraceID().String())
	require.Equal(t, producerSpanID, spans[0].Parent.SpanID().String())
}

func TestTracePropagationNonRecordingOTEL(t *testing.T) {
	const (
		incomingTraceID = "120f8a404939b97f421a85987290fcd2"
		producerSpanID  = "54c68ba15d8bc32d"
	)

	neverExp := tracetest.NewInMemoryExporter()
	neverTP := sdktrace.NewTracerProvider(
		sdktrace.WithSampler(sdktrace.NeverSample()),
		sdktrace.WithSyncer(neverExp),
	)
	t.Cleanup(func() { _ = neverTP.Shutdown(context.Background()) })

	tests := []struct {
		name         string
		tracer       trace.TracerProvider
		exp          *tracetest.InMemoryExporter
		delivHeaders amqp.Table
		wantHeaders  map[string][]string
	}{
		{
			name:   "noop tracer preserves lowercase traceparent without adding canonical or jaeger headers",
			tracer: noop.NewTracerProvider(),
			delivHeaders: amqp.Table{
				"traceparent": "00-" + incomingTraceID + "-" + producerSpanID + "-01",
				"x-custom":    "keep",
			},
			wantHeaders: map[string][]string{
				"traceparent": {"00-" + incomingTraceID + "-" + producerSpanID + "-01"},
				"x-custom":    {"keep"},
			},
		},
		{
			name:         "noop tracer does not allocate nil headers from null rr_headers",
			tracer:       noop.NewTracerProvider(),
			delivHeaders: amqp.Table{jobs.RRHeaders: []byte("null")},
			wantHeaders:  nil,
		},
		{
			name:   "never-sampled SDK tracer preserves lowercase traceparent without injecting unrecorded span",
			tracer: neverTP,
			exp:    neverExp,
			delivHeaders: amqp.Table{
				"traceparent": "00-" + incomingTraceID + "-" + producerSpanID + "-01",
				"x-custom":    "keep",
			},
			wantHeaders: map[string][]string{
				"traceparent": {"00-" + incomingTraceID + "-" + producerSpanID + "-01"},
				"x-custom":    {"keep"},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			drv, q := newTraceTestDriver(t, tc.tracer)
			item := consumeSingleDelivery(t, drv, q, amqp.Delivery{
				Headers: tc.delivHeaders,
				Body:    []byte(`{"ok":true}`),
			})

			require.Equal(t, tc.wantHeaders, item.Headers())

			pushCtx, cancel := context.WithCancel(t.Context())
			cancel()
			err := drv.Push(pushCtx, &fakeMessage{
				id:       "job-1",
				name:     "mail.login",
				pipeline: "mail",
				payload:  []byte(`{"ok":true}`),
			})
			require.ErrorContains(t, err, context.Canceled.Error())

			if tc.exp != nil {
				require.Empty(t, tc.exp.GetSpans())
			}
		})
	}
}
