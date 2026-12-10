package network

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	clienttesting "k8s.io/client-go/testing"

	"github.com/tsic404/kosd/api"
	"github.com/tsic404/kosd/api/v1beta1"
	"github.com/tsic404/kosd/pkg/controlplane"
	"github.com/tsic404/kosd/pkg/endpoint"
	"github.com/tsic404/kosd/pkg/extension"
	"github.com/tsic404/kosd/pkg/identity"
	"github.com/tsic404/kosd/pkg/pages"
)

// worldNamespace is the namespace the cases store their endpoints in unless a
// case names another one.
const worldNamespace = "default"

// worldClock is the moment every read observes unless a case moves it.
var worldClock = time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)

// world is one in-process cluster holding the kernel objects the page reads:
// endpoints, the applications they target and the providers they show. Nothing
// here reaches a network, a device or a database.
type world struct {
	t       *testing.T
	cluster dynamic.Interface
}

// newWorld builds an empty cluster.
func newWorld(t *testing.T) *world {
	t.Helper()
	return &world{t: t, cluster: testCluster(t)}
}

// testCluster builds the fake dynamic client over the three kernel kinds the
// network page reads.
func testCluster(t *testing.T) dynamic.Interface {
	t.Helper()
	scheme := runtime.NewScheme()
	lists := map[schema.GroupVersionResource]string{}
	for _, kind := range []string{"Endpoint", "Application", "Provider"} {
		resource, known := api.ResourceName(kind)
		if !known {
			t.Fatalf("kernel kind %q has no resource name", kind)
		}
		gvk := v1beta1.GroupVersion.WithKind(kind)
		scheme.AddKnownTypeWithName(gvk, &unstructured.Unstructured{})
		scheme.AddKnownTypeWithName(gvk.GroupVersion().WithKind(kind+"List"), &unstructured.UnstructuredList{})
		lists[v1beta1.GroupVersion.WithResource(resource)] = kind + "List"
	}
	return dynamicfake.NewSimpleDynamicClientWithCustomListKinds(scheme, lists)
}

// reader builds the product reader over this world with a fixed clock and a
// resolver that never leaves the process.
func (w *world) reader() *Readings {
	return &Readings{
		Dynamic:  w.cluster,
		Now:      func() time.Time { return worldClock },
		Resolver: fixedResolver{address: "192.0.2.10"},
	}
}

// create stores one kernel object.
func (w *world) create(kind, namespace, name string, spec, status map[string]any) {
	w.t.Helper()
	resource, known := api.ResourceName(kind)
	if !known {
		w.t.Fatalf("kernel kind %q has no resource name", kind)
	}
	metadata := map[string]any{"name": name, "resourceVersion": "1"}
	if namespace != "" {
		metadata["namespace"] = namespace
	}
	object := map[string]any{
		"apiVersion": v1beta1.GroupVersion.String(),
		"kind":       kind,
		"metadata":   metadata,
	}
	if spec != nil {
		object["spec"] = spec
	}
	if status != nil {
		object["status"] = status
	}
	resourceClient := w.cluster.Resource(gvr(resource))
	var target dynamic.ResourceInterface = resourceClient
	if namespace != "" {
		target = resourceClient.Namespace(namespace)
	}
	if _, err := target.Create(context.Background(), &unstructured.Unstructured{Object: object}, metav1.CreateOptions{}); err != nil {
		w.t.Fatalf("create %s %s: %v", kind, name, err)
	}
}

// delete removes one kernel object.
func (w *world) delete(kind, namespace, name string) {
	w.t.Helper()
	resource, known := api.ResourceName(kind)
	if !known {
		w.t.Fatalf("kernel kind %q has no resource name", kind)
	}
	resourceClient := w.cluster.Resource(gvr(resource))
	var target dynamic.ResourceInterface = resourceClient
	if namespace != "" {
		target = resourceClient.Namespace(namespace)
	}
	if err := target.Delete(context.Background(), name, metav1.DeleteOptions{}); err != nil {
		w.t.Fatalf("delete %s %s: %v", kind, name, err)
	}
}

// setStatus replaces one stored endpoint's status, so a case can move the
// certificate state the page and the alert list read.
func (w *world) setStatus(name string, status map[string]any) {
	w.t.Helper()
	resource, known := api.ResourceName("Endpoint")
	if !known {
		w.t.Fatalf("kernel kind %q has no resource name", "Endpoint")
	}
	target := w.cluster.Resource(gvr(resource)).Namespace(worldNamespace)
	object, err := target.Get(context.Background(), name, metav1.GetOptions{})
	if err != nil {
		w.t.Fatalf("read Endpoint %s: %v", name, err)
	}
	object.Object["status"] = status
	if _, err := target.Update(context.Background(), object, metav1.UpdateOptions{}); err != nil {
		w.t.Fatalf("update Endpoint %s: %v", name, err)
	}
}

