# Changelog

This file follows the format of [Keep a Changelog](https://keepachangelog.com/en/1.1.0/).

## [Unreleased]

## [0.1.0] - 2026-12-26

First tagged release.

### Added

- HTTP API to create, read and update features and their values, and to split traffic.
- Split order: blacklist, whitelist, murmur3 hash bucket, default value.
- In-memory cache of valid features, refreshed from MySQL every second.
- Unit tests for splitting, validation and the cache.
- `Dockerfile` and `docker-compose.yml` that start the service with MySQL.
- `Makefile`, GitHub Actions CI and contributing guide.

### Changed

- The Go module path is now `github.com/qingyangcx/feature-flag`.
- `script/build.sh` uses the `GOPROXY` from your environment instead of a fixed one.

### Fixed

- `sql/init.sql` selects the database it creates. It used to stop with "No database selected".
- `script/start.sh` finds the build archive. A quoted wildcard never matched it.
- The error for too much traffic on `POST /feature` shows the real limit (1000).
- The error for an unknown feature on `GET /split` shows the requested ID.

### Removed

- The old `docker/` directory and the editor settings in `.vscode/`.

[Unreleased]: https://github.com/qingyangcx/feature-flag/compare/v0.1.0...HEAD
[0.1.0]: https://github.com/qingyangcx/feature-flag/releases/tag/v0.1.0
