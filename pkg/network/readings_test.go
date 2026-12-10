package network

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	clienttesting "k8s.io/client-go/testing"

	"github.com/tsic404/kosd/api"
	"github.com/tsic404/kosd/api/v1beta1"
	"github.com/tsic404/kosd/pkg/controlplane"
	"github.com/tsic404/kosd/pkg/extension"
	"github.com/tsic404/kosd/pkg/identity"
	"k8s.io/client-go/dynamic"
)

// TestRead__stamps_the_read_clock_on_the_item checks that every read carries the
// moment its source observed the value (KOSD-C-13, KOSD-C-53).
func TestRead__stamps_the_read_clock_on_the_item(t *testing.T) {
	w := newWorld(t)
	result, failure := readItem(t, w.reader(), ItemEndpoints)
	if failure != nil {
		t.Fatalf("read the endpoint item: %s", failure.Message)
	}
	if !result.ObservedAt.Equal(worldClock) {
		t.Fatalf("observedAt = %s, want the read clock %s", result.ObservedAt, worldClock)
	}

	// A reader without an injected clock still stamps the read.
	defaulted := &Readings{Dynamic: w.cluster}
	reads, failure := defaulted.Read(context.Background(), identity.Session{}, extension.PageItem{ID: ItemProviders})
	if failure != nil {
		t.Fatalf("read without a clock: %s", failure.Message)
	}
	if reads.ObservedAt.IsZero() {
		t.Fatal("a read without an injected clock carries no observation time")
	}
}

// TestRead__an_undeclared_item_is_a_capability_failure checks that an item this
// product does not serve is refused with the capability code, not an empty value
// (KOSD-C-53).
func TestRead__an_undeclared_item_is_a_capability_failure(t *testing.T) {
	w := newWorld(t)
	_, failure := readItem(t, w.reader(), "not-a-network-item")
	if failure == nil {
		t.Fatal("an undeclared item read succeeded")
	}
	if failure.Code != controlplane.CodeCapabilityMissing || failure.Stage != controlplane.StageCapability {
		t.Fatalf("failure = %+v, want the capability code and stage", failure)
	}
	if failure.SideEffects != controlplane.SideEffectsNone {
		t.Fatalf("failure side effects = %s, want none", failure.SideEffects)
	}
}

// TestRead__every_declared_item_resolves_from_its_source checks each declared
// item against the source it names: every server item answers the promised
// value keys and carries the seeded object, and the browser-local item is
// refused by the server reader so the shell owns it (NET-C-1, KOSD-C-53).
func TestRead__every_declared_item_resolves_from_its_source(t *testing.T) {
	w := newWorld(t)
	w.application("web", false)
	expiry := worldClock.Add(24 * time.Hour)
	w.endpoint("site", hostShape("web", "site.test"),
		endpointStatus("Ready", "Healthy", certificateState("issuer", true, &expiry, false, "")))
	spec, status := providerObject("edge", "1.2.0",
		[]map[string]any{networkCapability("network.http-endpoint", "v1", "Cluster")}, nil, nil)
	w.provider("edge", spec, status)

	page := Declaration().Contributions.Pages[0]
	declared := make(map[string]string, len(page.Items))
	for _, item := range page.Items {
		declared[item.ID] = item.Source
	}
	wantKeys := map[string][]string{
		ItemEndpoints:         {"endpoints"},
		ItemCertificates:      {"window", "endpoints"},
		ItemCertificateAlerts: {"window", "alerts"},
		ItemLedger:            {"projection", "note"},
		ItemResolution:        {"probe", "timeout", "results"},
		ItemProviders:         {"providers"},
	}

	readings := w.reader()
	for id, source := range declared {
		if source == extension.PageSourceLocal {
			if _, failure := readItem(t, readings, id); failure == nil || failure.Code != controlplane.CodeCapabilityMissing {
				t.Fatalf("the local item %q answered %+v, want the server reader to refuse it", id, failure)
			}
			continue
		}
		value := readValue(t, readings, id)
		object, ok := value.(map[string]any)
		if !ok {
			t.Fatalf("item %q = %T, want the promised object", id, value)
		}
		keys, known := wantKeys[id]
		if !known {
			t.Fatalf("declared server item %q has no value commitment", id)
		}
		for _, key := range keys {
			if _, present := object[key]; !present {
				t.Fatalf("item %q carries no %q: %v", id, key, object)
			}
		}
		switch id {
		case ItemEndpoints:
			endpointByName(t, endpointRows(t, value), "site")
		case ItemCertificates:
			certificateByName(t, certificateRows(t, value), "site")
		case ItemCertificateAlerts:
			alerts := alertValues(t, value)
			if len(alerts) != 1 || alerts[0].Name != "site" {
				t.Fatalf("alerts = %v, want the seeded endpoint's certificate", alerts)
			}
		case ItemLedger:
			projectionByRef(t, projectionValues(t, value), "site")
		case ItemResolution:
			results := resolutionValues(t, value)
			if len(results) != 1 || results[0].Host != "site.test" || len(results[0].Addresses) != 1 {
				t.Fatalf("probe results = %v, want the seeded host's answer", results)
			}
		case ItemProviders:
			providerByName(t, providerValues(t, value), "edge")
		}
	}
}

