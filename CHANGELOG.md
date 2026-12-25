# Changelog

This file follows the format of [Keep a Changelog](https://keepachangelog.com/en/1.1.0/).

## [Unreleased]

## [0.1.2] - 2026-12-26

### Fixed

- `PATCH /feature_value/:id` returns 404 with the new error code 7 if the feature does not have this value. Before, it returned success and changed nothing.
- `POST /feature` without `valid` creates the feature with `valid` set to `true`, like the default of the database column. Before, it returned a raw database error.

### Changed

- `PATCH /feature_value/:id` can change `default`. `true` makes the value the only default of its feature, `false` on the current default returns 400. Before, `default` was ignored.
- `PATCH /feature_value/:id` with an unknown `feature_id` returns 404 instead of 400.

### Upgrading

The checks added in 0.1.1 and 0.1.2 only run when you create or change something. Features that are already in the database are not checked or migrated. If an old feature has:

- more than one default value: send `"default": true` for the right one with `PATCH /feature_value/:id`. This clears the others.
- duplicate values, or an identity in more than one list: splits work as before, but a change to that field can return 400 until you remove the conflict.

## [0.1.1] - 2026-12-26

### Fixed

- `GET /split` no longer returns 500 right after startup. The service loads all valid features before it accepts requests, and exits with a clear log if that fails.
- `POST /feature` returns 400 instead of 500 if a value is `null` or has no traffic.
- `POST /feature` rejects more than one default value, duplicate values, and an identity in more than one list (blacklist or whitelists).
- Very large traffic numbers no longer wrap around and pass the limit check.
- `POST /feature_value` works without `default`, returns the ID of the new value, and shows the correct total in its over-limit message.
- `GET /features` filters by `namespace`.
- `PATCH /feature/:id` succeeds when nothing changes.

### Changed

- `PATCH /feature/:id` can change `valid` and `name`, not only `blacklist`. Fields you leave out stay as they are. Before, leaving out `blacklist` cleared it; send `[]` to do that now.
- `PATCH /feature/:id` returns an error for a different `key` or `namespace`. Before, they were ignored.
- `PATCH /feature/:id` and the `/feature_value` routes return an error if an identity would be in both the blacklist and a whitelist.
- `PATCH /feature_value/:id` returns an error if another value of the feature has the same content.
- Some error messages are reworded.
- The main package moved to `cmd/feature-flag`, so `go install` gives a binary named `feature-flag`.
- Go 1.21.3 to 1.27.5.
- gin 1.9.1 to 1.12.0, gorm 1.25.9 to 1.31.2, gorm MySQL driver 1.5.6 to 1.6.0, logrus 1.9.3 to 1.10.2, and their indirect dependencies.
- Hashing uses the streaming API of murmur3, which passes the pointer checks of `go test -race`. Users keep the values they had.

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

[Unreleased]: https://github.com/qingyangcx/feature-flag/compare/v0.1.2...HEAD
[0.1.2]: https://github.com/qingyangcx/feature-flag/compare/v0.1.1...v0.1.2
[0.1.1]: https://github.com/qingyangcx/feature-flag/compare/v0.1.0...v0.1.1
[0.1.0]: https://github.com/qingyangcx/feature-flag/releases/tag/v0.1.0
