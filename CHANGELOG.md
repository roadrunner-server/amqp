# Changelog

## [6.1.0](https://github.com/roadrunner-server/amqp/compare/v6.0.2...v6.1.0) (2026-12-11)


### Features

* **amqp:** add consumer_args for basic.consume ([8f18427](https://github.com/roadrunner-server/amqp/commit/8f18427adb0cf477053a78760f539f0c0606b5ac))


### Bug Fixes

* **amqp:** track desired consumer state across redial ([632a1cb](https://github.com/roadrunner-server/amqp/commit/632a1cbd81799d64ab5c8d15f2d3dd12f05a0ca8))
* **otel:** propagate trace headers case-insensitively and use noop fallback ([#307](https://github.com/roadrunner-server/amqp/issues/307)) ([acdebd2](https://github.com/roadrunner-server/amqp/commit/acdebd286e4b76b0ce947e5307d4000b90c09b56))
* **schema:** use oneOf for consumer_args value types ([#308](https://github.com/roadrunner-server/amqp/issues/308)) ([03e7318](https://github.com/roadrunner-server/amqp/commit/03e731806d3e93ced8d0b033453815dc75522268))

## [6.0.2](https://github.com/roadrunner-server/amqp/compare/v6.0.1...v6.0.2) (2026-12-01)


### Bug Fixes

* **amqp:** replace invalid UTF-8 bytes in broker headers JSON ([#297](https://github.com/roadrunner-server/amqp/issues/297)) ([e95fb55](https://github.com/roadrunner-server/amqp/commit/e95fb553c63dfa825402c8b5b20162c87caacbed))

## 6.0.1 (2026-12-01)

### 🎯 Core

- ✨ **JSON v2**: Migrate JSON encoding and decoding to `encoding/json/v2`. See [PR #290](https://github.com/roadrunner-server/amqp/pull/290).
- 📦 **Dependencies**: Update `github.com/rabbitmq/amqp091-go` to `v1.17.0`, `github.com/roadrunner-server/api-plugins/v6` to `v6.0.0`, `github.com/roadrunner-server/endure/v2` to `v2.7.2`, `github.com/roadrunner-server/errors` to `v1.6.0`, `github.com/roadrunner-server/events` to `v1.1.0`, `tests` module dependencies (`goridge/v4` `v4.0.1`, `jobs/v6` `v6.1.2`, `pool/v2` `v2.0.1`, `rpc/v6` `v6.0.1`), and the Go toolchain in `go.mod`, `tests/go.mod`, and `go.work` to `go1.27.4`.
