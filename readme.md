# compretz

compretz is a local image compressor for PNG, JPEG, and WebP files. It provides a
concurrent command-line workflow and a setup-first web interface.

## Features

- Compresses PNG, JPEG, and WebP images
- Uses external codec binaries with keep-smallest-wins behavior
- Supports smart lossy, near-lossless WebP, and lossless modes
- Optionally strips image metadata
- Provides concurrent multi-file CLI processing
- Provides a responsive web UI with:
  - file browsing
  - drag and drop
  - clipboard paste
  - per-file name and size
  - compression progress
  - final sizes and savings
  - individual downloads
  - replace-original actions
  - a download-all ZIP
- Serves the HTML, CSS, and JavaScript as assets embedded in the Go binary

## Requirements

- Go toolchain
- One or more supported image codecs:
  - `oxipng`
  - `cwebp`
  - `jpegtran`
  - `pngquant`

Managed codec binaries are resolved from:

- macOS/Linux: `~/.local/share/compretz/bin`
- Windows: `%LOCALAPPDATA%\compretz\bin`

The managed directory is checked before `PATH`.

## Build

```bash
go build -o compretz ./cmd/compretz
```

Alternatively:

```bash
make build
make test
make vet
```

## Repository layout

```text
cmd/compretz/       Thin executable entrypoint
internal/cli/       CLI parsing, source discovery, concurrent output
internal/compress/  Format validation and codec execution
internal/download/  Expiring in-memory download tokens
internal/setup/     Codec discovery and installation
internal/web/       HTTP handlers and embedded web assets
examples/           Common command examples
```

## CLI usage

Use `-s` to select a folder, file, comma-separated files, or a glob:

```bash
./compretz -s ./photos
./compretz -s photo.jpg,image.png,./exports/*.webp
./compretz -s "./photos/*.jpg"
```

Options:

```text
-s source          Folder, file, comma-separated files, or glob
-o dir             Output directory; default is each source file's folder
-replace           Replace source files and ignore -o
-t types           Allowed extensions (default: png,jpg,jpeg,webp)
-limit 20          Maximum first-level images from folder sources; 0 means unlimited
-j 4               Worker concurrency
-m smart           Mode: smart, web, or lossless
-strip-meta        Strip metadata
-p skip            Setup policy: skip, keep, or cleanup
-c                 Clean up managed binaries after the run
```

Example:

```bash
./compretz -s ./images -t png,jpg,webp -limit 20 -o ./optimized -j 8 -m smart -strip-meta
```

Folder sources read only first-level children; subdirectories are not scanned.
Without `-o`, compressed files are written beside their source files. Use
`-replace` to make replacement output explicit; it ignores `-o`. Original files
are preserved whenever no codec candidate is smaller.

## Web usage

Start the server:

```bash
go run ./cmd/compretz serve -a 127.0.0.1:8080
```

Open `http://localhost:8080`.

On first use, the setup screen appears before the compressor. Missing codecs are
listed and installation requires an explicit choice:

- **Keep installation for future use** leaves managed binaries available
- **Clean up when the app stops** removes managed binaries when the app closes

After setup, the compressor supports:

- selecting multiple PNG, JPEG, or WebP files
- drag-and-drop and clipboard paste
- reviewing names and original sizes
- selecting smart, near-lossless WebP, or lossless mode
- optional metadata stripping
- per-file progress and final size results
- individual downloads
- replacing the selected original with the compressed result
- downloading all successful results as a ZIP

Use **Close app** or **Quit app** to stop the server from the browser. Closing
with **Clean up when the app stops** selected removes the managed binaries.
Closing the browser tab alone does not stop the server.

## Web server options

```text
-a 127.0.0.1:8080   Listen address
-m smart            Default compression mode
-strip-meta         Strip metadata by default
-p skip             Setup policy: skip, keep, or cleanup
-c                  Clean up managed binaries on shutdown
```

Example:

```bash
go run ./cmd/compretz serve -a 127.0.0.1:8080 -m web -strip-meta
```

## HTTP API

| Endpoint | Method | Purpose |
| --- | --- | --- |
| `/` | GET | Web interface |
| `/styles.css` | GET | Embedded stylesheet |
| `/app.js` | GET | Embedded client JavaScript |
| `/api/tools` | GET | Codec status and cleanup policy |
| `/api/setup` | POST | Install codecs and select `keep` or `cleanup` policy |
| `/api/compress` | POST | Compress multipart `files` uploads |
| `/api/download?id=<token>` | GET | Download one generated result |
| `/api/zip` | POST | Create a ZIP from result download IDs |
| `/api/close` | POST | Shut down the server and apply cleanup policy |

The `/api/setup` request body is:

```json
{"policy":"keep"}
```

or:

```json
{"policy":"cleanup"}
```

## Limits

- Maximum 128 MiB total multipart upload
- Maximum 32 MiB per image
- Maximum 64 megapixels
- PNG, JPEG, and WebP input only
- Download data expires after 5 minutes

## Codec modes

| Mode | PNG | JPEG | WebP |
| --- | --- | --- | --- |
| `smart` | `pngquant` plus `oxipng` when available | `jpegtran` optimization | Quality-based `cwebp` compression |
| `web` | `oxipng` optimization | `jpegtran` optimization | Near-lossless `cwebp` compression |
| `lossless` | `oxipng` optimization | `jpegtran` optimization | Lossless `cwebp` compression |

## License

MIT. See [LICENSE](LICENSE).
