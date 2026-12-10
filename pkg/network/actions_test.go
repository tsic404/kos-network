package network

import (
	"testing"

	"github.com/tsic404/kosd/api/v1beta1"
)

// TestEndpointManifest__carries_every_field_the_form_holds checks the object body
// one page action submits: the common identity, the requested form and each
// optional field the user filled in (NET-C-2, KOSD-C-12, KOSD-C-43).
func TestEndpointManifest__carries_every_field_the_form_holds(t *testing.T) {
	manifest := EndpointManifest("team", "site", EndpointSpec{
		Kind: "http.path", TargetApp: "web", Host: "site.test", Path: "/v1",
		Port: 8080, ServiceName: "printer",
		IssuerRef: "issuer", AuthProviderRef: "sso",
	})

	if got := manifest["apiVersion"]; got != v1beta1.GroupVersion.String() {
		t.Fatalf("apiVersion = %v, want %s", got, v1beta1.GroupVersion.String())
	}
	if got := manifest["kind"]; got != EndpointKind {
		t.Fatalf("kind = %v, want %s", got, EndpointKind)
	}
	metadata, _ := manifest["metadata"].(map[string]any)
	if metadata["name"] != "site" || metadata["namespace"] != "team" {
		t.Fatalf("metadata = %v, want name site in namespace team", metadata)
	}

	spec, _ := manifest["spec"].(map[string]any)
	for field, want := range map[string]any{
		"kind": "http.path", "targetApp": "web", "host": "site.test",
		"path": "/v1", "port": int32(8080), "serviceName": "printer",
	} {
		if got := spec[field]; got != want {
			t.Fatalf("spec.%s = %v, want %v", field, got, want)
		}
	}
	tls, _ := spec["tls"].(map[string]any)
	if tls["issuerRef"] != "issuer" {
		t.Fatalf("spec.tls = %v, want the issuer reference", tls)
	}
	auth, _ := spec["auth"].(map[string]any)
	if auth["providerRef"] != "sso" {
		t.Fatalf("spec.auth = %v, want the forward-auth provider", auth)
	}
}

// TestEndpointManifest__lets_the_control_plane_judge_absent_optional_fields
// checks that clearing one field leaves the submitted object intact: the request
// identity, the form and target application and every other field stay, and the
// cleared field is absent instead of defaulted, so the control plane names it
// when its shape requires it (NET-C-2, KOSD-C-43).
func TestEndpointManifest__lets_the_control_plane_judge_absent_optional_fields(t *testing.T) {
	full := EndpointSpec{
		Kind: "http.host", TargetApp: "web", Host: "site.test", Path: "/v1",
		Port: 8080, ServiceName: "printer", IssuerRef: "issuer", AuthProviderRef: "sso",
	}
	for _, omitted := range []string{"host", "path", "port", "serviceName", "issuer", "auth"} {
		spec := full
		switch omitted {
		case "host":
			spec.Host = ""
		case "path":
			spec.Path = ""
		case "port":
			spec.Port = 0
		case "serviceName":
			spec.ServiceName = ""
		case "issuer":
			spec.IssuerRef = ""
		case "auth":
			spec.AuthProviderRef = ""
		}
		manifest := EndpointManifest("team", "site", spec)

		metadata, ok := manifest["metadata"].(map[string]any)
		if !ok || metadata["name"] != "site" || metadata["namespace"] != "team" {
			t.Fatalf("%s absent: metadata = %v, want name site in namespace team", omitted, manifest["metadata"])
		}
		body, ok := manifest["spec"].(map[string]any)
		if !ok {
			t.Fatalf("%s absent: spec = %T %v, want the submitted object", omitted, manifest["spec"], manifest["spec"])
		}
		if body["kind"] != "http.host" || body["targetApp"] != "web" {
			t.Fatalf("%s absent: spec = %v, want the form and target application preserved", omitted, body)
		}

		want := map[string]any{
			"host": "site.test", "path": "/v1", "port": int32(8080), "serviceName": "printer",
		}
		for field, value := range want {
			if field == omitted {
				if present, found := body[field]; found {
					t.Fatalf("%s absent: spec.%s = %v although the form left it empty", omitted, field, present)
				}
				continue
			}
			if got := body[field]; got != value {
				t.Fatalf("%s absent: spec.%s = %v, want %v", omitted, field, got, value)
			}
		}
		if omitted == "issuer" {
			if _, found := body["tls"]; found {
				t.Fatalf("an empty issuer still submits spec.tls: %v", body)
			}
		} else if tls, _ := body["tls"].(map[string]any); tls["issuerRef"] != "issuer" {
			t.Fatalf("%s absent: spec.tls = %v, want the issuer reference", omitted, body["tls"])
		}
		if omitted == "auth" {
			if _, found := body["auth"]; found {
				t.Fatalf("an empty provider still submits spec.auth: %v", body)
			}
		} else if auth, _ := body["auth"].(map[string]any); auth["providerRef"] != "sso" {
			t.Fatalf("%s absent: spec.auth = %v, want the forward-auth provider", omitted, body["auth"])
		}
	}
}
