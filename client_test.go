package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestDocument(t *testing.T) {
	s := document("testing")
	if strings.Contains(s, "@@") || !strings.Contains(s, "data:image/webp;base64,UklG") || len(s) > 1000000 {
		t.Fatal("not self-contained")
	}
	if path := os.Getenv("VXT_TEST_PAGE"); path != "" {
		if err := os.WriteFile(path, []byte(s), 0600); err != nil {
			t.Fatal(err)
		}
	}
}
func TestServerList(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "servers.dat")
	if e := ensureServer(root); e != nil {
		t.Fatal(e)
	}
	b, _ := os.ReadFile(path)
	if !bytes.Contains(b, []byte(serverHost)) || !bytes.Contains(b, []byte(serverName)) || !bytes.HasPrefix(b, []byte("\x0a\x00\x00\x09\x00\x07servers\x0a\x00\x00\x00\x01")) {
		t.Fatal("invalid server")
	}
	again, err := withServer(b)
	if err != nil || !bytes.Equal(b, again) {
		t.Fatal("duplicate")
	}
	hidden := bytes.Clone(b)
	hidden[len(hidden)-3] = 1
	restored, err := withServer(hidden)
	if err != nil || !bytes.Equal(b, restored) {
		t.Fatal("not restored")
	}
	other := bytes.ReplaceAll(b, []byte(serverHost), []byte("play.example.com"))
	if len(other) != len(b) {
		t.Fatal("test fixture length")
	}
	os.WriteFile(path, other, 0600)
	if e := ensureServer(root); e != nil {
		t.Fatal(e)
	}
	updated, _ := os.ReadFile(path)
	backup, _ := os.ReadFile(path + ".vxt.bak")
	if updated[17] != 2 || !bytes.HasSuffix(updated, other[18:]) || !bytes.Equal(other, backup) {
		t.Fatal("lost content")
	}
	if b2, e := withServer(updated); e != nil || !bytes.Equal(updated, b2) {
		t.Fatal("duplicate entry")
	}
	for i := 0; i < len(b); i++ {
		if _, e := withServer(b[:i]); e == nil {
			t.Fatalf("truncated bytes accepted %d", i)
		}
	}
	os.WriteFile(path, []byte("invalid"), 0600)
	if err := ensureServer(root); err == nil {
		t.Fatal("data loss")
	}
	b, _ = os.ReadFile(path)
	if string(b) != "invalid" {
		t.Fatal("damaged list was overwritten")
	}
	if out := os.Getenv("VXT_TEST_NBT"); out != "" {
		os.Remove(path)
		ensureServer(root)
		b, _ = os.ReadFile(path)
		os.WriteFile(out, b, 0600)
	}
}
func TestPing(t *testing.T) {
	conn, server := net.Pipe()
	defer conn.Close()
	go func() {
		defer server.Close()
		r := bufio.NewReader(server)
		n, _ := getVar(r)
		io.CopyN(io.Discard, r, int64(n+2))
		status := []byte("{\"version\":{\"name\":\"VXT test\"},\"players\":{\"online\":10,\"max\":20}}")
		server.Write(append([]byte{byte(2 + len(status)), 0, byte(len(status))}, status...))
		ping := make([]byte, 10)
		io.ReadFull(r, ping)
		server.Write(ping)
	}()
	got, e := statusHandshake(conn, 25565)
	if e != nil || !got.Online || !got.Known || got.Players != 10 || got.Capacity != 20 || got.Ping < 1 || got.Version != "VXT test" {
		t.Fatal(got, e)
	}
}
func TestProfile(t *testing.T) {
	root := t.TempDir()
	a, err := newApp(root, 8)
	if err != nil {
		t.Fatal(err)
	}
	a.seed()
	if a.ramMax != 6 || a.cfg.RAM != 4 {
		t.Fatal(a.cfg)
	}
	c := a.cfg.Settings
	for _, name := range []string{"-help", "x", "çok", "Name/123", "oyuncu ve oyuncu", "abc-123", "01234567890123456"} {
		c.Name = name
		if _, err := a.call(Action{Kind: "save", Config: c}); err == nil {
			t.Fatal("name accepted", name)
		}
	}
	c.Name = "VXT_99"
	c.Quick = true
	c.Fullscreen = true
	if _, err = a.call(Action{Kind: "play", Config: c}); err == nil {
		t.Fatal("consent")
	}
	if _, err = a.call(Action{Kind: "save", Config: c}); err != nil {
		t.Fatal(err)
	}
	b, _ := newApp(root, 8)
	if b.cfg.Settings != c {
		t.Fatal("settings")
	}
	p := launchPlan{Index: "29", Classes: []string{"lib/a.jar", "lib/b.jar"}}
	args := a.args(c, p)
	if !slices.Contains(args, serverHost) || !slices.Contains(args, "--fullscreen") || !slices.Contains(args, version) || !slices.Contains(args, "--quickPlayMultiplayer") {
		t.Fatal(args)
	}
	c.Quick = false
	c.Fullscreen = false
	args = a.args(c, p)
	if slices.Contains(args, serverHost) || slices.Contains(args, "--fullscreen") {
		t.Fatal(args)
	}
	if localID("Steve") != "5627dd98e6be3c21b8a8e92344183641" {
		t.Fatal(localID("Steve"))
	}
}
func TestOfficialMetadata(t *testing.T) {
	dir := os.Getenv("VXT_TEST_METADATA")
	if dir == "" {
		t.Skip("set VXT_TEST_METADATA to a directory with client.json, jre.json and index.json")
	}
	root := t.TempDir()
	g, _ := lookup(version)
	metadata := g.specs()
	for i, name := range []string{"client.json", "jre.json", "index.json"} {
		b, e := os.ReadFile(filepath.Join(dir, name))
		if e != nil {
			t.Fatal(e)
		}
		rel := []string{metadata[0].Path, metadata[1].Path, "assets/indexes/29.json"}[i]
		if err := atomicWrite(filepath.Join(root, rel), b); err != nil {
			t.Fatal(err)
		}
	}
	p, err := loadPlan(context.Background(), root, version)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	sum := int64(0)
	for _, f := range p.Files {
		if seen[f.Path] {
			t.Fatal("duplicate", f.Path)
		}
		seen[f.Path] = true
		sum += f.Size
	}
	t.Logf("%d files • %d bytes • %d classpath items", len(p.Files), sum, len(p.Classes))
	if len(p.Files) < 5000 || !seen["java21/bin/javaw.exe"] || len(p.Classes) != 60 || !seen["versions/1.21.11/1.21.11.jar"] || !seen[p.Log] {
		t.Fatal("package missing")
	}
	for _, path := range p.Classes {
		if strings.Contains(path, "arm64") || strings.Contains(path, "x86") || strings.Contains(path, "natives-linux") {
			t.Fatal("bad platform")
		}
	}
	if output := os.Getenv("VXT_TEST_PLAN"); output != "" {
		b, _ := json.MarshalIndent(p, "", "  ")
		os.WriteFile(output, b, 0600)
	}
}

