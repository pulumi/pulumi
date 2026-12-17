package workspace

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLastUsedCIRemarkBackdated(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "resource-x-v1.0.0")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	marker := dir + pluginLastUsedSuffix

	markPluginUsed(dir)
	old := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(marker, old, old); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(marker)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("after backdate: mtime=%s", st.ModTime().Format(time.RFC3339Nano))

	markPluginUsed(dir)
	now := time.Now()
	st, err = os.Stat(marker)
	if err != nil {
		t.Fatal(err)
	}
	lu := (&PluginInfo{Path: dir}).LastUsedTime()
	t.Logf("now=%s stat.mtime=%s lastUsed=%s",
		now.Format(time.RFC3339Nano), st.ModTime().Format(time.RFC3339Nano), lu.Format(time.RFC3339Nano))
	if d := now.Sub(st.ModTime()); d < -5*time.Second || d > 5*time.Second {
		t.Errorf("stat mtime not refreshed: off by %s", d)
	}
	if d := now.Sub(lu); d < -5*time.Second || d > 5*time.Second {
		t.Errorf("LastUsedTime not refreshed: off by %s", d)
	}
}

func TestLastUsedCIRemarkAfterSleep(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "resource-x-v1.0.0")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	marker := dir + pluginLastUsedSuffix

	markPluginUsed(dir)
	st1, err := os.Stat(marker)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Second)
	markPluginUsed(dir)
	st2, err := os.Stat(marker)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("first=%s second=%s delta=%s",
		st1.ModTime().Format(time.RFC3339Nano), st2.ModTime().Format(time.RFC3339Nano), st2.ModTime().Sub(st1.ModTime()))
	if st2.ModTime().Sub(st1.ModTime()) < time.Second {
		t.Errorf("mtime did not advance by >= 1s: delta=%s", st2.ModTime().Sub(st1.ModTime()))
	}
}
