---
name: indexer-yarax
description: Step-by-step instructions to enable, build, configure, write rules for, and troubleshoot the optional in-process YARA-X module in ocfl-archive/indexer v3.
---

# Enabling & Using YARA-X in `ocfl-archive/indexer/v3`

Use this skill whenever the user wants to activate, build, configure, write rules for, or debug the optional in-process YARA-X engine (`github.com/ocfl-archive/indexer/v3/yarax`).

## Prerequisites & Activation

1. **Install native `yara_x_capi` library**:
   - Install `yara_x_capi` matching the Go binding version (`github.com/VirusTotal/yara-x/go v1.25.0` in `yarax/go.mod`) and ensure `pkg-config` can discover `yara_x_capi.pc`.
   - If installed outside standard paths, set `PKG_CONFIG_PATH` during build and `LD_LIBRARY_PATH` (Linux) / `DYLD_LIBRARY_PATH` (macOS) at runtime.

2. **Add matching module versions** (replace `vX.Y.Z` with the same release tag):
   ```bash
   go get github.com/ocfl-archive/indexer/v3@vX.Y.Z
   go get github.com/ocfl-archive/indexer/v3/yarax@vX.Y.Z
   ```

3. **Blank-import the module** in your `main` package (not imported by `cmd/identify/main.go` by default):
   ```go
   import _ "github.com/ocfl-archive/indexer/v3/yarax"
   ```

4. **Build with CGO and the `yarax` build tag**:
   ```bash
   CGO_ENABLED=1 go build -tags=yarax .
   # Together with govips:
   CGO_ENABLED=1 go build -tags=govips,yarax .
   ```

## Configuration (`indexer.toml`)

```toml
[Indexer.YaraX]
enabled = true
rulesfiles = [
    "/etc/indexer/rules/*.yar",
    "/etc/indexer/rules/compiled_set.yrc"
]
fastscan = false
timeout = "10s"
maxmatchesperpattern = 1000
streamsize = 67108864 # Defined in ConfigYaraX; currently not forwarded by util.InitIndexer
```

## Behavior Matrix

| Build setup | `enabled = false` | `enabled = true` |
|---|---|---|
| Core module only | Runs normally (skipped) | Returns `ErrYaraXCgoRequired` |
| `yarax` imported, without `CGO_ENABLED=1` and `-tags=yarax` | Runs normally (skipped) | Returns `ErrYaraXCgoRequired` |
| `yarax` imported + `CGO_ENABLED=1` + `-tags=yarax` + `yara_x_capi` | Runs normally (skipped) | Initializes and runs YARA-X |

## Writing Rules for `indexer`

The `yarax` action extracts standardized metadata keys from matching rules into `ResultV2`:

| Rule `meta` key | Target in `ResultV2` |
|---|---|
| `mime`, `mimetype` | `ResultV2.Mimetypes` (deduplicated) |
| `pronom` | `ResultV2.Pronoms` |
| `type` | `ResultV2.Type` |
| `subtype` | `ResultV2.Subtype` |

All rule matches (including custom `meta` keys, tags, namespaces, and pattern offsets) are stored in `ResultV2.Metadata["yarax"]` as `[]YaraXRuleMatch`.

```yara
rule CustomArchiveFormat {
    meta:
        description = "Detects proprietary archive container"
        mime = "application/x-custom-archive"
        pronom = "fmt/9999"
        type = "archive"
        subtype = "custom-v1"
    strings:
        $magic = { 50 4B 03 04 14 00 08 00 }
    condition:
        $magic at 0
}
```

## Optimization & Local Development

- **Precompiled rules (`.yrc`)**: Compile large rule sets ahead of time with `yr compile` to reduce startup time; `.yrc` vs `.yar` is auto-detected by extension.
- **Fast scan**: Set `fastscan = true` when only rule hits (not exhaustive match offsets) are needed.
- **Always close the indexer**: `defer closer.Close()` releases the YARA-X scanner pool.
- **Local repository development (`go.work`)**: `go.work` only includes `.`. Use a temporary `replace` directive in `yarax/go.mod` or `go work use ./yarax` when testing against local core changes.
