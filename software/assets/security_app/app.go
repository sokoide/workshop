// Package securityapp teaches HTTP contracts using in-process requests.
// It has no listener, login service, or persistent storage.
package securityapp

import (
	"bytes"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"html/template"
	"io"
	"mime"
	"net/http"
	"strings"
	"sync"
	"unicode/utf8"
)

const (
	appOrigin     = "https://docs.example.test"
	portalOrigin  = "https://portal.example.test"
	maxBodyBytes  = 1024
	maxTitleRunes = 40
)

type key struct{ tenant, doc string }
type session struct {
	subject, tenant, csrf string
	editor                bool
}
type event struct{ result, subject string }

type app struct {
	mu       sync.Mutex
	docs     map[key]string
	sessions map[string]session
	events   []event
}

func newApp() *app {
	return &app{
		docs: map[key]string{{"blue", "d1"}: "Budget", {"green", "d1"}: "Plan"},
		// Deliberately fixed synthetic fixtures, never real session generation.
		sessions: map[string]session{"lab-alice": {"alice", "blue", "csrf-alice", true}, "lab-bob": {"bob", "blue", "csrf-bob", false}},
	}
}

func trustedOrigin(origin string) bool {
	return origin == portalOrigin || origin == appOrigin
}

func (a *app) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Vary", "Origin")
	origin := r.Header.Get("Origin")
	if trustedOrigin(origin) {
		w.Header().Set("Access-Control-Allow-Origin", origin)
		w.Header().Set("Access-Control-Allow-Credentials", "true")
	}
	parts := strings.Split(r.URL.Path, "/")
	if len(parts) != 5 || parts[1] != "tenants" || parts[3] != "documents" {
		http.NotFound(w, r)
		return
	}
	if r.Method == "OPTIONS" {
		preflight(w, r, origin)
		return
	}
	if r.Method != "GET" && r.Method != "PATCH" {
		w.Header().Set("Allow", "GET, PATCH, OPTIONS")
		http.Error(w, "method not allowed", 405)
		return
	}
	k := key{parts[2], parts[4]}
	// A single lock keeps authorization and mutation consistent for this small,
	// in-memory model. A real service should not hold this lock over slow I/O.
	a.mu.Lock()
	defer a.mu.Unlock()
	subject := "anonymous"
	result := "denied"
	if r.Method == "PATCH" {
		defer func() { a.events = append(a.events, event{result, subject}) }()
	}
	cookie, err := r.Cookie("lab_session")
	if err != nil {
		http.Error(w, "sign-in required", 401)
		return
	}
	s, ok := a.sessions[cookie.Value]
	if !ok {
		http.Error(w, "sign-in required", 401)
		return
	}
	subject = s.subject
	if k.tenant != s.tenant || (r.Method == "PATCH" && !s.editor) {
		http.Error(w, "not permitted", 403)
		return
	}
	title, ok := a.docs[k]
	if !ok {
		http.NotFound(w, r)
		return
	}
	if r.Method == "GET" {
		render(w, title)
		return
	}
	// Browser-only contract: missing Origin and CSRF evidence are rejected too.
	if !trustedOrigin(origin) || subtle.ConstantTimeCompare([]byte(r.Header.Get("X-CSRF-Token")), []byte(s.csrf)) != 1 {
		http.Error(w, "not permitted", 403)
		return
	}
	title, status := parseTitle(w, r)
	if status != 0 {
		http.Error(w, "invalid request", status)
		return
	}
	a.docs[k] = title
	result = "updated"
	w.WriteHeader(http.StatusNoContent)
}

func preflight(w http.ResponseWriter, r *http.Request, origin string) {
	// Preflight asks which requests the browser may send; it grants no resource access.
	w.Header().Add("Vary", "Access-Control-Request-Method, Access-Control-Request-Headers")
	method := r.Header.Get("Access-Control-Request-Method")
	if !trustedOrigin(origin) || (method != "GET" && method != "PATCH") {
		http.Error(w, "not permitted", 403)
		return
	}
	for _, h := range strings.Split(r.Header.Get("Access-Control-Request-Headers"), ",") {
		switch strings.ToLower(strings.TrimSpace(h)) {
		case "", "content-type", "x-csrf-token":
		default:
			http.Error(w, "not permitted", 403)
			return
		}
	}
	w.Header().Set("Access-Control-Allow-Methods", "GET, PATCH")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-CSRF-Token")
	w.WriteHeader(http.StatusNoContent)
}

func parseTitle(w http.ResponseWriter, r *http.Request) (string, int) {
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" {
		return "", 415
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err != nil {
		var max *http.MaxBytesError
		if errors.As(err, &max) {
			return "", 413
		}
		return "", 400
	}
	if !utf8.Valid(raw) {
		return "", 400
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	// Require exactly one property, title, with a string value. A struct decoder
	// alone would accept repeated keys, including a later value replacing one.
	start, err := d.Token()
	if err != nil || start != json.Delim('{') {
		return "", 400
	}
	name, err := d.Token()
	if err != nil || name != "title" {
		return "", 400
	}
	value, err := d.Token()
	if err != nil {
		return "", 400
	}
	title, ok := value.(string)
	if !ok {
		return "", 400
	}
	end, err := d.Token()
	if err != nil || end != json.Delim('}') {
		return "", 400
	}
	if _, err = d.Token(); err != io.EOF {
		return "", 400
	}
	if n := utf8.RuneCountInString(title); n < 1 || n > maxTitleRunes {
		return "", 400
	}
	return title, 0
}

var page = template.Must(template.New("document").Parse("<!doctype html><p>{{.}}</p>"))

func render(w http.ResponseWriter, title string) {
	var out bytes.Buffer
	if err := page.Execute(&out, title); err != nil {
		http.Error(w, "render error", 500)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	// A disconnected client cannot be sent a second error response.
	// The recorder used by the lab does not model transport failures.
	_, _ = out.WriteTo(w)
}
