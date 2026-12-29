package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
)

func TestUIBridge(t *testing.T) {
	if os.Getenv("VXT_UI_BRIDGE") != "1" {
		t.Skip("offline UI test")
	}
	a, e := newApp(t.TempDir(), 16)
	if e != nil {
		t.Fatal(e)
	}
	a.seed()
	a.cfg.Name = "VXTPlayer"
	a.cfg.Quick = true
	a.state.Server = ServerStatus{Checking: true}
	a.open = func(string) error { return nil }
	a.shortcut = func() error { return nil }
	sc := bufio.NewScanner(os.Stdin)
	sc.Buffer(make([]byte, 1024), 1<<20)
	for sc.Scan() {
		var x Action
		if e := json.Unmarshal(sc.Bytes(), &x); e != nil {
			t.Fatal(e)
		}
		var out any
		var err error
		switch x.Kind {
		case "play", "repair":
			out = a.cfg
		case "state":
			out = a.snapshot()
		case "ping":
		default:
			out, err = a.call(x)
		}
		obj := map[string]any{"out": out}
		if err != nil {
			obj["error"] = err.Error()
		}
		s, _ := json.Marshal(obj)
		fmt.Println(strings.TrimSpace(string(s)))
	}
}
