package network

import (
	"sort"
	"strings"
	"testing"
	"time"
)

// TestEndpoints__renders_every_form_with_its_address_and_target checks the
// endpoint item (NET-C-1): all five forms with their target application, the
// address field each form owns, the stored phase and health and the update
// precondition.
func TestEndpoints__renders_every_form_with_its_address_and_target(t *testing.T) {
	w := newWorld(t)
	w.application("web", false)
	w.endpoint("site", hostShape("web", "site.test"), endpointStatus("Ready", "Healthy", nil))
	w.endpoint("site-api", pathShape("web", "api.test", "/v1"), endpointStatus("Ready", "Healthy", nil))
	w.endpoint("redis", portShape("l4.tcp", "web", 6379), endpointStatus("Ready", "Healthy", nil))
	w.endpoint("metrics", portShape("l4.udp", "web", 8125), endpointStatus("Ready", "Healthy", nil))
	w.endpoint("printer", mdnsShape("web", "printer", 631), endpointStatus("Ready", "Healthy", nil))

	rows := endpointRows(t, readValue(t, w.reader(), ItemEndpoints))
	if len(rows) != 5 {
		t.Fatalf("rows = %v, want one per endpoint form", rows)
	}
	for _, row := range rows {
		if row.TargetApp != "web" {
			t.Fatalf("%s targets %q, want web", row.Name, row.TargetApp)
		}
	}
	for _, want := range []struct {
		name, kind, host, path, serviceName string
		port                                int32
	}{
		{"site", "http.host", "site.test", "", "", 0},
		{"site-api", "http.path", "api.test", "/v1", "", 0},
		{"redis", "l4.tcp", "", "", "", 6379},
		{"metrics", "l4.udp", "", "", "", 8125},
		{"printer", "mdns", "", "", "printer", 631},
	} {
		row := endpointByName(t, rows, want.name)
		if row.Kind != want.kind || row.Host != want.host || row.Path != want.path ||
			row.ServiceName != want.serviceName || row.Port != want.port {
			t.Fatalf("%s = %+v, want form %s with the address fields of its form", want.name, row, want.kind)
		}
	}
	site := endpointByName(t, rows, "site")
	if site.Namespace != worldNamespace || site.ResourceVersion == "" {
		t.Fatalf("host endpoint = %+v, want its namespace and update precondition", site)
	}
	if site.Phase != "Ready" || site.Health != "Healthy" {
		t.Fatalf("host endpoint = %+v, want the stored phase and health", site)
	}
}

// TestEndpoints__renders_the_tls_and_auth_references_the_spec_declares checks
// that the dependency edges the page shows come from the stored spec, so a
// certificate issuer the user named is readable (NET-AC-40, NET-TC-79).
func TestEndpoints__renders_the_tls_and_auth_references_the_spec_declares(t *testing.T) {
	w := newWorld(t)
	spec := hostShape("web", "site.test")
	spec["tls"] = map[string]any{"issuerRef": "issuer"}
	spec["auth"] = map[string]any{"providerRef": "sso"}
	w.endpoint("site", spec, nil)

	site := endpointByName(t, endpointRows(t, readValue(t, w.reader(), ItemEndpoints)), "site")
	if site.IssuerRef != "issuer" {
		t.Fatalf("issuerRef = %q, want the declared issuer", site.IssuerRef)
	}
	if site.AuthProvider != "sso" {
		t.Fatalf("authProviderRef = %q, want the declared provider", site.AuthProvider)
	}
}

// TestEndpoints__an_endpoint_without_tls_carries_no_certificate_and_a_served_one_carries_readiness
// checks the per-endpoint certificate state: absent for a plain endpoint, ready
// with the issuer in use and its expiry for a served one (NET-C-1, KOSD-C-46).
func TestEndpoints__an_endpoint_without_tls_carries_no_certificate_and_a_served_one_carries_readiness(t *testing.T) {
	w := newWorld(t)
	expiry := worldClock.Add(90 * 24 * time.Hour)
	w.endpoint("served", hostShape("web", "served.test"),
		endpointStatus("Ready", "Healthy", certificateState("internal", true, &expiry, false, "")))
	w.endpoint("plain", portShape("l4.tcp", "web", 8080), nil)

	rows := endpointRows(t, readValue(t, w.reader(), ItemEndpoints))
	served := endpointByName(t, rows, "served")
	if served.Certificate == nil || !served.Certificate.Ready || served.Certificate.Issuer != "internal" {
		t.Fatalf("served endpoint certificate = %+v, want ready from the internal issuer", served.Certificate)
	}
	if served.Certificate.NotAfter == "" {
		t.Fatalf("served endpoint certificate carries no expiry: %+v", served.Certificate)
	}
	if plain := endpointByName(t, rows, "plain"); plain.Certificate != nil {
		t.Fatalf("an endpoint without TLS carries a certificate: %+v", plain.Certificate)
	}
}

