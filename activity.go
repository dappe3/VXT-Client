package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Local only. No usernames, chat, paths or server addresses are recorded.
type SessionSummary struct {
	Start          int64
	Duration       int64
	Version        string
	Modded, Failed bool
}

func (a *App) history() []SessionSummary {
	var list []SessionSummary
	if readJSON(a.root, "activity.json", &list) != nil {
		return nil
	}
	return list[:min(30, len(list))]
}
func (a *App) finished(start time.Time, id string, modded, failed bool) {
	seconds := max(0, int64(time.Since(start).Seconds()))
	a.state.TotalSeconds += seconds
	total, _ := json.Marshal(a.state.TotalSeconds)
	if e := atomicWrite(filepath.Join(a.root, "playtime.json"), total); e != nil {
		a.add("Süre kaydedilemedi • " + e.Error())
	}
	list := append([]SessionSummary{{start.Unix(), seconds, id, modded, failed}}, a.history()...)
	data, _ := json.Marshal(list[:min(30, len(list))])
	if e := atomicWrite(filepath.Join(a.root, "activity.json"), data); e != nil {
		a.add("Oyun geçmişi kaydedilemedi • " + e.Error())
	}
	a.state.Started = 0
}

// Show one actionable hint without sending game logs to a remote service.
func gameHint(path string, modded bool) string {
	f, e := os.Open(path)
	if e == nil {
		defer f.Close()
		if s, e := f.Stat(); e == nil {
			b := make([]byte, min(s.Size(), 256<<10))
			n, _ := f.ReadAt(b, s.Size()-int64(len(b)))
			msg := strings.ToLower(string(b[:n]))
			for _, x := range []struct{ needle, tip string }{
				{"incompatible mods found", "Mod sürümleri uyuşmuyor. Bir kez modsuz çalıştırıp paket seçimini kontrol et."},
				{"outofmemoryerror", "Java bellek sınırına ulaşmış olabilir. Diğer uygulamaları kapatıp RAM ayarını kontrol et."},
				{"could not reserve enough space", "Java belleği ayıramadı. Ayarlar’dan RAM sınırını düşür."},
				{"glfw error 65542", "OpenGL başlatılamadı. Ekran kartı sürücünü kontrol et."},
				{"no space left on device", "Diskte boş alan açıp dosyaları onar."},
				{"not enough space on the disk", "Diskte boş alan açıp dosyaları onar."},
				{"unsupportedclassversionerror", "Java sürümüyle uyumsuz bir bileşen var. Sürümü ve mod paketini kontrol et."},
			} {
				if strings.Contains(msg, x.needle) {
					return x.tip
				}
			}
		}
	}
	if modded {
		return "Bir kez modsuz dene. Kayıtlı mod seçimin korunur."
	}
	return "Ayarlar’dan dosyaları doğrula ve onar. Ayrıntılar oyun.log dosyasında."
}
