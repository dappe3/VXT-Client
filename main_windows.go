package main

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"github.com/go-ole/go-ole"
	"github.com/go-ole/go-ole/oleutil"
	webview "github.com/jchv/go-webview2"
	"github.com/jchv/go-webview2/webviewloader"
	"golang.org/x/sys/windows"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unsafe"
)

var user = windows.NewLazySystemDLL("user32.dll")

func wide(s string) *uint16 { v, _ := windows.UTF16PtrFromString(s); return v }
func info(s string) {
	windows.MessageBox(0, wide(s), wide("VXT Client"), windows.MB_ICONINFORMATION|windows.MB_OK)
}
func shellOpen(target string) error {
	return windows.ShellExecute(0, wide("open"), wide(target), nil, nil, 1)
}
func shortcut(root string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	installed := filepath.Join(root, "VXT-Client.exe")
	if !strings.EqualFold(exe, installed) {
		b, e := os.ReadFile(exe)
		if e != nil {
			return e
		}
		if e = atomicWrite(installed, b); e != nil {
			return e
		}
	}
	desktop, err := windows.KnownFolderPath(windows.FOLDERID_Desktop, 0)
	if err != nil {
		return err
	}
	obj, err := oleutil.CreateObject("WScript.Shell")
	if err != nil {
		return err
	}
	defer obj.Release()
	shell, err := obj.QueryInterface(ole.IID_IDispatch)
	if err != nil {
		return err
	}
	defer shell.Release()
	link, err := oleutil.CallMethod(shell, "CreateShortcut", filepath.Join(desktop, "VXT Client.lnk"))
	if err != nil {
		return err
	}
	defer link.Clear()
	sc := link.ToIDispatch()
	if sc == nil {
		return errors.New("Kısayol oluşturulamadı.")
	}
	for k, v := range map[string]string{"TargetPath": installed, "WorkingDirectory": root, "Description": "VXT Client • Minecraft Java", "Arguments": "", "IconLocation": installed + ",0"} {
		if _, err = oleutil.PutProperty(sc, k, v); err != nil {
			return err
		}
	}
	_, err = oleutil.CallMethod(sc, "Save")
	return err
}
func isOurGame(pid int, root string) bool {
	h, e := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.SYNCHRONIZE, false, uint32(pid))
	if e != nil {
		return false
	}
	defer windows.CloseHandle(h)
	status, _ := windows.WaitForSingleObject(h, 0)
	if status == windows.WAIT_OBJECT_0 {
		return false
	}
	b := make([]uint16, 32768)
	n := uint32(len(b))
	if windows.QueryFullProcessImageName(h, 0, &b[0], &n) != nil {
		return false
	}
	for _, java := range []string{"java17", "java21", "java25"} {
		if strings.EqualFold(windows.UTF16ToString(b[:n]), filepath.Join(root, java, "bin", "javaw.exe")) {
			return true
		}
	}
	return false
}
func ram() int {
	type memoryStatus struct {
		Length, Load                                                  uint32
		Total, Avail, Page, FreePage, Virtual, AvailVirtual, Extended uint64
	}
	var m memoryStatus
	m.Length = uint32(unsafe.Sizeof(m))
	ok, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("GlobalMemoryStatusEx").Call(uintptr(unsafe.Pointer(&m)))
	if ok == 0 {
		return 6
	}
	return int((m.Total + 1<<29) >> 30)
}
func metric(id uintptr) uint { v, _, _ := user.NewProc("GetSystemMetrics").Call(id); return uint(v) }
func main() {
	runtime.LockOSThread()
	mutex, err := windows.CreateMutex(nil, false, wide("Local\\VXTClient_Vanilla_12111"))
	if err == windows.ERROR_ALREADY_EXISTS {
		info("VXT Client zaten açık. Görev çubuğunu kontrol et.")
		return
	}
	if err != nil {
		info(err.Error())
		return
	}
	defer windows.CloseHandle(mutex)
	local, err := windows.KnownFolderPath(windows.FOLDERID_LocalAppData, 0)
	if err != nil {
		info(err.Error())
		return
	}
	root := filepath.Join(local, "VXTClient")
	a, err := newApp(root, ram())
	if err != nil {
		info(err.Error())
		return
	}
	a.open = shellOpen
	a.shortcut = func() error { return shortcut(root) }
	a.processAlive = func(pid int) bool { return isOurGame(pid, root) }
	a.resume()
	_ = atomicWrite(filepath.Join(root, "Lisanslar.txt"), notices())
	if v, e := webviewloader.GetInstalledVersion(); e != nil || v == "" {
		choice, _ := windows.MessageBox(0, wide("VXT Client için Microsoft Edge WebView2 Runtime gerekiyor. Microsoft indirme sayfası açılsın mı?"), wide("VXT Client"), windows.MB_YESNO|windows.MB_ICONINFORMATION)
		if choice == 6 {
			_ = shellOpen("https://developer.microsoft.com/microsoft-edge/webview2/")
		}
		return
	}
	dpi := uint(96)
	if proc := user.NewProc("GetDpiForSystem"); proc.Find() == nil {
		if v, _, _ := proc.Call(); v > 0 {
			dpi = uint(v)
		}
	}
	width := min(metric(0)*94/100, 1176*dpi/96)
	height := min(metric(1)*90/100, 770*dpi/96)
	w := webview.NewWithOptions(webview.WebViewOptions{AutoFocus: true, DataPath: filepath.Join(root, "WebView2"), WindowOptions: webview.WindowOptions{
		Title: "VXT Client  •  " + appVer, Width: width, Height: height, Center: true, IconId: 1}})
	if w == nil {
		info("Arayüz açılamadı. Microsoft Edge WebView2 Runtime kurulumunu kontrol et.")
		return
	}
	defer w.Destroy()
	w.SetSize(int(min(width, 820*dpi/96)), int(min(height, 560*dpi/96)), webview.HintMin)
	hw := uintptr(w.Window())
	dwm := windows.NewLazySystemDLL("dwmapi.dll").NewProc("DwmSetWindowAttribute")
	dark := uint32(1)
	color := uint32(0x00161212)
	dwm.Call(hw, 20, uintptr(unsafe.Pointer(&dark)), 4)
	dwm.Call(hw, 35, uintptr(unsafe.Pointer(&color)), 4)
	a.window = func(hide bool) {
		w.Dispatch(func() {
			mode := uintptr(9)
			if hide {
				mode = 6
			}
			user.NewProc("ShowWindow").Call(hw, mode)
		})
	}
	var nonce [24]byte
	rand.Read(nonce[:])
	key := hex.EncodeToString(nonce[:])
	err = w.Bind("vxtNative", func(token string, r Action) (any, error) {
		if token != key {
			return nil, errors.New("Geçersiz pencere")
		}
		if r.Kind == "state" {
			return a.snapshot(), nil
		}
		return a.call(r)
	})
	if err != nil {
		info(err.Error())
		return
	}
	w.SetHtml(document(key))
	w.Run()
	a.mu.Lock()
	if a.stop != nil {
		a.stop()
	}
	a.mu.Unlock()
}
