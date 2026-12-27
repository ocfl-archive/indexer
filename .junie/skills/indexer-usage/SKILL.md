---
name: indexer-usage
description: Guide for using the ocfl-archive/indexer v3 Go library, CLI tools (identify, nsrl2badger, test), action matrix, streaming pipeline, and custom Action extensions.
---

# Using `ocfl-archive/indexer/v3`

Use this skill when integrating, running, extending, or debugging `github.com/ocfl-archive/indexer/v3`.

## Related Skills

- **`indexer-configuration`**: Complete `indexer.toml` reference and `MimeRelevance` weighting.
- **`indexer-govips`**: Enabling, building, and troubleshooting optional in-process `govips` (`libvips`) image identification.
- **`indexer-yarax`**: Enabling, building, configuring, and writing rules for optional in-process YARA-X scanning.

## Architecture Overview

`indexer` processes files and streams concurrently in a single pass using `ActionDispatcher`:
1. Incoming `io.Reader` streams or disk files pass through MIME sniffing.
2. Data is fanned out to capable actions in parallel (`io.MultiWriter`).
3. Each action emits a `*indexer.ResultV2` containing detected MIME types, PRONOM PUIDs, dimensions, checksums, and action-specific metadata under `ResultV2.Metadata[<actionName>]`.
4. `ActionDispatcher` merges all results and resolves the primary `ResultV2.Mimetype` using configured `MimeRelevance` weights.

## Action Matrix

| Action | Capabilities | Purpose | Doc |
|---|---|---|---|
| `siegfried` | `ACTFILEHEAD`, `ACTSTREAM` | PRONOM PUID & signature identification | `docs/actions/siegfried.md` |
| `yarax` | `ACTFILEHEAD`, `ACTSTREAM` | Optional in-process YARA-X rule matching (requires `yarax` module) | `docs/actions/yarax.md` |
| `xml` | `ACTFILEHEAD`, `ACTSTREAM` | Streaming XML root element & namespace matching | `docs/actions/xml.md` |
| `json` | `ACTFILEHEAD`, `ACTSTREAM` | Streaming JSON mandatory/optional fieldset matching | `docs/actions/json.md` |
| `checksum` | `ACTSTREAM` | Single-pass multi-digest hashing (SHA-512, SHA-256, MD5, etc.) | `docs/actions/checksum.md` |
| `ffprobe` | `ACTFILEHEAD`, `ACTSTREAM`, `ACTALLPROTO` | Audio/video metadata via FFmpeg `ffprobe` | `docs/actions/ffprobe.md` |
| `identify` | `ACTFILEHEAD`, `ACTSTREAM`, `ACTALLPROTO` | Image metadata via ImageMagick CLI or optional `govips` (`libvips`) | `docs/actions/identify.md` |
| `tika` / `fulltext` | `ACTFILEHEAD`, `ACTSTREAM`, `ACTALLPROTO` | Document metadata and full-text extraction via Apache Tika | `docs/actions/tika.md` |
| `clamav` | `ACTFILEFULL` | Malware scanning via ClamAV | `docs/actions/clamav.md` |
| `nsrl` | `ACTFILE` | NIST NSRL RDS hash lookup via BadgerDB | `docs/actions/nsrl.md` |
| `External` | Configurable | Custom HTTP microservices / webhooks (`[[Indexer.External]]`) | `docs/actions/external.md` |

## Go Library Usage

### Core Installation

```bash
go get github.com/ocfl-archive/indexer/v3
```

Optional native modules (`govips`, `yarax`) live in separate Go modules and must be pinned to the **same release tag** as the core module, blank-imported in `main`, and built with `CGO_ENABLED=1` and their respective build tags (`-tags=govips`, `-tags=yarax`, or `-tags=govips,yarax`). See `indexer-govips` and `indexer-yarax` for details.

### Minimal Embedding Example

Use `pkg/util.InitIndexer` (do **not** use the deprecated `indexer.InitActionDispatcher`):

