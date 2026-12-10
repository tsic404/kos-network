package network

import (
	"testing"
)

// networkCapability builds one registered network capability.
func networkCapability(name, version, scope string, guarantees ...string) map[string]any {
	declared := make([]any, 0, len(guarantees))
	for _, key := range guarantees {
		declared = append(declared, map[string]any{"key": key})
	}
	capability := map[string]any{
		"name": name, "version": version, "scope": scope,
		"caseSet": name, "caseSetDigest": "sha256:cases",
	}
	if len(declared) != 0 {
		capability["guarantees"] = declared
	}
	return capability
}

// capabilityResult builds one stored verification result.
func capabilityResult(name, version, state, reason string) map[string]any {
	result := map[string]any{"name": name, "version": version, "state": state}
	if reason != "" {
		result["reason"] = reason
	}
	return result
}

// providerObject builds one provider registration with its verification status.
func providerObject(component, version string, capabilities, effective, results []map[string]any) (map[string]any, map[string]any) {
	spec := map[string]any{
		"componentRef": component,
		"version":      version,
		"capabilities": anyList(capabilities),
	}
	status := map[string]any{
		"phase":                 "Ready",
		"health":                map[string]any{"state": "Healthy"},
		"capabilities":          anyList(results),
		"effectiveCapabilities": anyList(effective),
		"conditions": []any{
			map[string]any{"type": "Registered", "status": "True"},
			map[string]any{"type": "Verified", "status": "True"},
		},
	}
	return spec, status
}

// anyList renders one map list for an unstructured object.
func anyList(entries []map[string]any) []any {
	list := make([]any, 0, len(entries))
	for _, entry := range entries {
		list = append(list, entry)
	}
	return list
}

// TestProviders__lists_only_network_capabilities_with_their_verification checks
// the provider item (NET-C-1, KOSD-C-47): the registered network capability, its
// scope and guarantees, the stored verification result, the conditions, and the
// omission of a non-network capability.
func TestProviders__lists_only_network_capabilities_with_their_verification(t *testing.T) {
	w := newWorld(t)
	capability := networkCapability("network.http-endpoint", "v1", "Cluster", "b", "a")
	other := networkCapability("storage.block", "v1", "Node")
	spec, status := providerObject("edge", "1.2.0",
		[]map[string]any{capability, other},
		[]map[string]any{capability},
		[]map[string]any{capabilityResult("network.http-endpoint", "v1", "Verified", "")},
	)
	w.provider("edge", spec, status)

	rows := providerValues(t, readValue(t, w.reader(), ItemProviders))
	if len(rows) != 1 {
		t.Fatalf("providers = %v, want the one network provider", rows)
	}
	edge := providerByName(t, rows, "edge")
	if edge.ComponentRef != "edge" || edge.Version != "1.2.0" || edge.Phase != "Ready" || edge.Health != "Healthy" {
		t.Fatalf("provider = %+v, want the registered identity and stored status", edge)
	}
	if edge.Conditions["Registered"] != "True" || edge.Conditions["Verified"] != "True" {
		t.Fatalf("provider conditions = %v, want the stored conditions", edge.Conditions)
	}
	if len(edge.Capabilities) != 1 {
		t.Fatalf("capabilities = %+v, want only the network capability", edge.Capabilities)
	}
	entry := edge.Capabilities[0]
	if entry.Name != "network.http-endpoint" || entry.Scope != "Cluster" {
		t.Fatalf("capability = %+v, want its name and scope", entry)
	}
	if !entry.Verified || entry.State != "Verified" {
		t.Fatalf("capability = %+v, want the stored verification", entry)
	}
	if len(entry.Guarantees) != 2 || entry.Guarantees[0] != "a" || entry.Guarantees[1] != "b" {
		t.Fatalf("guarantees = %v, want them sorted", entry.Guarantees)
	}
}

// TestProviders__an_effective_capability_without_a_result_reads_registered checks
// the fallback: a capability the effective set carries but no result names reads
// as registered and not verified (KOSD-C-47).
func TestProviders__an_effective_capability_without_a_result_reads_registered(t *testing.T) {
	w := newWorld(t)
	capability := networkCapability("network.dns", "v1", "Cluster")
	spec, status := providerObject("dns", "1.0.0",
		[]map[string]any{capability}, []map[string]any{capability}, nil)
	w.provider("dns", spec, status)

	entry := providerByName(t, providerValues(t, readValue(t, w.reader(), ItemProviders)), "dns").Capabilities[0]
	if entry.State != "Registered" || entry.Verified {
		t.Fatalf("capability = %+v, want registered without verification", entry)
	}
}

// TestProviders__a_registered_capability_outside_the_effective_set_carries_no_state
// checks that the page invents no state for a capability that is neither in the
// effective set nor verified (KOSD-C-47).
func TestProviders__a_registered_capability_outside_the_effective_set_carries_no_state(t *testing.T) {
	w := newWorld(t)
	capability := networkCapability("network.route", "v1", "Cluster")
	spec, status := providerObject("routes", "1.0.0", []map[string]any{capability}, nil, nil)
	w.provider("routes", spec, status)

	entry := providerByName(t, providerValues(t, readValue(t, w.reader(), ItemProviders)), "routes").Capabilities[0]
	if entry.State != "" || entry.Verified {
		t.Fatalf("capability = %+v, want no invented state", entry)
	}
}

// TestProviders__a_provider_with_no_network_capability_is_omitted checks the
// item's subject: a provider that registers no network capability is not shown
// (NET-C-1).
func TestProviders__a_provider_with_no_network_capability_is_omitted(t *testing.T) {
	w := newWorld(t)
	storage := networkCapability("storage.block", "v1", "Node")
	spec, status := providerObject("storage", "1.0.0", []map[string]any{storage}, []map[string]any{storage}, nil)
	w.provider("storage", spec, status)

	if rows := providerValues(t, readValue(t, w.reader(), ItemProviders)); len(rows) != 0 {
		t.Fatalf("providers = %v, want the non-network provider omitted", rows)
	}
}

// TestProviders__ordered_by_name checks the stable order the page renders one
// read in.
func TestProviders__ordered_by_name(t *testing.T) {
	w := newWorld(t)
	for _, name := range []string{"zeta", "alpha"} {
		capability := networkCapability("network.dns", "v1", "Cluster")
		spec, status := providerObject(name, "1.0.0", []map[string]any{capability}, []map[string]any{capability}, nil)
		w.provider(name, spec, status)
	}
	rows := providerValues(t, readValue(t, w.reader(), ItemProviders))
	if len(rows) != 2 || rows[0].Name != "alpha" || rows[1].Name != "zeta" {
		t.Fatalf("providers = %v, want them ordered by name", rows)
	}
}
