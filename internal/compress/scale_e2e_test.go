package compress

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/noisethanks/atak/internal/scan"
)

// Real-backend regression for profile size limits (scalePercent, minTextureSize,
// maxTextureSize). Every case runs the production pipeline twice: compressonator-bc7e
// primary with texconv fallback, and texconv alone. Sources are synthetic and
// deterministic, so every expected dimension below is a literal, not a value read
// back from the code under test.

// synthRGBADDS builds an uncompressed 32-bit legacy-header DDS, with the BGRA masks
// the corpus uses. px returns logical RGBA for each pixel.
func synthRGBADDS(width, height int, px func(x, y int) [4]byte) []byte {
	const (
		ddsdCaps        = 0x1
		ddsdHeight      = 0x2
		ddsdWidth       = 0x4
		ddsdPitch       = 0x8
		ddsdPixelFormat = 0x1000
		ddpfAlphaPixels = 0x1
		ddpfRGB         = 0x40
		ddscapsTexture  = 0x1000
	)
	var b bytes.Buffer
	b.Write([]byte("DDS "))
	w := func(v uint32) { _ = binary.Write(&b, binary.LittleEndian, v) }
	w(124)
	w(ddsdCaps | ddsdHeight | ddsdWidth | ddsdPitch | ddsdPixelFormat)
	w(uint32(height))
	w(uint32(width))
	w(uint32(width * 4))
	w(0) // depth
	w(1) // mips
	for i := 0; i < 11; i++ {
		w(0)
	}
	w(32)
	w(ddpfAlphaPixels | ddpfRGB)
	w(0)
	w(32)
	w(0x00ff0000) // R
	w(0x0000ff00) // G
	w(0x000000ff) // B
	w(0xff000000) // A
	w(ddscapsTexture)
	w(0)
	w(0)
	w(0)
	w(0)
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			p := px(x, y)
			b.Write([]byte{p[2], p[1], p[0], p[3]}) // on disk: B G R A
		}
	}
	return b.Bytes()
}

// ramp maps v in [0,n) onto 0..255.
func ramp(v, n int) byte {
	if n <= 1 {
		return 0
	}
	return byte(v * 255 / (n - 1))
}

// Each pattern gives every channel its own content, so a swapped or dropped
// channel cannot pass the channel check in TestScaleE2E.

// patternSquare: R and G gradients, 32px B checkerboard, opaque.
func patternSquare(w, h int) func(x, y int) [4]byte {
	return func(x, y int) [4]byte {
		b := byte(0)
		if (x/32+y/32)%2 == 0 {
			b = 255
		}
		return [4]byte{ramp(x, w), ramp(y, h), b, 255}
	}
}

// patternPacked: mask-style packing. R, G and A are gradients on different axes.
// B is diagonal stripes.
func patternPacked(w, h int) func(x, y int) [4]byte {
	return func(x, y int) [4]byte {
		b := byte(25)
		if (x+y)/16%2 == 0 {
			b = 230
		}
		return [4]byte{ramp(x, w), ramp(y, h), b, ramp(x+y, w+h-1)}
	}
}

// patternAlpha: an alpha ramp running against the R gradient. B is flat, which
// the channel check skips because a flat channel has no correlation to measure.
func patternAlpha(w, h int) func(x, y int) [4]byte {
	return func(x, y int) [4]byte {
		return [4]byte{ramp(x, w), ramp(y, h), 128, 255 - ramp(x, w)}
	}
}

type e2eSource struct {
	name string
	w, h int
	gen  func(w, h int) func(x, y int) [4]byte
}

var e2eSources = map[string]e2eSource{
	"square": {"square", 256, 256, patternSquare},
	"rect":   {"rect", 512, 128, patternSquare},
	"odd":    {"odd", 269, 271, patternSquare},
	"small":  {"small", 12, 10, patternSquare},
	"packed": {"packed", 256, 256, patternPacked},
	"alpha":  {"alpha", 128, 64, patternAlpha},
}

