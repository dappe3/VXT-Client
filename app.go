package main

import (
	"context"
	"crypto/md5"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const discordURL = "https://discord.gg/sbwvfKnqXp"
const eulaURL = "https://www.minecraft.net/eula"

var validName = regexp.MustCompile("^[a-zA-Z0-9_]{3,16}$")
var resolutions = []string{"1280x720", "1366x768", "1600x900", "1920x1080", "2560x1440"}

type Settings struct {
	Name, Version                       string
	RAM                                 int
	Resolution                          string
	Quick, Fullscreen, Motion, Minimize bool
}
type Config struct {
	Settings
	Profiles  []string
	Favorites []string
	Accepted  bool
}
type State struct {
	Display        Display
	DisplayIssue   bool
	Hint           string
	Started        int64
	Phase, Message string
	Version, Dir   string
	Installed      []string
	Progress       Progress
	Server         ServerStatus
	Logs           []string
	Ready          bool
	TotalSeconds   int64
}
type Action struct {
	Once             string
	Display          DisplayEdit
	Studio           Preferences
	ModConsent       bool
	Kind             string
	Config           Settings
	Accept, Shortcut bool
	Name             string
}
type App struct {
	prefs        Preferences
	mu           sync.Mutex
	root, game   string
	cfg          Config
	state        State
	ramMax       int
	lastPing     time.Time
	stop         context.CancelFunc
	open         func(string) error
	shortcut     func() error
	window       func(bool)
	processAlive func(int) bool
}

func newApp(root string, memory int) (*App, error) {
	a := &App{root: root, game: filepath.Join(root, "game"), ramMax: min(16, max(2, memory-2))}
	for _, p := range []string{a.game, filepath.Join(a.game, "resourcepacks"), filepath.Join(a.game, "screenshots"), filepath.Join(a.root, "natives")} {
		if err := os.MkdirAll(p, 0700); err != nil {
			return nil, err
		}
	}
	a.prefs = getPrefs(root)
	a.state.Phase = "idle"
	a.cfg.Settings = Settings{Version: version, RAM: min(4, a.ramMax), Resolution: resolutions[0], Motion: true, Minimize: true}
	loaded := a.cfg
	if err := readJSON(root, "settings.json", &loaded); err == nil {
		a.cfg = loaded
	} else if !os.IsNotExist(err) {
		if b, e := os.ReadFile(filepath.Join(root, "settings.json")); e == nil {
			_ = atomicWrite(filepath.Join(root, "settings.unreadable.json"), b)
		}
		a.add("Ayar dosyası okunamadı. Varsayılan ayarlar kullanılacak.")
	}
	if _, ok := lookup(a.cfg.Version); !ok {
		a.cfg.Version = version
	}
	a.cfg.Favorites = slices.DeleteFunc(a.cfg.Favorites, func(id string) bool { _, ok := lookup(id); return !ok })
	a.cfg.RAM = min(a.ramMax, max(2, a.cfg.RAM))
	if !slices.Contains(resolutions, a.cfg.Resolution) {
		a.cfg.Resolution = resolutions[0]
	}
	if !validName.MatchString(a.cfg.Name) {
		a.cfg.Name = ""
	}
	a.cfg.Profiles = slices.DeleteFunc(a.cfg.Profiles, func(s string) bool { return !validName.MatchString(s) })
	if len(a.cfg.Profiles) > 8 {
		a.cfg.Profiles = a.cfg.Profiles[:8]
	}
	_ = readJSON(root, "playtime.json", &a.state.TotalSeconds)
	a.state.Installed = a.installed()
	if err := a.choose(a.cfg.Version, false); err != nil {
		return nil, err
	}
	a.add("VXT Client " + appVer + " • Minecraft Java " + a.cfg.Version)
	return a, nil
}
func (a *App) seed() {
	if err := ensureServer(a.game); err != nil {
		a.add(err.Error())
	} else {
		a.add("VXT SMP • " + serverHost + " sunucu listesinde.")
	}
	_ = a.updateDisplay(DisplayEdit{})
}
func (a *App) add(line string) {
	a.state.Logs = append(a.state.Logs, time.Now().Format("15:04:05")+"  "+line)
	if len(a.state.Logs) > 150 {
		a.state.Logs = a.state.Logs[1:]
	}
}
func (a *App) change(phase, msg string) {
	if phase != "error" {
		a.state.Hint = ""
	}
	a.state.Phase = phase
	a.state.Message = msg
	if msg != "" {
		a.add(msg)
	}
}
func (a *App) snapshot() State {
	a.mu.Lock()
	defer a.mu.Unlock()
	s := a.state
	s.Logs = slices.Clone(s.Logs)
	s.Installed = slices.Clone(s.Installed)
	return s
}
func (a *App) save(c Config) error {
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	if err = atomicWrite(filepath.Join(a.root, "settings.json"), b); err == nil {
		a.cfg = c
	}
	return err
}
func (a *App) ping() {
	if a.state.Server.Checking || time.Since(a.lastPing) < 4*time.Second {
		return
	}
	a.lastPing = time.Now()
	a.state.Server.Checking = true
	go func() { s, _ := queryServer(); a.mu.Lock(); defer a.mu.Unlock(); a.state.Server = s }()
}
func (a *App) call(r Action) (any, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	switch r.Kind {
	case "display":
		if a.busy() || a.cfg.Version != r.Name {
			return nil, errors.New("Görüntü ayarları için işlemin bitmesini bekle ve seçili sürümü kontrol et.")
		}
		if err := a.updateDisplay(r.Display); err != nil {
			return nil, err
		}
		a.add("Görüntü ayarları kaydedildi • " + a.cfg.Version)
		return a.state.Display, nil
	case "activity":
		return a.history(), nil
	case "clearActivity":
		if a.busy() {
			return nil, errors.New("Önce açık işlemi tamamla.")
		}
		return nil, atomicWrite(filepath.Join(a.root, "activity.json"), []byte("[]"))
	case "studio":
		return a.studioData(), nil
	case "prefs":
		if a.busy() || a.cfg.Version != r.Name {
			return nil, errors.New("Sürüm değişti veya işlem devam ediyor.")
		}
		if e := a.saveStudio(r.Studio); e != nil {
			return nil, e
		}
		return a.prefs, nil
	case "project":
		for _, d := range book.Defs {
			if d.Key == r.Name {
				return nil, a.open("https://modrinth.com/mod/" + d.Project)
			}
		}
		return nil, errors.New("Bilinmeyen proje")
	case "shaders", "worlds", "cache":
		dir := filepath.Join(a.game, "shaderpacks")
		if r.Kind == "worlds" {
			dir = filepath.Join(a.game, "saves")
		}
		if r.Kind == "cache" {
			dir = filepath.Join(a.root, "modules")
		}
		if err := os.MkdirAll(dir, 0700); err != nil {
			return nil, err
		}
		return nil, a.open(dir)
	case "init":
		return map[string]any{"cfg": a.cfg, "state": a.state, "max": a.ramMax, "dir": a.game, "version": a.cfg.Version, "games": library.Games, "build": appVer, "host": serverHost}, nil
	case "select":
		if err := a.choose(r.Name, true); err != nil {
			return nil, err
		}
		return a.cfg, nil
	case "star":
		if _, ok := lookup(r.Name); !ok {
			return nil, errors.New("Geçersiz sürüm.")
		}
		c := a.cfg
		c.Favorites = slices.Clone(c.Favorites)
		if i := slices.Index(c.Favorites, r.Name); i >= 0 {
			c.Favorites = slices.Delete(c.Favorites, i, i+1)
		} else {
			c.Favorites = append(c.Favorites, r.Name)
		}
		return c, a.save(c)
	case "backup":
		if a.busy() {
			return nil, errors.New("Yedek almadan önce oyunu kapat.")
		}
		ctx, cancel := context.WithCancel(context.Background())
		a.stop = cancel
		a.change("backup", "Dünyalar yedekleniyor…")
		go a.runBackup(ctx, a.cfg.Version)
		return nil, nil
	case "backups":
		dir := filepath.Join(a.root, "backups")
		if err := os.MkdirAll(dir, 0700); err != nil {
			return nil, err
		}
		return nil, a.open(dir)
	case "ping":
		a.ping()
		return nil, nil
	case "stop":
		if a.stop != nil {
			a.stop()
		}
		return nil, nil
	case "folder", "shots", "packs", "logs", "discord", "eula", "licenses":
		target := map[string]string{"folder": a.game, "shots": filepath.Join(a.game, "screenshots"), "packs": filepath.Join(a.game, "resourcepacks"), "logs": a.root, "discord": discordURL, "eula": eulaURL, "licenses": filepath.Join(a.root, "Lisanslar.txt")}[r.Kind]
		return nil, a.open(target)
	case "shortcut":
		return nil, a.shortcut()
	case "forget":
		c := a.cfg
		c.Profiles = slices.DeleteFunc(slices.Clone(c.Profiles), func(n string) bool { return n == r.Name })
		if c.Name == r.Name {
			c.Name = ""
		}
		return c, a.save(c)
	case "save", "play", "repair":
		c := a.cfg
		c.Settings = r.Config
		if c.Version != a.cfg.Version {
			return nil, errors.New("Seçili sürüm değişti, yeniden dene.")
		}
		if c.RAM < 2 || c.RAM > a.ramMax || !slices.Contains(resolutions, c.Resolution) {
			return nil, errors.New("Oyun ayarlarını kontrol et.")
		}
		if c.Name != "" && !validName.MatchString(c.Name) || r.Kind == "play" && c.Name == "" {
			return nil, errors.New("İsim 3–16 karakter olmalı. İngilizce harf, sayı ve _ kullanabilirsin.")
		}
		if r.Kind == "save" {
			if a.busy() {
				return nil, errors.New("İşlem sürerken oyun ayarları değiştirilemez.")
			}
			return c, a.save(c)
		}
		if a.busy() {
			return nil, errors.New("Oyun ya da bir işlem zaten açık.")
		}
		if !c.Accepted && !r.Accept {
			return nil, errors.New("İlk kurulum onayı gerekli.")
		}
		launch, pack, err := launchChoices(c.Settings, a.prefs.Packs[c.Version], r.Kind, r.Once)
		if err != nil {
			return nil, err
		}
		if pack.Enabled && !r.ModConsent {
			return nil, errors.New("Seçili üçüncü taraf modlar için onay gerekiyor.")
		}
		c.Accepted = true
		if r.Kind == "play" {
			names := []string{c.Name}
			for _, name := range c.Profiles {
				if name != c.Name && len(names) < 8 {
					names = append(names, name)
				}
			}
			c.Profiles = names
		}
		if err := a.save(c); err != nil {
			return nil, err
		}
		if r.Shortcut {
			if err := a.shortcut(); err != nil {
				a.add("Kısayol oluşturulamadı • " + err.Error())
			} else {
				a.add("Masaüstü kısayolu oluşturuldu.")
			}
		}
		a.state.Hint = ""
		a.state.Progress = Progress{}
		ctx, cancel := context.WithCancel(context.Background())
		a.stop = cancel
		a.change("install", "Sürüm bilgileri kontrol ediliyor…")
		go a.run(ctx, launch, r.Kind == "repair", pack)
		return c, nil
	}
	return nil, errors.New("Bilinmeyen işlem")
}

// These overrides apply to one process. Only the normal settings are saved.
func launchChoices(c Settings, pack Pack, kind, mode string) (Settings, Pack, error) {
	if kind == "play" {
		switch mode {
		case "server":
			c.Quick = true
		case "menu":
			c.Quick = false
		case "vanilla":
			c.Quick = false
			pack = Pack{}
		case "":
		default:
			return c, pack, errors.New("Başlatma seçeneği geçersiz.")
		}
	}
	return c, pack, nil
}

func (a *App) run(ctx context.Context, c Settings, repair bool, pack Pack) {
	err := a.prepare(ctx, c, repair, pack)
	a.mu.Lock()
	cancelled := a.stop != nil && ctx.Err() == context.Canceled
	defer a.mu.Unlock()
	if a.stop != nil {
		a.stop()
		a.stop = nil
	}
	if err != nil {
		if cancelled || errors.Is(err, context.Canceled) {
			a.change("idle", "İşlem iptal edildi. Tamamlanan dosyalar korundu.")
		} else {
			a.add(err.Error())
			if a.state.Phase == "game" {
				a.state.Hint = gameHint(filepath.Join(a.root, "oyun.log"), pack.Enabled)
				a.change("error", "Oyun beklenmedik şekilde kapandı. Günlüğü kontrol et.")
			}
			if a.state.Phase == "starting" {
				a.state.Hint = "Java başlatılamadı. Dosyaları onarıp RAM ayarını kontrol et."
				a.change("error", "Java başlatılamadı. Ayarlardan dosyaları onar.")
			}
			if a.state.Phase == "install" {
				a.state.Hint = "Bağlantını ve boş disk alanını kontrol et. Tekrar başlatınca doğrulanmış dosyalar kullanılır."
				a.change("error", "Kurulum tamamlanamadı. Ayrıntılar günlükte.")
			}
		}
	} else if repair {
		a.change("idle", "Dosyalar doğrulandı. Oyun hazır.")
	} else {
		a.change("idle", "Oyun kapandı.")
	}
}
func (a *App) prepare(ctx context.Context, c Settings, repair bool, pack Pack) error {
	g, _ := lookup(c.Version)
	p, err := loadPlan(ctx, a.root, c.Version)
	if err != nil {
		return err
	}
	a.mu.Lock()
	a.change("install", fmt.Sprintf("Minecraft %s ve Java %d kontrol ediliyor…", g.ID, g.Java))
	if pack.Enabled {
		a.add(fmt.Sprintf("Fabric %s • %d mod seçildi.", book.Loader, len(pack.Keys)))
	}
	a.mu.Unlock()
	if err = extendPlan(&p, g.ID, pack); err != nil {
		return err
	}
	err = install(ctx, a.root, p.Files, repair, func(pr Progress) {
		a.mu.Lock()
		defer a.mu.Unlock()
		a.state.Progress = pr
		if pr.Downloaded > 0 {
			a.state.Message = "Eksik dosyalar indiriliyor…"
		}
	})
	if err != nil {
		return err
	}
	if !repair && pack.Enabled {
		cleanup, err := stageMods(ctx, a.root, &p)
		if err != nil {
			return err
		}
		defer cleanup()
	}
	a.mu.Lock()
	if ctx.Err() != nil {
		a.mu.Unlock()
		return ctx.Err()
	}
	a.stop()
	a.stop = nil
	a.add(fmt.Sprintf("%d dosya kontrol edildi • %d dosya indirildi.", len(p.Files), a.state.Progress.Downloaded))
	a.seed()
	a.state.Ready = true
	if err := atomicWrite(filepath.Join(a.root, "meta", "installed-"+g.ID), []byte(g.SHA1)); err != nil {
		a.add(err.Error())
	}
	if !slices.Contains(a.state.Installed, g.ID) {
		a.state.Installed = append(a.state.Installed, g.ID)
	}
	if repair {
		a.mu.Unlock()
		return nil
	}
	a.change("starting", "Minecraft "+g.ID+" başlatılıyor…")
	a.mu.Unlock()
	return a.launch(c, p)
}

// Stable local profile identifier. This does not sign in to Microsoft.
func localID(name string) string {
	id := md5.Sum([]byte("OfflinePlayer:" + name))
	id[6] = (id[6] & 15) | 48
	id[8] = (id[8] & 63) | 128
	return fmt.Sprintf("%x", id)
}
func (a *App) args(c Settings, p launchPlan) []string {
	path := func(rel string) string { return filepath.Join(a.root, filepath.FromSlash(rel)) }
	var cp []string
	for _, file := range p.Classes {
		cp = append(cp, path(file))
	}
	native := filepath.Join(a.root, "natives", c.Version)
	replacer := strings.NewReplacer("$"+"{natives_directory}", native, "$"+"{launcher_name}", "VXT-Client", "$"+"{launcher_version}", appVer, "$"+"{classpath}", strings.Join(cp, string(os.PathListSeparator)))
	jvm := p.JVM
	if len(jvm) == 0 {
		jvm = []string{"-Dminecraft.launcher.brand=VXT-Client", "-cp", "$" + "{classpath}"}
	}
	args := []string{"-Xms512M", fmt.Sprintf("-Xmx%dG", c.RAM), "-XX:+UseG1GC", "-Dlog4j.configurationFile=" + path(p.Log)}
	if p.ModDir != "" {
		args = append(args, "-XX:+UnlockDiagnosticVMOptions", "-XX:-UseBASE64Intrinsics", "-DFabricMcEmu= net.minecraft.client.main.Main ", "-Dfabric.modsFolder="+p.ModDir)
	}
	for _, arg := range jvm {
		args = append(args, replacer.Replace(arg))
	}
	return append(args, a.gameArgs(c, p)...)
}
func (a *App) launch(c Settings, p launchPlan) error {
	log, err := os.Create(filepath.Join(a.root, "oyun.log"))
	if err != nil {
		return err
	}
	defer log.Close()
	g, _ := lookup(c.Version)
	cmd := exec.Command(filepath.Join(a.root, g.runtimeFolder(), "bin", "javaw.exe"), a.args(c, p)...)
	cmd.Dir = a.game
	cmd.Stdout = log
	cmd.Stderr = log
	if err = cmd.Start(); err != nil {
		return err
	}
	start := time.Now()
	pidFile := filepath.Join(a.root, "oyun.pid")
	_ = atomicWrite(pidFile, []byte(strconv.Itoa(cmd.Process.Pid)))
	defer os.Remove(pidFile)
	a.mu.Lock()
	a.state.Started = start.Unix()
	a.change("game", "Minecraft çalışıyor • "+c.Name)
	a.mu.Unlock()
	if c.Minimize {
		a.window(true)
	}
	err = cmd.Wait()
	if c.Minimize {
		a.window(false)
	}
	a.mu.Lock()
	a.finished(start, c.Version, p.ModDir != "", err != nil)
	_ = a.updateDisplay(DisplayEdit{})
	if err != nil {
		a.add("Ayrıntılar için Kayıt klasörü içindeki oyun.log dosyasını aç.")
	}
	a.mu.Unlock()
	return err
}
func (a *App) resume() {
	b, err := os.ReadFile(filepath.Join(a.root, "oyun.pid"))
	pid, _ := strconv.Atoi(string(b))
	if err == nil && pid > 0 && a.processAlive(pid) {
		if b, e := readOptions(a.game); e == nil {
			a.state.Display = displayOf(b)
		}
		a.change("game", "Minecraft zaten çalışıyor.")
		go func() {
			for a.processAlive(pid) {
				time.Sleep(3 * time.Second)
			}
			a.mu.Lock()
			defer a.mu.Unlock()
			os.Remove(filepath.Join(a.root, "oyun.pid"))
			a.seed()
			a.change("idle", "Oyun kapandı.")
		}()
	} else {
		a.seed()
	}
}
