# Information Security Workshop: A Learning Map and Threat Model for Software Engineers

> **⏱️ Estimated Time**: Approximately 20 minutes (five follow-on workshops are separate sessions)
> **🎯 Level**: Beginner
> **💻 Environment**: macOS / Linux, paper or a text editor. The follow-on labs require the tools listed in each chapter.

## Goal

Knowing vulnerabilities and being able to deliver a secure product are different skills. Use a document-sharing service to distinguish assets, actors, and trust boundaries, and decide what to verify during design, implementation, testing, release, operations, and recovery.

Even a small service needs separate requirements for **confidentiality** (keeping document contents private), **integrity** (allowing only authorized changes), and **availability** (making documents accessible when needed). Authentication of people and services, authorization, auditability, privacy, and recovery also need design decisions.

```mermaid
flowchart LR
    U["User"] --> API["Document API"]
    API --> ID["Authentication / authorization"]
    API --> DB[("Documents")]
    API --> O["Audit / detection"]
    DB --> W["Preview processing"]
    CI["CI"] --> R["Release decision"]
    R --> API
    DB --> BK["Backup"]
```

This diagram is a **fictional design** connecting independent exercises, not a deployable end-to-end service. We turn knowledge from Capture the Flag (CTF) into design questions without using third-party services or credentials.

## Prerequisites

- Experience writing programs and simple unit tests in at least one language. Cryptographic mathematics, assembly, and Kubernetes are not prerequisites.
- Start with paper or an editor. Check each subsequent lab for OS, Go, Python, and C compiler version requirements.
- Each exercise uses independent synthetic data; no network access, account creation, or elevated privileges are required. These are not results from testing real products or live services.
- Start at the repository root. You do not need to complete any of the existing standalone workshops beforehand.

## Steps

### STEP 1: Turn security requirements into testable statements

**Pick one arrow in the diagram.** A trust boundary marks a change in who controls data and which assumptions hold. The caller chooses the team in the URL. The API looks up membership from the session and compares the two. Now follow the document-to-backup path. Who can read that copy? Access controls must cover paths that bypass the API too.

Alice, on team A (blue), can edit document d1. Bob is a viewer on the same team. The administrator of team B (green) can edit only that team’s documents. A preview worker can read document contents but cannot change them.

| Asset            | Property to protect                                 | Enforcement point                     | Evidence                                       |
| ---------------- | --------------------------------------------------- | ------------------------------------- | ---------------------------------------------- |
| Team A document  | Only team A editors can change it                   | API actor/resource/action policy      | Valid update, 403, unchanged on refusal        |
| User credentials | Reject expired or wrong-purpose credentials         | Verifier and intended recipient       | Expiry boundary, audience, revocation          |
| Stored document  | Detect changes and recover data                     | Crypto API, key and backup management | Reject modified data, test restoration         |
| Preview runtime  | Do not exhaust other workloads' resources           | OS isolation/limits, queues           | Limits, normal processing, recovery            |
| Release artifact | Change only an approved version and environment     | CI and release authorization          | Match version, digest, provenance and approval |
| Audit events     | Trace outcomes without retaining secrets or content | Log schema, access and retention      | Correlation and missing evidence               |

**Predict**: What if Bob receives edit permission and then loses it while editing? A successful update in one request says nothing about permission on the next request. Test the request after revocation and compare the complete document state before and after a refusal.

A threat is something that could happen to an asset, a vulnerability is a weakness that can enable it, and risk evaluates factors such as likelihood and impact in context. STRIDE (Spoofing, Tampering, Repudiation, Information Disclosure, Denial of Service, Elevation of Privilege) provides perspectives for identifying threats, not numeric risk scores or remediation priorities.

### ✅ Checkpoint

- [ ] Name one asset, allowed actor, disallowed actor, and testable invariant.
- [ ] Specify that a refusal should leave the protected state unchanged, not just return an error.

### STEP 2: Choose five workshops along the product lifecycle