type e2eCase struct {
	name   string
	src    string
	limits sizeLimits
	mips   bool
	wantW  int
	wantH  int
	reason string // expected FallbackReason
}

// Expected values are hand-computed from the rule order in planResize: scale,
// then cap, then the floor of 4, then BCn block alignment rounding up (or down
// under a cap). Half-way scaled values round away from zero.
var e2eCases = []e2eCase{
	// Legacy: zero limits and scalePercent 100 leave a block-aligned source alone.
	{"legacy zero limits", "square", sizeLimits{}, false, 256, 256, ""},
	{"scale 100 unchanged", "square", sizeLimits{ScalePercent: 100}, false, 256, 256, ""},
	{"square 75", "square", sizeLimits{ScalePercent: 75}, false, 192, 192, FallbackResize},
	{"square 50", "square", sizeLimits{ScalePercent: 50}, false, 128, 128, FallbackResize},
	{"square 25", "square", sizeLimits{ScalePercent: 25}, false, 64, 64, FallbackResize},
	{"square 50 mips", "square", sizeLimits{ScalePercent: 50}, true, 128, 128, FallbackResize},

	{"rect 100", "rect", sizeLimits{ScalePercent: 100}, false, 512, 128, ""},
	{"rect 75", "rect", sizeLimits{ScalePercent: 75}, false, 384, 96, FallbackResize},
	{"rect 50", "rect", sizeLimits{ScalePercent: 50}, false, 256, 64, FallbackResize},
	{"rect 25", "rect", sizeLimits{ScalePercent: 25}, false, 128, 32, FallbackResize},

	// 269x271 is misaligned at every scale. 134.5 and 67.25 round to 135 and 67,
	// then block alignment rounds up.
	{"odd legacy zero limits", "odd", sizeLimits{}, false, 272, 272, FallbackBlockAlign},
	{"odd 100", "odd", sizeLimits{ScalePercent: 100}, false, 272, 272, FallbackBlockAlign},
	{"odd 75", "odd", sizeLimits{ScalePercent: 75}, false, 204, 204, FallbackBlockAlign},
	{"odd 50", "odd", sizeLimits{ScalePercent: 50}, false, 136, 136, FallbackBlockAlign},
	{"odd 25", "odd", sizeLimits{ScalePercent: 25}, false, 68, 68, FallbackBlockAlign},
	// Cap 128 on the long side: height 129 rounds up to 132, which is over the cap,
	// so alignment rounds it down to 128.
	{"odd cap 128", "odd", sizeLimits{MaxTextureSize: 128}, false, 128, 128, FallbackBlockAlign},

	// 12x10 is the small case: the 4x4 floor applies, and so does alignment.
	{"small 100", "small", sizeLimits{ScalePercent: 100}, false, 12, 12, FallbackBlockAlign},
	{"small 75", "small", sizeLimits{ScalePercent: 75}, false, 12, 8, FallbackBlockAlign},
	{"small 50", "small", sizeLimits{ScalePercent: 50}, false, 8, 8, FallbackBlockAlign},
	{"small 25 floor", "small", sizeLimits{ScalePercent: 25}, false, 4, 4, FallbackResize},

	{"alpha 75", "alpha", sizeLimits{ScalePercent: 75}, false, 96, 48, FallbackResize},
	{"alpha 50", "alpha", sizeLimits{ScalePercent: 50}, false, 64, 32, FallbackResize},

	// minTextureSize: 256 is at the threshold, so it is protected. Protection also
	// turns off the cap.
	{"min protects 256", "packed", sizeLimits{ScalePercent: 50, MinTextureSize: 256}, false, 256, 256, ""},
	{"min below size scales", "packed", sizeLimits{ScalePercent: 50, MinTextureSize: 128}, false, 128, 128, FallbackResize},
	{"min protects from cap", "packed", sizeLimits{MaxTextureSize: 128, MinTextureSize: 256}, false, 256, 256, ""},

	// Cap after scale on a rectangle keeps the aspect ratio. 256x64 capped at 100
	// gives 100x25, and 25 rounds up to 28.
	{"rect cap 256", "rect", sizeLimits{MaxTextureSize: 256}, false, 256, 64, FallbackResize},
	{"rect scale 50 then cap 100", "rect", sizeLimits{ScalePercent: 50, MaxTextureSize: 100}, false, 100, 28, FallbackBlockAlign},
}

