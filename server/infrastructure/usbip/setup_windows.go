//go:build windows
// +build windows

package usbip

import (
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const (
	// usbipPort is the standard USB/IP protocol port — usbip-win2 always connects here.
	usbipPort        = "3240"
	usbipWin2Version = "0.9.7.7"
	usbipWin2URL     = "https://github.com/vadimgrn/usbip-win2/releases/download/v.0.9.7.7/USBip-0.9.7.7-x64.exe"
)

// Install checks that usbip-win2 is available on this PC (TIA Portal machine).
// If not found, installs it automatically from the embedded installer or downloads from GitHub.
// Also stops the usbipd-win service if running — it occupies port 3240 and is not needed on this PC.
// usbipd-win v4.x does NOT support VHCI on Windows (attach requires --wsl).
func Install() {
	// Stop usbipd service on server PC: it occupies port 3240 and is not needed here.
	// (usbipd is only needed on the agent PC to share the USB device.)
	stopUsbipdService()

	if exe := findUsbipWin2(); exe != "" {
		log.Printf("[usbip/vhci] usbip-win2 OK (%s)", exe)
		return
	}
	log.Println("[usbip/vhci] usbip-win2 not found — installing...")
	if err := installUsbipWin2(); err != nil {
		log.Printf("[usbip/vhci] install error: %v", err)
		log.Println("[usbip/vhci] manual install: https://github.com/vadimgrn/usbip-win2/releases")
	}
}

// FreePort3240 ensures port 3240 is available for our USB/IP relay listener.
// usbipd-win occupies 3240 but is not needed on the server PC (only on the agent PC).
// Exported so main.go can call it right before starting the listener.
func FreePort3240() {
	if !isPort3240Busy() {
		return
	}
	log.Println("[usbip/vhci] port 3240 busy — stopping usbipd (not needed on server PC)...")

	// Get PID holding the port.
	pid := port3240PID()

	// Try direct commands first (works if already admin).
	exec.Command("sc", "stop", "usbipd").Run()                //nolint
	exec.Command("taskkill", "/f", "/im", "usbipd.exe").Run() //nolint
	if pid != "" {
		exec.Command("taskkill", "/f", "/pid", pid).Run() //nolint
	}

	if !isPort3240Busy() {
		log.Println("[usbip/vhci] port 3240 is now free")
		return
	}

	// Needs elevation — request UAC.
	log.Println("[usbip/vhci] requesting UAC elevation to stop usbipd...")
	var psCmd string
	if pid != "" {
		psCmd = fmt.Sprintf(
			`Start-Process taskkill -ArgumentList '/f','/pid','%s' -Verb RunAs -Wait; `+
				`Start-Process sc.exe -ArgumentList 'stop','usbipd' -Verb RunAs -Wait`, pid)
	} else {
		psCmd = `Start-Process sc.exe -ArgumentList 'stop','usbipd' -Verb RunAs -Wait; ` +
			`Start-Process taskkill -ArgumentList '/f','/im','usbipd.exe' -Verb RunAs -Wait`
	}
	exec.Command("powershell", "-NoProfile", "-Command", psCmd).Run() //nolint

	// Wait up to 5s for port to be released.
	for i := 0; i < 10; i++ {
		time.Sleep(500 * time.Millisecond)
		if !isPort3240Busy() {
			log.Println("[usbip/vhci] port 3240 is now free")
			return
		}
	}
	log.Println("[usbip/vhci] WARNING: port 3240 still busy — run server.exe as Administrator")
}

// port3240PID returns the PID of the process listening on :3240, or "" if not found.
func port3240PID() string {
	out, _ := exec.Command("netstat", "-ano").Output()
	for _, line := range strings.Split(string(out), "\n") {
		if strings.Contains(line, ":3240 ") || strings.Contains(line, ":3240\t") {
			f := strings.Fields(line)
			if len(f) >= 5 {
				return f[len(f)-1]
			}
		}
	}
	return ""
}

func isPort3240Busy() bool {
	out, _ := exec.Command("netstat", "-ano").Output()
	for _, line := range strings.Split(string(out), "\n") {
		if strings.Contains(line, ":3240 ") || strings.Contains(line, ":3240\t") {
			return true
		}
	}
	return false
}

// stopUsbipdService is called at Install time for an early best-effort stop.
func stopUsbipdService() { FreePort3240() }

// AttachVHCIOnPort attaches the remote USB device identified by busID through the relay on localhost:port.
// busID is sent by the agent after it calls "usbipd bind" (e.g. "2-1").
// Requires usbip-win2 — usbipd-win v4.x removed VHCI support on Windows (attach --wsl only).
func AttachVHCIOnPort(port, busID string) error {
	if busID == "" {
		return fmt.Errorf("busid empty — agent has not reported a bound USB device")
	}

	exe := findUsbipWin2()
	if exe == "" {
		if findUsbipd() != "" {
			return fmt.Errorf("usbipd-win v4.x found but does not support VHCI on Windows — usbip-win2 install failed?")
		}
		return fmt.Errorf("usbip-win2 not found — manual install: https://github.com/vadimgrn/usbip-win2/releases")
	}

	// Ensure the usbip2_uh kernel driver is loaded before trying to attach.
	ensureVHCIDriver()

	log.Printf("[usbip/vhci] using usbip-win2: %s", exe)
	// usbip-win2 always connects to port 3240 (standard USB/IP port) — no port flag exists.
	return runAttach(exe, busID,
		[]string{exe, "attach", "-r", "localhost", "-b", busID},
	)
}

// ensureVHCIDriver makes sure the usbip2_uh kernel driver (VHCI) is running.
// Installed by usbip-win2 installer but may need a reboot or manual start on first use.
func ensureVHCIDriver() {
	const svc = "usbip2_uh"

	out, _ := exec.Command("sc", "query", svc).CombinedOutput()
	state := strings.ToUpper(string(out))

	if strings.Contains(state, "RUNNING") {
		return
	}

	if strings.Contains(state, "DOES NOT EXIST") || !strings.Contains(state, svc) {
		log.Printf("[usbip/vhci] kernel driver %s not found — reboot required after usbip-win2 install", svc)
		return
	}

	// Driver registered but not running — try to start it.
	log.Printf("[usbip/vhci] kernel driver %s not running — starting...", svc)

	start := func() bool {
		o, err := exec.Command("sc", "start", svc).CombinedOutput()
		if err == nil || strings.Contains(strings.ToLower(string(o)), "already") {
			log.Printf("[usbip/vhci] kernel driver %s started", svc)
			time.Sleep(time.Second)
			return true
		}
		log.Printf("[usbip/vhci] sc start %s: %v — %s", svc, err, strings.TrimSpace(string(o)))
		return false
	}

	if isAdmin() {
		start()
		return
	}

	// Not admin — request UAC elevation.
	psCmd := fmt.Sprintf(`Start-Process sc.exe -ArgumentList 'start','%s' -Verb RunAs -Wait`, svc)
	o, err := exec.Command("powershell", "-NoProfile", "-Command", psCmd).CombinedOutput()
	if err != nil {
		log.Printf("[usbip/vhci] elevated sc start %s: %v — %s", svc, err, strings.TrimSpace(string(o)))
	} else {
		log.Printf("[usbip/vhci] kernel driver %s started (elevated)", svc)
		time.Sleep(time.Second)
	}
}

// installUsbipWin2 installs usbip-win2 from the embedded asset or downloads from GitHub.
func installUsbipWin2() error {
	data, err := assets.ReadFile("assets/usbip-win2-setup.exe")
	if err == nil && len(data) > 0 {
		log.Printf("[usbip/vhci] installing embedded usbip-win2 v%s", usbipWin2Version)
		return runSetupExe(data)
	}
	log.Printf("[usbip/vhci] embedded installer not found, downloading v%s from GitHub...", usbipWin2Version)
	return downloadAndInstallUsbipWin2()
}

func runSetupExe(data []byte) error {
	tmp := filepath.Join(os.TempDir(), "usbip-win2-setup.exe")
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return fmt.Errorf("write temp: %w", err)
	}
	defer os.Remove(tmp)

	if isAdmin() {
		log.Println("[usbip/vhci] running usbip-win2 installer /S ...")
		out, err := exec.Command(tmp, "/S").CombinedOutput()
		if err != nil {
			return fmt.Errorf("installer: %w — %s", err, strings.TrimSpace(string(out)))
		}
	} else {
		log.Println("[usbip/vhci] requesting UAC elevation — approve the Windows prompt to install usbip-win2...")
		psCmd := fmt.Sprintf(
			`$p = Start-Process '%s' -ArgumentList '/S' -Verb RunAs -PassThru -Wait; `+
				`if ($p -eq $null) { exit 1602 }; exit $p.ExitCode`,
			tmp,
		)
		out, err := exec.Command("powershell", "-NoProfile", "-Command", psCmd).CombinedOutput()
		if err != nil {
			return fmt.Errorf("elevated install: %w — %s", err, strings.TrimSpace(string(out)))
		}
	}

	log.Println("[usbip/vhci] waiting for usbip-win2 to become available...")
	for i := 0; i < 20; i++ {
		time.Sleep(time.Second)
		if findUsbipWin2() != "" {
			log.Printf("[usbip/vhci] usbip-win2 v%s installed successfully", usbipWin2Version)
			return nil
		}
	}
	return fmt.Errorf("installer finished but usbip.exe not found — may need a reboot")
}

