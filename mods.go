package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// The catalog is read-only. WebView2 sends project keys, never paths, hashes or URLs.
//
//go:embed mods.json
var catalogData []byte

type ModDef struct{ Key, Title, Category, Text, Icon, Project string }
type ModChoice struct {
	File, Version string
	Beta          bool
	Requires      []string
	Bytes         int64
}
type BuildKit struct {
	Classpath []string
	Options   map[string]ModChoice
}
type Book struct {
	Loader string
	Defs   []ModDef
	Games  map[string]BuildKit
	Files  map[string]fileSpec
}

var book = func() Book {
	var b Book
	if err := json.Unmarshal(catalogData, &b); err != nil {
		panic(err)
	}
	return b
}()

type ModSet struct {
	Title string
	Keys  []string
}
type Pack struct {
	Enabled bool
	Keys    []string
	Sets    []ModSet
}
type Preferences struct {
	Scene, Accent       string
	Cursor              bool
	Friends, Favourites []string
	Packs               map[string]Pack
}

func getPrefs(root string) Preferences {
	var s Preferences
	err := readJSON(root, "studio.json", &s)
	// The only 1.21.2 Footsteps build actually requires Minecraft 1.21.3.
	// Remove that one selection before validating existing 3.0.0 profiles.
	if pack, ok := s.Packs["1.21.2"]; err == nil && ok {
		drop := func(k string) bool { return k == "presence-footsteps" }
		pack.Keys = slices.DeleteFunc(pack.Keys, drop)
		if len(pack.Keys) == 0 {
			pack.Enabled = false
		}
		for i := range pack.Sets {
			pack.Sets[i].Keys = slices.DeleteFunc(pack.Sets[i].Keys, drop)
		}
		pack.Sets = slices.DeleteFunc(pack.Sets, func(set ModSet) bool { return len(set.Keys) == 0 })
		s.Packs["1.21.2"] = pack
	}
	if err != nil || s.validate() != nil {
		if !os.IsNotExist(err) {
			if b, e := os.ReadFile(filepath.Join(root, "studio.json")); e == nil {
				_ = atomicWrite(filepath.Join(root, "studio.unreadable.json"), b)
			}
		}
		s = Preferences{Scene: "ember", Accent: "ruby", Cursor: true}
	}
	if s.Packs == nil {
		s.Packs = map[string]Pack{}
	}
	return s
}
func isOption(k string) bool {
	for _, d := range book.Defs {
		if d.Key == k {
			return d.Category != "Kitaplık"
		}
	}
	return false
}
func (s Preferences) validate() error {
	bad := errors.New("Stüdyo ayarları geçersiz.")
	if !slices.Contains([]string{"ember", "winter", "night"}, s.Scene) || !slices.Contains([]string{"ruby", "rose", "flame"}, s.Accent) || len(s.Friends) > 64 || len(s.Favourites) > 64 {
		return bad
	}
	for _, k := range s.Favourites {
		if !isOption(k) {
			return bad
		}
	}
	for _, n := range s.Friends {
		if !validName.MatchString(n) {
			return bad
		}
	}
	for v, p := range s.Packs {
		if _, ok := lookup(v); !ok || len(p.Sets) > 12 {
			return bad
		}
		if _, err := resolve(v, p.Keys); err != nil {
			return err
		}
		if p.Enabled && len(p.Keys) == 0 {
			return bad
		}
		for _, preset := range p.Sets {
			if _, err := resolve(v, preset.Keys); err != nil || len(preset.Keys) == 0 || strings.TrimSpace(preset.Title) == "" || len([]rune(preset.Title)) > 24 {
				return bad
			}
		}
	}
	return nil
}
func (a *App) saveStudio(p Preferences) error {
	if err := p.validate(); err != nil {
		return err
	}
	b, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	if err = atomicWrite(filepath.Join(a.root, "studio.json"), b); err == nil {
		a.prefs = p
	}
	return err
}
func (a *App) studioData() any {
	v := a.cfg.Version
	kit := book.Games[v]
	var bytes int64
	for _, lib := range kit.Classpath {
		bytes += book.Files[lib].Size
	}
	return map[string]any{"Version": v, "Prefs": a.prefs, "Defs": book.Defs, "Options": kit.Options, "Loader": book.Loader, "LoaderBytes": bytes}
}
func resolve(v string, keys []string) ([]string, error) {
	kit, ok := book.Games[v]
	if !ok || len(keys) > len(book.Defs) {
		return nil, errors.New("Geçersiz sürüm veya mod listesi.")
	}
	if len(keys) == 0 {
		return nil, nil
	}
	marks := map[string]byte{}
	var list []string
	var visit func(string) error
	visit = func(k string) error {
		if marks[k] == 2 {
			return nil
		}
		item, ok := kit.Options[k]
		if !ok || marks[k] == 1 {
			return fmt.Errorf("%s için gerekli mod bulunamadı: %s", v, k)
		}
		marks[k] = 1
		for _, key := range item.Requires {
			if err := visit(key); err != nil {
				return err
			}
		}
		marks[k] = 2
		list = append(list, k)
		return nil
	}
	if err := visit("fabric-api"); err != nil {
		return nil, err
	}
	for _, k := range keys {
		if !isOption(k) {
			return nil, errors.New("Bu mod seçilemiyor.")
		}
		if err := visit(k); err != nil {
			return nil, err
		}
	}
	return list, nil
}

