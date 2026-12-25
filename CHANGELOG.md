# Changelog

This file follows the format of [Keep a Changelog](https://keepachangelog.com/en/1.1.0/).

## [Unreleased]

## [0.1.5] - 2026-12-26

### Changed

- The Go module path is now `github.com/iterate-daily/feature-flag`, because the GitHub account was renamed. If you import a package from this module, change the path in your imports and in `go.mod`.
- Versions 0.1.0 to 0.1.4 still declare the old path, so `go install` and `go get` with the new path only work from 0.1.5. The service itself is the same as 0.1.4.

## [0.1.4] - 2026-12-26

### Security

- `GET /split` no longer shows other identities. Before, a blacklist or whitelist hit returned the full list in `reason`, so any caller that hit a list could see everyone else in it. All earlier versions are affected.
- The log lines for requests no longer contain blacklists or whitelists, only how many identities they have. Log files written by earlier versions can still contain full lists. A database write that fails or is slow still prints its SQL, which can include the list, to standard output.

### Changed

- `reason` in the `GET /split` response is now only `hit blacklist`, `hit whitelist`, `hit by hash` or `hit nothing`. Before, the first two were followed by the list, for example `hit blacklist=[alice bob]`. `reason_type` is the same as before. If your application reads `reason`, use `reason_type` instead.

## [0.1.3] - 2026-12-26

### Fixed

- `POST /feature` ignores IDs and times in the request. Before, an `id` inside `feature_values` could take a value away from another feature.
- Parallel requests can no longer get past a check together, for example push the total traffic over 1000. Each change to a feature now locks it.
- ID 0 returns 404. Before, `GET /feature/0` returned the first feature, and `POST /feature_value` with `feature_id` 0 stored a value without a feature.
- Values are always loaded in the same order, so the hash buckets of a value can not depend on how MySQL runs the query.
- `GET /features`: `%` and `_` in `name` and `key` only match themselves, `namespace` no longer ignores case, and text with an emoji returns an empty list instead of an error.
- Text that does not fit in the database returns 400 with a clear message instead of a database error.
- The service exits with an error if it can not listen on its port (before, it exited with code 0 and no log), and logs a clear message if the config file has no `database` (before, it crashed).
- `script/start.sh` uses the version from `-v`, and the latest archive if there are several.

### Changed

- An unknown feature or namespace returns 404 with the new error code 8. Before, it was 400 with code 1. This includes `GET /split`, also for a feature that is turned off.
- Database errors return 500 with the new error code 9 and the reason "internal error". Before, they returned 400 with the database message. The message is now only in the log.
- `POST /feature` with an empty `namespace` returns 400. Such a feature could never be used, because `GET /split` needs a namespace.
- API calls that wait for the database for more than 500 ms return 500. This limit was already in the code but had no effect. `GET /split` does not use the database.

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

- The Go module path is now the GitHub address of this repository.
- `script/build.sh` uses the `GOPROXY` from your environment instead of a fixed one.

### Fixed

- `sql/init.sql` selects the database it creates. It used to stop with "No database selected".
- `script/start.sh` finds the build archive. A quoted wildcard never matched it.
- The error for too much traffic on `POST /feature` shows the real limit (1000).
- The error for an unknown feature on `GET /split` shows the requested ID.

### Removed

- The old `docker/` directory and the editor settings in `.vscode/`.

[Unreleased]: https://github.com/iterate-daily/feature-flag/compare/v0.1.5...HEAD
[0.1.5]: https://github.com/iterate-daily/feature-flag/compare/v0.1.4...v0.1.5
[0.1.4]: https://github.com/iterate-daily/feature-flag/compare/v0.1.3...v0.1.4
[0.1.3]: https://github.com/iterate-daily/feature-flag/compare/v0.1.2...v0.1.3
[0.1.2]: https://github.com/iterate-daily/feature-flag/compare/v0.1.1...v0.1.2
[0.1.1]: https://github.com/iterate-daily/feature-flag/compare/v0.1.0...v0.1.1
[0.1.0]: https://github.com/iterate-daily/feature-flag/releases/tag/v0.1.0