// blocks returns the BC7 block count of a w x h level, counting partial blocks.
func blocks(w, h int) int64 {
	return int64((w+blockDim-1)/blockDim) * int64((h+blockDim-1)/blockDim)
}

// chainLevels returns the mip count of a w x h chain, down to 1x1.
func chainLevels(w, h int) int {
	n := 1
	for m := max(w, h); m > 1; m /= 2 {
		n++
	}
	return n
}

// expectedPayload is the bytes of BC7 blocks for every level of the chain.
func expectedPayload(w, h, levels int) int64 {
	var total int64
	for i := 0; i < levels; i++ {
		total += blocks(max(1, w>>i), max(1, h>>i)) * 16
	}
	return total
}

// texconvDecodeRGBA decodes a DDS to top-level R8G8B8A8 with texconv, which is
// a different code path from either encoder under test.
func texconvDecodeRGBA(t *testing.T, texconvBin, path string) (int, int, []byte) {
	t.Helper()
	outDir := t.TempDir()
	cmd := exec.Command(texconvBin, "-f", "R8G8B8A8_UNORM", "-m", "1", "-y", "-nologo", "-o", outDir, "--", path)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("texconv decode %s: %v\n%s", path, err, out)
	}
	base := filepath.Base(path)
	data, err := os.ReadFile(filepath.Join(outDir, base[:len(base)-len(filepath.Ext(base))]+".dds"))
	if err != nil {
		t.Fatalf("read decoded: %v", err)
	}
	offset := 128
	if len(data) > 88 && string(data[84:88]) == "DX10" {
		offset = 148
	}
	w := int(binary.LittleEndian.Uint32(data[16:20]))
	h := int(binary.LittleEndian.Uint32(data[12:16]))
	if len(data) < offset+w*h*4 {
		t.Fatalf("decoded %s: %d bytes for %dx%d", path, len(data), w, h)
	}
	return w, h, data[offset : offset+w*h*4]
}

// pearson returns the correlation of a and b, or NaN when either has no variance.
func pearson(a, b []float64) float64 {
	n := float64(len(a))
	var sa, sb float64
	for i := range a {
		sa += a[i]
		sb += b[i]
	}
	ma, mb := sa/n, sb/n
	var cov, va, vb float64
	for i := range a {
		da, db := a[i]-ma, b[i]-mb
		cov += da * db
		va += da * da
		vb += db * db
	}
	if va == 0 || vb == 0 {
		return math.NaN()
	}
	return cov / math.Sqrt(va*vb)
}

// boxReference returns the expected output pixels: the fixture box-averaged over
// the source footprint of each output pixel. Averaging matches what a resampling
// filter does to a checkerboard, so a nearest-neighbour sample would count as error.
func boxReference(gen func(x, y int) [4]byte, srcW, srcH, outW, outH int) [4][]float64 {
	var ref [4][]float64
	n := outW * outH
	for k := range ref {
		ref[k] = make([]float64, n)
	}
	for y := 0; y < outH; y++ {
		y0 := y * srcH / outH
		y1 := max((y+1)*srcH/outH, y0+1)
		for x := 0; x < outW; x++ {
			x0 := x * srcW / outW
			x1 := max((x+1)*srcW/outW, x0+1)
			var sum [4]float64
			count := 0.0
			for sy := y0; sy < y1; sy++ {
				for sx := x0; sx < x1; sx++ {
					p := gen(sx, sy)
					for k := range sum {
						sum[k] += float64(p[k])
					}
					count++
				}
			}
			i := y*outW + x
			for k := range sum {
				ref[k][i] = sum[k] / count
			}
		}
	}
	return ref
}

