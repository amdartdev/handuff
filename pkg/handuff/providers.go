package handuff

import "handuff/internal/harvester"

// ProviderCapabilities declares which signals a provider harvester can extract.
type ProviderCapabilities = harvester.ProviderCapabilities

// ProviderInfo describes a registered AI coding agent provider.
type ProviderInfo = harvester.ProviderDescriptor

// SupportedProviders returns all registered providers in deterministic ID order.
func SupportedProviders() []ProviderInfo {
	return harvester.RegisteredProviders()
}

// SupportedProviderIDs returns the sorted list of registered provider IDs.
func SupportedProviderIDs() []string {
	providers := harvester.RegisteredProviders()
	ids := make([]string, 0, len(providers))
	for _, p := range providers {
		ids = append(ids, p.ID)
	}
	return ids
}

// LookupProvider returns metadata for a registered provider by ID.
func LookupProvider(id string) (ProviderInfo, bool) {
	return harvester.LookupProvider(id)
}

// IsKnownProvider reports whether id matches a registered provider.
func IsKnownProvider(id string) bool {
	return harvester.IsKnownProvider(id)
}

// DefaultAlternateProvider returns the recommended target provider when handing off from id.
func DefaultAlternateProvider(id string) string {
	return harvester.DefaultAlternate(id)
}