type testTransport struct{}

func (testTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("test"))}, nil
}
func TestRepair(t *testing.T) {
	old := downloader
	downloader = &http.Client{Transport: testTransport{}}
	defer func() { downloader = old }()
	root := t.TempDir()
	hash := fmt.Sprintf("%x", sha1.Sum([]byte("test")))
	files := make([]fileSpec, 40)
	for i := range files {
		files[i] = fileSpec{Path: fmt.Sprintf("assets/objects/12/%d", i), Size: 4, URL: "https://piston-data.mojang.com/object", SHA1: hash}
	}
	var p Progress
	run := func(full bool, n int64) {
		t.Helper()
		err := install(context.Background(), root, files, full, func(s Progress) { p = s })
		if err != nil || p.Downloaded != n || p.Completed != 40 || p.Done != 160 {
			t.Fatal(err, p)
		}
	}
	run(false, 40)
	run(false, 0)
	os.WriteFile(filepath.Join(root, files[2].Path), []byte("bad!"), 0600)
	run(true, 1)
	ctx, stop := context.WithCancel(context.Background())
	stop()
	if install(ctx, root, files, false, func(p Progress) {}) == nil {
		t.Fatal("not stopped")
	}
	f := files[3]
	f.Path = "../file"
	if f.validate() == nil {
		t.Fatal("path allowed")
	}
	f = files[3]
	f.URL = "https://example.com/file"
	if f.validate() == nil {
		t.Fatal("host allowed")
	}
	f = files[3]
	f.Size = 1
	dest := filepath.Join(root, "invalid")
	if fetch(context.Background(), f, dest) == nil {
		t.Fatal("length accepted")
	}
	if _, err := os.Stat(dest); !os.IsNotExist(err) {
		t.Fatal("invalid file saved")
	}
}

func TestLiveManifests(t *testing.T) {
	if os.Getenv("VXT_LIVE_TEST") != "1" {
		t.Skip("set VXT_LIVE_TEST=1 to check the official metadata endpoints")
	}
	dir := t.TempDir()
	p, err := loadPlan(context.Background(), dir, version)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, f := range p.Files {
		if f.Path == "java21/release" || f.Path == p.Log || strings.HasSuffix(f.Path, "brigadier-1.3.10.jar") {
			if _, err = ensureFile(context.Background(), dir, f, true); err != nil {
				t.Fatal(err)
			}
			count++
		}
	}
	t.Log("Mojang manifests validated, sample downloads:", count)
	if count != 3 {
		t.Fatal(count)
	}
}
