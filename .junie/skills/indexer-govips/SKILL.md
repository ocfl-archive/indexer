---
name: indexer-govips
description: Step-by-step instructions to enable, build, configure, verify, and troubleshoot the optional in-process govips (libvips) backend for image identification in ocfl-archive/indexer v3.
---

# Enabling `govips` (`libvips`) in `ocfl-archive/indexer/v3`

Use this skill whenever the user wants to activate, build, test, or debug the in-process `govips`/`libvips` image identification engine instead of the external ImageMagick CLI (`identify`/`convert`).

## How Provider Registration Works

- The optional backend lives in the separate Go module `github.com/ocfl-archive/indexer/v3/govips` (`govips/` directory).
- `govips/actionIdentify_cgo.go` has the build constraint `//go:build cgo && govips`. Its `init()` calls:
  ```go
  indexer.RegisterImageMagickActionProvider(indexer.ImageMagickActionProvider{
      New: NewActionIdentifyGoVips,
  })
  ```
- `govips/action_govips_stub.go` has `//go:build !(cgo && govips)` and is an empty no-op.
- When `indexer.NewActionIdentifyV2(...)` is called (by `util.InitIndexer` when `conf.ImageMagick.Enabled == true`), it checks `registeredImageMagickActionProvider()`. If registered, it delegates to `NewActionIdentifyGoVips`; otherwise it falls back to the ImageMagick CLI (`ActionIdentifyV2`).
- Both backends emit the **shared** `indexer.IdentifyMetadata` struct (aliased as `govips.IdentifyMetadata`) under `ResultV2.Metadata["identify"]` (key `indexer.NameIdentify`), distinguished by the `engine` field (`"govips"` vs `"imagemagick"`).

## Step-by-Step Activation

### Step 1: Install Native Prerequisites

`govips` compiles against `libvips` 8.14+ using CGO and `pkg-config`. Install a C compiler, `pkg-config`, and `libvips` development headers:

- **Debian / Ubuntu**:
  ```bash
  sudo apt-get update && sudo apt-get install -y build-essential pkg-config libvips-dev
  ```
- **Alpine Linux**:
  ```bash
  apk add --no-cache build-base pkgconf vips-dev
  ```
- **macOS (Homebrew)**:
  ```bash
  brew install pkg-config vips
  ```
- **Windows (MSYS2 / MinGW-w64)**:
  Install `mingw-w64-x86_64-gcc`, `mingw-w64-x86_64-pkgconf`, and `mingw-w64-x86_64-vips`. Ensure the MSYS2 MinGW `bin` directory is on `PATH`.

Confirm `pkg-config` can find `libvips`:

```bash
pkg-config --modversion vips
```

If `libvips` is installed in a non-standard prefix:
- Set `PKG_CONFIG_PATH` during build so `pkg-config` finds `vips.pc`.
- Set `LD_LIBRARY_PATH` (Linux) or `DYLD_LIBRARY_PATH` (macOS) at runtime so the dynamic loader finds the shared library.

### Step 2: Add Matching Module Versions

Core and optional modules must be pinned to the **same release version** (replace `vX.Y.Z` with the matching release tag):

```bash
go get github.com/ocfl-archive/indexer/v3@vX.Y.Z
go get github.com/ocfl-archive/indexer/v3/govips@vX.Y.Z
```

(`govips/go.mod` currently pins `github.com/davidbyttow/govips/v2 v2.20.0`.)

### Step 3: Blank-Import `govips`

In your application's `main` package (or in `cmd/identify/main.go` if building the repository CLI with `govips`):

```go
import _ "github.com/ocfl-archive/indexer/v3/govips"
```

> `cmd/identify/main.go` in this repository does **not** blank-import `govips` by default. Adding `-tags=govips` alone without the blank import will **not** activate `govips`.

### Step 4: Build with `CGO_ENABLED=1` and `-tags=govips`

