//go:build !windows

package main

import "fmt"

// The launcher window needs Windows (WebView2). Elsewhere: console, or the
// test server (-devserver).
func runLauncher(o cliOptions) {
	fmt.Println("The launcher window needs Windows. Use -console, or -devserver 127.0.0.1:8765 for tests.")
	runConsole(o)
}
