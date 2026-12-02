// Package ui embeds the built frontend (ui/dist) into the binary.
package ui

import "embed"

//go:embed all:dist
var dist embed.FS

// FS returns the embedded UI assets.
func FS() embed.FS { return dist }
