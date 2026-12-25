# Security Practice 2: Identity and Cryptographic Trust Boundaries

> **⏱️ Estimated Time**: Approx. 45 minutes (5 minutes setup, 40 minutes practice)
> **🎯 Level**: Intermediate
> **💻 Environment**: macOS or Linux, Go 1.24+
>
> **💡 Glossary**: [OAuth2](glossary_en.md#oauth2), [TLS concepts](tls_en.md)

## Goal

Explore why a successfully authenticated user may not edit a document, why a CA migration can leave some clients disconnected, and why deleting an encryption key can make backups unrecoverable. Treat authentication, authorization, and key management as independent boundaries in a fictional document service.

```mermaid
flowchart LR
    U["User"] --> I["Identity provider"]
    I -->|Verified facts| P["Document service authorization"]
    R["Document relationships and policy revision"] --> P
    P --> S["Encrypted documents"]
    K["Key storage and recovery"] --> S
```

## Prerequisites

- Go 1.24 or later and Make (the exercise uses standard-library AES-GCM and X.509).
- Begin in the repository root. All data and in-memory keys are fictional. No additional services, containers, elevated privileges, or cloud costs.
- Existing [Kerberos](kerberos_en.md), [OAuth2](oauth2_en.md), [Entra ID](oauth2_entra_en.md), [TLS](tls_en.md), and [Secret Management](secret_management_en.md) workshops provide real-environment extensions. This chapter does not repeat installations.

## Steps

### STEP 1: Separate authentication, delegation, and authorization

Regardless of identity provider, the document service must decide whether a document may be modified.

| Mechanism      | What it provides                                           | What the consuming system checks                                                                                                                                     |
| -------------- | ---------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Kerberos       | Tickets for a service from a KDC (Key Distribution Center) | Trusted realm, target service, time constraints, ticket and authenticator; document editing permissions are separate                                                 |
| OAuth 2.0      | A framework for delegated API access                       | Credential type, issuer, target API, expiry, scope, etc. Follow the profile: signature verification for a JWT, issuer introspection for an opaque token, for example |
| OpenID Connect | Identity layer on OAuth 2.0                                | The client validates the ID token. Do not use an ID token as the document API's access token                                                                         |

In production, use established verification libraries. Distinguish issuer from subject identifiers, and never merge accounts across issuers on matching email addresses alone. Browser sessions need separate expiry, revocation, and reauthentication policies. Plan recovery when a device is lost, user notifications, and handling of previous sessions. Sensitive operations may require additional verification. An existing session alone does not establish sufficient authentication assurance.

The [model code](assets/security_identity_trust/policy_test.go) accepts verified facts as inputs to local specification tests; it does not issue or verify tokens. The contract concerns tenant "blue", a shared document, and an assurance deadline of 60 (a fictional integer clock).

```sh
cd infra/assets/security_identity_trust
go version
# Expected output: go version go1.24 or later
go test -count=1 -v -run '^TestIdentityPolicy$'
# Expected output: allowed, wrong_audience, id_token_not_access, assurance_expired ... PASS
# PASS means the expected allow/deny decision was observed.
```

| Facts                                                      | Result              | Document state |
| ---------------------------------------------------------- | ------------------- | -------------- |
| Editor, correct issuer/target/scope, time 30               | updated             | Budget         |
| Another API, an identity credential, or expired credential | credential-rejected | Draft          |
| Another tenant, read scope, or no editor relationship      | not-permitted       | Draft          |
| Valid credential but assurance expires at 60               | step-up-required    | Draft          |

### ✅ Checkpoint

- [ ] Can you explain identity verification and document editing permissions independently?
- [ ] Why is assurance time 60 separate from credential expiry time 100? (A fresh authentication check for a sensitive operation; neither value is a standards requirement.)

### STEP 2: Predict when permissions in a cache become stale

**Trace the clock.** `TestStaleSharingGrant` makes requests at 30 and 31. Assurance lasts until 60 and the credential expires at 100. Why does only the second request fail? Compare times 60 and 100 in `TestIdentityPolicy`. At 100 both deadlines have passed. The credential check runs first in `rename`, so the result is `credential-rejected`.

RBAC maps roles to allowed operations. ReBAC considers relationships between users, groups, and specific documents. For example, a user with an editor role may not edit all documents. This is a simple model of one editor relationship and a policy revision; it does not implement Zanzibar distributed authorization or graph traversal.

```sh
go test -count=1 -v -run '^TestStaleSharingGrant$'
# Expected output: TestStaleSharingGrant ... PASS
```

1. Alice edits a shared document to Budget. The cache contains an editor relationship at revision 1.
2. An administrator removes the sharing grant and advances the policy to revision 2. The credential remains unchanged.
3. The next edit refreshes the cache because the revision differs and is denied. The document remains Budget.

The model is sequential and always obtains the latest revision. Distributed systems must design and verify read/write consistency, invalidation delivery, outage behavior, and expiration. For sensitive updates, consider refusing the operation when authorization freshness cannot be established rather than falling back to a stale grant.

### ✅ Checkpoint

- [ ] If only the sharing grant is removed and the access token is unchanged, what relationship should be checked? (The current permission relationship for the target document.)

### STEP 3: Experiment with the order of root CA migration

The [certificate code](assets/security_identity_trust/trust_rotation_test.go) uses Go crypto/x509 to generate independent fictional roots A and B, each issuing an intermediate CA and a document service certificate. It performs real certificate signature verification, but starts no TLS server. It uses a fixed verification clock and does not change the OS trust store.

Predict the results for A and B before running the test.

```sh
go test -count=1 -v -run '^TestTrustRotation$'
# Expected output: before/A, before/B, overlap/A, overlap/B, after/A, after/B ... PASS
```

| Trusted client roots | Certificate issued by A | Certificate issued by B |
| -------------------- | ----------------------- | ----------------------- |
| A only               | Allow                   | Deny                    |
| A and B              | Allow                   | Allow                   |
| B only               | Deny                    | Allow                   |

For a planned migration, distribute the trust bundle first, check connectivity using the new certificate (including overnight jobs and disaster recovery), and then decide to retire the old trust. This is not a procedure for retaining trust in compromised keys. Name mismatch, a missing intermediate CA, and certificate expiry also cause rejection. Trust anchors and expected server identities come from the consumer, not from self-asserted certificate values. Go certificate verification alone does not guarantee revocation checks, possession of the private key in a TLS handshake, or business authorization.

Use a disposable copy to change the trust distribution order. The new requirement is that both A and B are trusted during the before phase. First change only the before/B expectation and confirm the old configuration still refuses B.

```sh
lab=$(mktemp -d)
sed '/"before\/B"/s/"unknown authority"/"ok"/' trust_rotation_test.go > "$lab/trust_rotation_test.go"
(cd "$lab" && go test -count=1 -run '^TestTrustRotation$/^before$/^B$' trust_rotation_test.go) > "$lab/red.log" 2>&1
# Expected output: nothing on screen; Go test exits nonzero.
grep -F 'got "unknown authority"; want "ok"' "$lab/red.log"
# Expected output: the expected authority mismatch (not a compilation error).
```

Next change the shared beforeRoots bundle used by both before/A and before/B to trust A and B and run every case. The original file stays untouched.

```sh
sed 's/beforeRoots := labPool(a.root)/beforeRoots := labPool(a.root, b.root)/' "$lab/trust_rotation_test.go" > "$lab/new.go"
mv "$lab/new.go" "$lab/trust_rotation_test.go"
(cd "$lab" && go test -count=1 -v trust_rotation_test.go)
# Expected output: all nine TestTrustRotation cases PASS.
```

### ✅ Checkpoint

- [ ] Why was the first test red? (The new expectation trusts B, but the old trust bundle excludes B.)
- [ ] Why reject a certificate whose server name is wrong, even when CA B is trusted?

### STEP 4: Connect key retirement to stored data

The [storage contract code](assets/security_identity_trust/storage_test.go) uses actual AES-GCM. The standard library generates a random nonce (an input that must not be reused with the same key); AAD (additional authenticated but not encrypted data) includes trusted tenant and document IDs. Authentication failure during decryption leaves the current value unchanged. Keys, ciphertext, and AAD in memory are for this exercise.

Go's [NewGCMWithRandomNonce](https://pkg.go.dev/crypto/cipher#NewGCMWithRandomNonce) prepends a 12-byte nonce and adds a 16-byte authentication tag, so the overhead is 28 bytes. Its API limits encryption under one key to at most 2^32 messages. For production, track aggregate use across workers per key and rotate well before the limit.

```sh
go test -count=1 -v -run '^TestStorage'
# Expected output: TestStorageContract ... PASS; TestStorageKeyRetirement ... PASS
make test
# Expected output: all tests PASS
```

New writes use v2 while older backups depend on v1. TestStorageKeyRetirement verifies both versions can be read and that old backups cannot be restored once the v1 entry is removed from the key resolver. Removing a resolver entry is not secure physical key erasure.

| Managed asset    | Condition for completed rotation                                                                                                                                                                     |
| ---------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| External API key | Storing a new version is not revocation. Confirm the issuer also rejects the old credential                                                                                                          |
| Encryption key   | Inventory old-key dependencies including retained backups; test recovery in isolation and approve destruction criteria                                                                               |
| Password         | For verification only, plaintext recovery is unnecessary. Use a distinct salt per stored record and a password-specific KDF such as Argon2id. Salt is public and does not strengthen a weak password |
| Password vault   | Design for authorized recovery of plaintext. Check device-loss recovery, master password change, key protection, and any additional secret storage                                                   |

Start a post-quantum cryptography (PQC) transition with an inventory too. In NIST's 2024 standards, ML-KEM establishes shared secrets, while ML-DSA and SLH-DSA provide signatures. Record each key's purpose, stored format, libraries, counterparties, retention periods, migration owner, and compatibility tests. Supporting new algorithms and interoperating securely in a protocol are different. This workshop does not test PQC performance or security.

### ✅ Checkpoint

- [ ] If new writes work under v2, can v1 be destroyed? (Not while retained backups still depend on it, unless intentional loss of recoverability is separately approved.)
- [ ] Should decryption succeed when tenant/document AAD differs? (No; the protected context does not match the record.)

## What you learned

- Authentication, authentication assurance, target API, and current document relationships are separate checks.
- Cache consistency is part of authorization design.
- Planned CA migration may require a client compatibility period.
- Key rotation and old-key destruction are separate events.
- Next workshops: [Zero Trust](zero_trust_en.md), [Web Security Defense](web_security_defense_en.md), [Secret Management](secret_management_en.md).

## Troubleshooting

| Symptom                                         | Cause and remedy                                               |
| ----------------------------------------------- | -------------------------------------------------------------- |
| Go API undefined                                | Confirm Go 1.24+                                               |
| FAIL outside the change experiment              | Re-run with unedited reference files and documented conditions |
| Experiment receives unknown authority and fails | Expected RED: the old trust bundle excludes B                  |

## Cleanup

Keys lose their ordinary references when the test process exits. No certificate files, persistent database, or server processes were created. Remove only the disposable copy made in STEP 3.

```sh
rm "$lab/trust_rotation_test.go" "$lab/red.log"
rmdir "$lab"
# Expected output: no output
```

## References

- [Kerberos V5 (RFC 4120)](https://www.rfc-editor.org/rfc/rfc4120.html)
- [OpenID Connect Core](https://openid.net/specs/openid-connect-core-1_0.html)
- [OAuth 2.0 Security Best Current Practice (RFC 9700)](https://www.rfc-editor.org/rfc/rfc9700.html)
- [Go crypto/x509](https://pkg.go.dev/crypto/x509#Certificate.Verify)
- [NIST PQC standards announcement](https://csrc.nist.gov/News/2024/postquantum-cryptography-fips-approved)