// TestEndpoints__an_endpoint_whose_application_is_gone_is_marked_missing_target
// checks the reverse-lookup consequence the page shows: an endpoint of a deleted
// application is listed with the missing-target conflict (NET-TC-74).
func TestEndpoints__an_endpoint_whose_application_is_gone_is_marked_missing_target(t *testing.T) {
	w := newWorld(t)
	w.application("web", false)
	w.endpoint("kept", hostShape("web", "kept.test"), nil)
	w.endpoint("orphan", hostShape("gone", "orphan.test"), nil)

	rows := endpointRows(t, readValue(t, w.reader(), ItemEndpoints))
	orphan := endpointByName(t, rows, "orphan")
	conflict := conflictOfKinds(t, orphan.Conflicts, "TargetMissing")
	if conflict.Key != worldNamespace+"/gone" {
		t.Fatalf("missing-target key = %q, want the application reference", conflict.Key)
	}
	if kept := endpointByName(t, rows, "kept"); len(kept.Conflicts) != 0 {
		t.Fatalf("the endpoint of an existing application reports %v", kept.Conflicts)
	}
}

// TestEndpoints__two_endpoints_on_one_key_are_both_marked_with_their_peer checks
// the duplicate-key conflict: neither object coexists silently and each names the
// other (NET-AC-37, NET-TC-73/TC-75, KOSD-C-44).
func TestEndpoints__two_endpoints_on_one_key_are_both_marked_with_their_peer(t *testing.T) {
	w := newWorld(t)
	w.application("web", false)
	for _, name := range []string{"dup-a", "dup-b"} {
		w.endpoint(name, pathShape("web", "dup.test", "/same"), nil)
	}

	rows := endpointRows(t, readValue(t, w.reader(), ItemEndpoints))
	for name, peer := range map[string]string{"dup-a": "dup-b", "dup-b": "dup-a"} {
		row := endpointByName(t, rows, name)
		conflict := conflictOfKinds(t, row.Conflicts, "DuplicateKey")
		if len(conflict.With) != 1 || conflict.With[0].Name != peer {
			t.Fatalf("%s conflict names %v, want %s alone", name, conflict.With, peer)
		}
	}
}

