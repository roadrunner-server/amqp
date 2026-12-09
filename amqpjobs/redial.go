package amqpjobs

import (
	"fmt"
	"time"

	"github.com/cenkalti/backoff/v4"
	amqp "github.com/rabbitmq/amqp091-go"
	"github.com/roadrunner-server/errors"
	"github.com/roadrunner-server/events"
)

const (
	restartStr       string = "restart"
	ConnCloseType    string = "connection"
	ConsumeCloseType string = "consume"
	PublishCloseType string = "publish"
	StatCloseType    string = "stat"
)

type redialMsg struct {
	t   string
	err *amqp.Error
}

// redialer forwards close notifications and handles shutdown in a goroutine.
func (d *Driver) redialer() { //nolint:gocognit,gocyclo
	go func() {
		for {
			select {
			case err, closed := <-d.notifyCloseConnCh:
				if closed && err == nil {
					d.log.Debug("[notify close connection channel]: channel is closed")
					return
				}

				if d.stopped.Load() == 1 {
					d.log.Debug("[notify close connection channel]: channel is not closed, but driver is stopped")
					return
				}

				select {
				case d.redialCh <- &redialMsg{
					t:   ConnCloseType,
					err: err,
				}:
					d.log.Debug("[notify close connection channel]: redial message was sent")
					return
				default:
					d.log.Debug("[notify close connection channel]: redial channel is full (or redial in progress)")
					return
				}

			case err, closed := <-d.notifyCloseConsumeCh:
				if closed && err == nil {
					d.log.Debug("[notify close consume channel]: channel is closed")
					return
				}

				if d.stopped.Load() == 1 {
					d.log.Debug("[notify close consume channel]: channel is not closed, but driver is stopped")
					return
				}

				select {
				case d.redialCh <- &redialMsg{
					t:   ConsumeCloseType,
					err: err,
				}:
					d.log.Debug("[notify close consume channel]: redial message was sent")
					return
				default:
					d.log.Debug("[notify close consume channel]: channel is not closed, but driver is stopped")
					return
				}

			case err, closed := <-d.notifyClosePubCh:
				if closed && err == nil {
					d.log.Debug("[notify close publish channel]: channel is closed")
					return
				}

				if d.stopped.Load() == 1 {
					d.log.Debug("[notify close publish channel]: channel is not closed, but driver is stopped")
					return
				}

				select {
				case d.redialCh <- &redialMsg{
					t:   PublishCloseType,
					err: err,
				}:
					d.log.Debug("[notify close publish channel]: redial message was sent")
					return
				default:
					d.log.Debug("[notify close publish channel]: redial channel is full (or redial in progress)")
					return
				}

			case err, closed := <-d.notifyCloseStatCh:
				if closed && err == nil {
					d.log.Debug("[notify close statistic channel]: channel is closed")
					return
				}

				if d.stopped.Load() == 1 {
					d.log.Debug("[notify close statistic channel]: channel is not closed, but driver is stopped")
					return
				}

				select {
				case d.redialCh <- &redialMsg{
					t:   StatCloseType,
					err: err,
				}:
					d.log.Debug("[notify close statistic channel]: redial message was sent")
					return
				default:
					d.log.Debug("[notify close statistic channel]: redialer stopped")
					return
				}

			case <-d.stopCh:
				d.log.Debug("starting stop routine")

				pch := <-d.publishChan
				stCh := <-d.stateChan

				// Cancel the consumer to stop new deliveries.
				if d.consumeChan != nil {
					if cancelErr := d.consumeChan.Cancel(d.config.Load().QueueConfig.ConsumerID, false); cancelErr != nil {
						d.log.Error("consumer cancel", "error", cancelErr, "consumerID", d.config.Load().QueueConfig.ConsumerID)
					}
				}

				for d.listeners.Load() != 0 {
					time.Sleep(time.Millisecond)
				}

				_ = d.pq.Remove((*d.pipeline.Load()).Name())

				if d.config.Load().QueueConfig.DeleteOnStop {
					var n int
					var err error
					n, err = pch.QueueDelete(d.config.Load().QueueConfig.Name, false, false, false)
					if err != nil {
						d.log.Error("queue delete", "error", err)
					}
					d.log.Debug("number of purged messages", "count", n)
				}

				if err := pch.Close(); err != nil {
					d.log.Error("publish channel close", "error", err)
				}
				if err := stCh.Close(); err != nil {
					d.log.Error("state channel close", "error", err)
				}

				if d.consumeChan != nil && !d.consumeChan.IsClosed() {
					if err := d.consumeChan.Close(); err != nil {
						d.log.Error("consume channel close", "error", err)
					}
				}

				if d.conn != nil && !d.conn.IsClosed() {
					if err := d.conn.Close(); err != nil {
						d.log.Error("amqp connection closed", "error", err)
					}
				}

				return
			}
		}
	}()
}