```bash
# Library / downstream application
CGO_ENABLED=1 go build -tags=govips .

# Repository CLI (after adding the blank import to cmd/identify/main.go)
CGO_ENABLED=1 go build -tags=govips -o identify ./cmd/identify

# Combined with optional YARA-X (when both modules are blank-imported)
CGO_ENABLED=1 go build -tags=govips,yarax .
```

### Step 5: Keep `[Indexer.ImageMagick]` Enabled

Because `govips` replaces the implementation behind `NewActionIdentifyV2`, you must keep ImageMagick enabled in configuration:

```toml
[Indexer.ImageMagick]
enabled = true
timeout = "480s"
online = true
```

In Go:

```go
cfg.ImageMagick = indexer.ConfigImageMagick{
    Enabled: true,
    Timeout: types.Duration(480 * time.Second),
    Online:  true,
}
```

The CLI-only fields `identify`, `convert`, and `wsl` are ignored by `NewActionIdentifyGoVips`.

## Behavior Matrix

| Build setup | `ImageMagick.enabled = false` | `ImageMagick.enabled = true` |
|---|---|---|
| Core module only | Skipped | ImageMagick CLI (`engine: "imagemagick"`) |
| `govips` imported, missing `CGO_ENABLED=1` or `-tags=govips` | Skipped | **Silent fallback** to ImageMagick CLI (`engine: "imagemagick"`) |
| `govips` imported + `CGO_ENABLED=1` + `-tags=govips` + `libvips` | Skipped | In-process `govips`/`libvips` (`engine: "govips"`) |

## Verification

Always verify which backend ran—because missing activation flags do **not** produce an error!

Inspect `result.Metadata["identify"]`:
- In JSON output: check `"engine": "govips"` (not `"imagemagick"`).
- In Go:
  ```go
  meta, ok := result.Metadata[indexer.NameIdentify].(indexer.IdentifyMetadata)
  // Expect ok == true && meta.Engine == "govips"
  ```

## Key Differences from `yarax`

| Aspect | `govips` | `yarax` |
|---|---|---|
| Config section | `[Indexer.ImageMagick] enabled = true` | `[Indexer.YaraX] enabled = true` |
| Build tag | `-tags=govips` (with `CGO_ENABLED=1`) | `-tags=yarax` (with `CGO_ENABLED=1`) |
| Missing provider behavior | **Silent fallback** to ImageMagick CLI | Returns `ErrYaraXCgoRequired` |
| Native dependency | `libvips` 8.14+ (`pkg-config: vips`) | `yara_x_capi` (`pkg-config: yara_x_capi`) |

## Known Caveats & Troubleshooting

1. **Silent fallback to ImageMagick**: Double-check all three requirements: blank import present, `CGO_ENABLED=1`, and `-tags=govips`.
2. **Deprecated `util.OptimizeConfig`**: Do **not** call `util.OptimizeConfig` when running `govips` without ImageMagick binaries installed—it probes for `convert` and `identify` on disk and sets `ImageMagick.Enabled = false` if missing. `util.InitIndexer` does not call `OptimizeConfig`.
3. **Local repository development (`go.work`)**: `go.work` only contains `use .`. To build or test `./govips` against local core changes:
   - Temporarily add a `replace` directive in `govips/go.mod` or run `go work use ./govips`.
   - Run tests inside `govips/`: `CGO_ENABLED=1 go test -tags=govips ./...`
4. **`pkg-config` cannot find `vips`**: Verify `pkg-config --modversion vips` works and set `PKG_CONFIG_PATH` if needed.
5. **Runtime shared library error**: Ensure `libvips` runtime libraries are on `PATH` (Windows), `LD_LIBRARY_PATH` (Linux), or `DYLD_LIBRARY_PATH` (macOS).
6. **Outdated `VipsMetadata` / `FullMagickResult` references**: Both backends now emit `indexer.IdentifyMetadata` (with `govips.IdentifyMetadata` as a type alias).
