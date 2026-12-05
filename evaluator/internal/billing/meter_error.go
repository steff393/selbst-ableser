package billing

import (
	"encoding/hex"

	"selbst-ableser/internal/archive"
	"selbst-ableser/internal/crypto"
	"selbst-ableser/internal/decode"
	"selbst-ableser/internal/telegram"
)

// MeterReportsError reports whether a meter's most recent archived
// telegram signals an error, for the meter status page and the weekly
// status mail. Two sources count: the transport header's status byte,
// readable without the key, and the error-flags record (FD 17) in the
// payload, readable once decrypted. Only whether an error is present is
// reported, never which one: the error-flag bits are manufacturer-
// specific, and analysing them is left to a tool like wmbusmeters.
//
// A meter never heard from, an unreadable entry, or a telegram without
// either source reports no error: this is a hint for the operator, not a
// check that can fail.
func MeterReportsError(store *archive.Store, meterNumber string, key [16]byte) (bool, error) {
	day, found, err := store.LastSeen(meterNumber)
	if err != nil || !found {
		return false, err
	}
	entry, found, err := store.Get(meterNumber, day)
	if err != nil || !found {
		return false, err
	}
	return EntryReportsError(entry, key), nil
}

// EntryReportsError is MeterReportsError for one archived entry.
func EntryReportsError(entry archive.Entry, key [16]byte) bool {
	raw, err := hex.DecodeString(entry.RawHex)
	if err != nil {
		return false
	}
	frame, err := telegram.ParseWMBus(raw)
	if err != nil {
		return false
	}
	if h, ok := telegram.IdentifyTransportHeader(frame.CI, frame.Raw); ok && h.AccessNumberOffset >= 0 {
		// The status byte follows the access number in both the short
		// and the long transport header.
		if at := h.AccessNumberOffset + 1; at < len(frame.Raw) && decode.StatusReportsError(frame.Raw[at]) {
			return true
		}
	}
	result := crypto.Decrypt(frame, key)
	if !result.Outcome.Evaluable() {
		return false
	}
	// A walk that runs aground behind the flags does not make them any
	// less readable (see decode.Standard).
	records, ok, _ := decode.Standard(frame.CI, result.Payload)
	return ok && decode.ErrorFlagsSet(records)
}