func (d *Driver) reset() {
	d.log.Debug("resetting connection on redial")
	pch := <-d.publishChan
	stCh := <-d.stateChan

	err := pch.Close()
	if err != nil {
		d.log.Error("publish channel close", "error", err)
	}
	err = stCh.Close()
	if err != nil {
		d.log.Error("state channel close", "error", err)
	}

	if d.consumeChan != nil {
		err = d.consumeChan.Close()
		if err != nil {
			d.log.Error("consume channel close", "error", err)
		}
	}

	if d.conn != nil && !d.conn.IsClosed() {
		err = d.conn.Close()
		if err != nil {
			d.log.Error("amqp connection closed", "error", err)
		}
	}

	d.log.Debug("connection was closed")
}

func (d *Driver) redialMergeCh() {
	go func() {
		for rm := range d.redialCh {
			d.mu.Lock()
			d.redial(rm)
			d.mu.Unlock()
		}
	}()
}

func (d *Driver) redial(rm *redialMsg) {
	const op = errors.Op("amqp_driver_redial")
	// Close the connection and its channels before reconnecting.
	d.reset()

	t := time.Now().UTC()
	pipe := *d.pipeline.Load()

	d.log.Error("pipeline connection was closed, redialing", "type", rm.t, "error", rm.err, "pipeline", pipe.Name(), "driver", pipe.Driver(), "start", t)

	expb := backoff.NewExponentialBackOff()
	// RedialTimeout sets the retry limit in seconds. An active attempt can exceed this limit.
	expb.MaxElapsedTime = time.Duration(d.config.Load().RedialTimeout) * time.Second
	operation := func() error {
		var err error
		d.conn, err = dial(d.config.Load().Addr, d.config.Load())
		if err != nil {
			return errors.E(op, err)
		}

		d.log.Info("amqp dial was succeed. trying to redeclare queues and subscribers")

		err = d.init()
		if err != nil {
			d.log.Error("amqp dial", "error", err)
			return errors.E(op, err)
		}

		pch, err := d.conn.Channel()
		if err != nil {
			return errors.E(op, err)
		}

		err = pch.Confirm(false)
		if err != nil {
			return errors.E(op, fmt.Errorf("failed to turn on publisher confirms on the channel: %w", err))
		}

		sch, err := d.conn.Channel()
		if err != nil {
			return errors.E(op, err)
		}

		d.notifyClosePubCh = make(chan *amqp.Error, 1)
		d.notifyCloseStatCh = make(chan *amqp.Error, 1)
		d.notifyCloseConnCh = make(chan *amqp.Error, 1)

		d.conn.NotifyClose(d.notifyCloseConnCh)
		pch.NotifyClose(d.notifyClosePubCh)
		sch.NotifyClose(d.notifyCloseStatCh)

		d.stateChan <- sch
		d.publishChan <- pch

		if d.shouldRestoreConsumer() {
			d.consumeChan, err = d.conn.Channel()
			if err != nil {
				return errors.E(op, err)
			}

			err = d.consumeChan.Qos(d.config.Load().Prefetch, 0, false)
			if err != nil {
				d.log.Error("QOS", "error", err)
				return errors.E(op, err)
			}

			deliv, err := d.consumeChan.Consume(
				d.config.Load().QueueConfig.Name,
				d.config.Load().QueueConfig.ConsumerID,
				false,
				false,
				false,
				false,
				d.config.Load().QueueConfig.ConsumerArgs,
			)
			if err != nil {
				return errors.E(op, err)
			}
			d.notifyCloseConsumeCh = make(chan *amqp.Error, 1)
			d.consumeChan.NotifyClose(d.notifyCloseConsumeCh)
			err = d.declareQueue()
			if err != nil {
				return err
			}

			d.listener(deliv)
			d.log.Info("consumer restored successfully")
		}

		d.log.Info("queues and subscribers was redeclared successfully")

		return nil
	}

	retryErr := backoff.Retry(operation, expb)
	if retryErr != nil {
		d.log.Error("backoff operation failed, pipeline will be recreated", "error", retryErr)
		// Request a pipeline restart after retries fail.
		d.eventBus.Send(events.NewEvent(events.EventJOBSDriverCommand, pipe.Name(), restartStr))
		return
	}

	d.log.Info("connection was successfully restored", "pipeline", pipe.Name(), "driver", pipe.Driver(), "start", t, "elapsed", time.Since(t).Milliseconds())

	d.redialer()
	d.log.Info("redialer restarted")
}

func (d *Driver) shouldRestoreConsumer() bool {
	return d.consuming.Load() && d.stopped.Load() == 0
}
