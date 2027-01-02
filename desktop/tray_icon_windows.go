//go:build windows

package main

import _ "embed"

//go:embed build/appicon.ico
var trayIconBytes []byte