Each chapter can run independently. Following them in order connects design, implementation, and operations. The implementations are small verification models or directly exercise standard APIs; there is no need to wire all five together.

| Order | Workshop                                                                         | Learning outcome                                                                                              |
| ----- | -------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------- |
| 1     | [Application and API security](security_app_en.md)                               | Document update, authentication/authorization, input/output, audit, browser boundaries, regression tests      |
| 2     | [Identity and cryptographic trust](../infra/security_identity_trust_en.md)       | IAM, credential expiry and sharing revocation, relationship-based authorization, certificates, key operations |
| 3     | [Network, runtime, and availability](../infra/security_platform_en.md)           | Both ends of a connection, isolation, resource limits, data protection, retry                                 |
| 4     | [Release, operations, and incident response](../infra/security_operations_en.md) | Release approval, dependency risk, evidence, recovery, AI and third-party governance                          |
| 5     | [Memory safety and native systems](security_systems_en.md)                       | Input boundaries, memory safety, acceptance/refusal, examining the ABI and artifacts                          |

Where a chapter uses an unfamiliar language, begin by reading the code and predicting the results. To run all of the new labs together, use an environment meeting each chapter's prerequisites and run:

```sh
make security-test
# Expected output: Tests for all five new workshops pass and the command exits.
```

You can also run the tests separately. The combined target runs only the local labs in this learning path; it does not launch existing cloud, container, external-service, or intentionally vulnerable exercises.

See the [validation record](../docs/security_validation.md) for observed results and reproduction.

### ✅ Checkpoint

- [ ] Choose a first exercise for your responsibilities.
- [ ] Explain what the test results establish and what they do not.

### STEP 3: Check for gaps in specialist areas

The following twelve domains describe security responsibilities, not competition categories. Choose one deliverable or verification approach in each relevant row. Existing standalone workshops are optional deep dives. Check their own prerequisites and safe conditions when they require clusters or external services.

| Domain                                              | This path       | Additional standalone labs or checks                                                                                                         |
| --------------------------------------------------- | --------------- | -------------------------------------------------------------------------------------------------------------------------------------------- |
| 1. Fundamentals, governance, risk, compliance (GRC) | This chapter, 4 | Record assets, owners, time-bounded exceptions, independent evidence                                                                         |
| 2. Web, API, applications                           | 1               | [Secure coding](secure_coding_en.md), [Web defense](../infra/web_security_defense_en.md)                                                     |
| 3. Identity and Access Management (IAM)             | 1, 2            | [OAuth 2.0](../infra/oauth2_en.md), [Kerberos](../infra/kerberos_en.md), [Entra ID](../infra/oauth2_entra_en.md)                             |
| 4. Crypto, secrets, PKI                             | 2               | [TLS](../infra/tls_en.md), [Secret management](../infra/secret_management_en.md)                                                             |
| 5. OS, systems, endpoint                            | 3, 5            | [Container runtime](../infra/container_runtime_en.md), [WASI](../infra/wasi_en.md)                                                           |
| 6. Network, cloud, containers                       | 3               | [TCP/IP](../infra/tcpip_stack_en.md), [Zero Trust](../infra/zero_trust_en.md), [Kubernetes operations](../infra/kubernetes_operations_en.md) |
| 7. Data protection, privacy                         | 1, 2, 3, 4      | Minimize collection, encrypt, retention/deletion, restoration and third parties                                                              |
| 8. Availability, abuse prevention                   | 3               | [Rate limiting](../infra/rate_limiting_en.md), [Idempotency](idempotency_en.md)                                                              |
| 9. DevSecOps, supply chain                          | 4               | [Supply Chain Security](../infra/supply_chain_security_en.md)                                                                                |
| 10. Vulnerability management                        | 4               | Prioritize fixes using impact and exposure, record remediation and retesting                                                                 |
| 11. Detection, investigation, response, recovery    | 4, 5            | Timeline and evidence retention, containment, integrity before and after restoration                                                         |
| 12. AI, ML, LLM                                     | 4               | Separate agent proposals from external permission, verification, and approval                                                                |

