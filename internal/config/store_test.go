package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNormalizeDefaultsAndFallbacks(t *testing.T) {
	got := normalize(Config{
		Language:         "fr",
		Theme:            "sepia",
		PreferredEncoder: "invalid",
		DefaultPreset:    "",
	})
	if got.Language != "es" {
		t.Fatalf("Language = %q, want es", got.Language)
	}
	if got.Theme != "dark" {
		t.Fatalf("Theme = %q, want dark", got.Theme)
	}
	if got.PreferredEncoder != "auto" {
		t.Fatalf("PreferredEncoder = %q, want auto", got.PreferredEncoder)
	}
	if got.DefaultPreset != "discord_10mb" {
		t.Fatalf("DefaultPreset = %q, want discord_10mb", got.DefaultPreset)
	}
}

func TestStoreSaveAndLoadAtomic(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	s := &Store{
		path: path,
		cfg:  DefaultConfig(),
	}

	want := Config{
		Language:         "en",
		Theme:            "light",
		PreferredEncoder: "nvenc",
		DefaultOutputDir: `D:\Out`,
		CustomFFmpegDir:  `C:\ffmpeg\bin`,
		OpenFolderOnDone: true,
		DefaultPreset:    "tv_smart",
	}
	if err := s.Save(want); err != nil {
		t.Fatalf("Save failed: %v", err)
	}

	if _, err := os.Stat(path + ".tmp"); !os.IsNotExist(err) {
		t.Fatalf("expected no .tmp file left behind, stat err=%v", err)
	}

	reloaded := &Store{
		path: path,
		cfg:  DefaultConfig(),
	}
	if err := reloaded.load(); err != nil {
		t.Fatalf("load failed: %v", err)
	}
	if reloaded.Get() != want {
		t.Fatalf("reloaded config mismatch:\n got: %+v\nwant: %+v", reloaded.Get(), want)
	}
}
