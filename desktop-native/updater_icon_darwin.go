//go:build darwin

package main

import _ "embed"

// updateWindowIcon is the app icon in the macOS icon shape, with the inset
// and rounded corners of the bundle icon. MyGo's update window draws its icon
// as is, and macOS masks only the icons it draws itself, so the shared
// icon.png would show there as a full square. tools/macos-icon/generate.swift
// writes it in the same run as icon.icns.
//
//go:embed tools/macos-icon/icon-update-window.png
var updateWindowIcon []byte

func updaterIcon() []byte { return updateWindowIcon }
