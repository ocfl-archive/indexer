# Configuration Reference

This guide provides a comprehensive reference for the `indexer` configuration file format (`indexer.toml`).

---

## Configuration Overview

The configuration is structured into core server/streaming settings and an `[Indexer]` block defining individual actions and format cascade rules.

```mermaid
graph LR
    Config["indexer.toml"] --> Root["Root Server & Stream Config"]
    Config --> Indexer["[Indexer] Action Config"]
    Indexer --> MR["[Indexer.MimeRelevance]"]
    Indexer --> SF["[Indexer.Siegfried]"]
    Indexer --> YARAX["[Indexer.YaraX]"]
    Indexer --> XML["[Indexer.XML]"]
    Indexer --> JSON["[Indexer.JSON]"]
    Indexer --> CS["[Indexer.Checksum]"]
    Indexer --> FF["[Indexer.FFMPEG]"]
    Indexer --> IM["[Indexer.ImageMagick]"]
    Indexer --> TK["[Indexer.Tika]"]
    Indexer --> AV["[Indexer.clamav]"]
    Indexer --> NSRL["[Indexer.nsrl]"]
    Indexer --> EXT["[[Indexer.External]]"]
```

---

## Root Options

| Parameter | Type | Default | Description |
|---|---|---|---|
| `headersize` | `int` | `100000` | Number of header bytes buffered for initial sniffing and identification. |
| `headertimeout` | `string` | `"100s"` | Timeout for reading the header stream. |
| `forcedownload` | `string` | `"^image/.*$"` | Regex of MIME types forced to download if remote source cannot be streamed. |
| `maxdownloadsize` | `int64` | `4294967295` | Maximum download size in bytes (4GB default). |
| `tempdir` | `string` | `"/tmp"` | Temporary directory used when streams spill to disk. |
| `logfile` | `string` | `""` | File path for primary application logs (empty logs to stdout). |
| `loglevel` | `string` | `"INFO"` | Log level: `DEBUG`, `INFO`, `NOTICE`, `WARNING`, `ERROR`, `CRITICAL`. |
| `accesslog` | `string` | `""` | File path for HTTP access log. |
| `addr` | `string` | `"localhost:8000"` | Listen address for server mode. |
| `jwtkey` | `string` | `""` | Shared secret key for JWT token verification. |
| `jwtalg` | `[]string` | `["HS256"]` | Allowed JWT signing algorithms. |

---

## Action Configurations

### 1. `[Indexer.MimeRelevance]`
Assigns relative weights to MIME types to resolve ambiguities. Higher weights take precedence when selecting the primary `ResultV2.Mimetype`.

```toml
[Indexer.MimeRelevance.1]
regexp = "^application/octet-stream$"
weight = 1

[Indexer.MimeRelevance.2]
regexp = "^text/plain$"
weight = 3

[Indexer.MimeRelevance.3]
regexp = "^.+/x-.+"
weight = 80
```

---

### 2. `[Indexer.Siegfried]`
Configures PRONOM signature identification.

```toml
[Indexer.Siegfried]
enabled = true
signature = "" # Path to .sig file, or "" to use embedded signature
streamsize = 67108864 # 64MB buffer

[Indexer.Siegfried.MimeMap]
"fmt/134" = "audio/mp3"
"x-fmt/92" = "image/psd"

[Indexer.Siegfried.TypeMap."fmt/483"]
Type = "text"
Subtype = "epub"
```

---

### 3. `[Indexer.YaraX]`
Configures optional in-process YARA-X rule matching and pattern-based format identification.

#### Without YARA-X (default)
Leave `[Indexer.YaraX]` out of your config or keep `enabled = false` (the default in `data/default.toml` and `configs/indexer.toml`). In this mode:
- You do **not** need to import `github.com/ocfl-archive/indexer/v3/yarax`.
- You do **not** need CGO, the `yarax` build tag, or the native `yara_x_capi` library.
- `InitIndexer` skips YARA-X initialization and does **not** return `ErrYaraXCgoRequired`.

#### With YARA-X
Setting `enabled = true` requires the optional `github.com/ocfl-archive/indexer/v3/yarax` module and native build/runtime prerequisites:
1. Blank-import the optional module in your application's `main` package:
   `import _ "github.com/ocfl-archive/indexer/v3/yarax"`
2. Build with CGO enabled and the `yarax` build tag:
   `CGO_ENABLED=1 go build -tags=yarax .`
