package main

import (
	"context"
	"crypto/sha1"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type fileSpec struct {
	URL, SHA1, Path, ID, SHA512 string
	Size                        int64
}
type versionInfo struct {
	ID, MainClass string
	Arguments     struct{ JVM, Game []json.RawMessage }
	JavaVersion   struct {
		MajorVersion int
		Component    string
	}
	AssetIndex fileSpec
	Downloads  struct{ Client fileSpec }
	Logging    struct{ Client struct{ File fileSpec } }
	Libraries  []struct {
		Name      string
		Downloads struct{ Artifact fileSpec }
		Rules     []struct {
			Action string
			OS     struct{ Name, Arch string }
		}
	}
}
type runtimeList struct {
	Files map[string]struct {
		Type      string
		Downloads struct{ Raw fileSpec }
	}
}
type assetList struct {
	Objects map[string]struct {
		Hash string
		Size int64
	}
}
type launchPlan struct {
	Mods       []fileSpec
	ModDir     string
	Files      []fileSpec
	Classes    []string
	Index, Log string
	JVM        []string
	UserType   bool
}

func makePlan(v versionInfo, j runtimeList, a assetList) (launchPlan, error) {
	var p launchPlan
	g, ok := lookup(v.ID)
	if !ok || v.JavaVersion.MajorVersion != g.Java || v.JavaVersion.Component != library.Java[g.Java].Component || v.MainClass != "net.minecraft.client.main.Main" || v.AssetIndex.ID == "" {
		return p, errors.New("Desteklenmeyen sürüm bilgisi")
	}
	p.Index = v.AssetIndex.ID
	// Conditional JVM items in the pinned manifests are for x86, Mac or
	// optional crash dumps. Keep the full set of common x64 JVM parameters.
	for _, raw := range v.Arguments.JVM {
		var token string
		if json.Unmarshal(raw, &token) == nil {
			p.JVM = append(p.JVM, token)
		}
	}
	for _, raw := range v.Arguments.Game {
		if string(raw) == `"--userType"` {
			p.UserType = true
		}
	}
	if len(p.JVM) == 0 {
		return p, errors.New("JVM parametreleri eksik.")
	}
	add := func(f fileSpec, path string) { f.Path = path; p.Files = append(p.Files, f) }
	for _, lib := range v.Libraries {
		allowed := len(lib.Rules) == 0
		for _, r := range lib.Rules {
			if (r.OS.Name == "" || r.OS.Name == "windows") && (r.OS.Arch == "" || r.OS.Arch == "amd64" || r.OS.Arch == "x86_64") {
				allowed = r.Action == "allow"
			}
		}
		if !allowed || strings.HasSuffix(lib.Name, ":natives-windows-x86") || strings.HasSuffix(lib.Name, ":natives-windows-arm64") {
			continue
		}
		f := lib.Downloads.Artifact
		path := "libraries/" + f.Path
		add(f, path)
		p.Classes = append(p.Classes, path)
	}
	client := "versions/" + g.ID + "/" + g.ID + ".jar"
	add(v.Downloads.Client, client)
	p.Classes = append(p.Classes, client)
	log := v.Logging.Client.File
	p.Log = "assets/log_configs/" + log.ID
	add(log, p.Log)
	var keys []string
	for k := range j.Files {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		x := j.Files[k]
		if x.Type == "directory" {
			continue
		}
		if x.Type != "file" {
			return p, fmt.Errorf("Java paketi desteklenmiyor: %s", k)
		}
		add(x.Downloads.Raw, g.runtimeFolder()+"/"+k)
	}
	seen := make(map[string]bool)
	for _, item := range a.Objects {
		h := item.Hash
		if seen[h] {
			continue
		}
		seen[h] = true
		if len(h) != 40 {
			return p, errors.New("Varlık dizini geçersiz")
		}
		rel := h[:2] + "/" + h
		add(fileSpec{SHA1: h, Size: item.Size, URL: "https://resources.download.minecraft.net/" + rel}, "assets/objects/"+rel)
	}
	sort.SliceStable(p.Files, func(i, j int) bool { return p.Files[i].Size > p.Files[j].Size })
	for _, f := range p.Files {
		if e := f.validate(); e != nil {
			return p, e
		}
	}
	return p, nil
}
func permitted(u *url.URL) bool {
	if u == nil || u.Scheme != "https" || u.User != nil {
		return false
	}
	switch u.Host {
	case "piston-meta.mojang.com", "piston-data.mojang.com", "libraries.minecraft.net", "resources.download.minecraft.net":
		return true
	}
	return false
}
func moduleURL(u *url.URL) bool {
	return u != nil && u.Scheme == "https" && u.User == nil && (u.Host == "maven.fabricmc.net" || u.Host == "cdn.modrinth.com")
}
func (f fileSpec) digest() (hash.Hash, string) {
	if f.SHA512 != "" {
		return sha512.New(), f.SHA512
	}
	return sha1.New(), f.SHA1
}
func (f fileSpec) validate() error {
	u, err := url.Parse(f.URL)
	if f.SHA512 != "" {
		_, hx := hex.DecodeString(f.SHA512)
		if err != nil || !moduleURL(u) || hx != nil || len(f.SHA512) != 128 || f.SHA1 != "" || !strings.HasSuffix(u.Path, ".jar") || f.Size <= 0 || f.Size > 256<<20 || !strings.HasPrefix(f.Path, "modules/") || strings.Contains(f.Path, "..") || !validJar.MatchString(strings.TrimPrefix(f.Path, "modules/")) {
			return errors.New("Geçersiz Fabric kaynağı.")
		}
		return nil
	}
	_, hexErr := hex.DecodeString(f.SHA1)
	if err != nil || hexErr != nil || !permitted(u) || len(f.SHA1) != 40 || f.Size < 0 || f.Size > 1<<30 || !filepath.IsLocal(f.Path) || strings.ContainsAny(f.Path, ":\\") || strings.Contains(f.Path, "..") {
		return fmt.Errorf("Geçersiz dosya tanımı: %s", f.Path)
	}
	return nil
}
func atomicWrite(path string, data []byte) error {
	if e := os.MkdirAll(filepath.Dir(path), 0700); e != nil {
		return e
	}
	f, e := os.CreateTemp(filepath.Dir(path), ".vxt-*")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	_, e = f.Write(data)
	ce := f.Close()
	if e != nil {
		return e
	}
	if ce != nil {
		return ce
	}
	return os.Rename(f.Name(), path)
}
func validFile(path string, f fileSpec, full bool) bool {
	st, e := os.Stat(path)
	if e != nil || !st.Mode().IsRegular() || st.Size() != f.Size {
		return false
	}
	if !full && strings.HasPrefix(f.Path, "assets/objects/") {
		return true
	}
	r, e := os.Open(path)
	if e != nil {
		return false
	}
	defer r.Close()
	h, want := f.digest()
	if _, e = io.Copy(h, r); e != nil {
		return false
	}
	return hex.EncodeToString(h.Sum(nil)) == want
}

var downloader = &http.Client{Timeout: 4 * time.Minute, CheckRedirect: func(req *http.Request, via []*http.Request) error {
	allowed := permitted(req.URL)
	if len(via) > 0 && moduleURL(via[0].URL) {
		allowed = moduleURL(req.URL) && req.URL.Host == via[0].URL.Host
	}
	if len(via) > 4 || !allowed {
		return errors.New("Geçersiz indirme yönlendirmesi")
	}
	return nil
}, Transport: &http.Transport{Proxy: http.ProxyFromEnvironment, ForceAttemptHTTP2: true, MaxIdleConnsPerHost: 12, IdleConnTimeout: 45 * time.Second, ResponseHeaderTimeout: 30 * time.Second, TLSHandshakeTimeout: 20 * time.Second}}

func fetch(ctx context.Context, f fileSpec, dest string) error {
	if err := f.validate(); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, "GET", f.URL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "VXT-Client/"+appVer)
	res, err := downloader.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("%s · HTTP %d", req.URL.Host, res.StatusCode)
	}
	if err = os.MkdirAll(filepath.Dir(dest), 0700); err != nil {
		return err
	}
	out, err := os.CreateTemp(filepath.Dir(dest), ".indir-*")
	if err != nil {
		return err
	}
	defer os.Remove(out.Name())
	hash, want := f.digest()
	size, err := io.Copy(io.MultiWriter(out, hash), io.LimitReader(res.Body, f.Size+1))
	ce := out.Close()
	if err != nil {
		return err
	}
	if ce != nil {
		return ce
	}
	if size != f.Size || hex.EncodeToString(hash.Sum(nil)) != want {
		return errors.New("İndirilen dosya doğrulanamadı")
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	return os.Rename(out.Name(), dest)
}
func ensureFile(ctx context.Context, root string, f fileSpec, full bool) (bool, error) {
	if e := f.validate(); e != nil {
		return false, e
	}
	path := filepath.Join(root, filepath.FromSlash(f.Path))
	if validFile(path, f, full) {
		return false, nil
	}
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	if reuse(path, f) {
		return false, nil
	}
	var err error
	for n := 0; n < 3; n++ {
		if n > 0 {
			select {
			case <-ctx.Done():
				return false, ctx.Err()
			case <-time.After(time.Duration(n) * time.Second):
			}
		}
		if err = fetch(ctx, f, path); err == nil {
			return true, nil
		}
	}
	return false, fmt.Errorf("%s • %w", f.Path, err)
}
func readJSON(root, rel string, to any) error {
	b, e := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
	if e != nil {
		return e
	}
	return json.Unmarshal(b, to)
}
func loadPlan(ctx context.Context, root, id string) (launchPlan, error) {
	var p launchPlan
	g, ok := lookup(id)
	if !ok {
		return p, errors.New("Bilinmeyen sürüm.")
	}
	metadata := g.specs()
	for _, f := range metadata {
		if _, err := ensureFile(ctx, root, f, true); err != nil {
			return p, err
		}
	}
	var v versionInfo
	var j runtimeList
	var a assetList
	if err := readJSON(root, metadata[0].Path, &v); err != nil {
		return p, err
	}
	if err := readJSON(root, metadata[1].Path, &j); err != nil {
		return p, err
	}
	if v.ID != id {
		return p, errors.New("Yanlış sürüm bildirimi.")
	}
	index := v.AssetIndex
	index.Path = "assets/indexes/" + index.ID + ".json"
	if _, err := ensureFile(ctx, root, index, true); err != nil {
		return p, err
	}
	if err := readJSON(root, index.Path, &a); err != nil {
		return p, err
	}
	return makePlan(v, j, a)
}

