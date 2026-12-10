package network

import (
	"testing"
	"time"

	"github.com/tsic404/kosd/pkg/endpoint"
)

// TestCertificateAlerts__lists_only_certificates_that_need_attention checks the
// computed expiry alert (NET-C-1, NET-AC-40, NET-TC-80): an unready certificate,
// a stored expiring flag and an expiry inside KOSD-C-46's window appear; a ready
// certificate outside the window and an endpoint without TLS do not.
func TestCertificateAlerts__lists_only_certificates_that_need_attention(t *testing.T) {
	w := newWorld(t)
	outside := worldClock.Add(90 * 24 * time.Hour)
	inside := worldClock.Add(10 * 24 * time.Hour)
	w.endpoint("ready", hostShape("web", "ready.test"),
		endpointStatus("Ready", "Healthy", certificateState("internal", true, &outside, false, "")))
	w.endpoint("unready", hostShape("web", "unready.test"),
		endpointStatus("Pending", "Degraded", certificateState("issuer", false, nil, false, "issuer 尚未写入证书")))
	w.endpoint("flagged", hostShape("web", "flagged.test"),
		endpointStatus("Ready", "Healthy", certificateState("issuer", true, &outside, true, "")))
	w.endpoint("expiring", hostShape("web", "expiring.test"),
		endpointStatus("Ready", "Healthy", certificateState("issuer", true, &inside, false, "")))
	w.endpoint("plain", portShape("l4.tcp", "web", 8080), nil)

	value := readValue(t, w.reader(), ItemCertificateAlerts).(map[string]any)
	if window := value["window"]; window != "336h0m0s" {
		t.Fatalf("window = %v, want the 14 days KOSD-C-46 fixes", window)
	}
	alerts := alertValues(t, value)
	names := map[string]Alert{}
	for _, alert := range alerts {
		names[alert.Name] = alert
	}
	if _, listed := names["ready"]; listed {
		t.Fatalf("a ready certificate outside the window carries an alert: %v", alerts)
	}
	if _, listed := names["plain"]; listed {
		t.Fatalf("an endpoint without TLS carries a certificate alert: %v", alerts)
	}
	if reason := names["unready"].Reason; reason == "" {
		t.Fatalf("the unready certificate's alert states no reason: %v", names["unready"])
	}
	if !names["flagged"].ExpiringSoon {
		t.Fatalf("a stored expiring flag does not reach the alert: %v", names["flagged"])
	}
	expiring := names["expiring"]
	if !expiring.ExpiringSoon {
		t.Fatalf("an expiry inside the window does not reach the alert: %v", expiring)
	}
	if expiring.NotAfter == "" || expiring.Namespace != worldNamespace {
		t.Fatalf("the alert = %+v, want the endpoint identity and its expiry", expiring)
	}
	wantIdentity := worldNamespace + "/expiring|issuer|" + inside.UTC().Format(time.RFC3339Nano)
	if expiring.Identity != wantIdentity {
		t.Fatalf("alert identity = %q, want %q", expiring.Identity, wantIdentity)
	}
}

// TestCertificateAlerts__orders_by_namespace_and_name checks the stable order the
// page renders the alert list in, so two reads of the same set compare.
func TestCertificateAlerts__orders_by_namespace_and_name(t *testing.T) {
	w := newWorld(t)
	expiring := worldClock.Add(24 * time.Hour)
	for _, entry := range []struct{ namespace, name string }{
		{"beta", "alpha"}, {"alpha", "beta"}, {"alpha", "alpha"},
	} {
		w.create("Endpoint", entry.namespace, entry.name, hostShape("web", entry.name+".test"),
			endpointStatus("Ready", "Healthy", certificateState("issuer", false, &expiring, false, "expiring")))
	}
	alerts := alertValues(t, readValue(t, w.reader(), ItemCertificateAlerts))
	if len(alerts) != 3 {
		t.Fatalf("alerts = %v, want three", alerts)
	}
	for index, want := range []struct{ namespace, name string }{
		{"alpha", "alpha"}, {"alpha", "beta"}, {"beta", "alpha"},
	} {
		if got := alerts[index]; got.Namespace != want.namespace || got.Name != want.name {
			t.Fatalf("alert %d = %s/%s, want %s/%s", index, got.Namespace, got.Name, want.namespace, want.name)
		}
	}
}

// TestCertificateIdentity__moves_when_the_certificate_is_renewed checks that the
// identity pins issuer and expiry, so a renewal is a new certificate (NET-C-3).
func TestCertificateIdentity__moves_when_the_certificate_is_renewed(t *testing.T) {
	first := worldClock.Add(10 * 24 * time.Hour)
	second := first.Add(time.Hour)
	base := CertificateIdentity("default", "site", endpoint.Certificate{Issuer: "internal", NotAfter: &first})
	if again := CertificateIdentity("default", "site", endpoint.Certificate{Issuer: "internal", NotAfter: &first}); again != base {
		t.Fatalf("the same certificate produced %q and %q", base, again)
	}
	if renewed := CertificateIdentity("default", "site", endpoint.Certificate{Issuer: "internal", NotAfter: &second}); renewed == base {
		t.Fatalf("a renewed certificate kept the identity %q", base)
	}
	if reissued := CertificateIdentity("default", "site", endpoint.Certificate{Issuer: "other", NotAfter: &first}); reissued == base {
		t.Fatalf("another issuer kept the identity %q", base)
	}
	if empty := CertificateIdentity("default", "site", endpoint.Certificate{Issuer: "internal"}); empty == base {
		t.Fatalf("a certificate without expiry kept the identity %q", base)
	}
}

