---
name: indexer-configuration
description: Complete indexer.toml configuration reference for ocfl-archive/indexer v3, including root options, MimeRelevance weighting, and all action sections (including optional govips and yarax behavior).
---

# Configuring `ocfl-archive/indexer/v3` (`indexer.toml`)

Use this skill when creating, modifying, validating, or debugging `indexer.toml` files or `indexer.Config` structs.

## Minimal Working Configuration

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

Load a TOML file in Go using `util.LoadConfig(tomlBytes)` (`pkg/util/config.go`).

## Root Options

| Parameter | Type | Default | Description |
|---|---|---|---|
| `headersize` | `int` | `100000` | Header bytes buffered for initial sniffing and identification. |
| `headertimeout` | `string` | `"100s"` | Timeout for reading the header stream. |
| `forcedownload` | `string` | `"^image/.*$"` | Regex of MIME types forced to download if remote source cannot be streamed. |
| `maxdownloadsize` | `int64` | `4294967295` | Maximum download size in bytes (4 GB). |
| `tempdir` | `string` | `"/tmp"` | Temporary directory when streams spill to disk. |
| `logfile` | `string` | `""` | Log file path (empty logs to stdout). |
| `loglevel` | `string` | `"INFO"` | `DEBUG`, `INFO`, `NOTICE`, `WARNING`, `ERROR`, `CRITICAL`. |
| `accesslog` | `string` | `""` | HTTP access log path. |
| `addr` | `string` | `"localhost:8000"` | Listen address in server mode. |
| `jwtkey` | `string` | `""` | Shared secret for JWT verification. |
| `jwtalg` | `[]string` | `["HS256"]` | Allowed JWT signing algorithms. |

## Action Sections

### `[Indexer.MimeRelevance]`

Controls priority weighting when resolving the primary `ResultV2.Mimetype`. Weights `< 100` rate down generic types; weights `> 100` rate up specific types; default is `100`.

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

### `[Indexer.Siegfried]`

```toml
[Indexer.Siegfried]
enabled = true
signature = ""        # "" or "internal" uses embedded default.sig
streamsize = 67108864 # 64 MB buffer

[Indexer.Siegfried.MimeMap]
"fmt/134" = "audio/mp3"

[Indexer.Siegfried.TypeMap."fmt/483"]
Type = "text"
Subtype = "epub"
```

### `[Indexer.YaraX]` (Optional Native Module)

Keep `enabled = false` unless built with the optional `github.com/ocfl-archive/indexer/yarax/v3` module (`CGO_ENABLED=1`, `-tags=yarax`, blank import, and `yara_x_capi`). Enabling it without the provider causes `InitIndexer` to return `ErrYaraXCgoRequired`.

```toml
[Indexer.YaraX]
enabled = false
rulesfiles = ["/etc/indexer/rules/*.yar", "/etc/indexer/rules/compiled.yrc"]
fastscan = false
timeout = "10s"
maxmatchesperpattern = 1000
streamsize = 67108864 # Defined in ConfigYaraX; currently not forwarded by util.InitIndexer
```

See skill **`indexer-yarax`** for full activation steps.

### `[Indexer.ImageMagick]` (ImageMagick CLI or Optional `govips` / `libvips`)

```toml
[Indexer.ImageMagick]
enabled = true
identify = "identify" # Ignored when built with govips
convert = "convert"   # Ignored when built with govips
wsl = false           # Ignored when built with govips
timeout = "480s"
online = true
```

- **Default (without `govips`)**: Spawns ImageMagick CLI (`identify`/`convert`); emits `metadata.identify.engine = "imagemagick"`.
- **With `govips`**: Keep `enabled = true`. When `github.com/ocfl-archive/indexer/govips/v3` is blank-imported and built with `CGO_ENABLED=1 -tags=govips`, `NewActionIdentifyV2` uses in-process `libvips` and emits `metadata.identify.engine = "govips"`.
- **Silent fallback**: Missing blank import, `CGO_ENABLED=1`, or `-tags=govips` does **not** return an error—it silently falls back to ImageMagick CLI.
- **Deprecated `util.OptimizeConfig`**: Do **not** call `util.OptimizeConfig` when running `govips` without ImageMagick installed, as it still probes for `convert`/`identify` and sets `ImageMagick.Enabled = false` if missing. `util.InitIndexer` does not call `OptimizeConfig`.

See skill **`indexer-govips`** for full activation steps.

### `[Indexer.XML]`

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

### `[Indexer.JSON]`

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

### `[Indexer.Checksum]`

```toml
[Indexer.Checksum]
enabled = true
digest = ["sha512", "sha256", "md5"]
```

### `[Indexer.FFMPEG]`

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

### `[Indexer.Tika]`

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

### `[Indexer.clamav]`

```toml
[Indexer.clamav]
enabled = true
clamscan = "/usr/bin/clamdscan"
wsl = false
timeout = "15s"
```

### `[Indexer.nsrl]`

```toml
[Indexer.nsrl]
enabled = false
badger = "/var/data/indexer/nsrl_badger"
```

### `[[Indexer.External]]`

```toml
[[Indexer.External]]
name = "validateimage"
address = "http://localhost:8083/validateimage/[[PATH]]"
calltype = "EACTURL"
mimetype = "^image/.*"
ActionCapabilities = ["ACTFILE"]
```
