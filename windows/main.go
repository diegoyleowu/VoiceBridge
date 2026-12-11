//go:build windows

package main

import (
	"bytes"
	_ "embed"
	"encoding/binary"
	"fmt"
	"os"
	"os/exec"
	"syscall"

	"github.com/getlantern/systray"
	"golang.org/x/sys/windows/registry"
)

//go:embed icon.png
var iconPNG []byte

const runKey = `Software\Microsoft\Windows\CurrentVersion\Run`

// pngToICO wraps a PNG in a minimal ICO container (supported since Windows Vista).
func pngToICO(png []byte, size byte) []byte {
	var b bytes.Buffer
	b.Write([]byte{0, 0, 1, 0, 1, 0})
	b.Write([]byte{size, size, 0, 0, 1, 0, 32, 0})
	_ = binary.Write(&b, binary.LittleEndian, uint32(len(png)))
	_ = binary.Write(&b, binary.LittleEndian, uint32(22))
	b.Write(png)
	return b.Bytes()
}

func openPairPage() {
	cmd := exec.Command("rundll32", "url.dll,FileProtocolHandler", fmt.Sprintf("http://127.0.0.1:%d/pair", port))
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	_ = cmd.Start()
}

func autostartEnabled() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	_, _, err = k.GetStringValue("VoiceBridge")
	return err == nil
}

func setAutostart(on bool) {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		return
	}
	defer k.Close()
	if !on {
		_ = k.DeleteValue("VoiceBridge")
		return
	}
	if exe, err := os.Executable(); err == nil {
		_ = k.SetStringValue("VoiceBridge", `"`+exe+`"`)
	}
}

func main() {
	if !acquireSingleInstance() {
		openPairPage() // already running: just show the QR code
		return
	}
	srv := newServer()
	go srv.watch()
	systray.Run(func() { onReady(srv) }, func() {})
}

func onReady(srv *server) {
	systray.SetIcon(pngToICO(iconPNG, 64))
	systray.SetTooltip("VoiceBridge")
	pair := systray.AddMenuItem("手机扫码配对 · Pair phone", "")
	auto := systray.AddMenuItemCheckbox("开机自启 · Start at login", "", autostartEnabled())
	reset := systray.AddMenuItem("更换配对码并断开旧设备 · Reset pairing", "")
	systray.AddSeparator()
	quit := systray.AddMenuItem("退出 · Quit", "")

	go openPairPage()
	go func() {
		for {
			select {
			case <-pair.ClickedCh:
				openPairPage()
			case <-auto.ClickedCh:
				if auto.Checked() {
					auto.Uncheck()
					setAutostart(false)
				} else {
					auto.Check()
					setAutostart(true)
				}
			case <-reset.ClickedCh:
				srv.resetKey()
				openPairPage()
			case <-quit.ClickedCh:
				systray.Quit()
				return
			}
		}
	}()
}
