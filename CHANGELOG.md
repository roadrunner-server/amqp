# Changelog

## [6.0.2](https://github.com/roadrunner-server/amqp/compare/v6.0.1...v6.0.2) (2026-12-01)


### Bug Fixes

* **amqp:** replace invalid UTF-8 bytes in broker headers JSON ([#297](https://github.com/roadrunner-server/amqp/issues/297)) ([e95fb55](https://github.com/roadrunner-server/amqp/commit/e95fb553c63dfa825402c8b5b20162c87caacbed))

## 6.0.1 (2026-12-01)

### 🎯 Core

- ✨ **JSON v2**: Migrate JSON encoding and decoding to `encoding/json/v2`. See [PR #290](https://github.com/roadrunner-server/amqp/pull/290).
- 📦 **Dependencies**: Update `github.com/rabbitmq/amqp091-go` to `v1.17.0`, `github.com/roadrunner-server/api-plugins/v6` to `v6.0.0`, `github.com/roadrunner-server/endure/v2` to `v2.7.2`, `github.com/roadrunner-server/errors` to `v1.6.0`, `github.com/roadrunner-server/events` to `v1.1.0`, `tests` module dependencies (`goridge/v4` `v4.0.1`, `jobs/v6` `v6.1.2`, `pool/v2` `v2.0.1`, `rpc/v6` `v6.0.1`), and the Go toolchain in `go.mod`, `tests/go.mod`, and `go.work` to `go1.27.4`.