type Progress struct {
	Total, Done, Downloaded, Bytes int64
	Count, Completed               int
}

func install(ctx context.Context, root string, files []fileSpec, full bool, update func(Progress)) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	jobs := make(chan fileSpec, len(files))
	var total int64
	for _, f := range files {
		total += f.Size
		jobs <- f
	}
	close(jobs)
	var done, dl, bytes, completed atomic.Int64
	var wg sync.WaitGroup
	var failed sync.Once
	var failure error
	report := func() {
		update(Progress{total, done.Load(), dl.Load(), bytes.Load(), len(files), int(completed.Load())})
	}
	report()
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for f := range jobs {
				if ctx.Err() != nil {
					return
				}
				fromWeb, err := ensureFile(ctx, root, f, full)
				if err != nil {
					failed.Do(func() { failure = err; cancel() })
					return
				}
				if fromWeb {
					dl.Add(1)
					bytes.Add(f.Size)
				}
				done.Add(f.Size)
				completed.Add(1)
			}
		}()
	}
	finished := make(chan struct{})
	go func() { wg.Wait(); close(finished) }()
	ticker := time.NewTicker(160 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			report()
		case <-finished:
			report()
			if failure != nil {
				return failure
			}
			return ctx.Err()
		}
	}
}

// Import only public game resources specified by the authenticated catalog.
// Never look at account data, profile data, or world saves in .minecraft.
func reuse(dest string, f fileSpec) bool {
	base := os.Getenv("APPDATA")
	if base == "" || !(strings.HasPrefix(f.Path, "assets/") || strings.HasPrefix(f.Path, "libraries/") || strings.HasPrefix(f.Path, "versions/")) {
		return false
	}
	src := filepath.Join(base, ".minecraft", filepath.FromSlash(f.Path))
	st, err := os.Lstat(src)
	if err != nil || !st.Mode().IsRegular() || st.Size() != f.Size {
		return false
	}
	file, err := os.Open(src)
	if err != nil {
		return false
	}
	defer file.Close()
	if os.MkdirAll(filepath.Dir(dest), 0700) != nil {
		return false
	}
	tmp, err := os.CreateTemp(filepath.Dir(dest), ".reuse-*")
	if err != nil {
		return false
	}
	defer os.Remove(tmp.Name())
	h := sha1.New()
	n, err := io.Copy(io.MultiWriter(tmp, h), io.LimitReader(file, f.Size+1))
	ce := tmp.Close()
	if n != f.Size || err != nil || ce != nil || hex.EncodeToString(h.Sum(nil)) != f.SHA1 {
		return false
	}
	return os.Rename(tmp.Name(), dest) == nil
}
