package lastusedprobe

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/blang/semver"
	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag/colors"
	"github.com/pulumi/pulumi/sdk/v3/go/common/workspace"
)

// setup creates a cached plugin under a fresh PULUMI_HOME and returns its dir, marker and spec.
func setup(t *testing.T) (string, string, workspace.PluginDescriptor) {
	home := t.TempDir()
	t.Setenv("PULUMI_HOME", home)
	t.Setenv("PULUMI_IGNORE_AMBIENT_PLUGINS", "true")
	dir := filepath.Join(home, "plugins", "resource-mock-v1.0.0")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	bin := "pulumi-resource-mock"
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	if err := os.WriteFile(filepath.Join(dir, bin), []byte{}, 0o700); err != nil { //nolint:gosec
		t.Fatal(err)
	}
	v := semver.MustParse("1.0.0")
	return dir, dir + ".lastused", workspace.PluginDescriptor{Name: "mock", Kind: apitype.ResourcePlugin, Version: &v}
}

func use(t *testing.T, spec workspace.PluginDescriptor) {
	d := diag.DefaultSink(os.Stderr, os.Stderr, diag.FormatOptions{Color: colors.Never})
	if _, err := workspace.GetPluginPath(t.Context(), d, spec, nil); err != nil {
		t.Fatal(err)
	}
}

func mtime(t *testing.T, p string) time.Time {
	st, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	return st.ModTime()
}

func TestLastUsedCIRemarkBackdated(t *testing.T) {
	dir, marker, spec := setup(t)
	use(t, spec)
	old := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(marker, old, old); err != nil {
		t.Fatal(err)
	}
	t.Logf("after backdate: mtime=%s", mtime(t, marker).Format(time.RFC3339Nano))

	use(t, spec)
	now := time.Now()
	m := mtime(t, marker)
	lu := (&workspace.PluginInfo{Path: dir}).LastUsedTime()
	t.Logf("now=%s stat.mtime=%s lastUsed=%s",
		now.Format(time.RFC3339Nano), m.Format(time.RFC3339Nano), lu.Format(time.RFC3339Nano))
	if d := now.Sub(m); d < -5*time.Second || d > 5*time.Second {
		t.Errorf("stat mtime not refreshed: off by %s", d)
	}
	if d := now.Sub(lu); d < -5*time.Second || d > 5*time.Second {
		t.Errorf("LastUsedTime not refreshed: off by %s", d)
	}
}

func TestLastUsedCIRemarkAfterSleep(t *testing.T) {
	_, marker, spec := setup(t)
	use(t, spec)
	m1 := mtime(t, marker)
	time.Sleep(2 * time.Second)
	use(t, spec)
	m2 := mtime(t, marker)
	t.Logf("first=%s second=%s delta=%s", m1.Format(time.RFC3339Nano), m2.Format(time.RFC3339Nano), m2.Sub(m1))
	if m2.Sub(m1) < time.Second {
		t.Errorf("mtime did not advance by >= 1s: delta=%s", m2.Sub(m1))
	}
}
