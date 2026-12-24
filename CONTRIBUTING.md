# Contributing

## Development

```bash
make test
make vet
make build
make serve
```

## Tests

Tests are colocated with each package:

- CLI source discovery and parsing
- Codec format and dimension validation
- Download-store expiration
- Codec setup policy
- Web origin and asset/API behavior

Run the complete suite with:

```bash
go test ./...
```

## Pull requests

- Keep changes scoped to one package or behavior.
- Add a focused test for bug fixes and new behavior.
- Run formatting, tests, and vet before submission.
- Do not commit binaries or local managed codec installations.
