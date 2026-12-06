//go:build !darwin

package main

// updaterIcon keeps the update window on the shared icon.png: these systems
// show app icons without rounding them.
func updaterIcon() []byte { return nil }
