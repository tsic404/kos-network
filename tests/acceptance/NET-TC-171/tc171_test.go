// Package nettc171 verifies that acknowledging a certificate expiry reminder
// from the network page changes only the reminding browser, and that a domain
// probe which completed without an answer still reports its result and
// observation time without passing as an answer or as a certificate failure
// (NET-AC-81, NET-TC-171; NET-C-1, NET-C-3, NET-C-4).
package nettc171

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/tsic404/kosd/pkg/endpoint"
	"github.com/tsic404/kosd/pkg/extension"
	"github.com/tsic404/kosd/tests/acceptance/harness"

	"github.com/tsic404/kos-network/pkg/network"
	"github.com/tsic404/kos-network/tests/acceptance/support"
)

func TestCertificateAlertAckAndUnansweredProbe__OnlyThisBrowserAndNoAnswer(t *testing.T) {
	facts := harness.Declarations{Capable: true, Safe: []string{"web"}}
	world := support.Start(t, facts)
	world.Application("web")
	reconciler := world.Reconciler(facts)

	// One endpoint whose certificate expires inside KOSD-C-46's warning window,
	// and a resolver that completes the lookup without an answer (NET-C-1).
	world.Endpoint("site", support.TLSShape("web", "site.test", ""))
	world.Reconcile(reconciler, "site")
	world.WriteCertificate("site", -time.Hour, 10*24*time.Hour)
	world.Reconcile(reconciler, "site")
	world.Readings.Resolver = unansweredResolver{}

	page := world.Page()

	// The endpoint detail names the target application and the certificate, so
	// the reader can tell what the reminder is about (NET-C-4).
	row := support.Row(t, support.Rows(t, page, network.ItemEndpoints, "endpoints"), "name", "site")
	if app := harness.String(row, "targetApp"); app != "web" {
		t.Fatalf("endpoint site targets %q, want web", app)
	}
	certificate, ok := row["certificate"].(map[string]any)
	if !ok {
		t.Fatalf("endpoint site carries no certificate state: %v", row)
	}
	if issuer := harness.String(certificate, "issuer"); issuer != endpoint.DefaultIssuer {
		t.Fatalf("certificate issuer = %q, want %q", issuer, endpoint.DefaultIssuer)
	}
	if notAfter := harness.String(certificate, "notAfter"); notAfter == "" {
		t.Fatal("the certificate state carries no expiry")
	}
	alerts := support.Alerts(t, page)
	if len(alerts) != 1 || alerts[0].Name != "site" {
		t.Fatalf("alerts = %v, want the expiring certificate of site", alerts)
	}
	if alerts[0].Issuer != endpoint.DefaultIssuer || alerts[0].NotAfter == "" {
		t.Fatalf("alert = %+v, does not identify the certificate", alerts[0])
	}
	if alerts[0].Identity == "" {
		t.Fatal("the alert carries no certificate identity")
	}

	// A narrow window walks one ordered projection: target, then certificate,
	// then reminder, then the probe result, with the reminder's local record in
	// the same read (NET-C-4, DASH-C-80).
	order := itemOrder(t, page)
	for _, pair := range [][2]string{
		{network.ItemEndpoints, network.ItemCertificates},
		{network.ItemCertificates, network.ItemCertificateAlerts},
		{network.ItemCertificateAlerts, network.ItemResolution},
		{network.ItemCertificateAlerts, network.ItemAcknowledgements},
	} {
		if order[pair[0]] >= order[pair[1]] {
			t.Fatalf("item %q is not before %q in the page read: %v", pair[0], pair[1], order)
		}
	}
	local := support.Item(t, page, network.ItemAcknowledgements)
	if store := harness.String(local, "store"); store != network.StoreAcknowledgements {
		t.Fatalf("the acknowledgement item's store = %q, want %q", store, network.StoreAcknowledgements)
	}

	// Every read-only region states why and offers no modification entry
	// (NET-C-1, NET-C-4).
	for _, id := range []string{
		network.ItemCertificates, network.ItemCertificateAlerts, network.ItemLedger,
		network.ItemResolution, network.ItemProviders, network.ItemAcknowledgements,
	} {
		support.RequireReadOnly(t, support.Item(t, page, id))
	}

	before := objectDocument(t, world)

	// This browser acknowledges the reminder. The record lands in its own
	// storage, so this browser no longer shows the alert (NET-C-3).
	browser := support.MemStore{}
	(&network.Acknowledgements{Store: browser}).Acknowledge(alerts[0].Identity, time.Now())
	if pending := (&network.Acknowledgements{Store: browser}).Pending(alerts); len(pending) != 0 {
		t.Fatalf("the acknowledging browser still shows %v", pending)
	}

	// Reopening the page in the same browser reads the same storage: the alert
	// stays gone, while the page's server-side projection still carries it for
	// every browser.
	reopened := world.Page()
	if pending := (&network.Acknowledgements{Store: browser}).Pending(support.Alerts(t, reopened)); len(pending) != 0 {
		t.Fatalf("the alert reappeared after reopening: %v", pending)
	}
	if projected := support.Alerts(t, reopened); len(projected) != 1 {
		t.Fatalf("the acknowledgement changed the page's server-side alert list: %v", projected)
	}

	// Another browser starts with empty storage and still shows the reminder
	// about the same certificate.
	second := (&network.Acknowledgements{Store: support.MemStore{}}).Pending(support.Alerts(t, reopened))
	if len(second) != 1 || second[0].Identity != alerts[0].Identity {
		t.Fatalf("the other browser shows %v, want the same alert", second)
	}

	// The probe completed with no answer: the result is present with its
	// observation time, carries no address, and is not classified as a read
	// failure (NET-C-1). It must not pass as a successful answer.
	probe := support.Item(t, reopened, network.ItemResolution)
	if source := harness.String(probe, "source"); source != extension.PageSourceProbe {
		t.Fatalf("the resolution item's source = %q, want %q", source, extension.PageSourceProbe)
	}
	if observedAt := harness.String(probe, "observedAt"); observedAt == "" {
		t.Fatal("the probe item carries no observation time")
	}
	if stale, _ := probe["stale"].(bool); stale {
		t.Fatal("a read-time probe is marked stale")
	}
	results := support.Rows(t, reopened, network.ItemResolution, "results")
	if len(results) != 1 {
		t.Fatalf("probe results = %v, want one result for site.test", results)
	}
	result := results[0]
	if host := harness.String(result, "host"); host != "site.test" {
		t.Fatalf("probe result host = %q, want site.test", host)
	}
	if addresses, present := result["addresses"]; present && len(addresses.([]any)) != 0 {
		t.Fatalf("the unanswered probe reports an address: %v", result)
	}
	if _, present := result["error"]; present {
		t.Fatalf("the unanswered probe is reported as a failure: %v", result)
	}

	// The certificate item and the alert list still show exactly the
	// certificate's own state: the unanswered probe is not a certificate
	// failure, and the acknowledgement never reached the cluster condition.
	certificateRow := support.Row(t, support.Rows(t, reopened, network.ItemCertificates, "endpoints"), "name", "site")
	if certificateRow["certificate"] == nil {
		t.Fatal("the certificate item no longer shows the served certificate")
	}
	if projected := support.Alerts(t, reopened); len(projected) != 1 || projected[0].Identity != alerts[0].Identity {
		t.Fatalf("the alert list = %v, want only the certificate's alert", projected)
	}
	after := objectDocument(t, world)
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("acknowledging or probing changed the endpoint:\nbefore %s\nafter  %s", before, after)
	}
	if strings.Contains(after, "acknowledg") {
		t.Fatalf("the acknowledgement reached the cluster object: %s", after)
	}
}

// unansweredResolver completes every lookup with no addresses and no error: the
// resolver answered, the name simply has no record in this read.
type unansweredResolver struct{}

// LookupHost returns no address for any host.
func (unansweredResolver) LookupHost(context.Context, string) ([]string, error) {
	return nil, nil
}

// itemOrder maps each rendered page item to its position in the one ordered
// read a narrow window walks.
func itemOrder(t *testing.T, page map[string]any) map[string]int {
	t.Helper()
	items, ok := page["items"].([]any)
	if !ok {
		t.Fatalf("the page carries no item list: %v", page)
	}
	order := make(map[string]int, len(items))
	for index, raw := range items {
		item, _ := raw.(map[string]any)
		order[harness.String(item, "id")] = index
	}
	return order
}

// objectDocument renders one endpoint as the cluster holds it, so the case can
// compare the object field by field across an acknowledgement and a probe read.
func objectDocument(t *testing.T, world *support.World) string {
	t.Helper()
	encoded, err := json.Marshal(world.EndpointObject("site").Object)
	if err != nil {
		t.Fatalf("encode the endpoint: %v", err)
	}
	return string(encoded)
}
