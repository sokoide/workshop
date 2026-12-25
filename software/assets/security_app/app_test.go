package securityapp

import (
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func request(a *app, method, path, origin, session, csrf, contentType, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "https://docs.example.test"+path, strings.NewReader(body))
	if origin != "" {
		r.Header.Set("Origin", origin)
	}
	if session != "" {
		r.AddCookie(&http.Cookie{Name: "lab_session", Value: session})
	}
	if csrf != "" {
		r.Header.Set("X-CSRF-Token", csrf)
	}
	if contentType != "" {
		r.Header.Set("Content-Type", contentType)
	}
	w := httptest.NewRecorder()
	a.ServeHTTP(w, r)
	return w
}

const blue = "/tenants/blue/documents/d1"
const green = "/tenants/green/documents/d1"

// These are requirements, not aliases of implementation configuration.
const expectedAppOrigin = "https://docs.example.test"
const expectedPortalOrigin = "https://portal.example.test"

func update(a *app, path, origin, session, csrf, body string) *httptest.ResponseRecorder {
	return request(a, "PATCH", path, origin, session, csrf, "application/json", body)
}
func assertUnchanged(t *testing.T, a *app) {
	t.Helper()
	want := map[key]string{{"blue", "d1"}: "Budget", {"green", "d1"}: "Plan"}
	if !maps.Equal(a.docs, want) {
		t.Fatal("document changed on rejection")
	}
}
func TestUpdateAndEscaping(t *testing.T) {
	a := newApp()
	// A literal title, not executable input.
	title := "R&D <review>"
	b, err := json.Marshal(map[string]string{"title": title})
	if err != nil {
		t.Fatal(err)
	}
	w := update(a, blue, expectedPortalOrigin, "lab-alice", "csrf-alice", string(b))
	if w.Code != 204 {
		t.Fatalf("PATCH status=%d", w.Code)
	}
	if a.docs[key{"blue", "d1"}] != title || a.docs[key{"green", "d1"}] != "Plan" {
		t.Fatal("bad state")
	}
	w = request(a, "GET", blue, "", "lab-alice", "", "", "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), "R&amp;D &lt;review&gt;") {
		t.Fatalf("HTML response: %d %s", w.Code, w.Body.String())
	}
	if w.Header().Get("Content-Security-Policy") != "default-src 'none'; frame-ancestors 'none'" || w.Header().Get("X-Content-Type-Options") != "nosniff" || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("missing headers")
	}
	if len(a.events) != 1 || a.events[0] != (event{"updated", "alice"}) {
		t.Fatalf("audit=%v", a.events)
	}
}
func TestAuthenticationAndAuthorization(t *testing.T) {
	for _, tc := range []struct {
		name, path, session, csrf string
		status                    int
	}{
		{"anonymous", blue, "", "", 401},
		{"viewer", blue, "lab-bob", "csrf-bob", 403},
		{"other-tenant", green, "lab-alice", "csrf-alice", 403},
		{"other-tenant-missing", "/tenants/green/documents/missing", "lab-alice", "csrf-alice", 403},
		{"unknown-document", "/tenants/blue/documents/missing", "lab-alice", "csrf-alice", 404},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newApp()
			w := update(a, tc.path, expectedPortalOrigin, tc.session, tc.csrf, `{"title":"Reviewed"}`)
			if w.Code != tc.status {
				t.Fatalf("status=%d want=%d", w.Code, tc.status)
			}
			assertUnchanged(t, a)
		})
	}
	a := newApp()
	w := request(a, "GET", green, "", "lab-alice", "", "", "")
	if w.Code != 403 || strings.Contains(w.Body.String(), "Plan") {
		t.Fatal("cross-tenant read")
	}
	w = request(a, "GET", blue, "", "lab-bob", "", "", "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Budget") {
		t.Fatal("authorized viewer cannot read")
	}
	assertUnchanged(t, a)
}
func TestRequestBoundary(t *testing.T) {
	for _, tc := range []struct {
		name, body, contentType string
		status                  int
	}{
		{"duplicate", `{"title":"A","title":"B"}`, "application/json", 400},
		{"type", `{"title":42}`, "application/json", 400},
		{"null", `{"title":null}`, "application/json", 400},
		{"extra", `{"title":"A","color":"blue"}`, "application/json", 400},
		{"trailing", `{"title":"A"} {}`, "application/json", 400},
		{"empty", `{"title":""}`, "application/json", 400},
		{"length", `{"title":"` + strings.Repeat("猫", 41) + `"}`, "application/json", 400},
		{"body-limit", strings.Repeat(" ", 1025), "application/json", 413},
		{"media-type", `{"title":"A"}`, "text/plain", 415},
		{"utf8", "{\"title\":\"" + string([]byte{0xff}) + "\"}", "application/json", 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newApp()
			w := request(a, "PATCH", blue, expectedPortalOrigin, "lab-alice", "csrf-alice", tc.contentType, tc.body)
			if w.Code != tc.status {
				t.Fatalf("status=%d want=%d", w.Code, tc.status)
			}
			assertUnchanged(t, a)
		})
	}
}
func TestTitleBoundary(t *testing.T) {
	a := newApp()
	w := update(a, blue, expectedPortalOrigin, "lab-alice", "csrf-alice", `{"title":"`+strings.Repeat("猫", 40)+`"}`)
	if w.Code != 204 {
		t.Fatalf("40 code points: %d", w.Code)
	}
}
func TestBodyBoundary(t *testing.T) {
	valid := `{"title":"Reviewed"}`
	for _, tc := range []struct{ size, status int }{{1024, 204}, {1025, 413}} {
		a := newApp()
		w := update(a, blue, expectedPortalOrigin, "lab-alice", "csrf-alice",
			valid+strings.Repeat(" ", tc.size-len(valid)))
		if w.Code != tc.status {
			t.Fatalf("body size %d: got %d want %d", tc.size, w.Code, tc.status)
		}
		if tc.status == 204 {
			if a.docs[key{"blue", "d1"}] != "Reviewed" || a.docs[key{"green", "d1"}] != "Plan" {
				t.Fatal("wrong document state on valid body")
			}
		} else {
			assertUnchanged(t, a)
		}
	}
}