// endpointDocument renders one stored endpoint the way the cluster holds it, so
// a case compares the object and its conditions across a browser-local write.
func (w *world) endpointDocument(name string) string {
	w.t.Helper()
	resource, known := api.ResourceName("Endpoint")
	if !known {
		w.t.Fatalf("kernel kind %q has no resource name", "Endpoint")
	}
	object, err := w.cluster.Resource(gvr(resource)).Namespace(worldNamespace).
		Get(context.Background(), name, metav1.GetOptions{})
	if err != nil {
		w.t.Fatalf("read Endpoint %s: %v", name, err)
	}
	encoded, err := json.Marshal(object.Object)
	if err != nil {
		w.t.Fatalf("encode Endpoint %s: %v", name, err)
	}
	return string(encoded)
}

// endpoint stores one endpoint in the world namespace.
func (w *world) endpoint(name string, spec, status map[string]any) {
	w.t.Helper()
	w.create("Endpoint", worldNamespace, name, spec, status)
}

// application stores one application in the world namespace.
func (w *world) application(name string, paused bool) {
	w.t.Helper()
	spec := map[string]any{}
	if paused {
		spec["paused"] = true
	}
	w.create("Application", worldNamespace, name, spec, nil)
}

// provider stores one cluster-scoped provider registration.
func (w *world) provider(name string, spec, status map[string]any) {
	w.t.Helper()
	w.create("Provider", "", name, spec, status)
}

// readValue reads one declared item and fails the case when the read fails.
func readValue(t *testing.T, readings *Readings, id string) any {
	t.Helper()
	reading, failure := readItem(t, readings, id)
	if failure != nil {
		t.Fatalf("read item %q: %s (%s)", id, failure.Message, failure.Code)
	}
	return reading.Value
}

// readItem reads one declared item and returns the failure instead of failing.
func readItem(t *testing.T, readings *Readings, id string) (pages.Reading, *controlplane.Error) {
	t.Helper()
	return readings.Read(context.Background(), identity.Session{}, extension.PageItem{ID: id})
}

// endpointRows projects the endpoint item into its rows.
func endpointRows(t *testing.T, value any) []endpointView {
	t.Helper()
	object, ok := value.(map[string]any)
	if !ok {
		t.Fatalf("the endpoint item is not an object: %v", value)
	}
	rows, ok := object["endpoints"].([]endpointView)
	if !ok {
		t.Fatalf("the endpoint item carries no rows: %v", object)
	}
	return rows
}

// certificateRows projects the certificate item into its rows.
func certificateRows(t *testing.T, value any) []certificateRow {
	t.Helper()
	object, ok := value.(map[string]any)
	if !ok {
		t.Fatalf("the certificate item is not an object: %v", value)
	}
	rows, ok := object["endpoints"].([]certificateRow)
	if !ok {
		t.Fatalf("the certificate item carries no rows: %v", object)
	}
	return rows
}

// alertValues projects the alert item into its alerts.
func alertValues(t *testing.T, value any) []Alert {
	t.Helper()
	object, ok := value.(map[string]any)
	if !ok {
		t.Fatalf("the alert item is not an object: %v", value)
	}
	alerts, ok := object["alerts"].([]Alert)
	if !ok {
		t.Fatalf("the alert item carries no alert list: %v", object)
	}
	return alerts
}

// providerValues projects the provider item into its rows.
func providerValues(t *testing.T, value any) []providerView {
	t.Helper()
	object, ok := value.(map[string]any)
	if !ok {
		t.Fatalf("the provider item is not an object: %v", value)
	}
	views, ok := object["providers"].([]providerView)
	if !ok {
		t.Fatalf("the provider item carries no provider list: %v", object)
	}
	return views
}

// projectionValues projects the ledger item into its rows.
func projectionValues(t *testing.T, value any) []endpoint.Projection {
	t.Helper()
	object, ok := value.(map[string]any)
	if !ok {
		t.Fatalf("the ledger item is not an object: %v", value)
	}
	rows, ok := object["projection"].([]endpoint.Projection)
	if !ok {
		t.Fatalf("the ledger item carries no projection: %v", object)
	}
	return rows
}

// resolutionValues projects the resolution item into its results.
func resolutionValues(t *testing.T, value any) []resolutionResult {
	t.Helper()
	object, ok := value.(map[string]any)
	if !ok {
		t.Fatalf("the resolution item is not an object: %v", value)
	}
	results, ok := object["results"].([]resolutionResult)
	if !ok {
		t.Fatalf("the resolution item carries no results: %v", object)
	}
	return results
}

