# Binary-level output validator (optional)

`atak_validate.py` checks ATAK's profile size limits (`scalePercent`,
`minTextureSize`, `maxTextureSize`) against the bundled Linux encoders. It runs
the same two production routes ATAK uses and checks each output independently of
the Go code: DDS header (`struct`), block payload size, mip chain, and decoded
channels (NumPy, box-filtered reference).

It is not part of `go test`. The Go suite covers the same behavior with real
backends and no Python.

## Requirements

- Python 3.9 or newer
- NumPy (`pip install numpy`). Nothing else.
- Linux x86-64, with the bundled `texconv-linux` and `compressonator-bc7e-linux`
  in `internal/tools/bin/` (or in `ATAK_BIN_DIR`).

## Invocation

From the repository root:

```sh
python3 tools/validate/atak_validate.py                # temp dir, removed on success
python3 tools/validate/atak_validate.py --keep out/    # keep case outputs for inspection
ATAK_BIN_DIR=/path/to/bins python3 tools/validate/atak_validate.py
```

Exit status is 0 when all 40 case and pipeline rows pass, and 1 on any failure
or setup error. Each row shows the expected size, mip count, payload, per-channel
MAE and correlation, and the failure text.

## Bundled encoder versions

Recorded for the release. Binaries are in `internal/tools/bin/`.

| Binary | Version | SHA-256 |
|---|---|---|
| `texconv-linux` | DirectXTex 209 (library) | `8a5b21859b7eabeaadf6a168432eb9d19f0544cfb8d030d7409dc4d06f1534f3` |
| `compressonator-bc7e-linux` | 4.5.0 (fork) | `f31093385d7c2b6f5cc90267bfa8c1a0980cd288b15e9c2e1d7b122aef93c91e` |
| `texconv-windows.exe` | DirectXTex 209 (library) | `807fcfd0408fd4ce84d48074c53cfd276d91fce69b0083e4260440474ef1122d` |
| `compressonator-bc7e-windows.exe` | 4.5.0 (fork) | `2443afd3663c7b4c04ad1b0f100805969162d2a2c7c9005d22523a44f995fb9c` |

Windows versions were read by running the binaries under wine with
`WINEDEBUG=-all`. Hashes are of the files as committed.
