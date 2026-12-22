package compress

import (
	"math"
	"strings"
	"testing"

	"github.com/noisethanks/atak/internal/scan"
)

// Self-test for the channel and header checks in scale_e2e_test.go. It builds a
// near-perfect decode of a known fixture, applies deliberate corruptions, and
// requires each one to be flagged. Without it, a loosened tolerance could pass
// bad output silently.

// idealDecode returns the box-averaged fixture at outW x outH, rounded to RGBA
// bytes. It stands in for a perfect encode and decode.
func idealDecode(gen func(x, y int) [4]byte, srcW, srcH, outW, outH int) []byte {
	ref := boxReference(gen, srcW, srcH, outW, outH)
	out := make([]byte, outW*outH*4)
	for i := 0; i < outW*outH; i++ {
		for k := 0; k < 4; k++ {
			out[i*4+k] = byte(math.Round(ref[k][i]))
		}
	}
	return out
}

// mutate applies f to every pixel of a copy of rgba.
func mutate(rgba []byte, f func(p []byte)) []byte {
	out := append([]byte(nil), rgba...)
	for i := 0; i+4 <= len(out); i += 4 {
		f(out[i : i+4])
	}
	return out
}

func TestReleaseGateChannelChecks(t *testing.T) {
	const srcW, srcH, outW, outH = 256, 256, 128, 128
	packed := e2eSources["packed"].gen(srcW, srcH)
	alphaGen := e2eSources["alpha"].gen(128, 64)
	ideal := idealDecode(packed, srcW, srcH, outW, outH)

	alphaIdeal := idealDecode(alphaGen, 128, 64, 64, 32)
	tests := []struct {
		name     string
		gen      func(x, y int) [4]byte
		srcW     int
		srcH     int
		outW     int
		outH     int
		got      []byte
		wantFail string // substring of a problem; empty means the output must pass
	}{
		{"ideal output passes", packed, srcW, srcH, outW, outH, ideal, ""},
		{"noise-level error passes", packed, srcW, srcH, outW, outH, mutate(ideal, func(p []byte) {
			for k := 0; k < 3; k++ {
				p[k] = byte(min(int(p[k])+2, 255))
			}
		}), ""},
		{"R and B swapped", packed, srcW, srcH, outW, outH, mutate(ideal, func(p []byte) { p[0], p[2] = p[2], p[0] }), "channels swapped"},
		{"G replaced by R", packed, srcW, srcH, outW, outH, mutate(ideal, func(p []byte) { p[1] = p[0] }), "channel 1"},
		{"substantial G corruption", packed, srcW, srcH, outW, outH, mutate(ideal, func(p []byte) {
			p[1] = byte(min(int(p[1])+80, 255))
		}), "channel 1: MAE"},
		{"ideal alpha passes", alphaGen, 128, 64, 64, 32, alphaIdeal, ""},
		{"alpha lost", alphaGen, 128, 64, 64, 32, mutate(alphaIdeal, func(p []byte) { p[3] = 0 }), "channel 3: MAE"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			problems, _, _ := channelProblems(tt.gen, tt.srcW, tt.srcH, tt.outW, tt.outH, tt.got)
			if tt.wantFail == "" {
				if len(problems) != 0 {
					t.Fatalf("expected pass, got %v", problems)
				}
				return
			}
			if !anyContains(problems, tt.wantFail) {
				t.Fatalf("expected a problem containing %q, got %v", tt.wantFail, problems)
			}
		})
	}
}

func TestReleaseGateHeaderChecks(t *testing.T) {
	good := scan.DDSInfo{Width: 128, Height: 128, Format: "BC7_UNORM", MipMapCount: 8}
	payload := expectedPayload(128, 128, 8)
	tests := []struct {
		name     string
		info     scan.DDSInfo
		payload  int64
		wantFail string
	}{
		{"matching header passes", good, payload, ""},
		{"wrong width", scan.DDSInfo{Width: 136, Height: 128, Format: "BC7_UNORM", MipMapCount: 8}, payload, "dimensions"},
		{"truncated mip chain", scan.DDSInfo{Width: 128, Height: 128, Format: "BC7_UNORM", MipMapCount: 7}, payload, "mip count"},
		{"payload missing last level", good, payload - 16*4, "payload"},
		{"BC3 instead of BC7", scan.DDSInfo{Width: 128, Height: 128, Format: "BC3_UNORM", MipMapCount: 8}, payload, "format"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			problems := headerProblems(tt.info, tt.payload, 128, 128, 8)
			if tt.wantFail == "" {
				if len(problems) != 0 {
					t.Fatalf("expected pass, got %v", problems)
				}
				return
			}
			if !anyContains(problems, tt.wantFail) {
				t.Fatalf("expected a problem containing %q, got %v", tt.wantFail, problems)
			}
		})
	}
}

func anyContains(problems []string, sub string) bool {
	for _, p := range problems {
		if strings.Contains(p, sub) {
			return true
		}
	}
	return false
}
