package main

import (
	"context"
	"crypto/sha512"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestModMatrix(t *testing.T) {
	if len(book.Games) != len(library.Games) {
		t.Fatal("catalogs differ")
	}
	for id := range book.Files {
		if _, err := moduleFile(id); err != nil {
			t.Fatalf("%s %v", id, err)
		}
	}
	for _, g := range library.Games {
		kit := book.Games[g.ID]
		var keys []string
		for k, o := range kit.Options {
			if book.Files[o.File].Size != o.Bytes || o.Bytes <= 0 {
				t.Fatal(g.ID, k)
			}
			if isOption(k) {
				keys = append(keys, k)
			}
		}
		if len(keys) == 0 || len(kit.Classpath) < 2 {
			t.Fatal(g.ID)
		}
		plan := launchPlan{Classes: []string{"libraries/org/ow2/asm/a.jar", "client.jar"}}
		if err := extendPlan(&plan, g.ID, Pack{Keys: keys}); err != nil || len(plan.Files) != 0 || len(plan.Classes) != 2 {
			t.Fatal("vanilla changed")
		}
		if err := extendPlan(&plan, g.ID, Pack{Enabled: true, Keys: keys}); err != nil {
			t.Fatal(g.ID, err)
		}
		if len(plan.Mods) != len(kit.Options) || len(plan.Classes) != len(kit.Classpath)+1 {
			t.Fatal(g.ID, "bad resolution")
		}
		seen := map[string]bool{}
		for _, f := range plan.Files {
			if seen[f.Path] {
				t.Fatal("duplicate", f.Path)
			}
			seen[f.Path] = true
		}
		t.Log(g.ID, len(keys), "options", len(plan.Mods)-len(keys), "libraries")
	}
	for _, k := range []string{"../outside", "fabric-api", "unknown", "modernfix"} {
		if _, err := resolve("1.21.11", []string{k}); err == nil {
			t.Fatal(k)
		}
	}
	keys, err := resolve("1.21.11", []string{"iris", "sodium-extra"})
	if err != nil || !slices.Contains(keys, "sodium") || !slices.Contains(keys, "fabric-api") {
		t.Fatal(keys, err)
	}
}
func TestStudioAndConsent(t *testing.T) {
	root := t.TempDir()
	a, err := newApp(root, 16)
	if err != nil {
		t.Fatal(err)
	}
	p := a.prefs
	p.Accent = "rose"
	p.Friends = []string{"Test_123"}
	p.Packs[version] = Pack{Enabled: true, Keys: []string{"iris"}, Sets: []ModSet{{Title: "Görsel", Keys: []string{"sodium"}}}}
	if _, err := a.call(Action{Kind: "prefs", Name: version, Studio: p}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.call(Action{Kind: "repair", Accept: true, Config: a.cfg.Settings}); err == nil || !strings.Contains(err.Error(), "onay") {
		t.Fatal("missing consent", err)
	}
	b, err := newApp(root, 16)
	if err != nil || b.prefs.Accent != "rose" || len(b.prefs.Packs[version].Sets) != 1 {
		t.Fatal(err)
	}
	p.Friends = []string{"bad name!"}
	if err := p.validate(); err == nil {
		t.Fatal("invalid name")
	}
}
func TestModuleSources(t *testing.T) {
	f, err := moduleFile(book.Games[version].Options["sodium"].File)
	if err != nil {
		t.Fatal(err)
	}
	for _, u := range []string{"https://example.org/m.jar", "http://cdn.modrinth.com/m.jar", "https://cdn.modrinth.com/m.exe"} {
		bad := f
		bad.URL = u
		if bad.validate() == nil {
			t.Fatal(u)
		}
	}
	bad := f
	bad.SHA512 = "ab"
	if bad.validate() == nil {
		t.Fatal("checksum")
	}
	bad = f
	bad.Path = "modules/../a.jar"
	if bad.validate() == nil {
		t.Fatal("path")
	}
}
func TestStaging(t *testing.T) {
	root := t.TempDir()
	ctx := context.Background()
	for _, d := range []string{"game/mods", "modules"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0700); err != nil {
			t.Fatal(err)
		}
	}
	old := filepath.Join(root, "game/mods/own.jar")
	data := []byte("sample")
	f := fileSpec{Size: int64(len(data)), SHA512: fmt.Sprintf("%x", sha512.Sum512(data)), Path: "modules/test.jar"}
	for _, file := range []string{old, filepath.Join(root, f.Path)} {
		if err := os.WriteFile(file, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	p := launchPlan{Mods: []fileSpec{f}}
	clean, err := stageMods(ctx, root, &p)
	if err != nil {
		t.Fatal(err)
	}
	if !validFile(filepath.Join(p.ModDir, "test.jar"), f, true) {
		t.Fatal("staging")
	}
	clean()
	if _, err := os.Stat(p.ModDir); !os.IsNotExist(err) || !validFile(old, f, true) {
		t.Fatal("isolation")
	}
	p.Mods[0].SHA512 = strings.Repeat("0", 128)
	if _, err := stageMods(ctx, root, &p); err == nil {
		t.Fatal("bad file accepted")
	}
}
func TestLiveMods(t *testing.T) {
	if os.Getenv("VXT_LIVE_MODS") != "1" {
		t.Skip("optional HTTPS downloads")
	}
	root := t.TempDir()
	a, err := newApp(root, 16)
	if err != nil {
		t.Fatal(err)
	}
	p := launchPlan{}
	if err := extendPlan(&p, "1.21.11", Pack{Enabled: true, Keys: []string{"iris", "zoomify", "lithium", "modmenu", "appleskin", "chat-heads", "entityculling", "ferrite-core", "mouse-tweaks", "sodium-extra", "immediatelyfast", "3dskinlayers"}}); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := install(ctx, root, p.Files, true, func(Progress) {}); err != nil {
		t.Fatal(err)
	}
	for _, f := range p.Files {
		if downloaded, err := ensureFile(ctx, root, f, true); err != nil || downloaded {
			t.Fatal("cache", f.Path, err)
		}
	}
	clean, err := stageMods(ctx, root, &p)
	if err != nil {
		t.Fatal(err)
	}
	defer clean()
	args := a.args(a.cfg.Settings, p)
	if !slices.Contains(args, "-Dfabric.modsFolder="+p.ModDir) || !slices.Contains(args, "net.fabricmc.loader.impl.launch.knot.KnotClient") {
		t.Fatal("arguments")
	}
	t.Log(len(p.Files), "files validated and cached,", len(p.Mods), "mods staged")
}