// lowpass3 replaces each pixel with the mean of its 3x3 neighbourhood, with edges
// clamped. A resampler's sub-pixel phase moves checker edges by a fraction of a
// pixel, and a raw per-pixel comparison scores that as full error. Blurring both
// sides first scores structure and level, not phase. Channel identity is still
// checked on the blurred data.
func lowpass3(p []float64, w, h int) []float64 {
	out := make([]float64, len(p))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var sum float64
			for dy := -1; dy <= 1; dy++ {
				for dx := -1; dx <= 1; dx++ {
					sx := min(max(x+dx, 0), w-1)
					sy := min(max(y+dy, 0), h-1)
					sum += p[sy*w+sx]
				}
			}
			out[y*w+x] = sum / 9
		}
	}
	return out
}

// checkChannels reports channel problems in decoded output against the
// box-averaged fixture, and logs the per-channel error.
func checkChannels(t *testing.T, gen func(x, y int) [4]byte, srcW, srcH, outW, outH int, got []byte) {
	t.Helper()
	problems, maes, cors := channelProblems(gen, srcW, srcH, outW, outH, got)
	for k := 0; k < 4; k++ {
		t.Logf("channel %d: MAE %.2f/255, corr(own) %.3f", k, maes[k], cors[k])
	}
	for _, p := range problems {
		t.Error(p)
	}
}

// channelProblems returns the channel failures for decoded RGBA output. A channel
// fails when its MAE is over the tolerance, when it correlates below
// channelMinCorr with its own source channel, or when another source channel
// correlates at least as well. The last case is a swap or a copied channel.
func channelProblems(gen func(x, y int) [4]byte, srcW, srcH, outW, outH int, got []byte) (problems []string, maes, cors [4]float64) {
	n := outW * outH
	var out [4][]float64
	for k := range out {
		out[k] = make([]float64, n)
	}
	for i := 0; i < n; i++ {
		for k := 0; k < 4; k++ {
			out[k][i] = float64(got[i*4+k])
		}
	}
	ref := boxReference(gen, srcW, srcH, outW, outH)
	for k := 0; k < 4; k++ {
		out[k] = lowpass3(out[k], outW, outH)
		ref[k] = lowpass3(ref[k], outW, outH)
	}
	for k := 0; k < 4; k++ {
		var mae float64
		for i := 0; i < n; i++ {
			mae += math.Abs(out[k][i] - ref[k][i])
		}
		mae /= float64(n)
		own := pearson(out[k], ref[k])
		maes[k], cors[k] = mae, own
		tol := channelMAETolerance
		if n <= 16 {
			tol = channelMAEToleranceTiny
		}
		if mae > tol {
			problems = append(problems, fmt.Sprintf("channel %d: MAE %.2f/255 exceeds %.1f", k, mae, tol))
		}
		if math.IsNaN(own) {
			continue // flat reference channel: nothing to correlate
		}
		if own < channelMinCorr {
			problems = append(problems, fmt.Sprintf("channel %d: corr with own source %.3f below %.2f", k, own, channelMinCorr))
		}
		for j := 0; j < 4; j++ {
			other := pearson(out[k], ref[j])
			if j == k || math.IsNaN(other) {
				continue
			}
			if other >= own {
				problems = append(problems, fmt.Sprintf("channel %d correlates with source channel %d (%.3f) at least as well as its own (%.3f): channels swapped",
					k, j, other, own))
			}
		}
	}
	return problems, maes, cors
}

