package main

// Serves the interface files (embedded in the exe) on 127.0.0.1 only.

import (
	"embed"
	"io"
	"io/fs"
	"net/http"
	"strings"
)

//go:embed ui
var uiFiles embed.FS

// Script defining window.sbCall in the launcher window. Go answers through
// window.__sbResolve, so slow calls never block the window.
const bridgeInitJS = `(function () {
  var pending = {}, next = 0;
  window.__sbResolve = function (id, ok, value) {
    var p = pending[id]; if (!p) return; delete pending[id];
    if (ok) p.resolve(value); else p.reject(new Error(value));
  };
  window.sbCall = function (method, args) {
    return new Promise(function (resolve, reject) {
      var id = ++next; pending[id] = { resolve: resolve, reject: reject };
      window.sbPost(id, method, args === undefined ? null : args);
    });
  };
})();`

// uiHandler serves ui/. bridgeJS replaces ui/bridge-mock.js (the fake bridge
// used only when the page is opened outside the launcher).
func uiHandler(bridgeJS string) http.Handler {
	sub, err := fs.Sub(uiFiles, "ui")
	if err != nil {
		panic(err)
	}
	files := http.FileServer(http.FS(sub))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if r.URL.Path == "/bridge-mock.js" {
			w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
			io.WriteString(w, bridgeJS)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/mockup") {
			http.NotFound(w, r)
			return
		}
		files.ServeHTTP(w, r)
	})
}

// Refuses requests whose Host is not this server (DNS rebinding).
func hostOnly(host string, h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != host {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		h.ServeHTTP(w, r)
	})
}

// Error text for the interface: first letter in upper case.
func sentence(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
