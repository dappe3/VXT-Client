package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"
)

const defaultScale = 2
const displayMarker = ".vxt-scale-v1"
const originalOptions = "options.txt.vxt-3.1.0.bak"
const previousOptions = "options.txt.vxt-last.bak"

// Only the keys explicitly changed by the player are written. In particular,
// opening VXT never resets unrelated game preferences or a mod's own keys.
type Display struct {
	Scale, Distance, Simulation, FPS int
	Sync                             string
}
type DisplayEdit struct {
	Scale, Distance, Simulation, FPS *int
	Sync                             *bool
}

func (d DisplayEdit) values() (map[string]string, error) {
	out := map[string]string{}
	for _, entry := range []struct {
		k      string
		n      *int
		lo, hi int
	}{
		{"guiScale", d.Scale, 0, 16}, {"renderDistance", d.Distance, 2, 32},
		{"simulationDistance", d.Simulation, 5, 32}, {"maxFps", d.FPS, 10, 260},
	} {
		if entry.n == nil {
			continue
		}
		v := *entry.n
		if v < entry.lo || v > entry.hi || (entry.k == "maxFps" && v%10 != 0) {
			return nil, errors.New("Görüntü ayarı izin verilen aralığın dışında.")
		}
		out[entry.k] = strconv.Itoa(v)
	}
	if d.Sync != nil {
		out["enableVsync"] = strconv.FormatBool(*d.Sync)
	}
	return out, nil
}
func displayOf(raw []byte) Display {
	var d Display
	d.Scale = -1
	for line := range strings.Lines(strings.TrimPrefix(string(raw), "\ufeff")) {
		k, v, ok := strings.Cut(strings.TrimSpace(line), ":")
		if !ok {
			continue
		}
		v = strings.TrimSpace(v)
		if k == "enableVsync" && (v == "true" || v == "false") {
			d.Sync = v
		}
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 || n > 10000 {
			continue
		}
		switch strings.TrimSpace(k) {
		case "guiScale":
			d.Scale = n
		case "renderDistance":
			d.Distance = n
		case "simulationDistance":
			d.Simulation = n
		case "maxFps":
			d.FPS = n
		}
	}
	return d
}
func patchOptions(raw []byte, updates map[string]string) []byte {
	var out strings.Builder
	text := string(raw)
	if strings.HasPrefix(text, "\ufeff") {
		out.WriteString("\ufeff")
		text = strings.TrimPrefix(text, "\ufeff")
	}
	nl := "\n"
	if strings.Contains(text, "\r\n") {
		nl = "\r\n"
	}
	written := map[string]bool{}
	for line := range strings.Lines(text) {
		key, _, ok := strings.Cut(line, ":")
		key = strings.TrimSpace(key)
		value, change := updates[key]
		if !ok || !change {
			out.WriteString(line)
			continue
		}
		if written[key] {
			continue
		}
		out.WriteString(key + ":" + value)
		if strings.HasSuffix(line, "\r\n") {
			out.WriteString("\r\n")
		} else if strings.HasSuffix(line, "\n") {
			out.WriteString("\n")
		}
		written[key] = true
	}
	for _, key := range []string{"guiScale", "renderDistance", "simulationDistance", "maxFps", "enableVsync"} {
		if value, ok := updates[key]; ok && !written[key] {
			if len(text) > 0 && !strings.HasSuffix(out.String(), "\n") {
				out.WriteString(nl)
			}
			out.WriteString(key + ":" + value + nl)
		}
	}
	return []byte(out.String())
}

func readOptions(dir string) ([]byte, error) {
	b, e := os.ReadFile(filepath.Join(dir, "options.txt"))
	if os.IsNotExist(e) {
		return nil, nil
	}
	if e != nil {
		return nil, e
	}
	if !utf8.Valid(b) || bytes.IndexByte(b, 0) >= 0 {
		return nil, errors.New("options.txt biçimi tanınmadı. Dosya korunuyor.")
	}
	return b, nil
}

// The marker is per game directory and is committed after the options file.
// A later Minecraft-side change (including Auto) wins, even on repair.
func syncDisplay(dir string, edit DisplayEdit) (Display, error) {
	fields, err := edit.values()
	if err != nil {
		return Display{}, err
	}
	raw, err := readOptions(dir)
	if err != nil {
		return Display{}, err
	}
	marker := filepath.Join(dir, displayMarker)
	_, err = os.Stat(marker)
	first := os.IsNotExist(err)
	if err != nil && !first {
		return Display{}, err
	}
	before := displayOf(raw)
	if _, set := fields["guiScale"]; !set && (first || before.Scale < 0) {
		fields["guiScale"] = strconv.Itoa(defaultScale)
	}
	if len(fields) == 0 {
		return before, nil
	}
	data := raw
	if len(data) == 0 {
		data = []byte("lang:tr_tr\n")
	}
	data = patchOptions(data, fields)
	if !bytes.Equal(raw, data) {
		if len(raw) > 0 {
			if first {
				backup := filepath.Join(dir, originalOptions)
				if _, e := os.Stat(backup); os.IsNotExist(e) {
					if e = atomicWrite(backup, raw); e != nil {
						return before, e
					}
				} else if e != nil {
					return before, e
				}
			} else if e := atomicWrite(filepath.Join(dir, previousOptions), raw); e != nil {
				return before, e
			}
		}
		// Refuse to overwrite a simultaneous external edit.
		current, e := readOptions(dir)
		if e != nil {
			return before, e
		}
		if !bytes.Equal(current, raw) {
			return before, errors.New("Oyun seçenekleri değişti. Tekrar dene.")
		}
		if err = atomicWrite(filepath.Join(dir, "options.txt"), data); err != nil {
			return before, err
		}
	}
	if first {
		if err = atomicWrite(marker, []byte("VXT 3.1.0\n")); err != nil {
			return displayOf(data), err
		}
	}
	return displayOf(data), nil
}

func (a *App) updateDisplay(edit DisplayEdit) error {
	d, err := syncDisplay(a.game, edit)
	if err != nil {
		a.state.DisplayIssue = true
		a.add("Görüntü ayarları uygulanamadı • " + err.Error())
		return fmt.Errorf("Görüntü ayarları kaydedilemedi. %w", err)
	}
	a.state.Display = d
	a.state.DisplayIssue = false
	return nil
}