// headerProblems checks a parsed output header against the expected shape and the
// payload length in bytes. A truncated mip chain or a wrong size shows here.
func headerProblems(info scan.DDSInfo, payload int64, wantW, wantH, wantLevels int) []string {
	var p []string
	if info.Width != wantW || info.Height != wantH {
		p = append(p, fmt.Sprintf("dimensions: got %dx%d, want %dx%d", info.Width, info.Height, wantW, wantH))
	}
	if info.Format != "BC7_UNORM" {
		p = append(p, fmt.Sprintf("format: got %q, want BC7_UNORM", info.Format))
	}
	if info.MipMapCount != wantLevels {
		p = append(p, fmt.Sprintf("mip count: got %d, want %d", info.MipMapCount, wantLevels))
	}
	if want := expectedPayload(wantW, wantH, wantLevels); payload != want {
		p = append(p, fmt.Sprintf("payload: got %d bytes, want %d (BC7 blocks x 16 over %d levels)", payload, want, wantLevels))
	}
	return p
}

// Tolerances for BC7 lossy encoding and resampling, set from observed error on
// these fixtures after the 3x3 blur in lowpass3. Blurred error on the checkerboard
// channel stays well under the bound on Linux and Windows builds alike. A 4x4
// output is only 16 pixels, and CUBIC ringing moves its mean more, so tiny
// outputs get a wider bound. Correlation and channel order are checked at every
// size.
const (
	channelMAETolerance     = 32.0 // per channel, out of 255
	channelMAEToleranceTiny = 40.0 // outputs of 16 pixels or fewer
	channelMinCorr          = 0.85
)

type e2ePipeline struct {
	name    string
	backend string // expected Backend on the result
	run     func(job Job) CompressionResult
}

func e2ePipelines(compressBin, texconvBin string) []e2ePipeline {
	comp := NewCompressonatorBackend(compressBin)
	tex := NewTexconvBackend(texconvBin)
	return []e2ePipeline{
		{"compressonator+texconv", "compressonator-bc7e", func(j Job) CompressionResult {
			return dispatch(context.Background(), comp, tex, j)
		}},
		{"texconv", "texconv", func(j Job) CompressionResult {
			return dispatch(context.Background(), tex, nil, j)
		}},
	}
}

func TestScaleE2E(t *testing.T) {
	compressBin := repoToolPath(t, "compressonator-bc7e")
	texconvBin := repoToolPath(t, "texconv")

	for _, c := range e2eCases {
		for _, p := range e2ePipelines(compressBin, texconvBin) {
			t.Run(fmt.Sprintf("%s/%s", c.name, p.name), func(t *testing.T) {
				src := e2eSources[c.src]
				gen := src.gen(src.w, src.h)
				srcPath := writeFixture(t, src.name+".dds", synthRGBADDS(src.w, src.h, gen))
				srcBefore, err := os.ReadFile(srcPath)
				if err != nil {
					t.Fatal(err)
				}
				outDir := t.TempDir()
				job := Job{
					Asset:          scan.Asset{Path: srcPath, Width: src.w, Height: src.h, SourceMipCount: 1, CurrentFmt: "R8G8B8A8_UNORM"},
					Format:         "BC7_UNORM",
					GenerateMips:   c.mips,
					ScalePercent:   c.limits.ScalePercent,
					MinTextureSize: c.limits.MinTextureSize,
					MaxTextureSize: c.limits.MaxTextureSize,
					OutputDir:      outDir,
				}

				r := p.run(job)
				if !r.Success {
					t.Fatalf("compression failed: err=%v stderr=%s", r.Err, r.Stderr)
				}
				if r.Backend != p.backend {
					t.Errorf("Backend: got %q, want %q", r.Backend, p.backend)
				}
				if r.FallbackReason != c.reason {
					t.Errorf("FallbackReason: got %q, want %q", r.FallbackReason, c.reason)
				}

				outPath := filepath.Join(outDir, src.name+".dds")
				info, err := scan.ParseDDS(outPath)
				if err != nil {
					t.Fatalf("parse output: %v", err)
				}
				wantLevels := 1
				if c.mips {
					wantLevels = chainLevels(c.wantW, c.wantH)
				}
				for _, msg := range headerProblems(info, ddsPayloadLen(t, outPath), c.wantW, c.wantH, wantLevels) {
					t.Error(msg)
				}

				srcAfter, _ := os.ReadFile(srcPath)
				if !bytes.Equal(srcBefore, srcAfter) {
					t.Errorf("source changed during compression")
				}

				w, h, px := texconvDecodeRGBA(t, texconvBin, outPath)
				if w != c.wantW || h != c.wantH {
					t.Fatalf("decoded dimensions %dx%d, want %dx%d", w, h, c.wantW, c.wantH)
				}
				checkChannels(t, gen, src.w, src.h, w, h, px)
			})
		}
	}
}

