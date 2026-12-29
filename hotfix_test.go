package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestGraphicsCompatibilityPins(t *testing.T) {
	// Pinned groups were checked together using Fabric Loader's ModResolver.
	for _, tc := range []struct{ v, sod, iris, extra, reeses string }{
		{"26.2", "xJZxADzI", "gxZWWnKH", "GJjGKm2A", "py1X8ZGN"},
		{"26.1.2", "tZQ3jqnf", "sZbVsl2Q", "nP6HUWD1", "qeZF1wFJ"},
		{"1.21.3", "LL4puCl1", "xQYJAYTI", "ZQ3k4KzW", "KoUrx3jJ"},
		{"1.21.2", "gXZfuKxx", "qyGMuaY6", "ZQ3k4KzW", "4sugrjBi"},
	} {
		for key, id := range map[string]string{"sodium": tc.sod, "iris": tc.iris, "sodium-extra": tc.extra, "reeses-sodium-options": tc.reeses} {
			if got := book.Games[tc.v].Options[key].File; got != key+"-"+id+".jar" {
				t.Fatal(tc.v, key, got)
			}
		}
		keys, err := resolve(tc.v, []string{"iris", "reeses-sodium-options", "sodium-extra"})
		if err != nil || !slices.Contains(keys, "sodium") || len(keys) != 5 {
			t.Fatal(tc.v, keys, err)
		}
	}
}

func TestUpgrade300(t *testing.T) {
	root := t.TempDir()
	before := Preferences{Scene: "winter", Accent: "rose", Cursor: true, Friends: []string{"Player1"}, Favourites: []string{"iris", "presence-footsteps"}, Packs: map[string]Pack{
		"26.2":   {Enabled: true, Keys: []string{"iris", "sodium-extra", "reeses-sodium-options"}, Sets: []ModSet{{Title: "Kızıl", Keys: []string{"sodium", "iris"}}}},
		"1.21.2": {Enabled: true, Keys: []string{"presence-footsteps"}, Sets: []ModSet{{Title: "Eski", Keys: []string{"presence-footsteps"}}, {Title: "Kalsın", Keys: []string{"iris", "presence-footsteps"}}}},
		"1.21.3": {Enabled: true, Keys: []string{"presence-footsteps"}},
	}}
	data, err := json.Marshal(before)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(root, "studio.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	cfg := Config{Settings: Settings{Version: "26.2", Name: "VXT_1", RAM: 4, Resolution: "1280x720"}, Accepted: true}
	data, err = json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(root, "settings.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	a, err := newApp(root, 12)
	if err != nil {
		t.Fatal(err)
	}
	s := a.prefs
	pay := s.Packs["26.2"]
	other := s.Packs["1.21.2"]
	if a.cfg.Version != "26.2" || a.cfg.Name != "VXT_1" || s.Scene != "winter" || len(s.Friends) != 1 || len(s.Favourites) != 2 || !pay.Enabled || !slices.Equal(pay.Keys, before.Packs["26.2"].Keys) || len(pay.Sets) != 1 || pay.Sets[0].Title != "Kızıl" || !s.Packs["1.21.3"].Enabled {
		t.Fatal("lost upgrade data", s)
	}
	if other.Enabled || len(other.Keys) != 0 || len(other.Sets) != 1 || other.Sets[0].Title != "Kalsın" || !slices.Equal(other.Sets[0].Keys, []string{"iris"}) {
		t.Fatal("bad migration", other)
	}
	if err := a.saveStudio(s); err != nil {
		t.Fatal(err)
	}
	if !getPrefs(root).Packs["26.2"].Enabled {
		t.Fatal("reload")
	}
}

func TestLiveUpgrade262(t *testing.T) {
	if os.Getenv("VXT_LIVE_MODS") != "1" {
		t.Skip("optional Fabric and Modrinth downloads")
	}
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "modules"), 0700); err != nil {
		t.Fatal(err)
	}
	// Stale artifacts may remain in the cache. None may enter the new session.
	stale := []string{"sodium-ptevCkYt.jar", "sodium-extra-JLwO95QA.jar", "reeses-sodium-options-fZ8fhgCc.jar"}
	for _, name := range stale {
		if err := os.WriteFile(filepath.Join(root, "modules", name), []byte("old"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	var plan launchPlan
	if err := extendPlan(&plan, "26.2", Pack{Enabled: true, Keys: []string{"iris", "sodium", "sodium-extra", "reeses-sodium-options"}}); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := install(ctx, root, plan.Files, true, func(Progress) {}); err != nil {
		t.Fatal(err)
	}
	clean, err := stageMods(ctx, root, &plan)
	if err != nil {
		t.Fatal(err)
	}
	defer clean()
	files, err := os.ReadDir(plan.ModDir)
	if err != nil || len(files) != 5 {
		t.Fatal(files, err)
	}
	for _, f := range files {
		if slices.Contains(stale, f.Name()) {
			t.Fatal("stale module", f.Name())
		}
		t.Log(f.Name())
	}
	for _, id := range []string{"sodium-xJZxADzI.jar", "iris-gxZWWnKH.jar", "sodium-extra-GJjGKm2A.jar", "reeses-sodium-options-py1X8ZGN.jar"} {
		if !validFile(filepath.Join(plan.ModDir, id), book.Files[id], true) {
			t.Fatal(id)
		}
	}
	for _, s := range stale {
		if b, err := os.ReadFile(filepath.Join(root, "modules", s)); err != nil || !strings.EqualFold(string(b), "old") {
			t.Fatal("touched stale cache", s)
		}
	}
}