func TestOriginAndCSRF(t *testing.T) {
	for _, tc := range []struct{ name, origin, csrf string }{
		{"unknown-origin", "https://other.example.test", "csrf-alice"},
		{"missing-origin", "", "csrf-alice"},
		{"missing-csrf", expectedPortalOrigin, ""},
		{"wrong-csrf", expectedPortalOrigin, "csrf-bob"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newApp()
			w := update(a, blue, tc.origin, "lab-alice", tc.csrf, `{"title":"Reviewed"}`)
			if w.Code != 403 {
				t.Fatalf("status=%d", w.Code)
			}
			assertUnchanged(t, a)
			if tc.origin != expectedPortalOrigin && w.Header().Get("Access-Control-Allow-Origin") != "" {
				t.Fatal("unexpected CORS grant")
			}
		})
	}
	for _, origin := range []string{expectedAppOrigin, expectedPortalOrigin} {
		t.Run(origin, func(t *testing.T) {
			a := newApp()
			w := update(a, blue, origin, "lab-alice", "csrf-alice", `{"title":"Reviewed"}`)
			if w.Code != 204 || w.Header().Get("Access-Control-Allow-Origin") != origin ||
				w.Header().Get("Access-Control-Allow-Credentials") != "true" || w.Header().Get("Vary") != "Origin" {
				t.Fatal("configured CORS response not present")
			}
			if a.docs[key{"blue", "d1"}] != "Reviewed" || a.docs[key{"green", "d1"}] != "Plan" {
				t.Fatal("wrong document state after allowed update")
			}
		})
	}
}
func TestPreflight(t *testing.T) {
	a := newApp()
	for _, tc := range []struct {
		origin, method, headers string
		status                  int
	}{{expectedPortalOrigin, "PATCH", "Content-Type, X-CSRF-Token", 204}, {expectedAppOrigin, "PATCH", "Content-Type, X-CSRF-Token", 204}, {"https://other.example.test", "PATCH", "Content-Type", 403}, {expectedPortalOrigin, "DELETE", "", 403}, {expectedPortalOrigin, "PATCH", "X-Other", 403}} {
		r := httptest.NewRequest("OPTIONS", "https://docs.example.test"+blue, nil)
		r.Header.Set("Origin", tc.origin)
		r.Header.Set("Access-Control-Request-Method", tc.method)
		r.Header.Set("Access-Control-Request-Headers", tc.headers)
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Fatalf("preflight status=%d want=%d", w.Code, tc.status)
		}
		assertUnchanged(t, a)
		if tc.status == 204 && (w.Header().Get("Access-Control-Allow-Methods") != "GET, PATCH" || w.Header().Get("Access-Control-Allow-Headers") != "Content-Type, X-CSRF-Token") {
			t.Fatal("missing preflight response")
		}
	}
}
func TestPreflightThenViewerPatch(t *testing.T) {
	a := newApp()
	r := httptest.NewRequest("OPTIONS", expectedAppOrigin+blue, nil)
	r.Header.Set("Origin", expectedPortalOrigin)
	r.Header.Set("Access-Control-Request-Method", "PATCH")
	r.Header.Set("Access-Control-Request-Headers", "Content-Type, X-CSRF-Token")
	w := httptest.NewRecorder()
	a.ServeHTTP(w, r)
	if w.Code != 204 || w.Header().Get("Access-Control-Allow-Origin") != expectedPortalOrigin || w.Header().Get("Access-Control-Allow-Credentials") != "true" || len(a.events) != 0 {
		t.Fatal("expected allowed preflight without a mutation event")
	}
	assertUnchanged(t, a)
	t.Logf("OPTIONS %d, events=%d", w.Code, len(a.events))
	w = update(a, blue, expectedPortalOrigin, "lab-bob", "csrf-bob", `{"title":"Reviewed"}`)
	if w.Code != 403 || w.Header().Get("Access-Control-Allow-Origin") != expectedPortalOrigin || len(a.events) != 1 || a.events[0] != (event{"denied", "bob"}) {
		t.Fatalf("PATCH status=%d events=%v", w.Code, a.events)
	}
	assertUnchanged(t, a)
	t.Logf("PATCH %d, events=%v, both documents unchanged", w.Code, a.events)
}

func TestAuditMinimization(t *testing.T) {
	a := newApp()
	w := update(a, blue, expectedPortalOrigin, "lab-bob", "csrf-bob", `{"title":"Sensitive example"}`)
	if w.Code != 403 {
		t.Fatal(w.Code)
	}
	if len(a.events) != 1 || a.events[0] != (event{"denied", "bob"}) {
		t.Fatalf("audit=%v", a.events)
	}
	assertUnchanged(t, a)
}
