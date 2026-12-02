//go:build windows

package main

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"syscall"
	"time"
	"unsafe"

	webview2 "github.com/jchv/go-webview2"
	"github.com/jchv/go-webview2/webviewloader"
)

const (
	mbOK          = 0x0
	mbYesNo       = 0x4
	mbIconWarning = 0x30
	mbIconError   = 0x10
	idYes         = 6
)

func messageBox(text string, flags uintptr) int {
	t, _ := syscall.UTF16PtrFromString(text)
	c, _ := syscall.UTF16PtrFromString("SB COOP")
	r, _, _ := syscall.NewLazyDLL("user32.dll").NewProc("MessageBoxW").Call(0,
		uintptr(unsafe.Pointer(t)), uintptr(unsafe.Pointer(c)), flags)
	return int(r)
}

// Opens the launcher window (WebView2).
func runLauncher(o cliOptions) {
	exe, _ := os.Executable()
	go cleanupAfterUpdate(exe, 15*time.Second)

	if v, err := webviewloader.GetInstalledVersion(); err != nil || v == "" {
		msg := "SB COOP needs the Microsoft Edge WebView2 Runtime to show its window. It is not installed on this PC.\n\n" +
			"It is free. Get it from Microsoft:\n" + webview2URL + "\n\nOpen this page now?"
		if messageBox(msg, mbYesNo|mbIconWarning) == idYes {
			platformOpenURL(webview2URL)
		}
		return
	}

	dataDir := appDataDir()
	b := newBridge(dataDir)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		messageBox("SB COOP could not start its window: "+err.Error(), mbOK|mbIconError)
		return
	}
	host := ln.Addr().String()
	srv := &http.Server{Handler: hostOnly(host, uiHandler("/* bridge provided by the launcher */")), ReadHeaderTimeout: 5 * time.Second}
	go srv.Serve(ln)

	w := webview2.NewWithOptions(webview2.WebViewOptions{
		AutoFocus: true,
		DataPath:  filepath.Join(dataDir, "WebView2"),
		WindowOptions: webview2.WindowOptions{
			Title: "SB COOP", Width: 1180, Height: 760, IconId: 1, Center: true,
		},
	})
	if w == nil {
		srv.Close()
		messageBox("SB COOP could not open its window (WebView2 did not start).\n\n"+
			"You can still use the relay: start sbcoop-launcher.exe -console", mbOK|mbIconError)
		b.shutdown()
		return
	}
	w.SetSize(980, 660, webview2.HintMin)
	b.quit = func() { w.Dispatch(w.Terminate) }
	w.Init(bridgeInitJS)
	w.Bind("sbPost", func(id int, method string, args json.RawMessage) {
		go func() {
			res, err := b.call(method, args)
			var js string
			if err != nil {
				msg, _ := json.Marshal(sentence(err.Error()))
				js = fmt.Sprintf("window.__sbResolve(%d,false,%s)", id, msg)
			} else if data, merr := json.Marshal(res); merr != nil {
				js = fmt.Sprintf("window.__sbResolve(%d,false,%q)", id, "Internal error")
			} else {
				js = fmt.Sprintf("window.__sbResolve(%d,true,%s)", id, data)
			}
			w.Dispatch(func() { w.Eval(js) })
		}()
	})
	b.startup()
	w.Navigate("http://" + host + "/index.html")
	w.Run()

	b.shutdown() // stops the relay cleanly (BYE to the other players)
	srv.Close()
	w.Destroy()
	if b.wantsRestart() {
		startDetached(exe, "-updated")
	}
}