// TestRead__a_cluster_failure_carries_the_read_stage checks that a refused
// cluster read is reported as unavailable with no side effects (KOSD-C-64).
func TestRead__a_cluster_failure_carries_the_read_stage(t *testing.T) {
	readings := failReader(t, errors.New("connection refused"))
	_, failure := readItem(t, readings, ItemEndpoints)
	if failure == nil {
		t.Fatal("a failed cluster read answered the item")
	}
	if failure.Code != controlplane.CodeClusterUnavailable || failure.Stage != controlplane.StageRead {
		t.Fatalf("failure = %+v, want the cluster-unavailable read failure", failure)
	}
	if !strings.Contains(failure.Message, "Endpoint") {
		t.Fatalf("message %q does not name the kind read", failure.Message)
	}
	if failure.SideEffects != controlplane.SideEffectsNone {
		t.Fatalf("failure side effects = %s, want none", failure.SideEffects)
	}
}

// TestRead__a_failed_application_read_fails_the_endpoint_item checks that the
// target judgement's own read failure reaches the caller instead of marking
// every endpoint as missing (KOSD-C-45).
func TestRead__a_failed_application_read_fails_the_endpoint_item(t *testing.T) {
	cluster := testCluster(t)
	cluster.(*dynamicfake.FakeDynamicClient).PrependReactor("list", "applications", func(clienttesting.Action) (bool, runtime.Object, error) {
		return true, nil, errors.New("applications unavailable")
	})
	readings := &Readings{Dynamic: cluster, Now: func() time.Time { return worldClock }}
	_, failure := readItem(t, readings, ItemEndpoints)
	if failure == nil || failure.Code != controlplane.CodeClusterUnavailable {
		t.Fatalf("failure = %+v, want the application read failure", failure)
	}
	if !strings.Contains(failure.Message, "Application") {
		t.Fatalf("message %q does not name the kind read", failure.Message)
	}
}

// TestListObjects__an_unknown_kind_is_an_internal_failure checks that a kind
// outside the kernel model cannot be read (KOSD-C-49).
func TestListObjects__an_unknown_kind_is_an_internal_failure(t *testing.T) {
	w := newWorld(t)
	_, failure := w.reader().listObjects(context.Background(), "Bogus")
	if failure == nil || failure.Code != controlplane.CodeInternal || failure.Stage != controlplane.StageRead {
		t.Fatalf("failure = %+v, want an internal read failure", failure)
	}
}

// TestDecode__an_unreadable_object_is_an_internal_failure checks that malformed
// stored data is reported as this process's failure, not as an unavailable
// cluster (KOSD-C-64).
func TestDecode__an_unreadable_object_is_an_internal_failure(t *testing.T) {
	failure := decode(map[string]any{"spec": "not-an-object"}, &v1beta1.Endpoint{})
	if failure == nil || failure.Code != controlplane.CodeInternal || failure.Stage != controlplane.StageRead {
		t.Fatalf("failure = %+v, want an internal read failure", failure)
	}
}

// TestObserve__orders_endpoints_by_reference checks that one read renders the
// stored set in a stable order (NET-C-1).
func TestObserve__orders_endpoints_by_reference(t *testing.T) {
	w := newWorld(t)
	for _, name := range []string{"charlie", "alpha", "bravo"} {
		w.endpoint(name, hostShape("web", name+".test"), nil)
	}
	rows := endpointRows(t, readValue(t, w.reader(), ItemEndpoints))
	for index, want := range []string{"alpha", "bravo", "charlie"} {
		if rows[index].Name != want {
			t.Fatalf("row %d = %q, want %q", index, rows[index].Name, want)
		}
	}
}

