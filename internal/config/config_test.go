package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadSaveRoundtrip(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("OCCTL_STATE", dir)
	c := Default()
	c.Mode = ModeWarp
	c.WarpDefault = "salida-2"
	c.CustomProxy = "socks5://127.0.0.1:1080"
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	got, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if got.Mode != ModeWarp || got.WarpDefault != "salida-2" || got.CustomProxy != "socks5://127.0.0.1:1080" {
		t.Errorf("roundtrip: %+v", got)
	}
}

func TestLoadMissing(t *testing.T) {
	t.Setenv("OCCTL_STATE", filepath.Join(t.TempDir(), "noexiste"))
	got, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if got.Mode != ModeDirect || got.RouterPort != 8899 {
		t.Errorf("default inesperado: %+v", got)
	}
}

func TestWarpServicesIndex(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("OCCTL_STATE", dir)
	if err := os.MkdirAll(filepath.Join(dir, "warp"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := SaveWarpServices([]WarpService{
		{Name: "salida-1", Port: 42902},
		{Name: "salida-2", Port: 42903},
	}, "salida-1"); err != nil {
		t.Fatal(err)
	}
	list, m := WarpServices()
	if len(list) != 2 {
		t.Fatalf("WarpServices len = %d", len(list))
	}
	if m["salida-2"] == nil || m["salida-2"].Port != 42903 {
		t.Errorf("map por nombre falla: %+v", m)
	}
}

func TestResolveMode(t *testing.T) {
	c := Default()
	c.Mode = ModeTor
	if c.ResolveMode("") != ModeTor || c.ResolveMode("auto") != ModeTor {
		t.Error("auto debería resolver al modo persistente")
	}
	if c.ResolveMode(ModeWarp) != ModeWarp {
		t.Error("modo explícito debería ganar")
	}
}
