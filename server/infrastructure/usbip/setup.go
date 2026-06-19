package usbip

import "embed"

//go:embed assets
var assets embed.FS

// Install and AttachVHCIOnPort are platform-specific — see setup_windows.go / setup_linux.go.
