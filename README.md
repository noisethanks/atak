# ATAK — Anomaly Texture Analysis Kit

> Texture compression and backup utility for S.T.A.L.K.E.R. Anomaly modlists.

![ATAK screenshot](atak.png)
![Compression results](results.png)

S.T.A.L.K.E.R. Anomaly and its modpacks represent a labor of love by hundreds of modders, culminating in a unique and memorable gaming experience. However, the ecosystem ships many texture assets uncompressed. On hardware with limited VRAM, this causes stuttering, hitching, and outright crashes during gameplay. ATAK compresses those textures to BCn block compression formats, dramatically reducing VRAM pressure with minimal visual difference.

Works with GAMMA, EFP, and any Anomaly-based modpack.

As of 0.3.0, atak now ships with a second backend option, our fork of AMD compressonator with Richard Geldreich's excellent BC7 encoder. This backend boasts slightly higher quality output than texconv and 20x-200x faster. It's CPU only with SIMD acceleration. It's the default, and we highly recommend it. For GPU accelerated compression on Windows only, switch to texconv.
- https://github.com/richgel999/bc7enc_rdo
- https://github.com/noisethanks/compressonator

---

## Download

Grab the latest binary for your platform from [Releases](https://github.com/noisethanks/atak/releases):

| Platform | File |
|---|---|
| Linux x86-64 | `atak-vX.X.X-linux-x64.tar.gz` |
| Windows x86-64 | `atak-vX.X.X-windows-x64.zip` |
| macOS Apple Silicon | `atak-vX.X.X-macos-arm64.tar.gz` |
| macOS Intel | `atak-vX.X.X-macos-x64.tar.gz` |

No installation required.

**Linux / macOS:**
```bash
tar -xzf atak-vX.X.X-linux-x64.tar.gz
chmod +x atak-linux
./atak-linux
```

**Windows:** Extract the zip, run `atak-windows.exe` in Windows Terminal or PowerShell.

---

## First time? Start here.

ATAK defaults to **Mod Output Mode** — a non-destructive workflow that outputs compressed textures to a separate MO2 mod folder instead of modifying your originals. This is the recommended approach.

**Setup:**
1. Launch ATAK and go to **Settings**
2. Set your MO2 `modlist.txt` path
3. Set output mod name (default: `ATAK`)
4. Go to **Backup Manager** and create a backup — still recommended as a safety net
5. Go to **Scan & Compress** and press **[r]** to compress everything
6. Add the output folder (e.g. `mods/ATAK/`) as a mod in MO2
7. Place it at the **highest priority** of your load order and enable it

**To compress in-place instead** (replaces original files — make a backup first):
Disable Mod Output Mode in Settings. Then follow the backup-first workflow below.

**In-place workflow:**
1. Go to **Backup Manager** — create a backup first, always
2. Go to **Scan & Compress**
3. Press **[m]** to compress a single mod first — verify it looks right in game
4. If happy, press **[r]** to compress everything
5. If something looks wrong, restore from backup

- Cancelling a compression job deletes the in-progress file — originals untouched
- Mod Output Mode without a valid modlist.txt will show 0 textures — check Settings if this happens

---
## Tips

### Compatibility

- ATAK was tested with G.A.M.M.A but should support most mods and mod packs. Feel free to report any bugs in the issue tracker.
- Texconv does not support GPU acceleration on Linux, and will likely take several hours to complete. I highly recommend using compressonator_bc7e instead.
- compressonator_bc7e is SIMD enabled and will very aggressively utilize your CPU cores. We highly reccomend killing background processes and setting your worker threads to 1-2.
- BC7 is compatible with the xray-monolith engine, but any block-compressed texture whose width or height is not a multiple of 4 is expensive to load. `d3dx11_43.dll` rounds those dimensions up, which forces a decode, resize and re-encode through Microsoft's 2010 reference encoder on first bind. For BC7 that costs seconds to minutes per texture and shows up as the game freezing when a UI window opens. UI art is authored at arbitrary sizes, so this lands on `textures/ui/` most often. ATAK now resizes those textures to a multiple of 4 during compression, which is the same resize the engine would do at load time, so BC7 is safe for UI profiles again.

### Backups

- Backup functionality isn't necessary in mod output mode, which leaves your original mods installations intact. We highly recommend making a backup before using in-line mode.
- Backup Compression level default is 1. Increasing it reduces your archive size by a few gigabytes, but will take much longer. YMMV.
- 7-Zip backup progress is sparse on large solid archives — the archive is growing even when the progress bar appears stuck

### Tuning
- The default profiles should satisfy most users, but can be tuned for your individual case.
- Users with less than 8GB VRAM budget can use downscaling to get even more VRAM savings.

- We recommend against downscaling AND using BC7. Replace 'BC7_UNORM' with 'BC3_UNORM'. It may introduce severe artifacting, but tinkering is encouraged.
- MIP chains clamp your VRAM usage to the Texture MIP bias setting.

### DirectX 9
- DirectX 9 does not support BC7. If you use DirectX 9, be sure to set every BC7_UNORM profile to BC3_UNORM.

- Keep reading for more details and advanced functionality.

## What it does

### Backup & Restore
- Create compressed LZMA archives of your full Anomaly mods directory
- Restore individual mods or your entire modlist from backup
- Verify archive integrity

### Mod Output Mode
Non-destructive compression that reads your MO2 `modlist.txt` to build a virtual filesystem — the same merged view MO2 presents to the game. Only the winning file for each texture path is compressed (respecting load order). Output goes to a single flat mod folder you add to MO2.

- Your original textures are never modified
- Incremental updates — rerun after adding mods, only new files are compressed
- Delete the output folder to force full recompression
- If scan shows 0 textures, check your modlist.txt path in Settings

### Scan & Compress
ATAK scans for uncompressed DDS textures and classifies them by type using filename patterns and directory paths. Only textures explicitly matched by a profile are compressed — nothing is touched blindly.

Default profiles cover the most common texture categories:

| Profile | Format | Detection method |
|---|---|---|
| Bump maps | BC7 | `_bump`, `_bump#`, `*nbump*`, `_normalbump` suffixes |
| Normal maps | BC5 | `_normal`, `_nm`, `_nrm`, `_norm` suffixes |
| Sights / Reticles | BC7 | `scope_reticles/`, `bonus_sights/`, `*crosshair*` |
| Scope textures | BC7 | `*scope*diff*`, `*scope*bump*`, `*lens_bump*`, `*/textures/wpn/scope_*` |
| UI / Icons | BC7 | `textures/ui/` path |
| Diffuse / color | BC7 | `_diff`, `_base`, `_col`, `_d` suffixes |
| Weapon textures | BC7 | `textures/wpn/`, `textures/rwap/` paths |
| Character / hands | BC7 | `textures/act/`, `textures/MK/` paths |
| Sky textures | BC7 | `textures/sky/` path |
| Terrain / detail | BC7 | `textures/terrain/`, `textures/detail/` paths |
| Items | BC7 | `textures/items/`, `textures/item/`, `textures/usable_items/` paths |
| Particle / FX | BC7 | `textures/semitone/` path |

Already-compressed textures (~24,000 in a typical G.A.M.M.A install) are detected and skipped automatically.

**Unmatched textures are never touched.** Files that don't match any profile are shown in scan results but excluded from compression. Add patterns to `profiles.json` to include them.

---

## Compression formats

ATAK uses BCn block compression — a GPU-native format that decompresses in hardware with no performance cost. The tradeoff is a small, usually imperceptible quality loss during the compression step.

| Format | Field value | Alpha | Quality | Size | Linux GPU | Best for |
|---|---|---|---|---|---|---|
| BC1 | `BC1_UNORM` | No | Good | 0.5 bpt | Yes | Opaque diffuse, environment |
| BC3 | `BC3_UNORM` | Yes | Good | 1 bpt | Yes | UI, general alpha textures |
| BC5 | `BC5_UNORM` | No | Excellent | 1 bpt | Yes | Two-channel normal maps only |
| BC7 | `BC7_UNORM` | Yes | Excellent | 1 bpt | No (CPU) | High quality diffuse, weapons |

*bpt = bytes per texel*

**BC5 is for two-channel normal maps only** — it is the best format for a texture that stores nothing but X and Y, and the wrong format for anything else, because a sampled BC5 texture returns 0 for blue and 1 for alpha. It costs the same 1 byte per texel as BC7, so there is no size reason to reach for it. Never set it on a profile that can match `_bump`.

**BC7 on Linux** is CPU-only with texconv — no GPU acceleration available. texconv encodes BC7 on the CPU and is slower than BC3; expect 40-60 minutes for large jobs. The compressonator-bc7e backend is CPU-only everywhere but 20x-200x faster, so it is the recommended backend. If you must use texconv on Linux, set profiles to BC3 for faster compression — that is a change from the shipped defaults, which use BC7 for every category. Quality difference is minimal at normal viewing distances.

**Mip chains:** ATAK resolves mip generation per file. World-texture profiles (`generateMips: true`) always get a full chain built with cubic filtering, letting the engine load lower-resolution versions for distant objects and reducing effective VRAM further. Fixed-size art profiles (`generateMips: false`) follow the source instead — a texture that shipped with mips keeps them, one that didn't stays single-level. This matters for flares and scope reticles: many ship a mip chain and flattening them makes them alias and read as the wrong shade in-game. To force the old always-strip behavior for `generateMips: false`, enable `stripMipsWhenDisabled` in Settings. Keep your in-game texture quality setting at High — lowering it on top of BCn compression will reduce visual quality unnecessarily.

---

## Configuration

Config lives at:
- **Linux:** `~/.config/atak/`
- **Windows:** `%AppData%\atak\`
- **macOS:** `~/Library/Application Support/atak/`

### config.json

```json
{
  "modsDir": "/path/to/Anomaly/mods",
  "backupDir": "/path/to/backups",
  "workerCount": 1,
  "backupLevel": 1,
  "scanExclusions": [".*", "downloads", "Downloads", "G.A.M.M.A. UI"],
  "modOutputMode": true,
  "modOutputName": "ATAK",
  "modlistPath": "/path/to/MO2/profiles/Default/modlist.txt",
  "stripMipsWhenDisabled": false
}
```

- `workerCount` — concurrent texconv/compressonator processes. Each worker pegs one CPU core. Default: 1
- `backupLevel` — 7-Zip compression level 1-9. Default: 1
- `scanExclusions` — directories to skip during scan. A plain name (`downloads`, `.*`) matches a directory or mod name anywhere; a path pattern (`*/textures/ui/SquareDOV`) matches a nested directory, using the same pattern syntax as the profile lists above. The matched directory and everything under it is skipped
- `modOutputMode` — non-destructive output mode. Default: true
- `modOutputName` — output mod folder name. Default: "ATAK"
- `modlistPath` — path to MO2 `modlist.txt`. Required when `modOutputMode` is true
- `stripMipsWhenDisabled` — when true, profiles with `generateMips: false` strip mips entirely, dropping any chain the source shipped. When false (default), such a source keeps its chain (see `generateMips` below). Never affects `generateMips: true`. Toggle in Settings ("Strip Mips When Disabled")

**Finding your modlist.txt:**
- Usually at `<MO2 install>/profiles/<Profile Name>/modlist.txt`
- In MO2: click the profile dropdown → "Open Profile Folder"

### profiles.json

Controls which textures get compressed and how. Created on first run from embedded defaults. Edit freely.

```json
{
  "minFileSizeBytes": 1024,
  "excludePatterns": ["fx_sun*", "fx_*", "lut_*", "*#small*", "*cube#*"],
  "profiles": [
    {
      "name": "Bump Maps",
      "format": "BC7_UNORM",
      "generateMips": true,
      "maxTextureSize": 0,
      "patterns": ["*_bump.*", "*_bump#.*"],
      "exclude": ["*scope*bump*", "*lens_bump*"]
    }
  ]
}
```

**Top-level fields:**
- `minFileSizeBytes` — skip files smaller than this. Default: 1024
- `excludePatterns` — glob patterns never compressed regardless of profile match. Matched against the filename, or against the full path when the pattern contains `/`. These run *before* profile matching, so an entry here always beats a profile pattern

**Per-profile fields:**
- `name` — display name in scan results
- `format` — compression format. See table above
- `generateMips` — mip-chain **policy**, not an on/off switch. `true` forces a full chain — use for world textures (diffuse, normals, weapons, terrain, sky) that minify with distance. `false` **preserves the source's own choice**: a source that shipped mips (many flares, scope reticles) keeps its chain, one that didn't (most flat UI art) stays single-level. Set the `stripMipsWhenDisabled` config option to make `false` strip unconditionally instead
- `maxTextureSize` — cap output resolution. `0` = no limit. Set to `1024` on sky/terrain profiles for 4GB VRAM cards. Textures smaller than this value are never scaled up to it. Block alignment is separate and can still round a dimension up by as much as 3 pixels
- `scalePercent` — downscale to this percentage of the source size. Integer 1-100, default 100 (no scaling). Applied before `maxTextureSize`. See [Low VRAM](#low-vram)
- `minTextureSize` — textures whose larger dimension is at or below this are never downscaled, by `scalePercent` or `maxTextureSize`. Default 0. Use it to protect small UI and icon textures
- `patterns` — glob patterns matched against filename or full path
- `exclude` — optional. A file matching this profile's `patterns` **and** its `exclude` is declined by this profile, and matching continues with later profiles. Use it to route exceptions elsewhere — Bump Maps declines `*scope*bump*` so scope lens bumps fall through to Scope Textures, which keeps every part of a scope under one profile. To drop a file outright, use the top-level `excludePatterns` instead

**Pattern syntax:**
- `*` matches any characters except `/`; `?` matches a single character except `/`
- Patterns without `/` match filename only: `*_bump.*` matches `rock_bump.dds`
- Patterns with `/` match full path: `*/textures/wpn/scope_*` matches `gamedata/textures/wpn/scope_30mm.dds`
- **A trailing `/*` is recursive** — it covers the whole subtree, not just direct children. `*/textures/ui/SquareDOV/*` also excludes `textures/ui/SquareDOV/nested/file.dds`. A bare trailing `/` means the same thing, so `*/textures/ui/SquareDOV/` is equivalent
- Matching is case-insensitive on all platforms
- **Order matters — first match wins.** Put specific patterns before general ones

---


## Low VRAM

Two per-profile fields in `profiles.json` shrink textures while ATAK compresses them. No default profile sets either one.

- `scalePercent` scales width and height.
- `minTextureSize` leaves any texture at or below that size (larger dimension) untouched.

`scalePercent` applies first, then `maxTextureSize` caps the result. BC formats then round each dimension to a multiple of 4: up by default, or down when rounding up would pass `maxTextureSize`. Scaling never upscales and never goes below 4x4. Rounding up can make a file up to 3 pixels larger than its scaled size, and that is the only way output exceeds the source.

**Terrain, sky and detail at 50%.** Add the two lines to the existing profiles. Keep the other fields as they are:

```json
{
  "name": "Sky Textures",
  "format": "BC7_UNORM",
  "generateMips": true,
  "scalePercent": 50,
  "minTextureSize": 512,
  "patterns": ["*/textures/sky/*"]
}
```

```json
{
  "name": "Detail / Terrain",
  "format": "BC7_UNORM",
  "generateMips": true,
  "scalePercent": 50,
  "minTextureSize": 512,
  "patterns": ["*/textures/detail/*", "*/textures/terrain/*"]
}
```

The first matching profile wins. A terrain file that ends in `_bump` or `_diff` matches Bump Maps or Diffuse / Color, not Detail / Terrain. To scale those files too, move Sky Textures and Detail / Terrain above those profiles.

**Characters and weapons:** do not add either field. They stay at full size.

**UI:** never add `scalePercent` or `maxTextureSize` to UI Readables, Custom UI or UI / Icons. UI art is drawn at a fixed size, so downscaling is visible.

**After you change these fields, delete your output folder** (for example `mods/ATAK/`) and run again. ATAK skips files that already exist there. In-place mode skips already-compressed files, so restore from backup first.

**Alternative without recompression:** lower the texture quality setting in the game. It skips the top mip levels at load time, so it only affects textures that have mips. You can change it back at any time.

---


## Compression quality

Every default profile that formerly used BC3 now uses BC7. BC7 and BC3 both cost 1 byte per texel, so BC7 is free in VRAM, and it holds smooth alpha gradients and color detail better. BC5 stays reserved for true two-channel normal maps, and BC1/BC4 profiles are unchanged. Sizes that are not a multiple of 4 are rounded up to the next block at encode time, which avoids the slow runtime resampling that once made BC7 UI textures freeze the game.

Scope lens textures pack reflection, gloss, and specular data across all four RGBA channels, so BC5 would discard blue and alpha and BC3 would band the gradients. They get their own profile so a scope stays one unit, rather than splitting across the bump and diffuse profiles. It covers a small number of files, so the CPU cost on Linux stays bounded — see [Compression formats](#compression-formats) for the BC7 caveat.

**Existing installs keep their old defaults.** `profiles.json` is only written when it is missing, so updating ATAK does not change it. To pick up new defaults, delete your `profiles.json` and let ATAK recreate it (back up any custom edits first).

For 4GB VRAM cards, set `"maxTextureSize": 1024` on Sky and Terrain profiles in `profiles.json` to reduce VRAM usage further beyond BCn compression.

---


## Building from source

Requires Go 1.21+.

```bash
git clone https://github.com/noisethanks/atak
cd atak
go build -o atak-linux .
```

Release build:
```bash
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build \
  -ldflags="-s -w -X main.version=v0.3.6" \
  -o atak-linux .
```

---

## GAMMA

[S.T.A.L.K.E.R. GAMMA](https://www.stalkergamma.com/) is a large modpack
for S.T.A.L.K.E.R. Anomaly maintained by Grok. Join the community on
[Discord](https://discord.com/invite/stalker-gamma).

---

## Attributions

- [texconv (Texconv-Custom-DLL)](https://github.com/matyalatte/Texconv-Custom-DLL) — MIT — matyalatte
- [7-Zip](https://www.7-zip.org) — LGPL v2.1 — Igor Pavlov
- [Bubble Tea](https://github.com/charmbracelet/bubbletea) — MIT — Charmbracelet
- [Bubbles](https://github.com/charmbracelet/bubbles) — MIT — Charmbracelet
- [Lip Gloss](https://github.com/charmbracelet/lipgloss) — MIT — Charmbracelet

The optional compressonator-bc7e compression backend additionally
incorporates:

- [AMD Compressonator](https://github.com/GPUOpen-Tools/compressonator) — MIT — © 2024 Advanced Micro Devices, Inc.; © 2004-2006 ATI Technologies Inc.
- [nlohmann/json](https://github.com/nlohmann/json) — MIT — © 2013-2017 Niels Lohmann (linked into Compressonator)
- [bc7e.ispc from richgel999/bc7enc_rdo](https://github.com/richgel999/bc7enc_rdo) — Apache License 2.0 — © 2018-2021 Binomial LLC (Richard Geldreich, Jr.)

> This software incorporates bc7e.ispc from richgel999/bc7enc_rdo,
> © Richard Geldreich / Binomial LLC, licensed under the Apache License,
> Version 2.0.

Full license text for every third-party component ships in
`licenses/compressonator-bc7e/` and is also available in-app via the About
screen.

---

## Support Development

Your support helps me dedicate more time to R&D.

[![GitHub Sponsors](https://img.shields.io/badge/Sponsor-GitHub-ea4aaa?style=for-the-badge&logo=githubsponsors&logoColor=white)](https://github.com/sponsors/noisethanks) [![Ko-fi](https://img.shields.io/badge/Support-Ko--fi-FF5E5B?style=for-the-badge&logo=kofi&logoColor=white)](https://ko-fi.com/O7J021W17A)
