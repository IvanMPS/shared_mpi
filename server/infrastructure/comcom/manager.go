package comcom

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Pair is a com0com virtual COM port pair.
type Pair struct {
	Index int
	Port1 string
	Port2 string
}

// Manager wraps com0com setupc.exe.
type Manager struct {
	setupcPath string
}

func New(setupcPath string) *Manager {
	return &Manager{setupcPath: setupcPath}
}

// IsInstalled checks if setupc.exe is reachable.
func (m *Manager) IsInstalled() bool {
	if _, err := os.Stat(m.setupcPath); err == nil {
		return true
	}
	// also try PATH
	if p, err := exec.LookPath("setupc.exe"); err == nil {
		m.setupcPath = p
		return true
	}
	// common install location
	candidates := []string{
		`C:\Program Files (x86)\com0com\setupc.exe`,
		`C:\Program Files\com0com\setupc.exe`,
	}
	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			m.setupcPath = c
			return true
		}
	}
	return false
}

// InstallDir returns the directory of setupc.exe.
func (m *Manager) InstallDir() string {
	return filepath.Dir(m.setupcPath)
}

// CreatePair creates a new virtual COM pair.
// port1 and port2 are the desired port names, e.g. "COM20" and "COM21".
func (m *Manager) CreatePair(port1, port2 string) error {
	out, err := exec.Command(m.setupcPath,
		"install",
		"PortName="+port1,
		"PortName="+port2,
	).CombinedOutput()
	if err != nil {
		return fmt.Errorf("setupc install: %w — %s", err, string(out))
	}
	return nil
}

// ListPairs lists all com0com managed port pairs.
// Returns an empty list (not an error) when com0com is not installed.
func (m *Manager) ListPairs() ([]Pair, error) {
	if !m.IsInstalled() {
		return []Pair{}, nil
	}
	out, err := exec.Command(m.setupcPath, "list").Output()
	if err != nil {
		return nil, fmt.Errorf("setupc list: %w", err)
	}
	return parsePairs(string(out)), nil
}

// RemovePair removes a pair by its index (from ListPairs).
func (m *Manager) RemovePair(index int) error {
	out, err := exec.Command(m.setupcPath, "remove", fmt.Sprintf("%d", index)).CombinedOutput()
	if err != nil {
		return fmt.Errorf("setupc remove %d: %w — %s", index, err, string(out))
	}
	return nil
}

// parsePairs parses "setupc list" output.
// Example output:
//   0 CNCA0 PortName=COM20
//     CNCB0 PortName=COM21
func parsePairs(output string) []Pair {
	var pairs []Pair
	var current *Pair
	scanner := bufio.NewScanner(strings.NewReader(output))
	idx := -1
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		// line starting with a digit → new pair
		if len(line) > 0 && line[0] >= '0' && line[0] <= '9' {
			if current != nil {
				pairs = append(pairs, *current)
			}
			idx++
			current = &Pair{Index: idx}
			// extract port name after PortName=
			if p := extractPortName(line); p != "" {
				current.Port1 = p
			}
		} else if current != nil && current.Port2 == "" {
			if p := extractPortName(line); p != "" {
				current.Port2 = p
			}
		}
	}
	if current != nil {
		pairs = append(pairs, *current)
	}
	return pairs
}

func extractPortName(line string) string {
	const prefix = "PortName="
	idx := strings.Index(line, prefix)
	if idx < 0 {
		return ""
	}
	rest := line[idx+len(prefix):]
	// stop at space or comma
	end := strings.IndexAny(rest, " ,\t")
	if end < 0 {
		return rest
	}
	return rest[:end]
}
