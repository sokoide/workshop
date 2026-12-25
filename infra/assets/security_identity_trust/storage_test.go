// Test a storage contract using the Go standard library. No stored keys or network.
package identitytrust

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/binary"
	"testing"
)

func freshStoreKey(t *testing.T) cipher.AEAD {
	t.Helper()
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		t.Fatal(err)
	}
	block, err := aes.NewCipher(raw)
	if err != nil {
		t.Fatal(err)
	}
	a, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// The storage service supplies numeric IDs from its trusted request context.
func recordContext(tenant, document uint32) []byte {
	aad := []byte("notes:v1:")
	aad = binary.BigEndian.AppendUint32(aad, tenant)
	return binary.BigEndian.AppendUint32(aad, document)
}

// Authenticate first; never replace the current value on an invalid record.
func loadRecord(a cipher.AEAD, aad, record []byte, current *[]byte) bool {
	cleartext, err := a.Open(nil, nil, record, aad)
	if err != nil {
		return false
	}
	*current = cleartext
	return true
}

func TestStorageContract(t *testing.T) {
	key := freshStoreKey(t)
	aad := recordContext(2, 41)
	original := []byte("quarterly draft")
	sealed := key.Seal(nil, nil, original, aad)
	changed := bytes.Clone(sealed)
	changed[len(changed)-1] ^= 1
	cases := []struct {
		name            string
		reader          cipher.AEAD
		context, record []byte
		accept          bool
	}{
		{"same_record", key, aad, sealed, true},
		{"wrong_tenant", key, recordContext(3, 41), sealed, false},
		{"wrong_document", key, recordContext(2, 42), sealed, false},
		{"changed_tag", key, aad, changed, false},
		{"truncated", key, aad, sealed[:3], false},
		{"different_key", freshStoreKey(t), aad, sealed, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			old := []byte("last accepted")
			current := bytes.Clone(old)
			ok := loadRecord(tc.reader, tc.context, tc.record, &current)
			if ok != tc.accept {
				t.Fatalf("accepted=%t; want %t", ok, tc.accept)
			}
			want := old
			if tc.accept {
				want = original
			}
			if !bytes.Equal(current, want) {
				t.Fatal("unexpected stored value")
			}
		})
	}
}

// keyID comes from stored metadata, not a secret. This selects exactly one
// key; a missing key never changes the currently accepted document.
func readVersion(keys map[string]cipher.AEAD, keyID string, aad, record []byte, current *[]byte) bool {
	key, ok := keys[keyID]
	return ok && loadRecord(key, aad, record, current)
}

func TestStorageKeyRetirement(t *testing.T) {
	aad := recordContext(2, 41)
	keys := map[string]cipher.AEAD{"v1": freshStoreKey(t), "v2": freshStoreKey(t)}
	backup := keys["v1"].Seal(nil, nil, []byte("draft"), aad)
	newRecord := keys["v2"].Seal(nil, nil, []byte("revised"), aad)
	var current []byte
	if !readVersion(keys, "v1", aad, backup, &current) || string(current) != "draft" {
		t.Fatal("old backup not recoverable")
	}
	if !readVersion(keys, "v2", aad, newRecord, &current) || string(current) != "revised" {
		t.Fatal("new record not recoverable")
	}
	// Simulate removing v1 from the resolver, not secure physical key erasure.
	delete(keys, "v1")
	if readVersion(keys, "v1", aad, backup, &current) || string(current) != "revised" {
		t.Fatal("retired key unexpectedly recovered backup or changed value")
	}
}
