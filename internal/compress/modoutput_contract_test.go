package compress

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/noisethanks/atak/internal/scan"
)

// Workflow contracts that the size limits must not change: Mod Output Mode skips
// existing outputs by name alone, source files are never written, and in-place
// mode still replaces the source under its own name.

// modJob builds a Mod Output Mode job for src/name, writing to modOut/tex/name.
func modJob(src, name string, scalePercent int) Job {
	return Job{
		Asset:        scan.Asset{Path: filepath.Join(src, name), Width: 256, Height: 256, SourceMipCount: 1},
		Format:       "BC7_UNORM",
		ScalePercent: scalePercent,
		ModOutputDir: "", // set by caller
		RelPath:      "tex/" + name,
	}
}

// Existing output is skipped even when the profile now asks for a different size.
// The stale output is left byte-identical and the source is untouched.
func TestModOutputSkipsExistingAfterProfileChange(t *testing.T) {
	src := t.TempDir()
	want := writeSources(t, src, []string{"a.dds"})
	modOut := t.TempDir()
	if err := os.MkdirAll(filepath.Join(modOut, "tex"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(modOut, "tex", "a.dds"), []byte("stale-100"), 0644); err != nil {
		t.Fatal(err)
	}

	job := modJob(src, "a.dds", 25) // profile changed to 25% since the last run
	job.ModOutputDir = modOut
	var got []CompressionResult
	for r := range RunPool(context.Background(), nil, nil, []Job{job}, 1) {
		got = append(got, r)
	}
	if len(got) != 1 || !got[0].Success || !got[0].OutputSkipped {
		t.Fatalf("result = %+v, want one skipped success", got)
	}
	if got[0].Backend != "" {
		t.Errorf("skipped job reported backend %q, want none", got[0].Backend)
	}
	assertDir(t, filepath.Join(modOut, "tex"), map[string]string{"a.dds": "stale-100"})
	assertDir(t, src, want)
}

// Skipped outputs are counted as skipped and not as compressed. Only the new
// files reach the backend.
func TestModOutputSkipCountsWithMixedJobs(t *testing.T) {
	src := t.TempDir()
	want := writeSources(t, src, []string{"a.dds", "b.dds", "c.dds"})
	modOut := t.TempDir()
	if err := os.MkdirAll(filepath.Join(modOut, "tex"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(modOut, "tex", "b.dds"), []byte("old"), 0644); err != nil {
		t.Fatal(err)
	}
	var jobs []Job
	for _, n := range []string{"a.dds", "b.dds", "c.dds"} {
		j := modJob(src, n, 50)
		j.ModOutputDir = modOut
		jobs = append(jobs, j)
	}

	skipped, compressed := 0, 0
	for r := range RunPool(context.Background(), NewTexconvBackend(fakeTexconv(t)), nil, jobs, 1) {
		switch {
		case !r.Success:
			t.Errorf("%s failed: %v", r.Asset.Path, r.Err)
		case r.OutputSkipped:
			skipped++
		default:
			compressed++
		}
	}
	if skipped != 1 || compressed != 2 {
		t.Errorf("skipped=%d compressed=%d, want 1 and 2", skipped, compressed)
	}
	assertDir(t, filepath.Join(modOut, "tex"), map[string]string{
		"a.dds": "new",
		"b.dds": "old",
		"c.dds": "new",
	})
	assertDir(t, src, want)
}

// Real-backend Mod Output rerun. The first run writes a 256x256 BC7. A later run
// with a 25% profile must skip that file, so it stays at 256x256, and must not
// write the source.
func TestModOutputRealBackendRerunAfterProfileChange(t *testing.T) {
	compressBin := repoToolPath(t, "compressonator-bc7e")
	texconvBin := repoToolPath(t, "texconv")
	gen := e2eSources["square"]
	srcPath := writeFixture(t, "square.dds", synthRGBADDS(gen.w, gen.h, gen.gen(gen.w, gen.h)))
	srcBefore, err := os.ReadFile(srcPath)
	if err != nil {
		t.Fatal(err)
	}
	modOut := t.TempDir()
	backend := dispatchBackends(compressBin, texconvBin)

	run := func(scalePercent int) CompressionResult {
		job := Job{
			Asset:        scan.Asset{Path: srcPath, Width: gen.w, Height: gen.h, SourceMipCount: 1},
			Format:       "BC7_UNORM",
			ScalePercent: scalePercent,
			ModOutputDir: modOut,
			RelPath:      "tex/square.dds",
		}
		var got []CompressionResult
		for r := range RunPool(context.Background(), backend.primary, backend.fallback, []Job{job}, 1) {
			got = append(got, r)
		}
		if len(got) != 1 {
			t.Fatalf("got %d results, want 1", len(got))
		}
		return got[0]
	}

	first := run(100)
	if !first.Success || first.OutputSkipped {
		t.Fatalf("first run: %+v, want a compressed success", first)
	}
	out := filepath.Join(modOut, "tex", "square.dds")
	before, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}

	second := run(25)
	if !second.Success || !second.OutputSkipped {
		t.Fatalf("second run: %+v, want a skipped success", second)
	}
	after, _ := os.ReadFile(out)
	if string(before) != string(after) {
		t.Errorf("skipped output was rewritten")
	}
	info, err := scan.ParseDDS(out)
	if err != nil {
		t.Fatal(err)
	}
	if info.Width != gen.w || info.Height != gen.h {
		t.Errorf("skipped output is %dx%d, want the first run's %dx%d", info.Width, info.Height, gen.w, gen.h)
	}
	if srcAfter, _ := os.ReadFile(srcPath); string(srcAfter) != string(srcBefore) {
		t.Errorf("source changed in Mod Output Mode")
	}
}

// In-place mode is unchanged by the size limits: the source is replaced under its
// own name, the staging directory is gone afterwards, and no backup-style copy is
// left beside it.
func TestInPlaceRealBackendScaleReplacesSource(t *testing.T) {
	compressBin := repoToolPath(t, "compressonator-bc7e")
	texconvBin := repoToolPath(t, "texconv")
	gen := e2eSources["square"]
	dir := t.TempDir()
	name := "Foo.DDS"
	if err := os.WriteFile(filepath.Join(dir, name), synthRGBADDS(gen.w, gen.h, gen.gen(gen.w, gen.h)), 0644); err != nil {
		t.Fatal(err)
	}
	job := Job{
		Asset:        scan.Asset{Path: filepath.Join(dir, name), Width: gen.w, Height: gen.h, SourceMipCount: 1},
		Format:       "BC7_UNORM",
		ScalePercent: 50,
		OutputDir:    dir,
	}
	backend := dispatchBackends(compressBin, texconvBin)
	if r := backend.run(job); !r.Success {
		t.Fatalf("in-place compression failed: %v %s", r.Err, r.Stderr)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != name {
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Fatalf("dir holds %v, want only %s", names, name)
	}
	info, err := scan.ParseDDS(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	if info.Width != 128 || info.Height != 128 || info.Format != "BC7_UNORM" {
		t.Errorf("in-place output %dx%d %s, want 128x128 BC7_UNORM", info.Width, info.Height, info.Format)
	}
}

// e2eBackends is the production pair: compressonator-bc7e primary, texconv fallback.
type e2eBackends struct {
	primary, fallback Backend
}

func dispatchBackends(compressBin, texconvBin string) e2eBackends {
	return e2eBackends{NewCompressonatorBackend(compressBin), NewTexconvBackend(texconvBin)}
}

func (b e2eBackends) run(job Job) CompressionResult {
	return dispatch(context.Background(), b.primary, b.fallback, job)
}
