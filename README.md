# feature-flag

A small self-hosted feature flag and traffic splitting service in Go, backed by MySQL.

[![CI](https://github.com/iterate-daily/feature-flag/actions/workflows/ci.yml/badge.svg)](https://github.com/iterate-daily/feature-flag/actions/workflows/ci.yml)
[![Go version](https://img.shields.io/github/go-mod/go-version/iterate-daily/feature-flag)](go.mod)
[![License](https://img.shields.io/github/license/iterate-daily/feature-flag)](LICENSE)

## What it does

You define a feature with a few possible values and a share of traffic for each. Your application sends an identity, such as a user ID, and gets back the value for that identity. The same identity keeps the same value until you change the feature.

Use it for:

- **Feature toggles:** deploy code first, turn it on later.
- **Canary releases:** give a new version a small share of traffic, then raise it.
- **Kill switch:** set the traffic of a value to 0, and everyone who is not on its whitelist gets another value.
- **Server-side A/B tests:** assign users to groups. The service does not collect or analyse results.

The design has run in production at peak loads above 3000 queries per second.

## How a decision is made

```mermaid
flowchart TD
    A[identity + feature] --> B{In the feature's blacklist?}
    B -- yes --> D[Default value]
    B -- no --> C{In a value's whitelist?}
    C -- yes --> W[That value]
    C -- no --> H["bucket = murmur3(identity, seed) % 1000"]
    H --> R{Does a value's traffic range cover the bucket?}
    R -- yes --> V[That value]
    R -- no --> D
```

- Traffic is in units of 1/1000, so `600` means 60%. The values of a feature can add up to at most 1000. Traffic that is not assigned gets the default value.
- The seed is the murmur3 hash of the feature key, so features with different keys split the same users differently.
- Splits are answered from memory. The service reloads valid features from MySQL every second, so a change takes about a second to show up.

## Quick start

With Docker:

```sh
docker compose up --build
```

This starts MySQL, creates the tables and serves the API on `127.0.0.1:8000`.

Create a feature that gives 60% of traffic to `value1` and 40% to `value2`:

```sh
curl 127.0.0.1:8000/feature \
  -H 'Content-Type: application/json' \
  -d '{
    "name": "feature_demo",
    "key": "feature_demo_key",
    "namespace": "demo",
    "valid": true,
    "blacklist": [],
    "feature_values": [
      {"value": "value1", "traffic": 600, "whitelist": [], "default": true},
      {"value": "value2", "traffic": 400, "whitelist": []}
    ]
  }'
```

```json
{"feature_id":21,"error":{"code":0,"reason":""}}
```

Wait a second, then ask for a value. IDs start at 21 in a new database; use the `feature_id` you got back.

```sh
curl -X GET 127.0.0.1:8000/split \
  -H 'Content-Type: application/json' \
  -d '{"namespace": "demo", "identity": "test", "feature_id": 21}'
```

```json
{"feature_values":[{"feature_id":21,"value_id":20,"value":"value2","reason":"hit by hash","reason_type":3}],"error":{"code":0,"reason":""}}
```

### Run from source

You need Go 1.27.5 or newer and MySQL 8.

1. Create the database and tables: `mysql -u root -p < sql/init.sql`
2. Put your database settings in `conf/test.json`.
3. Start the service: `make run`

To install only the binary, run `go install github.com/iterate-daily/feature-flag/cmd/feature-flag@latest`. Start it with `feature-flag --work_dir="$(pwd)" --config_file=conf/test.json`.

The service loads all valid features before it accepts requests. If that fails, it logs the reason and exits.

## HTTP API

Requests and responses are JSON. The `GET /features` and `GET /split` routes read a JSON body, so your HTTP client must be able to send a body with GET.

The API has no authentication. Run it on a private network.

| Method | Path | Purpose |
| --- | --- | --- |
| `POST` | `/feature` | Create a feature with its values |
| `GET` | `/feature/:id` | Get one feature |
| `GET` | `/features` | List features |
| `PATCH` | `/feature/:id` | Turn a feature on or off, change its name or blacklist |
| `POST` | `/feature_value` | Add a value to a feature |
| `PATCH` | `/feature_value/:id` | Change a value |
| `GET` | `/split` | Get the value for an identity |

Every response has an `error` object. `code` is 0 on success, with HTTP status 200. Codes 7 and 8 return HTTP status 404, code 9 returns 500, and all other errors return 400:

| Code | Meaning |
| --- | --- |
| 0 | OK |
| 1 | General error, see `reason` |
| 2 | The feature has no values |
| 3 | The traffic of a value, or the total, is over 1000 |
| 4 | The feature would have no default value |
| 5 | Feature name is empty |
| 6 | Feature key is empty |
| 7 | The feature does not have this value |
| 8 | Feature or namespace not found |
| 9 | Internal error, for example the database is down or took longer than 500 ms. The details are in the log. |

### `POST /feature`

See the [quick start](#quick-start) for a full example.

| Field | Required | Notes |
| --- | --- | --- |
| `name`, `key` | yes | The key decides the hash seed |
| `namespace` | yes | `GET /split` looks features up by namespace |
| `valid` | no | `true` if you leave it out. Only features with `true` are used for splits. |
| `blacklist` | no | Identities that always get the default value |
| `feature_values[].value` | yes | The string returned to your application. No duplicates in one feature. |
| `feature_values[].traffic` | yes | 0 to 1000 |
| `feature_values[].whitelist` | no | Identities that always get this value |
| `feature_values[].default` | one value | Mark exactly one value with `true` |

Names, keys, namespaces and values can have up to 255 characters. As JSON, a blacklist can have up to 2000 characters and a whitelist up to 20000. Characters outside the Unicode BMP, such as most emoji, are not supported. IDs and times in the request are ignored.

An identity can be in only one list of a feature: the blacklist or one of the whitelists. This rule also applies when you change a feature or its values.

### `GET /feature/:id`

No body. Response:

```json
{
  "feature": {
    "id": 21,
    "name": "feature_demo",
    "key": "feature_demo_key",
    "blacklist": [],
    "valid": true,
    "namespace": "demo",
    "feature_values": [
      {
        "id": 19,
        "feature_id": 21,
        "value": "value1",
        "traffic": 600,
        "whitelist": [],
        "default": true,
        "create_time": "2026-12-26T00:48:55+09:00",
        "modify_time": "2026-12-26T00:48:55+09:00"
      },
      {
        "id": 20,
        "feature_id": 21,
        "value": "value2",
        "traffic": 400,
        "whitelist": [],
        "default": false,
        "create_time": "2026-12-26T00:48:55+09:00",
        "modify_time": "2026-12-26T00:48:55+09:00"
      }
    ],
    "create_time": "2026-12-26T00:48:55+09:00",
    "modify_time": "2026-12-26T00:48:55+09:00"
  },
  "error": {"code": 0, "reason": ""}
}
```

### `GET /features`

All filters are optional, but the body is not: send `{}` to list everything. `name` and `key` match any part of the text and ignore case, `namespace` must match exactly.

```json
{"ids": [21], "name": "demo", "key": "demo", "namespace": "demo", "valid": true}
```

The response is `{"features": [...], "error": {...}}`, with each feature in the format shown above.

### `PATCH /feature/:id`

Send only the fields you want to change. Fields you leave out stay as they are.

| Field | Notes |
| --- | --- |
| `valid` | `false` turns the feature off, `true` turns it on again |
| `name` | An empty name is ignored |
| `blacklist` | Replaces the whole list. Send `[]` to clear it. |

```json
{"valid": false, "blacklist": ["mallory"]}
```

```json
{"error":{"code":0,"reason":""}}
```

While a feature is off, `GET /split` does not find it and returns status 404 if you ask for it by ID. Your application needs its own fallback for that case.

`key` and `namespace` can not be changed: a request with a different key or namespace returns an error. To change values, use `PATCH /feature_value/:id`; `feature_values` is ignored here.

### `POST /feature_value`

Adds a value to an existing feature. `feature_id`, `value` and `traffic` are required, and the value must be new for this feature. You can leave out `default` or set it to `false`. To make the new value the default, use `PATCH /feature_value/:id` afterwards.

```json
{"feature_id": 21, "value": "value3", "traffic": 100, "whitelist": []}
```

```json
{"feature_value_id":21,"error":{"code":0,"reason":""}}
```

### `PATCH /feature_value/:id`

Changes `value`, `traffic`, `whitelist` or `default`. Send `feature_id` and only the fields you want to change.

```json
{"feature_id": 21, "traffic": 300, "whitelist": ["alice"]}
```

```json
{"error":{"code":0,"reason":""}}
```

Every feature has exactly one default value. `"default": true` makes this value the default and clears the previous one in the same transaction. `"default": false` on the current default returns status 400; set another value to `true` instead.

If the feature does not have a value with this ID, the status is 404:

```json
{"error":{"code":7,"reason":"not found feature value id=99 in feature id=21"}}
```

### `GET /split`

| Field | Required | Notes |
| --- | --- | --- |
| `namespace` | yes | |
| `identity` | yes | For example a user ID |
| `feature_id` | no | Leave it out to get a value for every feature in the namespace |

See the [quick start](#quick-start) for an example. `reason_type` and `reason` tell you why a value was chosen. They never contain the blacklist or a whitelist.

| `reason_type` | `reason` | Meaning |
| --- | --- | --- |
| 0 | `hit nothing` | Nothing matched, default value |
| 1 | `hit blacklist` | Blacklist, default value |
| 2 | `hit whitelist` | Whitelist |
| 3 | `hit by hash` | Hash bucket |

## Configuration

The service reads one JSON file. `conf/test.json` is for a local MySQL and `conf/docker.json` is for docker compose.

| Field | Meaning |
| --- | --- |
| `loggerConfig.filePath` | Log file, added to the end of the work directory path. Start it with `/`. |
| `featureFlag.port` | HTTP port |
| `database.url` | MySQL address as `host:port` |
| `database.db` | Database name |
| `database.user` | Database user |
| `database.password` | Database password |

| Flag | Meaning |
| --- | --- |
| `--config_file` | Path of the config file, relative to the work directory |
| `--work_dir` | Work directory. Default: the parent of the directory that holds the binary. |

## Development

```sh
make test   # unit tests with the race detector, no database needed
make lint   # go vet and gofmt
make build  # bin/feature-flag
```

`go test ./...` works too. See [CONTRIBUTING.md](CONTRIBUTING.md) for how to send a change and [CHANGELOG.md](CHANGELOG.md) for releases.

## Roadmap

Not there yet:

- Client SDKs
- Admin UI
- Targeting rules, for example by country or app version
- Audit log of changes
- Authentication

## License

[MIT](LICENSE)
