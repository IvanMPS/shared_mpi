package usbip

import (
	"bufio"
	"embed"
	"errors"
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

//go:embed assets
var assets embed.FS

const (
	usbipdVersion = "4.4.0"
	usbipdURL     = "https://github.com/dorssel/usbipd-win/releases/download/v4.4.0/usbipd-win_4.4.0.msi"
)

// boundBusID is set after a successful bind and read by BoundBusID().
var boundBusID string

// BoundBusID returns the bus-id that was bound during CheckAndSetup (e.g. "2-1").
// Empty string if no device was bound.
func BoundBusID() string { return boundBusID }

// RebindAdapter resets the previously bound device back to "Shared" state.
// Call after each USB session ends: usbipd marks the device "Attached" when the
// VHCI connects and may not auto-reset if the TCP connection is forcibly closed.
func RebindAdapter() {
	if boundBusID == "" {
		return
	}
	exe := findUsbipd()
	if exe == "" {
		return
	}
	log.Printf("[usbip] rebinding bus-id=%s (reset Attached→Shared)", boundBusID)
	// Detach server-side if stuck in Attached state.
	exec.Command(exe, "detach", "--busid", boundBusID).Run() //nolint
	time.Sleep(300 * time.Millisecond)
	// Re-bind to put back into Shared state.
	out, err := exec.Command(exe, "bind", "--busid", boundBusID).CombinedOutput()
	if err != nil {
		msg := strings.ToLower(string(out))
		if strings.Contains(msg, "already") || strings.Contains(msg, "shared") {
			log.Printf("[usbip] bus-id=%s already shared", boundBusID)
			return
		}
		log.Printf("[usbip] rebind %s: %v — %s", boundBusID, err, strings.TrimSpace(string(out)))
		return
	}
	log.Printf("[usbip] bus-id=%s rebound to Shared", boundBusID)
}

// BindBusID binds a specific bus-id and records it as the bound device.
// Use when auto-detection fails but the bus-id is known (e.g. from config.json).
func BindBusID(busID string) error {
	exe := findUsbipd()
	if exe == "" {
		return fmt.Errorf("usbipd.exe not found")
	}
	out, err := exec.Command(exe, "bind", "--busid", busID).CombinedOutput()
	if err != nil {
		msg := strings.ToLower(string(out))
		if strings.Contains(msg, "already") || strings.Contains(msg, "shared") {
			log.Printf("[usbip] bus-id %s already bound", busID)
			boundBusID = busID
			return nil
		}
		return fmt.Errorf("usbipd bind %s: %w — %s", busID, err, strings.TrimSpace(string(out)))
	}
	log.Printf("[usbip] bus-id %s bound successfully", busID)
	boundBusID = busID
	return nil
}

// CheckAndSetup verifies usbipd-win is installed, installs it if needed,
// then binds the Siemens PC Adapter USB so it can be shared over TCP:3240.
// Non-fatal: all errors are logged as warnings.
func CheckAndSetup() {
	if !isInstalled() {
		log.Println("[usbip] usbipd-win not found, installing...")
		if err := install(); err != nil {
			log.Printf("[usbip] install error: %v", err)
			return
		}
	} else {
		log.Printf("[usbip] usbipd-win already installed at %s", findUsbipd())
	}

	if err := ensureRunning(); err != nil {
		log.Printf("[usbip] service: %v", err)
	}

	if err := bindSiemensAdapter(); err != nil {
		log.Printf("[usbip] bind: %v", err)
	}
}

func isInstalled() bool {
	// Registry key written by the MSI installer — more reliable than sc query or PATH lookup.
	out, _ := exec.Command("reg", "query",
		`HKLM\SYSTEM\CurrentControlSet\Services\usbipd`).Output()
	if len(out) > 0 {
		return true
	}
	// Fallback: Uninstall registry (covers product-name differences across versions).
	out2, _ := exec.Command("reg", "query",
		`HKLM\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`,
		"/f", "usbipd", "/s").Output()
	if strings.Contains(strings.ToLower(string(out2)), "usbipd") {
		return true
	}
	return findUsbipd() != ""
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
	// cmd /c where reads the system PATH from registry — finds programs installed
	// after this process started (exec.LookPath uses stale process PATH snapshot).
	if out, err := exec.Command("cmd", "/c", "where", "usbipd.exe").Output(); err == nil {
		if p := strings.TrimSpace(strings.SplitN(string(out), "\r\n", 2)[0]); p != "" {
			return p
		}
	}
	return ""
}

func isAdmin() bool {
	_, err := exec.Command("net", "session").Output()
	return err == nil
}

func install() error {
	// Prefer embedded MSI (built with scripts/fetch_usbipd.ps1 pre-run).
	data, err := assets.ReadFile("assets/usbipd-win.msi")
	if err == nil && len(data) > 0 {
		log.Printf("[usbip] installing embedded usbipd-win v%s", usbipdVersion)
		return runMSI(data)
	}
	// Fall back to downloading from GitHub.
	log.Printf("[usbip] embedded MSI not found, downloading v%s from GitHub...", usbipdVersion)
	return downloadAndInstall()
}

func runMSI(data []byte) error {
	tmp := filepath.Join(os.TempDir(), "usbipd-win-setup.msi")
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return fmt.Errorf("write temp: %w", err)
	}
	defer os.Remove(tmp)

	if isAdmin() {
		log.Println("[usbip] running msiexec /quiet /norestart ...")
		if err := runMsiexec(tmp, "[usbip]"); err != nil {
			return err
		}
	} else {
		// -PassThru + exit $p.ExitCode propagates the real msiexec exit code to Go.
		// Without this PowerShell always returns 0 even when msiexec fails.
		log.Println("[usbip] requesting UAC elevation — approve the Windows prompt to install driver...")
		psCmd := fmt.Sprintf(
			`$p = Start-Process msiexec -ArgumentList @('/i','%s','/quiet','/norestart') -Verb RunAs -PassThru -Wait; `+
				`if ($p -eq $null) { exit 1602 }; exit $p.ExitCode`,
			tmp,
		)
		out, err := exec.Command("powershell", "-NoProfile", "-Command", psCmd).CombinedOutput()
		if err != nil {
			return fmt.Errorf("elevated install: %w — %s", err, strings.TrimSpace(string(out)))
		}
	}

	// Wait up to 20 s for the service / exe to appear (Windows Installer finalises asynchronously).
	log.Println("[usbip] waiting for usbipd-win to become available...")
	for i := 0; i < 20; i++ {
		time.Sleep(time.Second)
		if isInstalled() {
			log.Println("[usbip] usbipd-win installed successfully")
			return nil
		}
	}
	return fmt.Errorf("msiexec finished but usbipd-win not detected — may need a reboot")
}

