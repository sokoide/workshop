package identitytrust

import "testing"

// This is a deliberately local policy model. Facts are supplied by a
// trusted verifier, not parsed from tokens, HTTP headers, or client JSON.
type verifiedFacts struct {
	issuer, audience, purpose, tenant, subject, scope string
	expires, assuredUntil                             int
}

type workspace struct {
	title          string
	editor         string
	revision       int
	cachedRevision int
	cachedEditor   string
}

func (w *workspace) rename(f verifiedFacts, next string, now int) string {
	if f.issuer != "org-idp" || f.audience != "docs-api" || f.purpose != "access" || now >= f.expires {
		return "credential-rejected"
	}
	if f.tenant != "blue" || f.scope != "docs.edit" {
		return "not-permitted"
	}
	// A fresh assurance deadline is a policy assumption; the model does not authenticate.
	if now >= f.assuredUntil {
		return "step-up-required"
	}
	// In this sequential model, an authoritative revision is always available.
	// A stale cached grant must not authorize a mutation.
	if w.cachedRevision != w.revision {
		w.cachedEditor, w.cachedRevision = w.editor, w.revision
	}
	if w.cachedEditor == "" || f.subject != w.cachedEditor {
		return "not-permitted"
	}
	w.title = next
	return "updated"
}

func TestIdentityPolicy(t *testing.T) {
	base := verifiedFacts{"org-idp", "docs-api", "access", "blue", "alice", "docs.edit", 100, 60}
	cases := []struct {
		name string
		edit func(*verifiedFacts)
		now  int
		want string
	}{
		{"allowed", func(*verifiedFacts) {}, 30, "updated"},
		{"wrong_issuer", func(f *verifiedFacts) { f.issuer = "other-idp" }, 30, "credential-rejected"},
		{"wrong_audience", func(f *verifiedFacts) { f.audience = "calendar-api" }, 30, "credential-rejected"},
		{"id_token_not_access", func(f *verifiedFacts) { f.purpose = "id" }, 30, "credential-rejected"},
		{"expired", func(*verifiedFacts) {}, 100, "credential-rejected"},
		{"different_tenant", func(f *verifiedFacts) { f.tenant = "green" }, 30, "not-permitted"},
		{"read_scope", func(f *verifiedFacts) { f.scope = "docs.read" }, 30, "not-permitted"},
		{"not_shared", func(f *verifiedFacts) { f.subject = "bob" }, 30, "not-permitted"},
		{"assurance_expired", func(*verifiedFacts) {}, 60, "step-up-required"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := workspace{title: "Draft", editor: "alice", revision: 1}
			f := base
			tc.edit(&f)
			got := w.rename(f, "Budget", tc.now)
			if got != tc.want {
				t.Fatalf("got %q; want %q", got, tc.want)
			}
			wantTitle := "Draft"
			if tc.want == "updated" {
				wantTitle = "Budget"
			}
			if w.title != wantTitle {
				t.Fatalf("title %q; want %q", w.title, wantTitle)
			}
		})
	}
}

func TestStaleSharingGrant(t *testing.T) {
	w := workspace{title: "Draft", editor: "alice", revision: 1}
	f := verifiedFacts{"org-idp", "docs-api", "access", "blue", "alice", "docs.edit", 100, 60}
	if got := w.rename(f, "Budget", 30); got != "updated" {
		t.Fatal(got)
	}
	// The permission changes, not the token or the cached grant.
	w.editor = ""
	w.revision++
	if got := w.rename(f, "Other", 31); got != "not-permitted" {
		t.Fatalf("got %q; want not-permitted", got)
	}
	if w.title != "Budget" {
		t.Fatal("rejected request mutated the document")
	}
}
