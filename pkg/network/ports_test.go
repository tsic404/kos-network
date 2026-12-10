package network

import (
	"strings"
	"testing"
	"time"

	"github.com/tsic404/kosd/pkg/endpoint"
)

// TestLedgerProjection__lists_every_entry_with_its_keys_conflicts_and_shared_medium
// checks the read-only port ledger item (NET-C-1, NET-AC-37/39, NET-TC-75/77/78,
// KOSD-C-44): every endpoint has a row, the mdns row states the shared medium,
// each duplicate key in both L4 spaces is listed with its specific peer under
// its own key, the other protocol and another mdns port stay clean, and the item
// carries the shared medium note.
func TestLedgerProjection__lists_every_entry_with_its_keys_conflicts_and_shared_medium(t *testing.T) {
	w := newWorld(t)
	w.application("web", false)
	w.endpoint("printer", mdnsShape("web", "printer", 631), nil)
	w.endpoint("printer-copy", mdnsShape("web", "printer", 631), nil)
	w.endpoint("redis", portShape("l4.tcp", "web", 6379), nil)
	w.endpoint("redis-again", portShape("l4.tcp", "web", 6379), nil)
	w.endpoint("metrics", portShape("l4.udp", "web", 6379), nil)

	value := readValue(t, w.reader(), ItemLedger).(map[string]any)
	if note, _ := value["note"].(string); !strings.Contains(note, "共享介质") {
		t.Fatalf("ledger note = %q, want the shared-medium impact", note)
	}
	rows := projectionValues(t, value)
	if len(rows) != 5 {
		t.Fatalf("ledger rows = %v, want one per endpoint", rows)
	}
	printer := projectionByRef(t, rows, "printer")
	if !printer.SharedMedium || !strings.Contains(printer.Note, "共享介质") {
		t.Fatalf("mdns row = %+v, want the shared-medium marker and note", printer)
	}
	if len(printer.Keys) != 1 || printer.Keys[0].Value != "printer:631" {
		t.Fatalf("mdns keys = %v, want the advertised name and port", printer.Keys)
	}
	copied := projectionByRef(t, rows, "printer-copy")
	if conflict := conflictOf(t, copied.Conflicts, endpoint.ConflictDuplicateKey); conflict.Key != "mdns/printer:631" ||
		len(conflict.With) != 1 || conflict.With[0].Name != "printer" {
		t.Fatalf("the duplicate mdns row conflict = %+v, want mdns/printer:631 held by printer", conflict)
	}
	held := conflictOf(t, printer.Conflicts, endpoint.ConflictDuplicateKey)
	if len(held.With) != 1 || held.With[0].Name != "printer-copy" {
		t.Fatalf("the original mdns row conflict = %+v, want its duplicate", held)
	}

	redis := projectionByRef(t, rows, "redis")
	if conflict := conflictOf(t, redis.Conflicts, endpoint.ConflictDuplicateKey); conflict.Key != "tcp/6379" ||
		len(conflict.With) != 1 || conflict.With[0].Name != "redis-again" {
		t.Fatalf("the duplicate TCP row conflict = %+v, want tcp/6379 held by redis-again", conflict)
	}
	again := projectionByRef(t, rows, "redis-again")
	if conflict := conflictOf(t, again.Conflicts, endpoint.ConflictDuplicateKey); len(conflict.With) != 1 || conflict.With[0].Name != "redis" {
		t.Fatalf("the second TCP row conflict = %+v, want its peer", conflict)
	}
	metrics := projectionByRef(t, rows, "metrics")
	if len(metrics.Conflicts) != 0 {
		t.Fatalf("the same port number in UDP reports %+v, want no conflict", metrics.Conflicts)
	}
	if len(printer.Conflicts) != 1 || len(copied.Conflicts) != 1 {
		t.Fatalf("the mdns rows report extra conflicts: %+v / %+v", printer.Conflicts, copied.Conflicts)
	}
}

// TestLedgerProjection__computes_the_certificate_alert_at_the_read_clock checks
// that the ledger row's certificate alert follows the reader's clock, not the
// wall clock (KOSD-C-46).
func TestLedgerProjection__computes_the_certificate_alert_at_the_read_clock(t *testing.T) {
	w := newWorld(t)
	expiring := worldClock.Add(24 * time.Hour)
	w.endpoint("site", hostShape("web", "site.test"),
		endpointStatus("Ready", "Healthy", certificateState("issuer", true, &expiring, false, "")))

	site := projectionByRef(t, projectionValues(t, readValue(t, w.reader(), ItemLedger)), "site")
	if site.CertificateAlert == "" {
		t.Fatalf("the ledger row carries no certificate alert: %+v", site)
	}
}
