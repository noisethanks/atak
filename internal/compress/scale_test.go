package compress

import (
	"testing"

	"github.com/noisethanks/atak/internal/scan"
)

func TestPlanResizeScale(t *testing.T) {
	tests := []struct {
		name   string
		w, h   int
		limits sizeLimits
		wantW  int // 0,0 means no resize
		wantH  int
	}{
		{"50 percent", 1024, 512, sizeLimits{ScalePercent: 50}, 512, 256},
		{"70 percent is block aligned", 1024, 1024, sizeLimits{ScalePercent: 70}, 720, 720},
		{"100 percent unchanged", 1024, 512, sizeLimits{ScalePercent: 100}, 0, 0},
		{"minTextureSize skips 256", 256, 128, sizeLimits{ScalePercent: 50, MinTextureSize: 256}, 0, 0},
		{"minTextureSize also skips the cap", 256, 256, sizeLimits{MaxTextureSize: 128, MinTextureSize: 256}, 0, 0},
		{"above minTextureSize scales", 1024, 1024, sizeLimits{ScalePercent: 50, MinTextureSize: 512}, 512, 512},
		{"cap applies after scale", 4096, 2048, sizeLimits{ScalePercent: 50, MaxTextureSize: 1024}, 1024, 512},
		{"scale already under cap", 2048, 2048, sizeLimits{ScalePercent: 25, MaxTextureSize: 1024}, 512, 512},
		{"floor of 4x4", 16, 16, sizeLimits{ScalePercent: 1}, 4, 4},
		{"floor on the short axis", 1024, 8, sizeLimits{ScalePercent: 25}, 256, 4},
		{"half rounds away from zero", 1022, 1022, sizeLimits{ScalePercent: 25}, 256, 256},
		{"cap on a tall texture keeps aspect", 128, 512, sizeLimits{MaxTextureSize: 256}, 64, 256},
		{"cap floor holds the short axis", 2048, 4, sizeLimits{MaxTextureSize: 64}, 64, 4},
		{"zero limits leave a block-aligned source alone", 512, 512, sizeLimits{}, 0, 0},
		{"zero limits still align a misaligned source", 269, 271, sizeLimits{}, 272, 272},
		{"scale 100 with minTextureSize unchanged", 1024, 512, sizeLimits{ScalePercent: 100, MinTextureSize: 256}, 0, 0},
	}
	for _, tt := range tests {
		got := planResize(scan.Asset{Width: tt.w, Height: tt.h}, "BC7_UNORM", tt.limits)
		if got.Width != tt.wantW || got.Height != tt.wantH {
			t.Errorf("%s: got %dx%d, want %dx%d", tt.name, got.Width, got.Height, tt.wantW, tt.wantH)
		}
	}
}

// The floor must not enlarge a source that is already below 4 on an axis.
func TestPlanResizeScaleNeverUpscales(t *testing.T) {
	got := planResize(scan.Asset{Width: 2, Height: 2}, "R8G8B8A8_UNORM", sizeLimits{ScalePercent: 50})
	if got.needed() {
		t.Errorf("got %dx%d, want no resize", got.Width, got.Height)
	}
}
