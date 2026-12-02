// Package plugins defines Mach's L4 capability-free WebAssembly plug-in host
// contract (`wazero`-compatible ABI v1, inspired by PhotoCraft `docs/plugins.md`).
//
// Layer: L4 (depends only on L0-L3).
package plugins

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode"
)

const ABIVersion = 1

// Limits enforces strict sandbox resource caps per WebAssembly plug-in invocation.
type Limits struct {
	MaxModuleBytes  int    `json:"maxModuleBytes"`
	MaxMemoryMiB    int    `json:"maxMemoryMiB"`
	MaxFuel         uint64 `json:"maxFuel"`
	MaxWallClockSec int    `json:"maxWallClockSec"`
	AllowHostImport bool   `json:"allowHostImport"`
}

func DefaultLimits() Limits {
	return Limits{
		MaxModuleBytes:  32 << 20, // 32 MiB
		MaxMemoryMiB:    256,      // 256 MiB linear memory
		MaxFuel:         50_000_000,
		MaxWallClockSec: 30,
		AllowHostImport: false, // zero ambient WASI/FS/net authority
	}
}

type Kind string

const (
	KindInspection Kind = "inspection"
	KindIntention  Kind = "intention"
	KindGenerator  Kind = "generator"
)

type Manifest struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Version     string `json:"version"`
	Kind        Kind   `json:"kind"`
	Author      string `json:"author,omitempty"`
	Description string `json:"description,omitempty"`
}

var validPluginID = regexp.MustCompile(`^[A-Za-z0-9._\-]{1,64}$`)

// ValidateManifest enforces strict clean-input rules on untrusted `.wasm` manifests
// (rejecting control/bidi characters, empty labels, or unknown plug-in kinds).
func ValidateManifest(m Manifest) error {
	if !validPluginID.MatchString(m.ID) {
		return fmt.Errorf("plugins: invalid id %q", m.ID)
	}
	name := strings.TrimSpace(m.Name)
	if name == "" || len([]rune(name)) > 64 {
		return errors.New("plugins: name must be 1..64 printable characters")
	}
	for _, r := range name {
		if unicode.IsControl(r) || r == '\u202E' || r == '\u202D' || r == '\u200B' {
			return errors.New("plugins: name contains disallowed control or format characters")
		}
	}
	switch m.Kind {
	case KindInspection, KindIntention, KindGenerator:
	default:
		return fmt.Errorf("plugins: unsupported kind %q", m.Kind)
	}
	if strings.TrimSpace(m.Version) == "" {
		return errors.New("plugins: version is required")
	}
	return nil
}