```go
package main

import (
	"context"
	"fmt"
	"log"
	"os"

	"github.com/je4/utils/v2/pkg/zLogger"
	"github.com/ocfl-archive/indexer/v3/pkg/indexer"
	"github.com/ocfl-archive/indexer/v3/pkg/util"
	"github.com/rs/zerolog"
)

func main() {
	zl := zerolog.New(os.Stdout).With().Timestamp().Logger()
	var logger zLogger.ZLogger = &zl

	cfg := &indexer.Config{
		Siegfried: indexer.ConfigSiegfried{Enabled: true},
		Checksum:  indexer.ConfigChecksum{Enabled: true, Digest: []string{"sha256", "md5"}},
		XML:       indexer.ConfigXML{Enabled: true},
		JSON:      indexer.ConfigJSON{Enabled: true},
		ImageMagick: indexer.ConfigImageMagick{
			Enabled: true,
		},
	}

	idx, actions, closer, err := util.InitIndexer(cfg, logger)
	if err != nil {
		log.Fatalf("init indexer: %v", err)
	}
	defer closer.Close()

	file, err := os.Open("sample.tif")
	if err != nil {
		log.Fatalf("open file: %v", err)
	}
	defer file.Close()

	result, err := idx.ActionDispatcher().StreamContext(
		context.Background(),
		file,
		[]string{"sample.tif"},
		actions,
	)
	if err != nil {
		log.Fatalf("stream failed: %v", err)
	}

	fmt.Printf("MIME: %s | PRONOM: %s | WxH: %dx%d\n",
		result.Mimetype, result.Pronom, result.Width, result.Height)
}
```

### Checking `InitIndexer` Return Values

- `idx` (`*util.Indexer`): Wrapper around `*indexer.ActionDispatcher`. Call `idx.ActionDispatcher().StreamContext(...)` for streams or inspect registered actions.
- `actions` (`[]string`): Slice of active action names enabled from `cfg`.
- `closer` (`io.Closer`): Always `defer closer.Close()` to release resources such as BadgerDB (NSRL) or YARA-X scanner pools.

### Implementing a Custom Action

Implement the `indexer.Action` interface and register it with `ad.RegisterAction`:

- `GetName() string`
- `GetCaps() indexer.ActionCapability` (e.g. `indexer.ACTSTREAM | indexer.ACTFILEHEAD`)
- `GetWeight() uint`
- `CanHandle(contentType, filename string) bool`
- `Stream(ctx context.Context, contentType string, reader io.Reader, filename string) (*indexer.ResultV2, error)`
- `DoV2(ctx context.Context, filename string) (*indexer.ResultV2, error)`

## CLI Tools

### 1. `identify`

Build standard binary (without optional `govips` or `yarax` modules):

```bash
go build -o identify ./cmd/identify
```

Run:

```bash
./identify -cfg configs/indexer.toml -in /path/to/file
```

> **Note**: `cmd/identify/main.go` does **not** blank-import `github.com/ocfl-archive/indexer/v3/govips` or `github.com/ocfl-archive/indexer/v3/yarax`. Adding `-tags=govips` or `-tags=yarax` alone has no effect until the corresponding blank import is added to `cmd/identify/main.go` and the optional module is added to `go.mod`.

### 2. `nsrl2badger`

Converts NIST NSRL RDS archives (`.zip`, `.iso`, or uncompressed) into a BadgerDB database:

```bash
nsrl2badger -badger <output-db-dir> -in <nsrl-archive> [-checkonly]
```

### 3. `test`

Runs sample files against a configuration:

```bash
test -cfg <config.toml> -in <test-file>
```

## Local Development (`go.work`)

`go.work` at the repository root only includes `.` (the core module). It does **not** include `./govips` or `./yarax` by default.
When testing or developing either optional module against local core changes:
- Either add a temporary `replace github.com/ocfl-archive/indexer/v3 => ..` in the optional module's `go.mod`, or
- Temporarily run `go work use ./govips` / `go work use ./yarax`.