3. Install the native `yara_x_capi` library matching the Go binding version (`github.com/VirusTotal/yara-x/go v1.25.0` in `yarax/go.mod`) and make its `pkg-config` metadata discoverable.
4. If `yara_x_capi` is installed outside standard system paths, set `PKG_CONFIG_PATH` when building (so `pkg-config` finds `yara_x_capi.pc`) and `LD_LIBRARY_PATH` at runtime (so the loader finds `libyara_x_capi.so`).

> **Note**: A build tag alone does not link the optional provider. Whenever `enabled = true` is configured without a registered provider (missing blank import, `CGO_ENABLED=0`, or missing `-tags=yarax`), `InitIndexer` returns `ErrYaraXCgoRequired`. See the [Go API guide](api.md#enable-optional-yara-x-support) and [YARA-X action reference](actions/yarax.md) for full setup details.
>
> **Local repository development**: `go.work` only includes the core module (`.`). When building or testing the optional `yarax` module against local core changes, explicitly point it to the local core module (for example with a temporary `replace` directive).

#### Behavior Matrix

| Build setup | `enabled = false` | `enabled = true` |
|---|---|---|
| Core module only | Runs normally without YARA-X | Returns `ErrYaraXCgoRequired` |
| Optional module imported, without `CGO_ENABLED=1` and `-tags=yarax` | Runs normally without YARA-X | Returns `ErrYaraXCgoRequired` |
| Optional module imported, with `CGO_ENABLED=1`, `-tags=yarax`, and `yara_x_capi` | Runs normally (YARA-X skipped) | Initializes and runs YARA-X |

```toml
[Indexer.YaraX]
# Set to true only when built with the optional yarax module (CGO + -tags=yarax + yara_x_capi).
enabled = false
rulesfiles = [
    "/etc/indexer/rules/*.yar",
    "/etc/indexer/rules/compiled.yrc"
]
fastscan = false
timeout = "10s"
maxmatchesperpattern = 1000
streamsize = 67108864 # Currently not forwarded by util.InitIndexer
```

#### Parameters

| Parameter | Type | Default | Description |
|---|---|---|---|
| `enabled` | `bool` | `false` | Enables or disables YARA-X scanning. Keep `false` when building without the optional `yarax` module. |
| `rulesfiles` | `[]string` | `[]` | Paths or glob patterns to YARA-X rule files (`.yar`, `.yara`, or precompiled `.yrc`). |
| `compiled` | `bool` | `false` | Optional/deprecated; rule format is auto-detected from the file extension (`.yar`/`.yrc`). |
| `fastscan` | `bool` | `false` | Stops matching a pattern after its first hit to improve scan speed. |
| `timeout` | `duration` | `"0s"` | Maximum duration per scan (`"0s"` means no timeout). |
| `maxmatchesperpattern` | `int` | `0` | Maximum number of match records kept per pattern (`0` means unlimited). |
| `streamsize` | `int` | `67108864` | Stream buffer limit in bytes defined in `ConfigYaraX` (note: `util.InitIndexer` does not currently forward this field to `NewActionYaraXFromFiles`). |

---

### 4. `[Indexer.XML]`
Configures streaming XML root/namespace matching.

```toml
[Indexer.XML]
enabled = true

[Indexer.XML.Format.mets]
Element = "mets:mets"
Regexp = true
Attributes."xmlns:mets" = "^https?://www.loc.gov/METS/?$"
Type = "metadata"
Subtype = "METS"
Mime = "application/xml"
Pronom = "fmt/917"
```

---

### 5. `[Indexer.JSON]`
Configures JSON schema identification based on required and candidate fields.

```toml
[Indexer.JSON]
enabled = true

[Indexer.JSON.Format.geojson]
mandatoryfields = ["type", "features"]
optionalfields = ["bbox", "crs"]
numoptionals = 0
pronom = "fmt/817"
mime = "application/geo+json"
type = "vector"
subtype = "geojson"
```

---

### 6. `[Indexer.Checksum]`
Configures multi-algorithm checksum calculations.

```toml
[Indexer.Checksum]
enabled = true
digest = ["sha512", "sha256", "md5"]
```

---

### 7. `[Indexer.FFMPEG]`
Configures audio/video metadata extraction with `ffprobe`.

```toml
[Indexer.FFMPEG]
enabled = true
ffprobe = "ffprobe"
wsl = false
timeout = "25s"
online = true

[[Indexer.FFMPEG.Mime]]
video = true
audio = true
format = "mov,mp4,m4a,3gp,3g2,mj2"
mime = "video/mp4"
```

---

### 8. `[Indexer.ImageMagick]`
Configures image metadata, frame inspection, and geometry extraction. By default this runs the external ImageMagick CLI (`identify`/`convert`); optionally, it can run in-process via the separate `github.com/ocfl-archive/indexer/v3/govips` (`libvips`) module.

#### Without `govips` (default)
Use the core module only (or build without CGO / `-tags=govips`). In this mode:
- `NewActionIdentifyV2` executes ImageMagick (`convert` / `identify`) as a subprocess.
- You do **not** need `libvips`, CGO, or the `govips` build tag.
- `ResultV2.Metadata["identify"].engine` is `"imagemagick"`.

#### With `govips` (`libvips`)
To run image identification in-process without spawning ImageMagick subprocesses:
1. Keep `[Indexer.ImageMagick] enabled = true` (the `identify`, `convert`, and `wsl` fields are ignored by `govips`).
2. Add the optional module at the same release version as the core module:
   `go get github.com/ocfl-archive/indexer/v3/govips@vX.Y.Z`
3. Blank-import it in your application's `main` package:
   `import _ "github.com/ocfl-archive/indexer/v3/govips"`
4. Install `libvips` 8.14+ development headers, a C compiler, and `pkg-config`, and build with:
   `CGO_ENABLED=1 go build -tags=govips .`
5. If `libvips` is installed outside standard system paths, set `PKG_CONFIG_PATH` during build and `LD_LIBRARY_PATH` (Linux) / `DYLD_LIBRARY_PATH` (macOS) at runtime.

> **Note**: Unlike `yarax`, omitting the blank import, `CGO_ENABLED=1`, or `-tags=govips` does **not** return an error—`NewActionIdentifyV2` silently falls back to the ImageMagick CLI. Check `metadata.identify.engine` (`"govips"` vs `"imagemagick"`) to confirm which backend ran. See the [Go API guide](api.md#enable-optional-govips-libvips-support) and [Identify action reference](actions/identify.md) for full setup details.
>
> **Deprecated `util.OptimizeConfig`**: Calling `util.OptimizeConfig` checks for the `convert`/`identify` binaries and disables `ImageMagick.Enabled` if they are missing, even when `govips` is compiled in. `util.InitIndexer` does not call `OptimizeConfig`.

#### Behavior Matrix

| Build setup | `enabled = false` | `enabled = true` |
|---|---|---|
| Core module only | Skipped | Uses ImageMagick CLI (`engine: "imagemagick"`) |
| Optional module imported, without `CGO_ENABLED=1` and `-tags=govips` | Skipped | Silently falls back to ImageMagick CLI (`engine: "imagemagick"`) |
| Optional module imported, with `CGO_ENABLED=1`, `-tags=govips`, and `libvips` | Skipped | Initializes and runs in-process `govips`/`libvips` (`engine: "govips"`) |

```toml
[Indexer.ImageMagick]
enabled = true
identify = "identify" # Ignored when built with govips
convert = "convert"   # Ignored when built with govips
wsl = false           # Ignored when built with govips
timeout = "480s"
online = true
```

---

### 9. `[Indexer.Tika]`
Configures Apache Tika metadata and full-text extraction endpoints.

```toml
[Indexer.Tika]
enabled = true
online = true
timeout = "15s"
addressmeta = "http://localhost:9998/rmeta/text"
addressfulltext = "http://localhost:9998/tika"
regexpmimemeta = "^."
regexpmimemetanot = "^(audio|video|image)/"
regexpmimefulltext = "^(application/pdf|text/)"
regexpmimefulltextnot = "^(audio|video|image)/"
```

---

### 10. `[Indexer.clamav]`
Configures ClamAV antivirus scanning.

```toml
[Indexer.clamav]
enabled = true
clamscan = "/usr/bin/clamdscan"
wsl = false
timeout = "15s"
```

---

### 11. `[Indexer.nsrl]`
Configures NIST NSRL hash lookup using BadgerDB.

```toml
[Indexer.nsrl]
enabled = false
badger = "/var/data/indexer/nsrl_badger"
```

---

### 12. `[[Indexer.External]]`
Registers external microservices or webhooks.

```toml
[[Indexer.External]]
name = "validateimage"
address = "http://localhost:8083/validateimage/[[PATH]]"
calltype = "EACTURL"
mimetype = "^image/.*"
ActionCapabilities = ["ACTFILE"]
```

---

## Minimal Working Example (`minimal.toml`)

```toml
[Indexer]
[Indexer.Siegfried]
enabled = true
signature = ""

[Indexer.Checksum]
enabled = true
digest = ["sha256", "md5"]

[Indexer.XML]
enabled = true

[Indexer.JSON]
enabled = true
```