// TestEndpoints__a_host_and_a_path_on_one_host_are_exclusive checks the host
// key space in both directions: an http.host endpoint and every http.path
// endpoint on the same host name each other, while two paths on a host no host
// endpoint holds and a path on another host stay admitted; deleting the holder
// releases the paths (NET-TC-73).
func TestEndpoints__a_host_and_a_path_on_one_host_are_exclusive(t *testing.T) {
	w := newWorld(t)
	w.application("web", false)
	w.endpoint("site", hostShape("web", "site.test"), nil)
	w.endpoint("site-api", pathShape("web", "site.test", "/api"), nil)
	w.endpoint("site-docs", pathShape("web", "site.test", "/docs"), nil)
	w.endpoint("paths-a", pathShape("web", "paths.test", "/a"), nil)
	w.endpoint("paths-b", pathShape("web", "paths.test", "/b"), nil)
	w.endpoint("other-site", hostShape("web", "other.test"), nil)
	readings := w.reader()

	rows := endpointRows(t, readValue(t, readings, ItemEndpoints))
	holder := endpointByName(t, rows, "site")
	held := conflictOfKinds(t, holder.Conflicts, "HostExclusive")
	if held.Key != "site.test" || strings.Join(conflictPeerNames(held), ",") != "site-api,site-docs" {
		t.Fatalf("the host endpoint conflict = %+v, want both paths on site.test", held)
	}
	for _, name := range []string{"site-api", "site-docs"} {
		path := endpointByName(t, rows, name)
		conflict := conflictOfKinds(t, path.Conflicts, "HostExclusive")
		if conflict.Key != "site.test" || strings.Join(conflictPeerNames(conflict), ",") != "site" {
			t.Fatalf("%s conflict = %+v, want site holding site.test", name, conflict)
		}
		if len(conflict.With) != 1 || conflict.With[0].Namespace != worldNamespace {
			t.Fatalf("%s conflict names %v, want the holder in its namespace", name, conflict.With)
		}
	}
	// A path may share a host with another path when no host endpoint holds it,
	// and a different host carries no conflict.
	for _, name := range []string{"paths-a", "paths-b", "other-site"} {
		if row := endpointByName(t, rows, name); len(row.Conflicts) != 0 {
			t.Fatalf("the control endpoint %s reports %v", name, row.Conflicts)
		}
	}

	w.delete("Endpoint", worldNamespace, "site")
	rows = endpointRows(t, readValue(t, readings, ItemEndpoints))
	for _, name := range []string{"site-api", "site-docs"} {
		if row := endpointByName(t, rows, name); len(row.Conflicts) != 0 {
			t.Fatalf("the released path endpoint %s still reports %v", name, row.Conflicts)
		}
	}
	if row := endpointByName(t, rows, "paths-a"); len(row.Conflicts) != 0 {
		t.Fatalf("releasing the holder changed the path-only host: %v", row.Conflicts)
	}
}

// TestEndpoints__l4_tcp_and_udp_ports_share_a_number_without_conflicting checks
// the two L4 key spaces: the same port number in the other protocol is not a
// peer, a duplicate inside one protocol marks both sides with the ledger key and
// the specific peer, and deleting either holder releases its duplicate
// (NET-AC-39, NET-TC-77).
func TestEndpoints__l4_tcp_and_udp_ports_share_a_number_without_conflicting(t *testing.T) {
	w := newWorld(t)
	w.application("web", false)
	w.endpoint("redis-tcp", portShape("l4.tcp", "web", 8080), nil)
	w.endpoint("metrics-udp", portShape("l4.udp", "web", 8080), nil)
	readings := w.reader()

	rows := endpointRows(t, readValue(t, readings, ItemEndpoints))
	for _, name := range []string{"redis-tcp", "metrics-udp"} {
		if row := endpointByName(t, rows, name); len(row.Conflicts) != 0 {
			t.Fatalf("%s conflicts across the TCP and UDP spaces: %v", name, row.Conflicts)
		}
	}

	w.endpoint("redis-tcp-again", portShape("l4.tcp", "web", 8080), nil)
	w.endpoint("metrics-udp-again", portShape("l4.udp", "web", 8080), nil)
	rows = endpointRows(t, readValue(t, readings, ItemEndpoints))
	for _, want := range []struct{ name, peer, key string }{
		{"redis-tcp", "redis-tcp-again", "tcp/8080"},
		{"redis-tcp-again", "redis-tcp", "tcp/8080"},
		{"metrics-udp", "metrics-udp-again", "udp/8080"},
		{"metrics-udp-again", "metrics-udp", "udp/8080"},
	} {
		row := endpointByName(t, rows, want.name)
		conflict := conflictOfKinds(t, row.Conflicts, "DuplicateKey")
		if conflict.Key != want.key || strings.Join(conflictPeerNames(conflict), ",") != want.peer {
			t.Fatalf("%s conflict = %+v, want key %s with %s", want.name, conflict, want.key, want.peer)
		}
	}
	// The same number in the other protocol is not a peer of either side.
	if conflict := conflictOfKinds(t, endpointByName(t, rows, "redis-tcp").Conflicts, "DuplicateKey"); len(conflict.With) != 1 {
		t.Fatalf("the TCP conflict names %v, want only its TCP peer", conflict.With)
	}

	w.delete("Endpoint", worldNamespace, "redis-tcp")
	rows = endpointRows(t, readValue(t, readings, ItemEndpoints))
	if row := endpointByName(t, rows, "redis-tcp-again"); len(row.Conflicts) != 0 {
		t.Fatalf("the released TCP port still reports %v", row.Conflicts)
	}
	udp := endpointByName(t, rows, "metrics-udp-again")
	if conflict := conflictOfKinds(t, udp.Conflicts, "DuplicateKey"); conflict.Key != "udp/8080" {
		t.Fatalf("releasing the TCP holder changed the UDP key space: %+v", conflict)
	}
	w.delete("Endpoint", worldNamespace, "metrics-udp")
	rows = endpointRows(t, readValue(t, readings, ItemEndpoints))
	if row := endpointByName(t, rows, "metrics-udp-again"); len(row.Conflicts) != 0 {
		t.Fatalf("the released UDP port still reports %v", row.Conflicts)
	}
}

