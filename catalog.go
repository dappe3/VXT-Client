package main

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

//go:embed releases.json
var releaseData []byte

const version = "1.21.11" // Default and original world folder
const appVer = "3.1.0"
const manifestBase = "https://piston-meta.mojang.com/v1/packages/"

type Game struct {
	ID, Date, SHA1 string
	Java, MiB      int
	Size           int64
}
type Runtime struct {
	Component, SHA1 string
	Size            int64
}
type Catalog struct {
	Games []Game
	Java  map[int]Runtime
}

var library = func() Catalog {
	var c Catalog
	if err := json.Unmarshal(releaseData, &c); err != nil {
		panic(err)
	}
	return c
}()

func lookup(id string) (Game, bool) {
	for _, g := range library.Games {
		if g.ID == id {
			return g, true
		}
	}
	return Game{}, false
}
func (g Game) specs() []fileSpec {
	j := library.Java[g.Java]
	return []fileSpec{
		{URL: manifestBase + g.SHA1 + "/" + g.ID + ".json", SHA1: g.SHA1, Size: g.Size, Path: "meta/games/" + g.ID + ".json"},
		{URL: manifestBase + j.SHA1 + "/manifest.json", SHA1: j.SHA1, Size: j.Size, Path: "meta/" + j.Component + ".json"},
	}
}
func (g Game) runtimeFolder() string { return fmt.Sprintf("java%d", g.Java) }
func (a *App) dirFor(id string) string {
	if id == version {
		return filepath.Join(a.root, "game")
	}
	return filepath.Join(a.root, "instances", id, "game")
}
func (a *App) installed() []string {
	var ids []string
	for _, g := range library.Games {
		if _, err := os.Stat(filepath.Join(a.root, "meta", "installed-"+g.ID)); err == nil {
			if _, err = os.Stat(filepath.Join(a.root, "versions", g.ID, g.ID+".jar")); err == nil {
				ids = append(ids, g.ID)
			}
		}
	}
	return ids
}
func (a *App) busy() bool {
	return a.state.Phase != "idle" && a.state.Phase != "error"
}

// Selection is serialized with launch, repair and backup. Save directories
// intentionally never follow a path supplied directly by the UI.
func (a *App) choose(id string, persist bool) error {
	g, ok := lookup(id)
	if !ok {
		return errors.New("Bu sürüm katalogda yok.")
	}
	if a.busy() {
		return errors.New("Sürüm değiştirmek için açık işlemin bitmesini bekle.")
	}
	dir := a.dirFor(id)
	for _, folder := range []string{"", "resourcepacks", "screenshots", "saves"} {
		if err := os.MkdirAll(filepath.Join(dir, folder), 0700); err != nil {
			return err
		}
	}
	for _, folder := range []string{"", "java", "jna", "lwjgl", "netty"} {
		if err := os.MkdirAll(filepath.Join(a.root, "natives", id, folder), 0700); err != nil {
			return err
		}
	}
	cfg := a.cfg
	cfg.Version = g.ID
	if persist {
		if err := a.save(cfg); err != nil {
			return err
		}
	} else {
		a.cfg = cfg
	}
	a.game = dir
	a.state.Version = id
	a.state.Dir = dir
	a.state.Ready = slices.Contains(a.state.Installed, id)
	a.state.Progress = Progress{}
	a.state.Phase = "idle"
	a.state.Message = ""
	a.state.Hint = ""
	a.state.Display = Display{Scale: -1}
	a.state.DisplayIssue = false
	if persist {
		a.add(fmt.Sprintf("Minecraft %s seçildi • otomatik Java %d", id, g.Java))
		a.seed()
	}
	return nil
}
func (a *App) gameArgs(c Settings, p launchPlan) []string {
	size := strings.Split(c.Resolution, "x")
	g, _ := lookup(c.Version)
	mainClass := "net.minecraft.client.main.Main"
	if p.ModDir != "" {
		mainClass = "net.fabricmc.loader.impl.launch.knot.KnotClient"
	}
	args := []string{mainClass, "--username", c.Name, "--version", g.ID,
		"--gameDir", a.dirFor(g.ID), "--assetsDir", filepath.Join(a.root, "assets"),
		"--assetIndex", p.Index, "--uuid", localID(c.Name), "--accessToken", "0", "--versionType", "release",
		"--width", size[0], "--height", size[1]}
	if p.UserType {
		args = append(args, "--userType", "legacy")
	}
	if c.Fullscreen {
		args = append(args, "--fullscreen")
	}
	if c.Quick {
		if g.ID == "1.19.4" {
			args = append(args, "--server", serverHost, "--port", "25565")
		} else {
			args = append(args, "--quickPlayMultiplayer", serverHost)
		}
	}
	return args
}
