package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadProfilesSizeFields(t *testing.T) {
	tests := []struct {
		fields    string
		wantScale int
		wantMin   int
		wantErr   string // empty means success
	}{
		{"", 100, 0, ""},
		{`,"scalePercent":1`, 1, 0, ""},
		{`,"scalePercent":50,"minTextureSize":512`, 50, 512, ""},
		{`,"scalePercent":0`, 0, 0, "scalePercent"},
		{`,"scalePercent":101`, 0, 0, "scalePercent"},
		{`,"scalePercent":-5`, 0, 0, "scalePercent"},
		{`,"scalePercent":50.5`, 0, 0, "scalePercent"},
		{`,"scalePercent":"50"`, 0, 0, "scalePercent"},
		{`,"minTextureSize":-1`, 0, 0, "minTextureSize"},
	}
	for _, tc := range tests {
		t.Run(tc.fields, func(t *testing.T) {
			dir := redirectConfigDir(t)
			if err := os.MkdirAll(dir, 0755); err != nil {
				t.Fatal(err)
			}
			body := `{"profiles":[{"name":"Sky","format":"BC7_UNORM","patterns":["*"]` + tc.fields + `}]}`
			if err := os.WriteFile(filepath.Join(dir, "profiles.json"), []byte(body), 0644); err != nil {
				t.Fatal(err)
			}
			profiles, _, _, _, err := LoadProfiles()
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), `profile "Sky"`) || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("error = %v, want one naming profile Sky and %s", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if p := profiles[0]; p.ScalePercent != tc.wantScale || p.MinTextureSize != tc.wantMin {
				t.Errorf("got scale=%d min=%d, want %d %d", p.ScalePercent, p.MinTextureSize, tc.wantScale, tc.wantMin)
			}
		})
	}
}
