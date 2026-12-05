package billing

import (
	"encoding/hex"
	"testing"

	"selbst-ableser/internal/archive"
)

// withStatus returns rawHex (as buildEncryptedTelegramHex builds it: link
// layer, then CI 0x7A, ACC, STS) with its status byte replaced.
func withStatus(t *testing.T, rawHex string, status byte) string {
	t.Helper()
	raw, err := hex.DecodeString(rawHex)
	if err != nil || raw[10] != 0x7A {
		t.Fatalf("unexpected fixture %q", rawHex)
	}
	raw[12] = status
	return hex.EncodeToString(raw)
}

func errorFlagsPayload(flags byte) []byte {
	p := hcaPayload([3]byte{0x45, 0x00, 0x00})
	copy(p[9:], []byte{0x01, 0xFD, 0x17, flags})
	return p
}

func TestEntryReportsError(t *testing.T) {
	key := [16]byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}
	wrongKey := [16]byte{9}
	for _, tc := range []struct {
		name   string
		flags  byte
		status byte
		key    [16]byte
		want   bool
	}{
		{"all clear", 0x00, 0x00, key, false},
		{"error flags set", 0x04, 0x00, key, true},
		{"status: power low", 0x00, 0x04, key, true},
		{"status readable without the key", 0x00, 0x08, wrongKey, true},
		{"flags unreadable without the key", 0x04, 0x00, wrongKey, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rawHex := withStatus(t, buildEncryptedTelegramHex(t, key, errorFlagsPayload(tc.flags)), tc.status)
			if got := EntryReportsError(archive.Entry{RawHex: rawHex}, tc.key); got != tc.want {
				t.Errorf("EntryReportsError = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestEntryReportsErrorOnTheRealTamperedQundis: the Qundis test device
// 40740558 is not mounted on a radiator, its tamper protection has tripped,
// and its status byte says so (0x18, which buildEncryptedTelegramHex keeps).
func TestEntryReportsErrorOnTheRealTamperedQundis(t *testing.T) {
	key := [16]byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}
	rawHex := buildEncryptedTelegramHex(t, key, hcaPayload([3]byte{0x45, 0x00, 0x00}))
	if !EntryReportsError(archive.Entry{RawHex: rawHex}, key) {
		t.Error("status 0x18 not reported as an error")
	}
}
