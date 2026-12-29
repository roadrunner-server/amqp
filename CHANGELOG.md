# Changelog

## [6.1.1](https://github.com/roadrunner-server/amqp/compare/v6.1.0...v6.1.1) (2026-12-29)


### Miscellaneous Chores

* **release:** prepare v6.1.1 release ([64b09f3](https://github.com/roadrunner-server/amqp/commit/64b09f3b67109f6d49cffa4cc53cb2d9fca7ba70))

## 6.1.0 (2026-12-11)

### 🎯 Core

- ✨ **Consumer arguments**: Add `queue.consumer_args` for `basic.consume` arguments such as RabbitMQ stream offsets, normalize out-of-range integer values to `int64`, and preserve them across `Run`, `Resume`, and reconnects. See [PR #299](https://github.com/roadrunner-server/amqp/pull/299) and [PR #308](https://github.com/roadrunner-server/amqp/pull/308).
- 🐛 **Consumer state across redial**: Track desired consumer state in an atomic flag across `Run`, `Pause`, `Resume`, and `Stop` so paused pipelines stay paused and active consumers restore cleanly after redial. See [PR #305](https://github.com/roadrunner-server/amqp/pull/305).
- 🐛 **OpenTelemetry trace headers**: Propagate AMQP job trace headers case-insensitively with lowercase W3C and Jaeger keys on inject, guard injection with `IsRecording()`, and replace the SDK tracer fallback with `noop.NewTracerProvider()`. See [PR #307](https://github.com/roadrunner-server/amqp/pull/307) and [roadrunner#2491](https://github.com/roadrunner-server/roadrunner/issues/2491).
- 📦 **Dependencies**: Update OpenTelemetry packages (`otel`, `otel/sdk`, `otel/trace`, `jaeger`) to `v1.48.0`, test dependencies, and the Go toolchain in `go.mod`, `tests/go.mod`, and `go.work` to `go1.27.5`.

## [6.0.2](https://github.com/roadrunner-server/amqp/compare/v6.0.1...v6.0.2) (2026-12-01)


### Bug Fixes

* **amqp:** replace invalid UTF-8 bytes in broker headers JSON ([#297](https://github.com/roadrunner-server/amqp/issues/297)) ([e95fb55](https://github.com/roadrunner-server/amqp/commit/e95fb553c63dfa825402c8b5b20162c87caacbed))

## 6.0.1 (2026-12-01)

### 🎯 Core

- ✨ **JSON v2**: Migrate JSON encoding and decoding to `encoding/json/v2`. See [PR #290](https://github.com/roadrunner-server/amqp/pull/290).
- 📦 **Dependencies**: Update `github.com/rabbitmq/amqp091-go` to `v1.17.0`, `github.com/roadrunner-server/api-plugins/v6` to `v6.0.0`, `github.com/roadrunner-server/endure/v2` to `v2.7.2`, `github.com/roadrunner-server/errors` to `v1.6.0`, `github.com/roadrunner-server/events` to `v1.1.0`, `tests` module dependencies (`goridge/v4` `v4.0.1`, `jobs/v6` `v6.1.2`, `pool/v2` `v2.0.1`, `rpc/v6` `v6.0.1`), and the Go toolchain in `go.mod`, `tests/go.mod`, and `go.work` to `go1.27.4`.
