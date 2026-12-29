//go:build linux

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Run our real child-process path and JVM options with a tiny argument probe.
// No game files, online credentials, or server connection are needed.
func TestLaunchWithJava(t *testing.T) {
	java, e := exec.LookPath("java")
	if e != nil {
		t.Skip("JDK not available")
	}
	dir := filepath.Join(t.TempDir(), "Türkçe Kullanıcı", "VXTClient")
	a, e := newApp(dir, 8)
	if e != nil {
		t.Fatal(e)
	}
	a.seed()
	destination := filepath.Join(dir, "java21", "bin", "javaw.exe")
	if e = os.MkdirAll(filepath.Dir(destination), 0700); e != nil {
		t.Fatal(e)
	}
	if e = os.Symlink(java, destination); e != nil {
		t.Fatal(e)
	}
	probe := filepath.Join(dir, "Main.java")
	source := `package net.minecraft.client.main;
 import java.io.*; import java.util.*;
 public class Main { public static void main(String[] args) throws Exception {
  List<String> argv=Arrays.asList(args);
  if(!argv.contains("1.21.11") || !argv.contains("VXT_Oyuncu") || !argv.contains("play.vxtcete.xyz") ||
     !argv.contains("--quickPlayMultiplayer") || !new File("servers.dat").exists() ||
     !System.getProperty("minecraft.launcher.brand").equals("VXT-Client")) throw new IOException("Bad arguments");
  System.out.println("VXT local launch probe passed");
 }}`
	if err := os.WriteFile(probe, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	out, e := exec.Command(java, "com.sun.tools.javac.Main", "-d", dir, probe).CombinedOutput()
	if e != nil {
		t.Fatalf("%v %s", e, out)
	}
	c := a.cfg.Settings
	c.Name = "VXT_Oyuncu"
	c.Quick = true
	var changes []bool
	a.window = func(s bool) { changes = append(changes, s) }
	err := a.launch(c, launchPlan{Classes: []string{"."}, Index: "29", Log: "test.xml"})
	output, _ := os.ReadFile(filepath.Join(dir, "oyun.log"))
	if err != nil || !strings.Contains(string(output), "probe passed") || len(changes) != 2 || !changes[0] || changes[1] {
		t.Fatal(err, string(output), changes)
	}
}

// Exercise the Fabric JVM arguments with our own empty class. No mod code is run.
func TestFabricJvmProbe(t *testing.T) {
	java, err := exec.LookPath("java")
	if err != nil {
		t.Skip("JDK unavailable")
	}
	root := filepath.Join(t.TempDir(), "Kırmızı Oyun", "VXTClient")
	a, err := newApp(root, 10)
	if err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(root, "KnotClient.java")
	code := "package net.fabricmc.loader.impl.launch.knot; public class KnotClient { public static void main(String[] args) { System.out.println(System.getProperty(\"fabric.modsFolder\")); } }"
	if err = os.WriteFile(src, []byte(code), 0600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(java, "com.sun.tools.javac.Main", "-d", root, src).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	dir := filepath.Join(root, "sessions", "Örnek oturum")
	p := launchPlan{Classes: []string{"."}, ModDir: dir, Index: "29", Log: "local.xml"}
	out, err := exec.Command(java, a.args(a.cfg.Settings, p)...).CombinedOutput()
	if err != nil || !strings.Contains(string(out), dir) {
		t.Fatal(err, string(out))
	}
}
