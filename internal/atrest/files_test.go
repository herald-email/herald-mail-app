package atrest

import (
	"bytes"
	"testing"
)

func TestSealRoundTripAndTamper(t *testing.T) {
	key := bytes.Repeat([]byte{7}, 32)
	sealed, err := Seal(key, []byte("records/a.json"), []byte(`{"claim":"synthetic"}`))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(sealed, []byte("synthetic")) {
		t.Fatal("sealed file contains plaintext")
	}
	plain, err := Open(key, []byte("records/a.json"), sealed)
	if err != nil || string(plain) != `{"claim":"synthetic"}` {
		t.Fatalf("open = %q %v", plain, err)
	}
	sealed[len(sealed)-1] ^= 0xff
	if _, err := Open(key, []byte("records/a.json"), sealed); err == nil {
		t.Fatal("tampered ciphertext opened")
	}
}

func TestLegacyPlaintextPassesThrough(t *testing.T) {
	key := bytes.Repeat([]byte{3}, 32)
	plain, err := Open(key, []byte("x"), []byte(`{"id":"legacy"}`))
	if err != nil || string(plain) != `{"id":"legacy"}` {
		t.Fatalf("legacy open = %q %v", plain, err)
	}
}
