package network

import (
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"
)

// TestResolution__probes_each_distinct_host_once_in_sorted_order checks the
// read-time probe (NET-C-1): hosts come from the endpoints' hosts, duplicates
// and empty hosts are dropped, the probe answers in sorted order, and every
// result carries the answer.
func TestResolution__probes_each_distinct_host_once_in_sorted_order(t *testing.T) {
	w := newWorld(t)
	w.endpoint("b", hostShape("web", "b.test"), nil)
	w.endpoint("a", hostShape("web", "a.test"), nil)
	w.endpoint("b-copy", pathShape("web", "b.test", "/v1"), nil)
	w.endpoint("port", portShape("l4.tcp", "web", 8080), nil)

	resolver := &recordingResolver{answers: map[string][]string{
		"a.test": {"192.0.2.1"}, "b.test": {"192.0.2.2"},
	}}
	readings := w.reader()
	readings.Resolver = resolver

	reading, failure := readItem(t, readings, ItemResolution)
	if failure != nil {
		t.Fatalf("read the resolution item: %s", failure.Message)
	}
	if !reading.ObservedAt.Equal(worldClock) {
		t.Fatalf("observedAt = %s, want the read clock %s", reading.ObservedAt, worldClock)
	}
	value := reading.Value.(map[string]any)
	if value["probe"] != "dns" || value["timeout"] != probeTimeout.String() {
		t.Fatalf("probe description = %v, want the DNS probe and its bound", value)
	}
	if len(resolver.asked) != 2 || resolver.asked[0] != "a.test" || resolver.asked[1] != "b.test" {
		t.Fatalf("probed %v, want each distinct host once in sorted order", resolver.asked)
	}
	results := resolutionValues(t, value)
	if len(results) != 2 {
		t.Fatalf("results = %v, want one per host", results)
	}
	for index, want := range []struct{ host, address string }{
		{"a.test", "192.0.2.1"}, {"b.test", "192.0.2.2"},
	} {
		result := results[index]
		if result.Host != want.host || len(result.Addresses) != 1 ||
			result.Addresses[0] != want.address || result.Error != "" {
			t.Fatalf("result %d = %+v, want %s answered with %s", index, result, want.host, want.address)
		}
	}
}

// TestResolution__keeps_a_failed_lookup_and_its_error_beside_the_other_results
// checks that one failing name does not hide the other results and carries its
// failure instead of an answer (NET-C-1).
func TestResolution__keeps_a_failed_lookup_and_its_error_beside_the_other_results(t *testing.T) {
	w := newWorld(t)
	w.endpoint("bad", hostShape("web", "bad.test"), nil)
	w.endpoint("ok", hostShape("web", "ok.test"), nil)

	resolver := &recordingResolver{
		answers: map[string][]string{"ok.test": {"192.0.2.10"}},
		fail:    map[string]error{"bad.test": errors.New("no such host")},
	}
	readings := w.reader()
	readings.Resolver = resolver

	results := resolutionValues(t, readValue(t, readings, ItemResolution))
	if len(results) != 2 {
		t.Fatalf("results = %v, want both hosts", results)
	}
	if results[0].Error != "no such host" || results[0].Addresses != nil {
		t.Fatalf("failed result = %+v, want the error and no address", results[0])
	}
	if results[1].Error != "" || len(results[1].Addresses) != 1 {
		t.Fatalf("answered result = %+v, want the answer", results[1])
	}
}

