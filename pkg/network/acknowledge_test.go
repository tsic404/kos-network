package network

import (
	"encoding/json"
	"testing"
	"time"
)

// memoryStore is one browser's local storage; two memoryStore values are two
// browsers.
type memoryStore map[string]string

// Get returns the stored value and whether the key holds one.
func (m memoryStore) Get(key string) (string, bool) {
	value, found := m[key]
	return value, found
}

// Set writes one value.
func (m memoryStore) Set(key, value string) { m[key] = value }

// TestAcknowledgements__an_acknowledged_alert_stays_acknowledged_until_the_certificate_changes
// checks NET-C-3 against the real alert projection: acknowledging one browser
// silences the exact certificate identity it saw, a reload keeps it, another
// browser keeps showing it, the server-side alert list and the endpoint object
// stay identical, and a renewed certificate reappears in both browsers with its
// new identity.
func TestAcknowledgements__an_acknowledged_alert_stays_acknowledged_until_the_certificate_changes(t *testing.T) {
	w := newWorld(t)
	w.application("web", false)
	expiry := worldClock.Add(10 * 24 * time.Hour)
	status := endpointStatus("Ready", "Healthy", certificateState("internal", true, &expiry, false, ""))
	status["conditions"] = []any{map[string]any{"type": "Ready", "status": "True", "reason": "Reconciled"}}
	w.endpoint("site", hostShape("web", "site.test"), status)
	readings := w.reader()

	alerts := alertValues(t, readValue(t, readings, ItemCertificateAlerts))
	if len(alerts) != 1 || alerts[0].Name != "site" {
		t.Fatalf("alerts = %v, want the expiring certificate of site", alerts)
	}
	wantIdentity := worldNamespace + "/site|internal|" + expiry.UTC().Format(time.RFC3339Nano)
	if alerts[0].Identity != wantIdentity {
		t.Fatalf("alert identity = %q, want %q", alerts[0].Identity, wantIdentity)
	}
	serverBefore := append([]Alert(nil), alerts...)
	objectBefore := w.endpointDocument("site")

	// One browser acknowledges the alert it read.
	first := memoryStore{}
	acknowledgements := &Acknowledgements{Store: first}
	acknowledgements.Acknowledge(alerts[0].Identity, worldClock)
	if pending := acknowledgements.Pending(alerts); len(pending) != 0 {
		t.Fatalf("the acknowledging browser still shows %v", pending)
	}
	stored, found := first.Get(StoreAcknowledgements)
	if !found {
		t.Fatalf("the acknowledgement wrote no record under %q: %v", StoreAcknowledgements, first)
	}
	var record map[string]string
	if err := json.Unmarshal([]byte(stored), &record); err != nil {
		t.Fatalf("the stored record %q is not the documented JSON object: %v", stored, err)
	}
	if record[wantIdentity] != "2026-05-01T12:00:00Z" {
		t.Fatalf("stored acknowledgement = %v, want the certificate at the confirmation moment", record)
	}

	// A reload keeps the record: the same browser storage read afresh.
	if pending := (&Acknowledgements{Store: first}).Pending(alerts); len(pending) != 0 {
		t.Fatalf("the acknowledged alert reappeared after a reload: %v", pending)
	}
	// Another browser has its own, empty storage and shows the same identity.
	second := &Acknowledgements{Store: memoryStore{}}
	if pending := second.Pending(alerts); len(pending) != 1 || pending[0].Identity != wantIdentity {
		t.Fatalf("the other browser shows %v, want the same certificate", pending)
	}

	// The acknowledgement is not a control-plane write: the server-side alert
	// list and the stored endpoint, conditions included, are unchanged.
	serverAfter := alertValues(t, readValue(t, readings, ItemCertificateAlerts))
	if len(serverAfter) != 1 || serverAfter[0] != serverBefore[0] {
		t.Fatalf("acknowledging changed the server-side alerts: before %v, after %v", serverBefore, serverAfter)
	}
	if got := w.endpointDocument("site"); got != objectBefore {
		t.Fatalf("acknowledging changed the endpoint object:\nbefore %s\nafter  %s", objectBefore, got)
	}

	// A renewed certificate is another identity: it warns again in both
	// browsers although the old identity stays acknowledged.
	renewedExpiry := worldClock.Add(9 * 24 * time.Hour)
	w.setStatus("site", endpointStatus("Ready", "Healthy", certificateState("internal", true, &renewedExpiry, false, "")))
	renewed := alertValues(t, readValue(t, readings, ItemCertificateAlerts))
	wantRenewed := worldNamespace + "/site|internal|" + renewedExpiry.UTC().Format(time.RFC3339Nano)
	if len(renewed) != 1 || renewed[0].Identity == wantIdentity || renewed[0].Identity != wantRenewed {
		t.Fatalf("renewed alerts = %v, want the same certificate at %q", renewed, wantRenewed)
	}
	if pending := (&Acknowledgements{Store: first}).Pending(renewed); len(pending) != 1 || pending[0].Identity != wantRenewed {
		t.Fatalf("the acknowledging browser shows %v, want the renewed certificate", pending)
	}
	if pending := second.Pending(renewed); len(pending) != 1 || pending[0].Identity != wantRenewed {
		t.Fatalf("the other browser shows %v, want the renewed certificate", pending)
	}
}

// TestAcknowledgements__damaged_or_absent_storage_reads_as_no_record checks that
// a browser with no store, no record, an empty record or a damaged record shows
// every alert instead of failing the read (NET-C-3).
func TestAcknowledgements__damaged_or_absent_storage_reads_as_no_record(t *testing.T) {
	alerts := []Alert{{Identity: "site|cert"}}
	for name, store := range map[string]BrowserStore{
		"nil store":      nil,
		"empty store":    memoryStore{},
		"empty value":    memoryStore{StoreAcknowledgements: ""},
		"damaged JSON":   memoryStore{StoreAcknowledgements: "{"},
		"other identity": memoryStore{StoreAcknowledgements: `{"other|cert":"2026-05-01T00:00:00Z"}`},
	} {
		if pending := (&Acknowledgements{Store: store}).Pending(alerts); len(pending) != 1 {
			t.Fatalf("%s: pending = %v, want the alert", name, pending)
		}
		if acknowledged := (&Acknowledgements{Store: store}).Acknowledged("site|cert"); acknowledged {
			t.Fatalf("%s: the alert reads as acknowledged", name)
		}
	}
}

// TestAcknowledgements__acknowledging_without_a_store_keeps_the_alerts checks
// that a browser whose storage is unavailable cannot silence anything.
func TestAcknowledgements__acknowledging_without_a_store_keeps_the_alerts(t *testing.T) {
	acknowledgements := &Acknowledgements{}
	acknowledgements.Acknowledge("site|cert", time.Now())
	if acknowledgements.Acknowledged("site|cert") {
		t.Fatal("an acknowledgement without storage reads back")
	}
	if pending := acknowledgements.Pending([]Alert{{Identity: "site|cert"}}); len(pending) != 1 {
		t.Fatalf("pending = %v, want the alert", pending)
	}
}