// runMsiexec runs msiexec with retry on 1618 (another installer already running).
func runMsiexec(msiPath, logPrefix string) error {
	const maxRetries = 5
	for attempt := 0; attempt < maxRetries; attempt++ {
		if attempt > 0 {
			log.Printf("%s msiexec busy (1618), waiting 10s before retry %d/%d...", logPrefix, attempt, maxRetries-1)
			time.Sleep(10 * time.Second)
			if isInstalled() {
				log.Printf("%s usbipd-win now available (installed by concurrent process)", logPrefix)
				return nil
			}
		}
		out, err := exec.Command("msiexec", "/i", msiPath, "/quiet", "/norestart").CombinedOutput()
		if err == nil {
			return nil
		}
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr.ExitCode() == 1618 {
			continue
		}
		return fmt.Errorf("msiexec: %w — %s", err, strings.TrimSpace(string(out)))
	}
	if isInstalled() {
		log.Printf("%s usbipd-win available after waiting (concurrent install succeeded)", logPrefix)
		return nil
	}
	return fmt.Errorf("msiexec still busy after %d retries (1618) — close other installers and retry", maxRetries)
}

func downloadAndInstall() error {
	tmp := filepath.Join(os.TempDir(), "usbipd-win-setup.msi")
	log.Printf("[usbip] downloading %s ...", usbipdURL)

	client := &http.Client{Timeout: 5 * time.Minute}
	resp, err := client.Get(usbipdURL) //nolint:gosec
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
		return fmt.Errorf("download write: %w", err)
	}
	f.Close()

	data, err := os.ReadFile(tmp)
	if err != nil {
		return fmt.Errorf("read temp: %w", err)
	}
	os.Remove(tmp)
	return runMSI(data)
}

