package harvester

import (
	"fmt"
	"slices"
	"strings"
	"sync"
)

// ProviderCapabilities declares which signals a provider harvester can extract.
type ProviderCapabilities struct {
	SessionHistory bool `json:"session_history"`
	TokenUsage     bool `json:"token_usage"`
	QuotaLimits    bool `json:"quota_limits"`
	CostEstimate   bool `json:"cost_estimate"`
	ErrorTracking  bool `json:"error_tracking"`
}

// ProviderDescriptor is the single source of truth for a supported AI coding agent.
type ProviderDescriptor struct {
	ID                string               `json:"id"`
	DisplayName       string               `json:"display_name"`
	Kind              string               `json:"kind"` // "cli", "ide", "extension"
	DefaultAlternate  string               `json:"default_alternate"`
	TokenSource       string               `json:"token_source,omitempty"`
	QuotaSource       string               `json:"quota_source,omitempty"`
	StorageFormat     string               `json:"storage_format"`
	EnvOverrides      []string             `json:"env_overrides,omitempty"`
	WindowExecutables []string             `json:"window_executables,omitempty"`
	Capabilities      ProviderCapabilities `json:"capabilities"`
}

// ProviderRegistration binds a ProviderDescriptor to a Harvester factory.
type ProviderRegistration struct {
	Descriptor ProviderDescriptor
	New        func() Harvester
}

var (
	registryMu sync.RWMutex
	registry   = make(map[string]ProviderRegistration)
)

// Register adds a provider to the global harvester registry.
// Providers should call Register from an init() function in their own file.
func Register(reg ProviderRegistration) {
	id := reg.Descriptor.ID
	if !isValidProviderID(id) {
		panic(fmt.Sprintf("harvester: invalid provider id %q (must be lowercase [a-z0-9-])", id))
	}
	if strings.TrimSpace(reg.Descriptor.DisplayName) == "" {
		panic(fmt.Sprintf("harvester: provider %q missing DisplayName", id))
	}
	if reg.New == nil {
		panic(fmt.Sprintf("harvester: provider %q missing New factory", id))
	}

	registryMu.Lock()
	defer registryMu.Unlock()
	if _, exists := registry[id]; exists {
		panic(fmt.Sprintf("harvester: duplicate provider registration %q", id))
	}
	registry[id] = cloneRegistration(reg)
}

func isValidProviderID(id string) bool {
	if id == "" {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		isLower := c >= 'a' && c <= 'z'
		isDigit := c >= '0' && c <= '9'
		isHyphen := c == '-' && i > 0 && i < len(id)-1
		if !isLower && !isDigit && !isHyphen {
			return false
		}
	}
	return true
}

func cloneDescriptor(d ProviderDescriptor) ProviderDescriptor {
	d.EnvOverrides = slices.Clone(d.EnvOverrides)
	d.WindowExecutables = slices.Clone(d.WindowExecutables)
	return d
}

func cloneRegistration(reg ProviderRegistration) ProviderRegistration {
	reg.Descriptor = cloneDescriptor(reg.Descriptor)
	return reg
}

// RegisteredProviders returns all registered provider descriptors sorted by ID.
func RegisteredProviders() []ProviderDescriptor {
	registryMu.RLock()
	defer registryMu.RUnlock()

	list := make([]ProviderDescriptor, 0, len(registry))
	for _, reg := range registry {
		list = append(list, cloneDescriptor(reg.Descriptor))
	}
	slices.SortFunc(list, func(a, b ProviderDescriptor) int {
		return strings.Compare(a.ID, b.ID)
	})
	return list
}

// RegisteredHarvesters instantiates all registered harvesters in deterministic ID order.
func RegisteredHarvesters() []Harvester {
	registryMu.RLock()
	regs := make([]ProviderRegistration, 0, len(registry))
	for _, reg := range registry {
		regs = append(regs, reg)
	}
	registryMu.RUnlock()

	slices.SortFunc(regs, func(a, b ProviderRegistration) int {
		return strings.Compare(a.Descriptor.ID, b.Descriptor.ID)
	})
	harvesters := make([]Harvester, 0, len(regs))
	for _, reg := range regs {
		harvesters = append(harvesters, reg.New())
	}
	return harvesters
}

// LookupProvider returns the descriptor for a registered provider ID.
func LookupProvider(id string) (ProviderDescriptor, bool) {
	registryMu.RLock()
	defer registryMu.RUnlock()
	reg, ok := registry[strings.ToLower(strings.TrimSpace(id))]
	if !ok {
		return ProviderDescriptor{}, false
	}
	return cloneDescriptor(reg.Descriptor), true
}

// IsKnownProvider reports whether id is registered in the provider registry.
func IsKnownProvider(id string) bool {
	_, ok := LookupProvider(id)
	return ok
}

// DefaultAlternate returns the recommended receiving agent when handing off from id.
func DefaultAlternate(id string) string {
	if desc, ok := LookupProvider(id); ok && desc.DefaultAlternate != "" {
		return desc.DefaultAlternate
	}
	if strings.EqualFold(id, "codex") {
		return "antigravity"
	}
	return "codex"
}

// TokenSource returns the usage history source identifier for token readings from id.
func TokenSource(id string) string {
	if desc, ok := LookupProvider(id); ok && desc.TokenSource != "" {
		return desc.TokenSource
	}
	return "session_tokens"
}

// QuotaSource returns the usage history source identifier for quota readings from id.
func QuotaSource(id string) string {
	if desc, ok := LookupProvider(id); ok && desc.QuotaSource != "" {
		return desc.QuotaSource
	}
	return "provider_quota"
}
