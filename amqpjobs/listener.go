package amqpjobs

import (
	"context"

	amqp "github.com/rabbitmq/amqp091-go"
)

func (d *Driver) listener(deliv <-chan amqp.Delivery) {
	d.listeners.Add(1)
	go func() {
		defer func() {
			d.listeners.Add(-1)
			d.log.Debug("number of listeners", "listeners", d.listeners.Load())
		}()

		for msg := range deliv {
			del := d.fromDelivery(msg)

			ctx := d.prop.Extract(context.Background(), headerCarrier(del.headers))
			ctx, span := d.tracer.Tracer(tracerName).Start(ctx, "amqp_listener")

			if del.Options.AutoAck {
				// AutoAck jobs enter the queue even if acknowledgment fails.
				_ = msg.Ack(false)
			}

			if span.IsRecording() {
				if del.headers == nil {
					del.headers = make(map[string][]string, 2)
				}
				d.prop.Inject(ctx, headerCarrier(del.headers))
			}

			d.pq.Insert(del)
			span.End()
		}

		d.log.Debug("delivery channel was closed, leaving the AMQP listener")
	}()
}
