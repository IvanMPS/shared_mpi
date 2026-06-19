//go:build linux
// +build linux

package usbip

import (
	"log"
	"os/exec"
)

// Install checks that usbip is present on Linux.
// AttachVHCI is intentionally a no-op: even if usbip attach --remote were used to pull
// the USB device to this server, TIA Portal / STEP 7 is Windows-only and cannot run here,
// so there is no consumer for the virtual USB device.
// Remote tag monitoring requires a CP343-1 Ethernet module on the S7-300 (connection_type=ethernet).
func Install() {
	if _, err := exec.Command("which", "usbip").Output(); err != nil {
		log.Println("[usbip/server] usbip not found. Install: sudo apt-get install -y usbip")
		return
	}
	log.Println("[usbip/server] usbip present (not used — TIA Portal is Windows-only)")
}

func AttachVHCIOnPort(port, busID string) error {
	log.Printf("[usbip/server] AttachVHCIOnPort(%s, %s): skipped — TIA Portal is Windows-only", port, busID)
	return nil
}
