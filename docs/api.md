# Go API & Library Usage Guide

This guide describes how to embed and use `indexer` as a Go library within your applications.

---

## Installation

```bash
go get github.com/ocfl-archive/indexer/v3
```

### Enable Optional YARA-X Support

YARA-X is maintained in a separate optional Go module. Add the core and optional modules at compatible, matching release versions (replace `vX.Y.Z` below with the same published release for both), then blank-import the optional module in your application's main package so its provider is registered:

```bash
go get github.com/ocfl-archive/indexer/v3@vX.Y.Z
go get github.com/ocfl-archive/indexer/yarax/v3@vX.Y.Z
```

```go
import _ "github.com/ocfl-archive/indexer/yarax/v3"
```

Build with CGO enabled and the `yarax` build tag. The YARA-X Go bindings also require the native `yara_x_capi` library and its `pkg-config` metadata to be available to the build:

```bash
CGO_ENABLED=1 go build -tags=yarax .
```

Importing the optional module without both CGO and the `yarax` build tag does not register its provider. If `IndexerConfig.YaraX.Enabled` is `true` without that provider, `InitIndexer` returns `ErrYaraXCgoRequired`. The core module itself remains usable without the native YARA-X library.

### Enable Optional `govips` (`libvips`) Support

In-process image identification via [`govips`](https://github.com/davidbyttow/govips) (`libvips`) is also maintained in a separate optional Go module. Add the core and optional modules at compatible, matching release versions (replace `vX.Y.Z` with the same published release for both), then blank-import the optional module in your application's main package so its `init()` registers the provider via `indexer.RegisterImageMagickActionProvider`:

```bash
go get github.com/ocfl-archive/indexer/v3@vX.Y.Z
go get github.com/ocfl-archive/indexer/govips/v3@vX.Y.Z
```

```go
import _ "github.com/ocfl-archive/indexer/govips/v3"
```

Build with CGO enabled and the `govips` build tag. The build requires `libvips` 8.14+ development headers, a C compiler, and `pkg-config` metadata (`vips.pc`):

```bash
CGO_ENABLED=1 go build -tags=govips .
```

Keep `ImageMagick.Enabled = true` in your configuration; CLI-specific fields (`Identify`, `Convert`, `Wsl`) are ignored by the `govips` backend. Unlike `yarax`, omitting the blank import, `CGO_ENABLED=1`, or `-tags=govips` does **not** return an error—`NewActionIdentifyV2` silently falls back to the ImageMagick CLI backend. Check `result.Metadata["identify"]` for `Engine == "govips"` (both backends emit the shared `indexer.IdentifyMetadata` struct).

Both optional modules can be enabled together in a single build:

```bash
CGO_ENABLED=1 go build -tags=govips,yarax .
```

See the [Identify action reference](actions/identify.md) for platform-specific `libvips` installation steps and troubleshooting details.

---

## Basic Indexing Example

Initialize the indexer using `pkg/util.InitIndexer` and process an open `io.Reader`:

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
	// 1. Create logger
	zl := zerolog.New(os.Stdout).With().Timestamp().Logger()
	var logger zLogger.ZLogger = &zl

	// 2. Prepare configuration
	cfg := &indexer.IndexerConfig{
		Siegfried: indexer.ConfigSiegfried{
			Enabled: true,
		},
		YaraX: indexer.ConfigYaraX{
			Enabled:    true,
			RulesFiles: []string{"rules/*.yar"},
		},
		Checksum: indexer.ConfigChecksum{
			Enabled: true,
			Digest:  []string{"sha256", "md5"},
		},
		XML: indexer.ConfigXML{
			Enabled: true,
		},
		JSON: indexer.ConfigJSON{
			Enabled: true,
		},
	}

	// 3. Initialize Indexer
	idx, actions, closer, err := util.InitIndexer(cfg, logger)
	if err != nil {
		log.Fatalf("Failed to initialize indexer: %v", err)
	}
	defer closer.Close()

	// 4. Open file for streaming
	file, err := os.Open("testdata/sample.xml")
	if err != nil {
		log.Fatalf("Failed to open file: %v", err)
	}
	defer file.Close()

	// 5. Execute streaming analysis
	result, err := idx.ActionDispatcher().StreamContext(
		context.Background(),
		file,
		[]string{"sample.xml"},
		actions,
	)
	if err != nil {
		log.Fatalf("Indexing failed: %v", err)
	}

	// 6. Inspect Results
	fmt.Printf("MIME Type: %s\n", result.Mimetype)
	fmt.Printf("PRONOM:    %s\n", result.Pronom)
	fmt.Printf("Type:      %s / Subtype: %s\n", result.Type, result.Subtype)
	fmt.Printf("Checksums: %+v\n", result.Checksum)
}
```

---

## Implementing a Custom Action

You can extend `indexer` with bespoke analyzers by implementing the `indexer.Action` interface:

```mermaid
classDiagram
    class Action {
        <<interface>>
        +Stream(ctx, contentType, reader, filename) (*ResultV2, error)
        +DoV2(ctx, filename) (*ResultV2, error)
        +CanHandle(contentType, filename) bool
        +GetName() string
        +GetCaps() ActionCapability
        +GetWeight() uint
    }
    class CustomAction {
        -string name
        -ActionCapability caps
        +Stream(...)
        +DoV2(...)
        +CanHandle(...)
        +GetName() string
        +GetCaps() ActionCapability
        +GetWeight() uint
    }
    Action <|.. CustomAction
```

### Custom Action Implementation

```go
package myactions

import (
	"context"
	"io"
	"strings"

	"github.com/ocfl-archive/indexer/v3/pkg/indexer"
)

type CustomValidator struct {
	name string
}

func NewCustomValidator(name string, ad *indexer.ActionDispatcher) indexer.Action {
	v := &CustomValidator{name: name}
	ad.RegisterAction(v)
	return v
}

func (v *CustomValidator) GetName() string {
	return v.name
}

func (v *CustomValidator) GetCaps() indexer.ActionCapability {
	return indexer.ACTSTREAM | indexer.ACTFILEHEAD
}

func (v *CustomValidator) GetWeight() uint {
	return 20
}

func (v *CustomValidator) CanHandle(contentType, filename string) bool {
	return strings.HasSuffix(filename, ".custom") || contentType == "application/x-custom"
}

func (v *CustomValidator) Stream(ctx context.Context, contentType string, reader io.Reader, filename string) (*indexer.ResultV2, error) {
	result := indexer.NewResultV2()
	result.Type = "custom"
	result.Subtype = "format-v1"
	result.Mimetype = "application/x-custom"
	result.Metadata[v.name] = map[string]any{
		"validated": true,
	}
	return result, nil
}

func (v *CustomValidator) DoV2(ctx context.Context, filename string) (*indexer.ResultV2, error) {
	// Call stream or custom file logic
	return v.Stream(ctx, "", nil, filename)
}
```
