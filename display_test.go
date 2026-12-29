package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func readTest(t *testing.T, dir, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestScaleForEveryVersion(t *testing.T) {
	a, e := newApp(t.TempDir(), 16)
	if e != nil {
		t.Fatal(e)
	}
	for _, g := range library.Games {
		if _, e = a.call(Action{Kind: "select", Name: g.ID}); e != nil {
			t.Fatal(e)
		}
		if a.state.Display.Scale != 2 || readTest(t, a.game, "options.txt") != "lang:tr_tr\nguiScale:2\n" {
			t.Fatal(g.ID)
		}
		if e := atomicWrite(filepath.Join(a.game, "options.txt"), []byte("guiScale:0\nlang:en_us\n")); e != nil {
			t.Fatal(e)
		}
	}
	for _, g := range library.Games {
		if _, e = a.call(Action{Kind: "select", Name: g.ID}); e != nil {
			t.Fatal(e)
		}
		a.seed()
		if a.state.Display.Scale != 0 || readTest(t, a.game, "options.txt") != "guiScale:0\nlang:en_us\n" {
			t.Fatal(g.ID)
		}
	}
}

func TestUpgradeOptions(t *testing.T) {
	for _, input := range []string{
		"lang:en_us\nguiScale:0\nmySetting:one:two\n",
		"version:4671\r\nlang:tr_tr\r\nguiScale:4\r\nrenderDistance:18",
		"\ufeffguiScale:1\nkey_key.jump:key.keyboard.space\nguiScale:3\n",
		"myKey:abc\nresourcePacks:[\"vanilla\",\"file/xyz.zip\"]",
		"lang:tr_tr\nmaxFps:130\nenableVsync:false\n",
	} {
		root := t.TempDir()
		a, e := newApp(root, 8)
		if e != nil {
			t.Fatal(e)
		}
		original := filepath.Join(a.game, "options.txt")
		if e = atomicWrite(original, []byte(input)); e != nil {
			t.Fatal(e)
		}
		a.seed()
		data := readTest(t, a.game, "options.txt")
		if strings.Count(data, "guiScale:") != 1 || !strings.Contains(data, "guiScale:2") || readTest(t, a.game, originalOptions) != input {
			t.Fatal(data)
		}
		for line := range strings.Lines(strings.TrimPrefix(input, "\ufeff")) {
			if !strings.HasPrefix(line, "guiScale:") && !strings.Contains(data, line) {
				t.Fatal(line, data)
			}
		}
		if strings.Contains(input, "\r\n") && strings.Contains(strings.ReplaceAll(data, "\r\n", ""), "\n") {
			t.Fatal("CRLF changed")
		}
		n := 3
		if _, err := a.call(Action{Kind: "display", Name: version, Display: DisplayEdit{Scale: &n}}); err != nil {
			t.Fatal(err)
		}
		if readTest(t, a.game, previousOptions) != data {
			t.Fatal("last backup lost")
		}
		b, e := newApp(root, 8)
		if e != nil {
			t.Fatal(e)
		}
		b.resume()
		if b.state.Display.Scale != 3 || readTest(t, a.game, originalOptions) != input {
			t.Fatal("player choice lost")
		}
	}
}
func TestDisplaySafeguards(t *testing.T) {
	a, _ := newApp(t.TempDir(), 12)
	if err := atomicWrite(filepath.Join(a.game, "options.txt"), []byte{1, 0, 1}); err != nil {
		t.Fatal(err)
	}
	a.seed()
	if !a.state.DisplayIssue || !bytes.Equal([]byte(readTest(t, a.game, "options.txt")), []byte{1, 0, 1}) {
		t.Fatal("unreadable file changed")
	}
	os.Remove(filepath.Join(a.game, "options.txt"))
	a.seed()
	n, f, d, m, s := 2, 120, 12, 8, false
	r := Action{Kind: "display", Name: version, Display: DisplayEdit{Scale: &n, FPS: &f, Distance: &d, Simulation: &m, Sync: &s}}
	if _, err := a.call(r); err != nil {
		t.Fatal(err)
	}
	if a.state.Display != (Display{2, 12, 8, 120, "false"}) {
		t.Fatal(a.state.Display)
	}
	old := readTest(t, a.game, "options.txt")
	n = 100
	if _, err := a.call(r); err == nil {
		t.Fatal("invalid scale")
	}
	n = 4
	a.state.Phase = "game"
	if _, err := a.call(r); err == nil {
		t.Fatal("game active")
	}
	a.state.Phase = "idle"
	r.Name = "1.20"
	if _, err := a.call(r); err == nil {
		t.Fatal("wrong game")
	}
	if readTest(t, a.game, "options.txt") != old {
		t.Fatal("unintended changes")
	}
}
func TestActivityAndHints(t *testing.T) {
	a, _ := newApp(t.TempDir(), 8)
	for i := 0; i < 32; i++ {
		a.finished(time.Now().Add(-60*time.Second), version, i%2 == 0, false)
	}
	list := a.history()
	if len(list) != 30 || list[0].Modded || !list[1].Modded || list[0].Duration < 60 || a.state.TotalSeconds < 32*60 {
		t.Fatal(list)
	}
	if _, err := a.call(Action{Kind: "clearActivity"}); err != nil || len(a.history()) != 0 || a.state.TotalSeconds < 32*60 {
		t.Fatal("clear activity")
	}
	path := filepath.Join(a.root, "oyun.log")
	for message, want := range map[string]string{"java.lang.OutOfMemoryError": "RAM", "Incompatible mods found!": "modsuz", "GLFW error 65542": "OpenGL"} {
		if e := atomicWrite(path, []byte(message)); e != nil {
			t.Fatal(e)
		}
		if !strings.Contains(gameHint(path, true), want) {
			t.Fatal(message)
		}
	}
}
func TestBrokenConfigDoesNotPartiallyLoad(t *testing.T) {
	root := t.TempDir()
	bad := []byte(`{"Name":"VXT_99","Accepted":true,"RAM":"oops"}`)
	if err := atomicWrite(filepath.Join(root, "settings.json"), bad); err != nil {
		t.Fatal(err)
	}
	a, _ := newApp(root, 12)
	if a.cfg.Accepted || a.cfg.Name != "" || readTest(t, root, "settings.unreadable.json") != string(bad) {
		t.Fatal("incomplete config accepted")
	}
}

func TestSingleLaunch(t *testing.T) {
	config := Settings{Quick: true, Version: version}
	mods := Pack{Enabled: true, Keys: []string{"sodium"}}
	for _, x := range []struct {
		mode          string
		quick, modded bool
	}{{"server", true, true}, {"menu", false, true}, {"vanilla", false, false}, {"", true, true}} {
		c, p, e := launchChoices(config, mods, "play", x.mode)
		if e != nil || c.Quick != x.quick || p.Enabled != x.modded || !config.Quick || !mods.Enabled || len(mods.Keys) != 1 {
			t.Fatal(x.mode, c, p, e)
		}
		_, p, e = launchChoices(config, mods, "repair", x.mode)
		if e != nil || !p.Enabled {
			t.Fatal("repair must use configured pack")
		}
	}
}