// TestObserve__a_paused_application_is_not_a_missing_target checks the two
// application judgements: a paused target stays present, an absent one is
// missing (KOSD-C-45, KOSD-C-66).
func TestObserve__a_paused_application_is_not_a_missing_target(t *testing.T) {
	w := newWorld(t)
	w.application("paused", true)
	w.endpoint("paused-endpoint", hostShape("paused", "paused.test"), nil)
	w.endpoint("orphan", hostShape("gone", "orphan.test"), nil)

	observations, failure := w.reader().observe(context.Background())
	if failure != nil {
		t.Fatalf("observe: %s", failure.Message)
	}
	byName := map[string]observation{}
	for _, observed := range observations {
		byName[observed.stored.Name] = observed
	}
	paused := byName["paused-endpoint"]
	if !paused.entry.TargetPaused || paused.entry.TargetMissing {
		t.Fatalf("paused endpoint entry = %+v, want paused and present", paused.entry)
	}
	orphan := byName["orphan"]
	if orphan.entry.TargetPaused || !orphan.entry.TargetMissing {
		t.Fatalf("orphan endpoint entry = %+v, want missing and not paused", orphan.entry)
	}
}

// TestObserve__malformed_stored_status_is_an_internal_failure checks the decode
// failure of one stored endpoint.
func TestObserve__malformed_stored_status_is_an_internal_failure(t *testing.T) {
	w := newWorld(t)
	w.createRaw(map[string]any{
		"apiVersion": v1beta1.GroupVersion.String(),
		"kind":       "Endpoint",
		"metadata":   map[string]any{"name": "broken", "namespace": worldNamespace},
		"spec":       hostShape("web", "broken.test"),
		"status":     "unexpected",
	})

	_, failure := w.reader().observe(context.Background())
	if failure == nil || failure.Code != controlplane.CodeInternal {
		t.Fatalf("failure = %+v, want an internal failure for the malformed object", failure)
	}
}

// TestCertificateOf__keeps_the_stored_certificate_state checks the conversion
// from the stored status into the ledger's certificate, including its normalised
// expiry (KOSD-C-46).
func TestCertificateOf__keeps_the_stored_certificate_state(t *testing.T) {
	if certificateOf(nil) != nil {
		t.Fatal("an absent certificate converted to one")
	}
	zone := time.FixedZone("UTC+8", 8*60*60)
	moment := metav1.NewTime(time.Date(2026, 5, 1, 20, 0, 0, 0, zone))
	certificate := certificateOf(&v1beta1.EndpointCertificate{
		Issuer: "issuer", Ready: true, NotAfter: &moment,
		ExpiringSoon: true, Reason: "warning",
	})
	if certificate.Issuer != "issuer" || !certificate.Ready || !certificate.ExpiringSoon || certificate.Reason != "warning" {
		t.Fatalf("certificate = %+v, want the stored state", certificate)
	}
	if certificate.NotAfter == nil || !certificate.NotAfter.Equal(moment.Time.UTC()) {
		t.Fatalf("certificate expiry = %v, want the UTC instant", certificate.NotAfter)
	}
}

// createRaw stores one object whose field shapes are not the typed ones.
func (w *world) createRaw(object map[string]any) {
	w.t.Helper()
	metadata, _ := object["metadata"].(map[string]any)
	kind, _ := object["kind"].(string)
	name, _ := metadata["name"].(string)
	resource, known := api.ResourceName(kind)
	if !known {
		w.t.Fatalf("kernel kind %q has no resource name", kind)
	}
	resourceClient := w.cluster.Resource(gvr(resource))
	var target dynamic.ResourceInterface = resourceClient
	if namespace, _ := metadata["namespace"].(string); namespace != "" {
		target = resourceClient.Namespace(namespace)
	}
	if _, err := target.Create(context.Background(), &unstructured.Unstructured{Object: object}, metav1.CreateOptions{}); err != nil {
		w.t.Fatalf("create %s %s: %v", kind, name, err)
	}
}
