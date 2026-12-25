# Contributing

## Build and test

You need the Go version from `go.mod` or newer. The tests do not need a database.

```sh
make build
make test
make lint
```

To try a change against a real database, run `docker compose up --build` and use the examples in the [README](README.md).

## Send a change

1. For anything larger than a small fix, open an issue first and describe the problem.
2. Fork the repository and create a branch.
3. Add or update tests for the behaviour you change.
4. Run `make lint` and `make test`.
5. If users will notice the change, add a line under "Unreleased" in [CHANGELOG.md](CHANGELOG.md).
6. Open a pull request against `main`. CI must pass.