func downloadAndInstallUsbipWin2() error {
	tmp := filepath.Join(os.TempDir(), "usbip-win2-setup.exe")
	log.Printf("[usbip/vhci] downloading %s ...", usbipWin2URL)

	client := &http.Client{Timeout: 5 * time.Minute}
	resp, err := client.Get(usbipWin2URL) //nolint:gosec
	if err != nil {
		return fmt.Errorf("http get: %w", err)
	}
	defer resp.Body.Close()

	f, err := os.Create(tmp)
	if err != nil {
		return fmt.Errorf("create temp: %w", err)
	}
	if _, err := io.Copy(f, resp.Body); err != nil {
		f.Close()
		os.Remove(tmp)
		return fmt.Errorf("download: %w", err)
	}
	f.Close()

	data, err := os.ReadFile(tmp)
	if err != nil {
		return fmt.Errorf("read temp: %w", err)
	}
	os.Remove(tmp)
	return runSetupExe(data)
}

// runAttach tries each command form in order, with up to 3 retries.
func runAttach(exe, busID string, forms ...[]string) error {
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			log.Printf("[usbip/vhci] retry %d/3 (500ms)...", attempt)
			time.Sleep(500 * time.Millisecond)
		}
		for _, args := range forms {
			log.Printf("[usbip/vhci] $ %s", strings.Join(args, " "))
			out, err := exec.Command(args[0], args[1:]...).CombinedOutput()
			if err == nil {
				log.Printf("[usbip/vhci] attached bus-id=%s", busID)
				return nil
			}
			msg := strings.ToLower(string(out))
			if strings.Contains(msg, "already") || strings.Contains(msg, "attached") {
				log.Printf("[usbip/vhci] bus-id=%s already attached", busID)
				return nil
			}
			log.Printf("[usbip/vhci] failed (%v): %s", err, strings.TrimSpace(string(out)))
		}
	}
	return fmt.Errorf("attach bus-id=%s failed after 3 attempts — see logs above", busID)
}

