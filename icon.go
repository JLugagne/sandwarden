package main

import _ "embed"

// appIcon is the application icon embedded from the committed PNG so the
// window manager, about box and macOS dock show the sandwarden logo.
//
//go:embed build/appicon.png
var appIcon []byte
