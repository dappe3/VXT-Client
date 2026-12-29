package main

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// All snapshots are user initiated. Use a rooted filesystem so only files
// inside the selected instance's saves directory can enter the archive.
func worldsBackup(ctx context.Context, game, root, versionID string) (string, error) {
	if _, ok := lookup(versionID); !ok {
		return "", errors.New("Geçersiz sürüm.")
	}
	source, err := os.OpenRoot(filepath.Join(game, "saves"))
	if err != nil {
		return "", err
	}
	defer source.Close()
	dir := filepath.Join(root, "backups")
	if err = os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(dir, ".vxt-*.part")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	writer := zip.NewWriter(tmp)
	count := 0
	err = fs.WalkDir(source.FS(), ".", func(rel string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err = ctx.Err(); err != nil {
			return err
		}
		if d.IsDir() || !d.Type().IsRegular() || d.Name() == "session.lock" {
			return nil
		}
		meta, err := d.Info()
		if err != nil {
			return err
		}
		if !meta.Mode().IsRegular() {
			return nil
		}
		f, err := source.Open(filepath.FromSlash(rel))
		if err != nil {
			return err
		}
		defer f.Close()
		h, err := zip.FileInfoHeader(meta)
		if err != nil {
			return err
		}
		h.Name = "saves/" + rel
		h.Method = zip.Deflate
		out, err := writer.CreateHeader(h)
		if err != nil {
			return err
		}
		var total int64
		for {
			if err = ctx.Err(); err != nil {
				return err
			}
			n, readErr := io.CopyN(out, f, 512*1024)
			total += n
			if readErr == io.EOF {
				break
			}
			if readErr != nil {
				return readErr
			}
		}
		if total != meta.Size() {
			return fmt.Errorf("Yedekleme sırasında değişen dosya: %s", rel)
		}
		count++
		return nil
	})
	eZip := writer.Close()
	eFile := tmp.Close()
	for _, e := range []error{err, eZip, eFile, ctx.Err()} {
		if e != nil {
			return "", e
		}
	}
	if count == 0 {
		return "", errors.New("Bu sürümde yedeklenecek dünya bulunamadı.")
	}
	name := "VXT-" + versionID + "-" + time.Now().Format("20060102-150405.000") + ".zip"
	target := filepath.Join(dir, name)
	if err = os.Rename(tmp.Name(), target); err != nil {
		return "", err
	}
	return name, nil
}
func (a *App) runBackup(ctx context.Context, id string) {
	name, err := worldsBackup(ctx, a.dirFor(id), a.root, id)
	a.mu.Lock()
	defer a.mu.Unlock()
	a.stop()
	a.stop = nil
	switch {
	case errors.Is(err, context.Canceled):
		a.change("idle", "Yedekleme iptal edildi.")
	case err != nil:
		a.add(err.Error())
		a.state.Hint = "Dünyalar klasörünü ve boş disk alanını kontrol et."
		a.change("error", "Yedek oluşturulamadı. "+err.Error())
	default:
		a.change("idle", "Yedek kaydedildi • "+name)
	}
}
