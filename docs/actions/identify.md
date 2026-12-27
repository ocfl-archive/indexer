# ImageMagick Action (`identify`)

The `identify` action validates image files, identifies specific graphic formats, and extracts technical properties (dimensions, colorspace, format profiles, and multi-frame geometries) using ImageMagick's `identify` and `convert` tools by default.

An optional in-process implementation backed by [`govips`](https://github.com/davidbyttow/govips) (`libvips`) is provided in the separate `github.com/ocfl-archive/indexer/v3/govips` module, analogous to the optional `yarax` module.

---

## Optional In-Process Module (`govips` / `libvips`)

By default (without importing the optional module, or without CGO and the `govips` build tag), `NewActionIdentifyV2` uses the ImageMagick CLI implementation (`engine: "imagemagick"`).

To replace the ImageMagick CLI backend with the in-process `govips`/`libvips` engine (`engine: "govips"`):

### 1. Install Native Prerequisites

`govips` compiles against `libvips` via CGO and `pkg-config`. Install a C compiler, `pkg-config`, and the `libvips` 8.14+ development libraries:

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
  Install `mingw-w64-x86_64-gcc`, `mingw-w64-x86_64-pkgconf`, and `mingw-w64-x86_64-vips`, and ensure the MSYS2 MinGW `bin` directory is on `PATH`.

Verify that `pkg-config` can locate `libvips`:

```bash
pkg-config --modversion vips
```

### 2. Add Matching Module Versions

`govips` lives in a separate Go module (`github.com/ocfl-archive/indexer/v3/govips`) and must be released and pinned at the same version as the core module (replace `vX.Y.Z` with the matching release tag):

```bash
go get github.com/ocfl-archive/indexer/v3@vX.Y.Z
go get github.com/ocfl-archive/indexer/v3/govips@vX.Y.Z
```

### 3. Blank-Import the Module

Import `govips` in your application's `main` package (or the package that initializes the indexer) so its `init()` function registers the provider via `indexer.RegisterImageMagickActionProvider`:

```go
import _ "github.com/ocfl-archive/indexer/v3/govips"
```

### 4. Build with CGO and the `govips` Build Tag

```bash
CGO_ENABLED=1 go build -tags=govips .
```

If `libvips` is installed outside standard system paths, set `PKG_CONFIG_PATH` during the build (so `pkg-config` finds `vips.pc`) and `LD_LIBRARY_PATH` (Linux) / `DYLD_LIBRARY_PATH` (macOS) at runtime.

### 5. Keep ImageMagick Enabled in Configuration

The `govips` provider hooks into `NewActionIdentifyV2`, so keep `[Indexer.ImageMagick]` enabled in `indexer.toml` (or `ImageMagick.Enabled = true` in Go). The CLI-specific fields `identify`, `convert`, and `wsl` are ignored by `NewActionIdentifyGoVips`.

```toml
[Indexer.ImageMagick]
enabled = true
timeout = "480s"
online = true
```

> **Important**: Unlike `yarax` (which returns `ErrYaraXCgoRequired` when enabled without a registered provider), a missing `govips` provider does **not** return an error. If the blank import, `CGO_ENABLED=1`, or `-tags=govips` is missing, `NewActionIdentifyV2` silently falls back to the ImageMagick CLI implementation. Verify that `govips` is active by checking `metadata.identify.engine == "govips"` in the output.
>
> **Deprecated `util.OptimizeConfig`**: Do not rely on `util.OptimizeConfig` when using `govips` without ImageMagick installed, because `OptimizeConfig` still checks for the `convert` and `identify` executables and sets `ImageMagick.Enabled = false` if they are missing. `util.InitIndexer` does not call `OptimizeConfig` automatically.
>
> **Local repository development**: `go.work` only includes the core module (`.`). When developing or testing `govips` against local core changes, add a temporary `replace` directive in `govips/go.mod` or include `./govips` in your local workspace (`go work use ./govips`), and run tests with `CGO_ENABLED=1 go test -tags=govips ./...`.

### Behavior Matrix

| Build setup | `[Indexer.ImageMagick] enabled = false` | `[Indexer.ImageMagick] enabled = true` |
|---|---|---|
| Core module only | Skipped | Uses ImageMagick CLI (`engine: "imagemagick"`) |
| `govips` imported, without `CGO_ENABLED=1` and `-tags=govips` | Skipped | Silently falls back to ImageMagick CLI (`engine: "imagemagick"`) |
| `govips` imported, with `CGO_ENABLED=1`, `-tags=govips`, and `libvips` | Skipped | Uses in-process `govips`/`libvips` (`engine: "govips"`) |

When `govips` is enabled, `ResultV2.Metadata["identify"]` stores the shared `indexer.IdentifyMetadata` struct (aliased as `govips.IdentifyMetadata`) with `engine: "govips"`.

---

## Overview

ImageMagick provides deep raster and vector graphic inspection. The `identify` action (implemented in `ActionIdentifyV2`) parses ImageMagick's JSON output to extract precise geometry, canvas offsets, color depths, compression types, and embedded profiles across single and multi-page images (e.g. TIFF, GIF animations, PDF frames).

### Key Capabilities
- **Capability Flags**: `ACTFILEHEAD | ACTSTREAM` (and `ACTALLPROTO` in `online` mode)
- **JSON Metadata Parsing**: Reads ImageMagick structured `-format "%[json:]"` output into `MagickResult` models.
- **Embedded MIME DB**: Matches MIME types and acronym extensions via embedded ImageMagick `mime.xml` data.
- **Multi-Frame Analysis**: Extracts individual frame dimensions and page count for multi-layer/multi-page files.
- **Default Priority Weight**: `50`

---

## Execution Flow

```mermaid
flowchart TD
    A[Image Stream / File] --> B{CanHandle Image MIME or Extension?}
    B -->|No| C[Skip Action]
    B -->|Yes| D[Construct identify Command with JSON format]
    D --> E{Input Source}
    E -->|Stream| F[Pipe image stream via stdin: identify -]
    E -->|File| G[Pass filepath: identify filename]
    F --> H[Execute ImageMagick Process]
    G --> H
    H --> I[Parse JSON into MagickResult / Geometry structures]
    I --> J[Extract Width, Height, Depth, ColorSpace]
    J --> K[Map Format Acronym to Standard MIME]
    K --> L[Populate ResultV2 Width, Height, Metadata]
```

---

## Configuration

In `indexer.toml`, configure the `[Indexer.ImageMagick]` section:

```toml
[Indexer.ImageMagick]
enabled = true
identify = "identify" # Path to identify executable (or magick identify)
convert = "convert"   # Path to convert executable
wsl = false           # Set to true if executable runs inside WSL
timeout = "480s"      # Subprocess timeout
online = true         # Allow remote URL image sources
```

### Configuration Fields

| Parameter | Type | Default | Description |
|---|---|---|---|
| `enabled` | `bool` | `true` | Enables or disables ImageMagick analysis. |
| `identify` | `string` | `"identify"` | Path or executable command for `identify`. |
| `convert` | `string` | `"convert"` | Path or executable command for `convert`. |
| `wsl` | `bool` | `false` | When `true`, executes ImageMagick tools via WSL on Windows. |
| `timeout` | `config.Duration` | `"480s"` | Maximum execution time allowed for processing an image. |
| `online` | `bool` | `false` | Enables processing of online/remote HTTP/HTTPS image sources. |

---

## Output Structure

The action populates `ResultV2`:

- `Width`: Primary width in pixels of image (or first/largest frame).
- `Height`: Primary height in pixels of image (or first/largest frame).
- `Mimetype` / `Mimetypes`: Appended with detected graphic MIME type.
- `Metadata["identify"]`: Stores the shared `indexer.IdentifyMetadata` struct (aliased as `govips.IdentifyMetadata`), emitted by both backends:
  - `engine`: `"imagemagick"` or `"govips"`.
  - `format`, `originalFormat`, `mimeType`, `loader`: Detected graphic format and MIME metadata.
  - `width`, `height`, `pageHeight`, `pages`, `pageDelay`, `loop`, `offsetX`, `offsetY`: Image and multi-frame geometry.
  - `bands`, `bandFormat`, `depth`, `colorspace`, `coding`, `resX`, `resY`, `resolutionUnit`, `orientation`, `compression`, `quality`, `gamma`: Color, resolution, and encoding properties.
  - `hasAlpha`, `hasProfile`, `hasExif`, `hasICCProfile`, `hasIPTC`, `hasXMP`, `iccProfileSize`, `exif`, `xmp`: Embedded metadata flags and normalized EXIF/XMP payloads.
  - `frames`: Array of per-frame `Geometry` objects for multi-frame images (populated by the ImageMagick CLI backend).
  - `fields`: Sorted list of raw `libvips` metadata fields (populated by the `govips` backend).
