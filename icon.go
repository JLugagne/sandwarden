package main

import _ "embed"

// appID is the reverse-DNS identity shared by the macOS bundle and the Linux
// desktop entry. Linux Wayland compositors match the window's application id
// against <appID>.desktop to resolve its taskbar/dock icon.
const appID = "com.jlugagne.sandwarden"

// appIcon is the application icon embedded from the committed PNG so the
// window manager, about box and macOS dock show the sandwarden logo.
//
//go:embed build/appicon.png
var appIcon []byte
