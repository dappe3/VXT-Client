package main

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestVersionMatrix(t *testing.T) {
	if len(library.Games) != 27 {
		t.Fatal("catalog length")
	}
	dir := os.Getenv("VXT_MATRIX")
	if dir == "" && os.Getenv("VXT_LIVE_MATRIX") != "1" {
		t.Skip("set VXT_MATRIX for saved metadata or VXT_LIVE_MATRIX=1 to download official metadata")
	}
	root := t.TempDir()
	app, e := newApp(root, 8)
	if e != nil {
		t.Fatal(e)
	}
	copyFile := func(src string, dst string) {
		b, err := os.ReadFile(filepath.Join(dir, src+".json"))
		if err != nil {
			t.Fatal(err)
		}
		if err = atomicWrite(filepath.Join(root, dst), b); err != nil {
			t.Fatal(err)
		}
	}
	ids := map[string]bool{}
	for _, g := range library.Games {
		if ids[g.ID] {
			t.Fatal(g.ID)
		}
		ids[g.ID] = true
		meta := g.specs()
		if dir != "" {
			copyFile(g.ID, meta[0].Path)
			copyFile(library.Java[g.Java].Component, meta[1].Path)
			var stored versionInfo
			if e := readJSON(root, meta[0].Path, &stored); e != nil {
				t.Fatal(e)
			}
			copyFile("assets-"+stored.AssetIndex.ID, "assets/indexes/"+stored.AssetIndex.ID+".json")
		}
		p, e := loadPlan(context.Background(), root, g.ID)
		if e != nil {
			t.Fatal(g.ID, e)
		}
		var v versionInfo
		if e := readJSON(root, meta[0].Path, &v); e != nil {
			t.Fatal(e)
		}
		known := map[string]bool{}
		total := g.Size + meta[1].Size + v.AssetIndex.Size
		for _, f := range p.Files {
			total += f.Size
			if known[f.Path] || strings.Contains(f.Path, "windows-arm64") || strings.Contains(f.Path, "windows-x86") || strings.Contains(f.Path, "natives-linux") || strings.Contains(f.Path, "natives-macos") {
				t.Fatal(g.ID, f.Path)
			}
			known[f.Path] = true
		}
		if int((total+1048575)/1048576) != g.MiB || !known[g.runtimeFolder()+"/bin/javaw.exe"] || !known[p.Log] || !known["versions/"+g.ID+"/"+g.ID+".jar"] || len(p.Classes) < 25 {
			t.Fatal(g.ID, total)
		}
		if _, e = app.call(Action{Kind: "select", Name: g.ID}); e != nil {
			t.Fatal(e)
		}
		cfg := app.cfg.Settings
		cfg.Quick = true
		cfg.Name = "VXT_99"
		args := app.args(cfg, p)
		if strings.Contains(strings.Join(args, " "), "$"+"{") || !slices.Contains(args, g.ID) || !slices.Contains(args, app.game) || !slices.Contains(args, serverHost) || !slices.Contains(args, "-cp") || !slices.Contains(args, p.Index) {
			t.Fatal(g.ID, args)
		}
		if (g.ID == "1.19.4") != slices.Contains(args, "--server") {
			t.Fatal(g.ID)
		}
		if g.Java == 25 && !slices.Contains(args, "--enable-native-access=ALL-UNNAMED") {
			t.Fatal(g.ID)
		}
		data, e := os.ReadFile(filepath.Join(app.game, "servers.dat"))
		if e != nil || !bytes.Contains(data, []byte(serverHost)) {
			t.Fatal(g.ID, e)
		}
		t.Logf("%8s  Java %2d   %d files   %d MiB", g.ID, g.Java, len(p.Files), g.MiB)
	}
}
func TestSwitchAndFavorites(t *testing.T) {
	root := t.TempDir()
	a, err := newApp(root, 8)
	if err != nil {
		t.Fatal(err)
	}
	if a.cfg.Version != version || a.game != filepath.Join(root, "game") {
		t.Fatal(a.cfg)
	}
	if _, err = a.call(Action{Kind: "select", Name: "../game"}); err == nil {
		t.Fatal("unlisted version")
	}
	a.state.Phase = "install"
	if _, err = a.call(Action{Kind: "select", Name: "1.20.1"}); err == nil {
		t.Fatal("mutated active version")
	}
	a.state.Phase = "idle"
	if _, err = a.call(Action{Kind: "select", Name: "1.20.1"}); err != nil {
		t.Fatal(err)
	}
	if _, err = a.call(Action{Kind: "star", Name: "1.21.4"}); err != nil {
		t.Fatal(err)
	}
	b, err := newApp(root, 8)
	if err != nil || b.cfg.Version != "1.20.1" || !slices.Contains(b.cfg.Favorites, "1.21.4") || b.game == filepath.Join(root, "game") {
		t.Fatal(err)
	}
	if _, err = b.call(Action{Kind: "star", Name: "1.21.4"}); err != nil || len(b.cfg.Favorites) != 0 {
		t.Fatal(err)
	}
}
func TestWorldSnapshots(t *testing.T) {
	dir := t.TempDir()
	a, e := newApp(dir, 8)
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if _, e = worldsBackup(ctx, a.game, dir, version); e == nil {
		t.Fatal("empty snapshot")
	}
	for _, s := range []string{"Dünya/level.dat", "Dünya/region/x.mca", "Dünya/session.lock"} {
		if e = atomicWrite(filepath.Join(a.game, "saves", s), []byte("version 1")); e != nil {
			t.Fatal(e)
		}
	}
	os.Symlink(filepath.Join(dir, "settings.json"), filepath.Join(a.game, "saves", "link"))
	name, e := worldsBackup(ctx, a.game, dir, version)
	if e != nil {
		t.Fatal(e)
	}
	z, e := zip.OpenReader(filepath.Join(dir, "backups", name))
	if e != nil {
		t.Fatal(e)
	}
	defer z.Close()
	if len(z.File) != 2 || z.File[0].Name != "saves/Dünya/level.dat" {
		t.Fatal(z.File)
	}
	cancel()
	if _, err := worldsBackup(ctx, a.game, dir, version); err == nil {
		t.Fatal("not cancelled")
	}
}
func TestFileReuse(t *testing.T) {
	base := t.TempDir()
	t.Setenv("APPDATA", base)
	f := fileSpec{Path: "libraries/fixture.jar", SHA1: "a94a8fe5ccb19ba61c4c0873d391e987982fbbd3", Size: 4}
	path := filepath.Join(base, ".minecraft", f.Path)
	dest := filepath.Join(base, "local", f.Path)
	if err := atomicWrite(path, []byte("junk")); err != nil {
		t.Fatal(err)
	}
	if reuse(dest, f) {
		t.Fatal("bad hash accepted")
	}
	if err := atomicWrite(path, []byte("test")); err != nil {
		t.Fatal(err)
	}
	if !reuse(dest, f) || !validFile(dest, f, true) {
		t.Fatal(fmt.Errorf("missing verified copy"))
	}
}