var validJar = regexp.MustCompile("^[A-Za-z0-9_.+-]+[.]jar$")

func moduleFile(id string) (fileSpec, error) {
	f, ok := book.Files[id]
	if !ok || !validJar.MatchString(id) || f.Size <= 0 || len(f.SHA512) != 128 {
		return f, errors.New("Geçersiz mod dosyası.")
	}
	f.Path = "modules/" + id
	return f, f.validate()
}
func extendPlan(plan *launchPlan, v string, pack Pack) error {
	if !pack.Enabled {
		return nil
	}
	keys, err := resolve(v, pack.Keys)
	if err != nil {
		return err
	}
	if len(keys) == 0 {
		return errors.New("Mod seçimi boş.")
	}
	kit := book.Games[v]
	classes := make([]string, 0, len(kit.Classpath))
	for _, id := range kit.Classpath {
		f, err := moduleFile(id)
		if err != nil {
			return err
		}
		plan.Files = append(plan.Files, f)
		classes = append(classes, f.Path)
	}
	// Loader-provided ASM must take precedence over older vanilla copies.
	for _, c := range plan.Classes {
		if !strings.HasPrefix(c, "libraries/org/ow2/asm/") {
			classes = append(classes, c)
		}
	}
	plan.Classes = classes
	for _, k := range keys {
		f, err := moduleFile(kit.Options[k].File)
		if err != nil {
			return err
		}
		plan.Files = append(plan.Files, f)
		plan.Mods = append(plan.Mods, f)
	}
	return nil
}

// A fresh isolated directory for every run. Never rename or delete game/mods.
func stageMods(ctx context.Context, root string, p *launchPlan) (func(), error) {
	noop := func() {}
	if len(p.Mods) == 0 {
		return noop, nil
	}
	base := filepath.Join(root, "sessions")
	if err := os.MkdirAll(base, 0700); err != nil {
		return noop, err
	}
	dir, err := os.MkdirTemp(base, "fabric-")
	if err != nil {
		return noop, err
	}
	cleanup := func() {
		for _, f := range p.Mods {
			os.Remove(filepath.Join(dir, filepath.Base(f.Path)))
		}
		os.Remove(dir)
	}
	for _, f := range p.Mods {
		if err = ctx.Err(); err != nil {
			cleanup()
			return noop, err
		}
		src := filepath.Join(root, filepath.FromSlash(f.Path))
		dst := filepath.Join(dir, filepath.Base(f.Path))
		err = os.Link(src, dst)
		if err != nil {
			err = copyJar(src, dst, f.Size)
		}
		if err != nil || !validFile(dst, f, true) {
			cleanup()
			return noop, fmt.Errorf("Mod hazırlanamadı: %s", filepath.Base(f.Path))
		}
	}
	p.ModDir = dir
	return cleanup, nil
}
func copyJar(src, dst string, size int64) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, io.LimitReader(in, size+1))
	ce := out.Close()
	if err != nil {
		return err
	}
	return ce
}