func splitHostPort(remote string) (host, port string) {
	if i := strings.LastIndex(remote, ":"); i >= 0 {
		return remote[:i], remote[i+1:]
	}
	return remote, usbipPort
}

func isAdmin() bool {
	_, err := exec.Command("net", "session").Output()
	return err == nil
}

func isInstalled() bool { return findUsbipWin2() != "" }

func findUsbipWin2() string {
	candidates := []string{
		`C:\Program Files\USBip\usbip.exe`,
		`C:\Program Files (x86)\USBip\usbip.exe`,
		`C:\Program Files\usbip-win2\usbip.exe`,
		`C:\Program Files (x86)\usbip-win2\usbip.exe`,
		`C:\usbip-win2\usbip.exe`,
	}
	for _, p := range candidates {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	if out, err := exec.Command("cmd", "/c", "where", "usbip.exe").Output(); err == nil {
		if p := strings.TrimSpace(strings.SplitN(string(out), "\r\n", 2)[0]); p != "" {
			return p
		}
	}
	return ""
}

func findUsbipd() string {
	candidates := []string{
		`C:\Program Files\usbipd-win\usbipd.exe`,
		`C:\Program Files (x86)\usbipd-win\usbipd.exe`,
		`C:\Windows\System32\usbipd.exe`,
	}
	for _, p := range candidates {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	if out, err := exec.Command("cmd", "/c", "where", "usbipd.exe").Output(); err == nil {
		if p := strings.TrimSpace(strings.SplitN(string(out), "\r\n", 2)[0]); p != "" {
			return p
		}
	}
	return ""
}