// TestEndpoints__a_multicast_entry_conflicts_only_on_the_same_name_and_port
// checks the mdns key space: the duplicate names its specific peer under the
// service-name-and-port key, and the same name on another port stays admitted
// (NET-TC-78).
func TestEndpoints__a_multicast_entry_conflicts_only_on_the_same_name_and_port(t *testing.T) {
	w := newWorld(t)
	w.application("web", false)
	w.endpoint("printer", mdnsShape("web", "printer", 631), nil)
	w.endpoint("printer-copy", mdnsShape("web", "printer", 631), nil)
	w.endpoint("printer-other-port", mdnsShape("web", "printer", 632), nil)
	rows := endpointRows(t, readValue(t, w.reader(), ItemEndpoints))

	copied := endpointByName(t, rows, "printer-copy")
	conflict := conflictOfKinds(t, copied.Conflicts, "DuplicateKey")
	if conflict.Key != "mdns/printer:631" || strings.Join(conflictPeerNames(conflict), ",") != "printer" {
		t.Fatalf("duplicate mdns conflict = %+v, want mdns/printer:631 held by printer", conflict)
	}
	held := endpointByName(t, rows, "printer")
	peer := conflictOfKinds(t, held.Conflicts, "DuplicateKey")
	if peer.Key != "mdns/printer:631" || strings.Join(conflictPeerNames(peer), ",") != "printer-copy" {
		t.Fatalf("the original mdns entry conflict = %+v, want its duplicate", peer)
	}
	if other := endpointByName(t, rows, "printer-other-port"); len(other.Conflicts) != 0 {
		t.Fatalf("the same name on another port reports %v", other.Conflicts)
	}
}

// TestEndpoints__projection_serializes_the_contract_field_names checks the JSON
// the page API hands the shell, so a renamed field cannot pass the typed
// assertions above (NET-C-1).
func TestEndpoints__projection_serializes_the_contract_field_names(t *testing.T) {
	w := newWorld(t)
	w.application("web", false)
	spec := hostShape("web", "site.test")
	spec["tls"] = map[string]any{"issuerRef": "issuer"}
	w.endpoint("site", spec, endpointStatus("Ready", "Healthy", nil))

	object := jsonObject(t, readValue(t, w.reader(), ItemEndpoints))
	rows, ok := object["endpoints"].([]any)
	if !ok || len(rows) != 1 {
		t.Fatalf("serialized rows = %v, want one endpoint", object)
	}
	row, _ := rows[0].(map[string]any)
	for _, field := range []string{"namespace", "name", "resourceVersion", "kind", "targetApp", "host", "issuerRef", "phase", "health"} {
		if _, present := row[field]; !present {
			t.Fatalf("the projected endpoint carries no %q: %v", field, row)
		}
	}
	// An absent conflict list stays out of the projection.
	if _, present := row["conflicts"]; present {
		t.Fatalf("an admitted endpoint projects a conflicts field: %v", row)
	}
}

// conflictOfKinds returns the named conflict of one rendered row.
func conflictOfKinds(t *testing.T, conflicts []conflictView, kind string) conflictView {
	t.Helper()
	for _, conflict := range conflicts {
		if conflict.Kind == kind {
			return conflict
		}
	}
	t.Fatalf("no %s conflict in %v", kind, conflicts)
	return conflictView{}
}

// conflictPeerNames returns the endpoint names one conflict names, ordered, so
// a case asserts the specific peers instead of a bare count.
func conflictPeerNames(conflict conflictView) []string {
	names := make([]string, 0, len(conflict.With))
	for _, ref := range conflict.With {
		names = append(names, ref.Name)
	}
	sort.Strings(names)
	return names
}
