package crypto

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"testing"

	"selbst-ableser/internal/telegram"
)

// ellFrame is a telegram shaped like an Engelmann water meter's: a short
// extended link layer (8C CC ACC) and behind it a short transport header
// (7A ACC STS CW), its data region encrypted with key. The identification
// is made up.
func ellFrame(t *testing.T, key [16]byte, plain []byte) *telegram.Frame {
	t.Helper()
	const (
		ellACC = 0x92
		acc    = 0x91 // the transport header's: the one the IV repeats
	)
	link := []byte{0x00, 0x44, 0xC5, 0x14, 0x78, 0x56, 0x34, 0x12, 0x70, 0x06}
	iv := append(append([]byte{}, link[2:10]...), bytes.Repeat([]byte{acc}, 8)...)
	block, err := aes.NewCipher(key[:])
	if err != nil {
		t.Fatal(err)
	}
	enc := make([]byte, len(plain))
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(enc, plain)

	raw := append(link, 0x8C, 0x20, ellACC, 0x7A, acc, 0x00, byte(len(plain)/aes.BlockSize)<<4, 0x05)
	raw = append(raw, enc...)
	raw[0] = byte(len(raw) - 1)
	f, err := telegram.ParseWMBus(raw)
	if err != nil {
		t.Fatalf("ParseWMBus: %v", err)
	}
	return f
}

var ellPlain = []byte{
	0x2F, 0x2F, 0x04, 0x13, 0xE8, 0x03, 0x00, 0x00, 0x2F, 0x2F, 0x2F, 0x2F, 0x2F, 0x2F, 0x2F, 0x2F,
	0x2F, 0x2F, 0x2F, 0x2F, 0x2F, 0x2F, 0x2F, 0x2F, 0x2F, 0x2F, 0x2F, 0x2F, 0x2F, 0x2F, 0x2F, 0x2F,
}

// Behind an extended link layer, the config word and the access number are
// the transport header's, three bytes further on than without one.
func TestDecryptBehindExtendedLinkLayer(t *testing.T) {
	key := [16]byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}
	f := ellFrame(t, key, ellPlain)

	got := Decrypt(f, key)
	if got.Outcome != OutcomeDecrypted {
		t.Fatalf("outcome = %v, want decrypted", got.Outcome)
	}
	if !bytes.Equal(got.Payload[18:], ellPlain) {
		t.Errorf("payload = % x, want % x", got.Payload[18:], ellPlain)
	}

	back, err := Encrypt(f, got.Payload, key)
	if err != nil || !bytes.Equal(back, f.Raw) {
		t.Errorf("Encrypt did not give the telegram back: %v", err)
	}
}

// Without its key such a telegram is not evaluable: it once counted as
// cleartext, so its ciphertext was decoded as records, now and then
// yielding a made-up reading, now and then an error that failed the UVI.
func TestDecryptBehindExtendedLinkLayerWithoutKey(t *testing.T) {
	key := [16]byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}
	f := ellFrame(t, key, ellPlain)
	if got := Decrypt(f, [16]byte{}); got.Outcome.Evaluable() {
		t.Errorf("outcome = %v, want not evaluable", got.Outcome)
	}
}