// TestResolution__an_empty_answer_is_a_result_not_a_failure checks that a
// resolver which completes without an address reports the exact host, its read
// time and no answer, and that the probe changes neither the endpoint nor its
// certificate state and alert (NET-C-1, NET-TC-171).
func TestResolution__an_empty_answer_is_a_result_not_a_failure(t *testing.T) {
	w := newWorld(t)
	w.application("web", false)
	expiry := worldClock.Add(10 * 24 * time.Hour)
	w.endpoint("site", hostShape("web", "site.test"),
		endpointStatus("Ready", "Healthy", certificateState("internal", true, &expiry, false, "")))
	readings := w.reader()
	readings.Resolver = &recordingResolver{answers: map[string][]string{}}

	endpointsBefore := endpointRows(t, readValue(t, readings, ItemEndpoints))
	certificatesBefore := certificateRows(t, readValue(t, readings, ItemCertificates))
	alertsBefore := alertValues(t, readValue(t, readings, ItemCertificateAlerts))
	objectBefore := w.endpointDocument("site")

	reading, failure := readItem(t, readings, ItemResolution)
	if failure != nil {
		t.Fatalf("read the resolution item: %s", failure.Message)
	}
	if !reading.ObservedAt.Equal(worldClock) {
		t.Fatalf("observedAt = %s, want the read clock %s", reading.ObservedAt, worldClock)
	}
	results := resolutionValues(t, reading.Value.(map[string]any))
	if len(results) != 1 {
		t.Fatalf("results = %v, want the one host", results)
	}
	if results[0].Host != "site.test" {
		t.Fatalf("unanswered result = %+v, want the exact host", results[0])
	}
	if results[0].Error != "" {
		t.Fatalf("an unanswered probe reads as a failure: %+v", results[0])
	}
	if len(results[0].Addresses) != 0 {
		t.Fatalf("an unanswered probe carries an address: %+v", results[0])
	}

	if after := endpointRows(t, readValue(t, readings, ItemEndpoints)); !reflect.DeepEqual(endpointsBefore, after) {
		t.Fatalf("the probe changed the endpoint projection: before %v, after %v", endpointsBefore, after)
	}
	if after := certificateRows(t, readValue(t, readings, ItemCertificates)); !reflect.DeepEqual(certificatesBefore, after) {
		t.Fatalf("the probe changed the certificate item: before %v, after %v", certificatesBefore, after)
	}
	if after := alertValues(t, readValue(t, readings, ItemCertificateAlerts)); !reflect.DeepEqual(alertsBefore, after) {
		t.Fatalf("the probe changed the alert item: before %v, after %v", alertsBefore, after)
	}
	if got := w.endpointDocument("site"); got != objectBefore {
		t.Fatalf("the probe changed the stored endpoint:\nbefore %s\nafter  %s", objectBefore, got)
	}
}

// TestResolution__probes_at_most_the_limit checks the bound on one read: more
// hosts than probeLimit still produce one answer per host probed, capped at the
// limit (NET-C-1).
func TestResolution__probes_at_most_the_limit(t *testing.T) {
	w := newWorld(t)
	for index := range probeLimit + 5 {
		host := fmt.Sprintf("host-%02d.test", index)
		w.endpoint(fmt.Sprintf("site-%02d", index), hostShape("web", host), nil)
	}
	resolver := &recordingResolver{answers: map[string][]string{}}
	readings := w.reader()
	readings.Resolver = resolver

	results := resolutionValues(t, readValue(t, readings, ItemResolution))
	if len(resolver.asked) != probeLimit {
		t.Fatalf("probed %d hosts, want the limit %d", len(resolver.asked), probeLimit)
	}
	if len(results) != probeLimit {
		t.Fatalf("results = %d, want the limit %d", len(results), probeLimit)
	}
	if results[0].Host != "host-00.test" {
		t.Fatalf("first probed host = %q, want the sorted first host", results[0].Host)
	}
}

// TestResolution__a_missing_endpoint_read_fails_the_item checks that a cluster
// read failure reaches the probe item instead of returning an empty success.
func TestResolution__a_missing_endpoint_read_fails_the_item(t *testing.T) {
	readings := failReader(t, errors.New("cluster unavailable"))
	_, failure := readItem(t, readings, ItemResolution)
	if failure == nil || failure.Code != "cluster_unavailable" {
		t.Fatalf("failure = %+v, want a cluster-unavailable read error", failure)
	}
}
