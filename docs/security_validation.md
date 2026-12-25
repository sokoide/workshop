# Security workshops: validation / セキュリティ実習の検証記録

Validation date / 検証日: 2026-12-25. Host: Darwin arm64, Go 1.27.5, Python 3.15.3, Apple clang 21.0.0.

The five new labs are deliberately independent and use generated or fictional data. They exercise actual standard-library features where appropriate and explicitly label contract models and tabletop decisions. No listener, cloud account, real credential or external target is required.

5 実習は独立した人工データを使用し、実 API の検証、契約モデル、机上判断を区別しています。サービスの公開・クラウドアカウント・実際の資格情報・第三者の対象は不要です。

| Lab / 実習                                                   | Observed checks / 実行結果                                                          | Scope / 範囲                                                                                        |
| ------------------------------------------------------------ | ----------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------- |
| [Application / API](../software/security_app_en.md)          | 9 Go top-level tests and table cases; race, vet                                     | Actual in-process HTTP handler; mock sessions, no browser or IdP                                    |
| [Identity and trust](../infra/security_identity_trust_en.md) | 26 cases (identity 10, X.509 9, AEAD/key retirement 7); race, vet                   | Actual X.509 and AES-GCM APIs; identity policy model, no TLS connection, live PKI or Vault          |
| [Platform](../infra/security_platform_en.md)                 | 13 Python tests                                                                     | Directional policy model; actual child-only file-size limit; queue/retention/restore models         |
| [Operations](../infra/security_operations_en.md)             | 14 Python tests                                                                     | Actual SHA-256; synthetic provenance, scoped approvals, evidence, vulnerability and recovery models |
| [Native systems](../software/security_systems_en.md)         | 9 named C cases, 5,632 boundary inputs, 0 mismatches; ASan/UBSan, object inspection | Actual C and OS toolchain; Mach-O arm64, not Linux ELF runtime verification                         |

Red/Green was exercised in disposable copies: 40→41 Unicode code points, unrelated Origin settings detected by independent expectations, early CA migration (old trust set rejected B until the bundle was updated), network policy union and queue contract changes, release/triage rules, and the native frame boundary. The original files retain the baseline requirements. Separate body-size tests use the same valid JSON padded to 1024 (accepted) and 1025 bytes (rejected).

各要求変更は作業コピーで検証し、配布版の基準仕様は維持しました。Python・Go のモデルは実クラスタ、IdP、CI/CD、ブラウザや本番データの挙動を保証しません。Linux 実行環境での全実習の再検証は未実施です。

Reproduce from the repository root / リポジトリルートで再確認:

```sh
GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off make security-test
make -C software/assets/security_systems sanitize
make -C software/assets/security_systems inspect
make -C software/assets/security_systems clean
make check-docs
make test-tools
```

The Go toolchain and standard libraries must already be installed. The tests above are local-only. The full repository Go/integration suite (including unrelated services) was not rerun for this change. The generated native build outputs are ignored by Git.

Go は必要な版を事前に用意します。この検証では既存の外部サービス等を含む全 Go/integration suite は再実行せず、変更された実習とドキュメントの検証に限定しました。C の生成物は Git 追跡対象外です。

Documentation regression / 資料の回帰検証: 68 bilingual pairs synchronized, 165 files checked for relative links, glossary anchors and asset paths (0 violations), 120 workshop skeletons (0 missing items), Go requirement check (0 violations), 36 maintenance-tool tests passed. Targeted Markdown lint and textlint passed.
