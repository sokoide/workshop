# Software Security 1: A document service that keeps its promises

> **⏱️ Estimated Time**: 40 minutes (10 reading/setup + 30 experiments)
> **🎯 Level**: Intermediate
> **💻 Environment**: macOS / Linux; Go 1.22.0+
>
> **💡 Glossary**: [Security](../infra/glossary_en.md#security), [Web origin](../infra/glossary_en.md#web-origin)

## Goal

Alice edits a budget document. Bob may read but cannot edit. A different tenant has a document with the **same ID**. A request can contain valid data and still be unauthorized. Learn to state a business invariant, enforce it at the HTTP boundary, and test both the response and every document's state.

```mermaid
flowchart LR
    U["Browser (modeled request)"] --> H["HTTP boundary: origin, session, request"]
    H --> A["Tenant and operation authorization"]
    A --> D["In-memory documents"]
    D --> R["HTML output / response headers"]
    A --> L["Minimal update audit"]
```

The diagram describes responsibilities, not execution order. In this implementation, the handler checks session and resource permission before parsing the update body. A request to change a document must also meet the browser-origin and CSRF policy.

## Prerequisites

- Go 1.22.0 or newer and a terminal at the repository root. Make is optional.
- Read basic Go maps and tests. No browser, container, service account, network or cloud cost.
- This is a completed **local** reference implementation. The caller drives a real Go HTTP handler through `httptest` without opening a listening socket. Fixed session and CSRF values are fictional test fixtures, not secrets suitable for deployment. TLS, real login, cookie issuance, browser enforcement, persistence and distributed consistency are not tested.

## Steps

### STEP 1: Write a threat model before changing code

Identify the assets (document contents and edit authority), actors (reader, editor and anonymous caller), and trust boundaries (client to handler, handler to state, state to representation). Decide these initial contracts independently of the code.

| Request                                                         | Contract                                |
| --------------------------------------------------------------- | --------------------------------------- |
| Anonymous update                                                | 401, neither document changes           |
| Known reader updates or cross-tenant access                     | 403, neither document changes on denial |
| Permitted editor, malformed title                               | 400, neither document changes           |
| Permitted editor, correct title                                 | 204, only the named document changes    |
| Authorized read of a title containing literal markup characters | 200 and escaped text, not HTML markup   |

Follow the decision path in the complete [app.go](assets/security_app/app.go). The two tenants contain `blue/d1 = Budget` and `green/d1 = Plan`. The synthetic Alice session has edit permission in blue, and Bob has read-only permission in blue.

Prepare an isolated copy. Run commands in the same shell for all steps; retain the printed directory if taking a break. The source tree remains untouched.

```bash
lab_dir=$(mktemp -d "${TMPDIR:-/tmp}/workshop-security-app.XXXXXX")
cp -R software/assets/security_app/. "$lab_dir/"
cd "$lab_dir"
printf 'Lab: %s\n' "$lab_dir"
go test -run 'TestAuthenticationAndAuthorization|TestUpdateAndEscaping' -v
# Expected output: TestAuthenticationAndAuthorization (and five subtests)
# and TestUpdateAndEscaping PASS, then PASS and ok.
```

Compare `other-tenant` and `other-tenant-missing`. Alice gets 403 for both d1 and a missing document in green. `ServeHTTP` checks membership before looking up the document. A missing document in blue returns 404 for Alice. On denial `assertUnchanged` compares the entire document map with its expected initial state, catching unintended inserts too.

### ✅ Checkpoint

- [ ] Explain why an authenticated user can receive 403. Hint: identity is evidence of who called; permission concerns the operation and resource.
- [ ] Why is a document key a pair rather than just `d1`? Answer: identical IDs in distinct tenants must not select the same state.

### STEP 2: Trace input and output contracts

The update accepts exactly one JSON property, a nonempty string named `title`, with at most 40 Unicode code points. The serialized body is separately limited to 1024 bytes. TestBodyBoundary pads the same valid JSON with spaces to verify that 1024 bytes are accepted and 1025 are rejected. A conventional struct decoder may accept duplicate property names by default, so this handler explicitly requires one property and end-of-input. Raw invalid UTF-8 is rejected. Go's JSON decoder handles escaped Unicode according to its own rules; this exercise does not enforce Unicode normalization or count visual grapheme clusters.

```bash
go test -run 'TestRequestBoundary|TestTitleBoundary|TestBodyBoundary|TestUpdateAndEscaping' -v
# Expected output: ten RequestBoundary subtests PASS,
# TitleBoundary, BodyBoundary and UpdateAndEscaping PASS.
```

Read the cases in [app_test.go](assets/security_app/app_test.go). Notice their assertions examine the documents, not merely whether the HTTP status looks plausible. The permitted title `R&D <review>` is stored as given. HTML rendering uses `html/template` and returns text containing `R&amp;D &lt;review&gt;`. The title is data, not a template.

### ✅ Checkpoint

- [ ] Predict the result of 40 occurrences of the character 猫 and then 41. Answer: 40 succeeds; 41 is rejected. The 1024-byte limit bounds body processing independently.
- [ ] Explain why storing already-escaped HTML is not the general solution. Hint: HTML, JSON and CSV require different representations of the same value.

### STEP 3: Separate browser policy from resource authorization

**Predict** whether both OPTIONS and PATCH will succeed when Bob tries to edit blue/d1 from the portal.

The lab models two approved HTTPS origins, `docs.example.test` and `portal.example.test`. These are fictional endpoints, not servers. The handler grants CORS response access only to approved origins; a preflight may succeed without a session because it establishes the browser's request policy, not permission to edit a document.

For an update the application also requires an approved Origin and the CSRF header associated with the authenticated session. Missing Origin is deliberately rejected for this browser-only contract; non-browser clients would need a separately designed authentication path. CORS does not confer user permissions, and Origin alone does not authenticate an arbitrary HTTP client.

```bash
go test -run 'TestOriginAndCSRF|TestPreflight|TestAuditMinimization' -v
# Expected output: all four tests and six OriginAndCSRF subtests PASS.
```

```text
OPTIONS 204, events=0
PATCH 403, events=[{denied bob}], both documents unchanged
```

In `TestPreflightThenViewerPatch` the 204 permits the proposed method and headers. The next request identifies Bob by cookie and denies the edit because he is a viewer. One audit entry is added while both documents stay unchanged. The test calls the handler twice without running a browser.

Inspect the headers on the allowed HTML response: a restrictive CSP, `nosniff`, and `no-store`. They are a separate layer from output encoding. The app's update log stores only a synthetic subject and result; it does not store titles, arbitrary URLs or credentials. For production, discuss a safe resource identifier, time, correlation ID, protected storage, retention and who may read the log.

### ✅ Checkpoint

- [ ] A preflight succeeded but Bob's update returned 403. Is this inconsistent? No: browser protocol policy and document access answer different questions.
- [ ] Which part remains unverified? Answer: actual browser enforcement, cookie flags, cookie/CSRF issuance and real authentication. This lab verifies the handler's decisions and headers only.

### STEP 4: Change a requirement with red-green TDD

A product owner now requests 41 code points, not 40. Keep the 1024-byte cap. First edit the independent test expectations in your working copy of `app_test.go`:

- In `TestTitleBoundary`, change the accepted count from 40 to 41 (and the diagnostic).
- In the `length` case of `TestRequestBoundary`, change the rejected count from 41 to 42.

Do **not** change the implementation yet.

```bash
go test -run 'TestTitleBoundary|TestRequestBoundary|TestBodyBoundary' -v
# Expected output: TestTitleBoundary FAIL (status 400); RequestBoundary and BodyBoundary PASS.
```

Then change `maxTitleRunes` from 40 to 41 in `app.go` and rerun.

```bash
go test -v ./...
# Expected output: PASS for nine top-level tests and their subtests.
go test -race ./...
# Expected output: ok; no race reported in the exercised paths.
go vet ./...
# Expected output: no diagnostics.
```

The authorization checks, body-size cap, output encoding and mutation rules did not change. The tests do not derive their expected counts from the implementation constant. If resuming after a break, return to your printed working directory and rerun the last checkpoint; the repository version still implements the original 40-code-point requirement.

### ✅ Checkpoint

- [ ] Observe the failure before the implementation change and the passing test afterward.
- [ ] Explain why changing only the maximum-accepted test was insufficient: a new maximum also needs a rejected value just outside the boundary.

## What you learned

- Turn a business security invariant into independently specified positive and negative tests.
- Distinguish identity, tenant and operation permission, and do not mutate documents on denial.
- Place byte and string limits at separate boundaries and encode output for its context.
- Treat browser headers, CSRF policy and audit minimization as separate controls.
- Continue with [Secure coding](secure_coding_en.md) for language/API-level defenses and [Web security defense](../infra/web_security_defense_en.md) for browser-focused material (separate prerequisites).

## Troubleshooting

| Symptom                              | Cause and fix                                                                          |
| ------------------------------------ | -------------------------------------------------------------------------------------- |
| Go module not found                  | Run in the printed working directory, where `go.mod` exists.                           |
| First run takes longer               | Go may compile the standard library on first use. No third-party modules are required. |
| Boundary test still fails after edit | Check that only the intended counts changed and the implementation is now 41.          |
| Race detector unavailable            | It requires a supported host/compiler; run regular tests and record the limitation.    |

## Cleanup

No ports, containers or cloud resources were opened. Leave the working directory and remove only the copy created in STEP 1, after confirming the printed path.

```bash
printf '%s\n' "$lab_dir"
cd ..
# After checking the path is your disposable workshop-security-app directory:
rm -r -- "$lab_dir"
```

## References

- [Go html/template](https://pkg.go.dev/html/template)
- [Go net/http/httptest](https://pkg.go.dev/net/http/httptest)
- [OWASP Input Validation Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/Input_Validation_Cheat_Sheet.html)
- [OWASP CSRF Prevention Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/Cross-Site_Request_Forgery_Prevention_Cheat_Sheet.html)
- [OWASP Authorization Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/Authorization_Cheat_Sheet.html)
- [MDN CORS](https://developer.mozilla.org/en-US/docs/Web/HTTP/Guides/CORS)
