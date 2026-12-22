package compress

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/noisethanks/atak/internal/scan"
)

// TestScaleBenchmark compares 100%, 75%, 50% and 25% scaling on one 1024x1024
// source, with identical settings apart from scalePercent. It is opt-in because
// it runs both real encoders on a large texture:
//
//	ATAK_SCALE_BENCH=1 go test ./internal/compress -run TestScaleBenchmark -v -count=1
//
// It reports output dimensions, format, mip count, file size, the BC7 block
// payload computed from the output's own header, and wall-clock time. The payload
// is theoretical GPU texture memory (uncompressed mip chain not included). Measured
// in-game VRAM is a separate question this test cannot answer.
func TestScaleBenchmark(t *testing.T) {
	if os.Getenv("ATAK_SCALE_BENCH") != "1" {
		t.Skip("set ATAK_SCALE_BENCH=1 to run the scaling benchmark")
	}
	compressBin := repoToolPath(t, "compressonator-bc7e")
	texconvBin := repoToolPath(t, "texconv")

	const size = 1024
	gen := patternPacked(size, size)
	srcPath := writeFixture(t, "bench_1024.dds", synthRGBADDS(size, size, gen))

	pipelines := e2ePipelines(compressBin, texconvBin)
	t.Logf("%-6s %-24s %-10s %-12s %-6s %-12s %-14s %-10s", "scale", "pipeline", "output", "format", "mips", "file bytes", "BC7 payload", "wall")
	for _, pct := range []int{100, 75, 50, 25} {
		for _, p := range pipelines {
			outDir := t.TempDir()
			job := Job{
				Asset:        scan.Asset{Path: srcPath, Width: size, Height: size, SourceMipCount: 1},
				Format:       "BC7_UNORM",
				GenerateMips: true,
				ScalePercent: pct,
				OutputDir:    outDir,
			}
			start := time.Now()
			r := p.run(job)
			wall := time.Since(start)
			if !r.Success {
				t.Fatalf("%d%% %s: %v %s", pct, p.name, r.Err, r.Stderr)
			}
			outPath := filepath.Join(outDir, "bench_1024.dds")
			info, err := scan.ParseDDS(outPath)
			if err != nil {
				t.Fatal(err)
			}
			fi, _ := os.Stat(outPath)
			payload := expectedPayload(info.Width, info.Height, info.MipMapCount)
			if got := ddsPayloadLen(t, outPath); got != payload {
				t.Errorf("%d%% %s: header-derived payload %d != file payload %d", pct, p.name, payload, got)
			}
			t.Logf("%-6s %-24s %-10s %-12s %-6d %-12d %-14d %-10s",
				fmt.Sprintf("%d%%", pct), p.name,
				fmt.Sprintf("%dx%d", info.Width, info.Height), info.Format,
				info.MipMapCount, fi.Size(), payload, wall.Round(time.Millisecond))
		}
	}
}
