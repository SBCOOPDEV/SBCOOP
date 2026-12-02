package main

// Test server (-devserver 127.0.0.1:8765): the same interface in any browser,
// talking to the real Go bridge over HTTP. Used to test the interface with
// screenshots outside Windows. A random token protects the calls.

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

const devBridgeJS = `(function () {
  var token = new URLSearchParams(location.search).get("token") || "";
  window.sbCall = function (method, args) {
    return fetch("/call", { method: "POST", headers: { "Content-Type": "application/json", "X-SB-Token": token },
      body: JSON.stringify({ method: method, args: args === undefined ? null : args }) })
      .then(function (r) { return r.json(); })
      .then(function (r) { if (r.ok) return r.value; throw new Error(r.error); });
  };
})();`

func runDevServer(addr string) error {
	tok := make([]byte, 16)
	rand.Read(tok)
	token := hex.EncodeToString(tok)
	b := newBridge(appDataDir())
	b.startup()
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	host := ln.Addr().String()
	mux := http.NewServeMux()
	mux.Handle("/", uiHandler(devBridgeJS))
	mux.HandleFunc("/call", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.Header.Get("X-SB-Token") != token {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		var req struct {
			Method string          `json:"method"`
			Args   json.RawMessage `json:"args"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 300<<20)).Decode(&req); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		res, err := b.call(req.Method, req.Args)
		w.Header().Set("Content-Type", "application/json")
		if err != nil {
			json.NewEncoder(w).Encode(map[string]interface{}{"ok": false, "error": sentence(err.Error())})
			return
		}
		json.NewEncoder(w).Encode(map[string]interface{}{"ok": true, "value": res})
	})
	fmt.Printf("SB COOP test server: http://%s/index.html?token=%s\n", host, token)
	srv := &http.Server{Handler: hostOnly(host, mux), ReadHeaderTimeout: 5 * time.Second}
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-sig
		b.shutdown()
		srv.Close()
	}()
	err = srv.Serve(ln)
	if err == http.ErrServerClosed {
		return nil
	}
	return err
}