// TestScaleE2EPayloadLayoutMatchesHeader decodes the output payload with a loop
// independent of ddsPayloadLen, to confirm the file is exactly the header plus the
// expected block bytes and nothing is missing or padded.
func TestScaleE2EPayloadLayoutMatchesHeader(t *testing.T) {
	compressBin := repoToolPath(t, "compressonator-bc7e")
	texconvBin := repoToolPath(t, "texconv")
	src := e2eSources["odd"]
	srcPath := writeFixture(t, "odd_layout.dds", synthRGBADDS(src.w, src.h, src.gen(src.w, src.h)))
	outDir := t.TempDir()
	job := Job{
		Asset:        scan.Asset{Path: srcPath, Width: src.w, Height: src.h, SourceMipCount: 1},
		Format:       "BC7_UNORM",
		ScalePercent: 50,
		OutputDir:    outDir,
	}
	if r := dispatch(context.Background(), NewCompressonatorBackend(compressBin), NewTexconvBackend(texconvBin), job); !r.Success {
		t.Fatalf("compression failed: %v %s", r.Err, r.Stderr)
	}
	data, err := os.ReadFile(filepath.Join(outDir, "odd_layout.dds"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data[84:88]) != "DX10" {
		t.Fatalf("BC7 output has no DX10 header: fourCC %q", data[84:88])
	}
	dxgi := binary.LittleEndian.Uint32(data[128:132])
	if dxgi != 98 { // DXGI_FORMAT_BC7_UNORM
		t.Errorf("DXGI format %d, want 98 (BC7_UNORM)", dxgi)
	}
	// 136x136 BC7 is 34*34 blocks, 16 bytes each.
	if want := 148 + 34*34*16; len(data) != want {
		t.Errorf("file size %d, want %d (148-byte header + 34x34 blocks)", len(data), want)
	}
}

// TestScaleE2EPipelinesAgree checks that the compressonator pipeline and a
// texconv-only run produce the same output dimensions for the same job.
func TestScaleE2EPipelinesAgree(t *testing.T) {
	compressBin := repoToolPath(t, "compressonator-bc7e")
	texconvBin := repoToolPath(t, "texconv")
	src := e2eSources["rect"]
	srcPath := writeFixture(t, "rect_agree.dds", synthRGBADDS(src.w, src.h, src.gen(src.w, src.h)))
	var dims [][2]int
	for _, p := range e2ePipelines(compressBin, texconvBin) {
		outDir := t.TempDir()
		job := Job{
			Asset:        scan.Asset{Path: srcPath, Width: src.w, Height: src.h, SourceMipCount: 1},
			Format:       "BC7_UNORM",
			ScalePercent: 75,
			OutputDir:    outDir,
		}
		if r := p.run(job); !r.Success {
			t.Fatalf("%s: %v %s", p.name, r.Err, r.Stderr)
		}
		info, err := scan.ParseDDS(filepath.Join(outDir, "rect_agree.dds"))
		if err != nil {
			t.Fatal(err)
		}
		dims = append(dims, [2]int{info.Width, info.Height})
	}
	if dims[0] != dims[1] {
		t.Errorf("pipelines disagree: compressonator+texconv %v, texconv %v", dims[0], dims[1])
	}
}