func ensureRunning() error {
	out, _ := exec.Command("sc", "query", "usbipd").Output()
	if strings.Contains(string(out), "RUNNING") {
		log.Println("[usbip] usbipd service is running")
		return nil
	}
	log.Println("[usbip] starting usbipd service...")
	sout, err := exec.Command("sc", "start", "usbipd").CombinedOutput()
	if err != nil {
		return fmt.Errorf("sc start usbipd: %w — %s", err, strings.TrimSpace(string(sout)))
	}
	time.Sleep(2 * time.Second)
	return nil
}

// bindSiemensAdapter finds the Siemens PC Adapter USB in usbipd's device list
// and marks it as shared so remote clients can attach via TCP:3240.
func bindSiemensAdapter() error {
	exe := findUsbipd()
	if exe == "" {
		return fmt.Errorf("usbipd.exe not found after install")
	}
	out, err := exec.Command(exe, "list").Output()
	if err != nil {
		return fmt.Errorf("usbipd list: %w", err)
	}
	busID := findSiemensBusID(string(out))
	if busID == "" {
		return fmt.Errorf("Siemens PC Adapter USB not found in device list — check USB connection")
	}
	log.Printf("[usbip] binding bus-id=%s", busID)
	// Detach any stale session left from a previous agent run (agent killed mid-session
	// leaves the device in Attached state; usbipd bind alone won't fix it).
	detachOut, _ := exec.Command(exe, "detach", "--busid", busID).CombinedOutput()
	if len(strings.TrimSpace(string(detachOut))) > 0 {
		log.Printf("[usbip] startup detach %s: %s", busID, strings.TrimSpace(string(detachOut)))
	}
	time.Sleep(300 * time.Millisecond)
	bOut, err := exec.Command(exe, "bind", "--busid", busID).CombinedOutput()
	if err != nil {
		msg := strings.ToLower(string(bOut))
		if strings.Contains(msg, "already bound") || strings.Contains(msg, "already shared") || strings.Contains(msg, "shared") {
			log.Printf("[usbip] adapter %s already in Shared state", busID)
			boundBusID = busID
			return nil
		}
		return fmt.Errorf("usbipd bind %s: %w — %s", busID, err, strings.TrimSpace(string(bOut)))
	}
	log.Printf("[usbip] Siemens adapter bound and ready: bus-id=%s", busID)
	boundBusID = busID
	return nil
}

// findSiemensBusID parses 'usbipd list' output looking for the PC Adapter USB A2.
// Matches by VID:PID 0908: or keywords Siemens/MPI/SIMATIC/PC Adapter.
func findSiemensBusID(list string) string {
	keywords := []string{"0908:", "siemens", "mpi", "pc adapter", "simatic"}
	sc := bufio.NewScanner(strings.NewReader(list))
	for sc.Scan() {
		line := sc.Text()
		low := strings.ToLower(line)
		for _, kw := range keywords {
			if strings.Contains(low, kw) {
				// Bus ID is the first field (e.g. "2-1")
				if f := strings.Fields(line); len(f) > 0 && strings.Contains(f[0], "-") {
					return f[0]
				}
			}
		}
	}
	return ""
}