// TestCertificates__distinguishes_served_unserved_and_unready checks the
// certificate item's rows: an endpoint without TLS carries no certificate, a
// served one is ready with its issuer, and a pending one is unready with its
// reason (NET-C-1, KOSD-C-46).
func TestCertificates__distinguishes_served_unserved_and_unready(t *testing.T) {
	w := newWorld(t)
	expiry := worldClock.Add(90 * 24 * time.Hour)
	w.endpoint("served", hostShape("web", "served.test"),
		endpointStatus("Ready", "Healthy", certificateState("internal", true, &expiry, false, "")))
	w.endpoint("pending", hostShape("web", "pending.test"),
		endpointStatus("Pending", "Degraded", certificateState("internal", false, nil, false, "尚未签发")))
	w.endpoint("plain", portShape("l4.tcp", "web", 8080), nil)

	value := readValue(t, w.reader(), ItemCertificates).(map[string]any)
	if window := value["window"]; window != "336h0m0s" {
		t.Fatalf("window = %v, want the 14 days KOSD-C-46 fixes", window)
	}
	rows := certificateRows(t, value)
	if len(rows) != 3 {
		t.Fatalf("certificate rows = %v, want one per endpoint", rows)
	}
	served := certificateByName(t, rows, "served")
	if served.Certificate == nil || !served.Certificate.Ready || served.Certificate.Issuer != "internal" {
		t.Fatalf("served certificate = %+v, want ready from the internal issuer", served.Certificate)
	}
	if served.Certificate.NotAfter != expiry.UTC().Format(time.RFC3339) {
		t.Fatalf("served notAfter = %q, want %q", served.Certificate.NotAfter, expiry.UTC().Format(time.RFC3339))
	}
	pending := certificateByName(t, rows, "pending")
	if pending.Certificate == nil || pending.Certificate.Ready || pending.Certificate.Reason == "" {
		t.Fatalf("pending certificate = %+v, want unready with its reason", pending.Certificate)
	}
	if plain := certificateByName(t, rows, "plain"); plain.Certificate != nil {
		t.Fatalf("an endpoint without TLS carries a certificate: %+v", plain.Certificate)
	}
}

// TestCertificateAlerts__warns_at_the_fourteen_day_boundary checks the window
// NET-AC-40 and KOSD-C-46 fix: the page states 14 days, an expiry one minute
// before it is quiet, and an expiry exactly on or inside it warns. The
// expectations are the design's literal, not a value read back from the
// production constant.
func TestCertificateAlerts__warns_at_the_fourteen_day_boundary(t *testing.T) {
	const warningWindow = 14 * 24 * time.Hour
	w := newWorld(t)
	w.application("web", false)
	before := worldClock.Add(warningWindow + time.Minute)
	boundary := worldClock.Add(warningWindow)
	inside := worldClock.Add(warningWindow - time.Minute)
	for name, moment := range map[string]time.Time{"before": before, "boundary": boundary, "inside": inside} {
		moment := moment
		w.endpoint(name, hostShape("web", name+".test"),
			endpointStatus("Ready", "Healthy", certificateState("issuer", true, &moment, false, "")))
	}

	value := readValue(t, w.reader(), ItemCertificateAlerts).(map[string]any)
	if window := value["window"]; window != "336h0m0s" {
		t.Fatalf("window = %v, want the 14 days KOSD-C-46 fixes", window)
	}
	alerts := alertValues(t, value)
	listed := map[string]Alert{}
	for _, alert := range alerts {
		listed[alert.Name] = alert
	}
	if _, present := listed["before"]; present {
		t.Fatalf("an expiry one minute before the 14-day window warns: %v", alerts)
	}
	for _, name := range []string{"boundary", "inside"} {
		alert, present := listed[name]
		if !present {
			t.Fatalf("an expiry at or inside the 14-day window does not warn: %v", alerts)
		}
		if !alert.ExpiringSoon || alert.NotAfter == "" {
			t.Fatalf("%s alert = %+v, want the expiry and its warning", name, alert)
		}
	}

	// The inclusive edge itself, again expected from the design's 14 days.
	if !expiringSoon(endpoint.Certificate{NotAfter: &boundary}, worldClock) {
		t.Fatal("an expiry exactly on the 14-day boundary does not read as expiring soon")
	}
	if expiringSoon(endpoint.Certificate{NotAfter: &before}, worldClock) {
		t.Fatal("an expiry beyond the 14-day boundary reads as expiring soon")
	}
	if expiringSoon(endpoint.Certificate{}, worldClock) {
		t.Fatal("a certificate without expiry reads as expiring soon")
	}
	for _, certificate := range []endpoint.Certificate{
		{Ready: false},
		{Ready: true, ExpiringSoon: true},
		{Ready: true, NotAfter: &inside},
	} {
		if !needsAttention(certificate, worldClock) {
			t.Fatalf("certificate %+v does not need attention", certificate)
		}
	}
	if needsAttention(endpoint.Certificate{Ready: true, NotAfter: &before}, worldClock) {
		t.Fatal("a ready certificate beyond the window needs attention")
	}
}

// TestTimeText__renders_a_utc_timestamp_or_nothing checks the rendered expiry
// form: nil is empty and any zone is rendered in UTC.
func TestTimeText__renders_a_utc_timestamp_or_nothing(t *testing.T) {
	if got := timeText(nil); got != "" {
		t.Fatalf("timeText(nil) = %q, want empty", got)
	}
	zone := time.FixedZone("UTC+8", 8*60*60)
	moment := time.Date(2026, 5, 1, 20, 0, 0, 0, zone)
	if got := timeText(&moment); got != "2026-05-01T12:00:00Z" {
		t.Fatalf("timeText = %q, want the UTC form", got)
	}
}