CTF domains are another view of the above. Web relates to input/output and authorization, Crypto to cryptographic use and key management, Pwn/Binary to memory safety, Reversing to the ABI and artifact investigation, Forensics to evidence and timelines, Blockchain to contract and distributed-state invariants, and Misc to data representation and AI.

| Specialist area                      | Entry point here                                               | Further study and verification needed                                                                                |
| ------------------------------------ | -------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------- |
| OSINT and social engineering         | Source provenance, independence, verification                  | Explicit research authorization, data minimization and training assessment; no identifying or contacting real people |
| Windows, mobile, directory services  | Identity, OS boundaries, audit, updates                        | Tests using platform-specific APIs, permissions, and OS configuration                                                |
| Malware / DFIR                       | Artifact structure and reading logs                            | Safe sample handling and evidence preservation in a specialist environment                                           |
| Hardware, IoT, OT/ICS                | Resource and physical boundaries, availability, end of support | Device roots of trust, updating/safety, evaluation under specialist supervision                                      |
| Blockchain and advanced cryptography | State invariants, crypto use and migration                     | Separate courses for consensus, contract verification, mathematics, implementation                                   |

### ✅ Checkpoint

- [ ] Distinguish domains relevant to your product from real environments this course cannot verify.

### STEP 4: Create a release-decision record

Conduct a tabletop review. A backup restoration test passed, and the latest release was tested in development. Production deployment is not approved, and the deletion schedule for customer diagnostic data from the old version is unknown. May you release?

| Decision                   | Example owner and evidence                                                      |
| -------------------------- | ------------------------------------------------------------------------------- |
| Hold production deployment | Wait for approval of the specific version/environment and rollback verification |
| Continue ordinary support  | Keep an alternative channel that requires no diagnostic data                    |
| Time-bound exceptions      | Record unknowns, residual risk, owner, expiry, and resume/stop conditions       |

A passing test informs a release decision; it is not approval by itself. Legal, contractual, and real operational decisions belong to the responsible organization. NIST CSF 2.0 organizes cybersecurity risk management activities, SSDF 1.1 addresses secure software development and supply practices, and OWASP ASVS 5.0.0 describes verifiable technical requirements for web applications. Finishing this course does not establish compliance with any of them.

### ✅ Checkpoint

- [ ] Record reasons for release/hold/stop, owner, evidence needed, and residual risk separately.

## What you learned

- Confidentiality, integrity, and availability need distinct enforcement points and evidence.
- Vulnerability conditions can become acceptance, refusal, and state-invariance regression tests.
- Cryptography, authentication, authorization, release approval, and detection have different guarantees.
- Distinguish a model, execution of a standard API, and real operations to choose the next verification.

## Troubleshooting

- If `make security-test` stops because of missing tools, check the prerequisites for each chapter and run individual test targets first where supported.
- If tests pass but design concerns remain, write down the asset, boundary, and unverified requirement, then select a deeper workshop.

## Cleanup

This chapter changes no environment state. Follow the individual cleanup instructions for the separate labs and working copies.

## References

- [NIST Cybersecurity Framework 2.0](https://csrc.nist.gov/pubs/cswp/29/the-nist-cybersecurity-framework-csf-20/final)
- [NIST SP 800-218 SSDF 1.1](https://csrc.nist.gov/pubs/sp/800/218/final)
- [OWASP ASVS 5.0.0](https://github.com/OWASP/ASVS/tree/v5.0.0)
- [MITRE CWE](https://cwe.mitre.org/)

**Reading exercises**

- Use chapters 8 and 11 of _ソフトウェアエンジニアのためのセキュリティ_ (Japanese edition) to mark every path to the document and its authorization check. Apply the bounds checks in chapter 7 to both sides of the copy in lab 5.
- Use chapters 3 and 4 of _Cloud Native Security Cookbook_ to mark who can disable log collection and who can use the backup decryption key.