// jsonObject renders one value the way the page API serializes it, so a case
// asserts the field names the shell receives rather than Go field names.
func jsonObject(t *testing.T, value any) map[string]any {
	t.Helper()
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("encode the value: %v", err)
	}
	var object map[string]any
	if err := json.Unmarshal(encoded, &object); err != nil {
		t.Fatalf("decode the value: %v", err)
	}
	return object
}

// endpointByName returns one rendered endpoint.
func endpointByName(t *testing.T, rows []endpointView, name string) endpointView {
	t.Helper()
	for _, row := range rows {
		if row.Name == name {
			return row
		}
	}
	t.Fatalf("no endpoint row named %q: %v", name, rows)
	return endpointView{}
}

// certificateByName returns one rendered certificate row.
func certificateByName(t *testing.T, rows []certificateRow, name string) certificateRow {
	t.Helper()
	for _, row := range rows {
		if row.Name == name {
			return row
		}
	}
	t.Fatalf("no certificate row named %q: %v", name, rows)
	return certificateRow{}
}

// projectionByRef returns one ledger row by the referenced endpoint name.
func projectionByRef(t *testing.T, rows []endpoint.Projection, name string) endpoint.Projection {
	t.Helper()
	for _, row := range rows {
		if row.Ref.Name == name {
			return row
		}
	}
	t.Fatalf("no ledger row references %q: %v", name, rows)
	return endpoint.Projection{}
}

// providerByName returns one rendered provider.
func providerByName(t *testing.T, rows []providerView, name string) providerView {
	t.Helper()
	for _, row := range rows {
		if row.Name == name {
			return row
		}
	}
	t.Fatalf("no provider row named %q: %v", name, rows)
	return providerView{}
}

// hasConflict reports whether a conflict list carries one kind.
func hasConflict(conflicts []endpoint.Conflict, kind string) bool {
	for _, conflict := range conflicts {
		if conflict.Kind == kind {
			return true
		}
	}
	return false
}

// conflictOf returns the first conflict of one kind.
func conflictOf(t *testing.T, conflicts []endpoint.Conflict, kind string) endpoint.Conflict {
	t.Helper()
	for _, conflict := range conflicts {
		if conflict.Kind == kind {
			return conflict
		}
	}
	t.Fatalf("no %s conflict in %v", kind, conflicts)
	return endpoint.Conflict{}
}

// certificateState builds the endpoint status certificate object.
func certificateState(issuer string, ready bool, notAfter *time.Time, expiringSoon bool, reason string) map[string]any {
	fields := map[string]any{"issuer": issuer, "ready": ready, "expiringSoon": expiringSoon}
	if notAfter != nil {
		fields["notAfter"] = notAfter.UTC().Format(time.RFC3339)
	}
	if reason != "" {
		fields["reason"] = reason
	}
	return fields
}

// endpointStatus builds an endpoint status with its shared axes and certificate.
func endpointStatus(phase, health string, certificate map[string]any) map[string]any {
	status := map[string]any{
		"phase":  phase,
		"health": map[string]any{"state": health},
	}
	if certificate != nil {
		status["certificate"] = certificate
	}
	return status
}

// hostShape is one http.host spec.
func hostShape(app, host string) map[string]any {
	return map[string]any{"kind": "http.host", "targetApp": app, "host": host}
}

// pathShape is one http.path spec.
func pathShape(app, host, path string) map[string]any {
	return map[string]any{"kind": "http.path", "targetApp": app, "host": host, "path": path}
}

// portShape is one L4 spec.
func portShape(kind, app string, port int) map[string]any {
	return map[string]any{"kind": kind, "targetApp": app, "port": int64(port)}
}

// mdnsShape is one mdns spec.
func mdnsShape(app, service string, port int) map[string]any {
	return map[string]any{"kind": "mdns", "targetApp": app, "serviceName": service, "port": int64(port)}
}

// fixedResolver answers every host with one address.
type fixedResolver struct {
	address string
}

// LookupHost resolves any host to the fixed address.
func (r fixedResolver) LookupHost(context.Context, string) ([]string, error) {
	return []string{r.address}, nil
}

// recordingResolver records the hosts it was asked and answers per host.
type recordingResolver struct {
	answers map[string][]string
	fail    map[string]error
	asked   []string
}

// LookupHost records one probe and answers it.
func (r *recordingResolver) LookupHost(_ context.Context, host string) ([]string, error) {
	r.asked = append(r.asked, host)
	if err, found := r.fail[host]; found {
		return nil, err
	}
	return r.answers[host], nil
}

// failReader answers every list with the given error.
func failReader(t *testing.T, err error) *Readings {
	t.Helper()
	cluster := testCluster(t)
	cluster.(*dynamicfake.FakeDynamicClient).PrependReactor("list", "*", func(clienttesting.Action) (bool, runtime.Object, error) {
		return true, nil, err
	})
	return &Readings{Dynamic: cluster, Now: func() time.Time { return worldClock }}
}
