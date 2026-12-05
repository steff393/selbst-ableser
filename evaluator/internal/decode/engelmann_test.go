package decode

import (
	"encoding/hex"
	"testing"
)

// Decrypted Engelmann telegrams, captured 2026-11-24 (the AES-encrypted
// part already replaced by its plaintext). The meter numbers are made up.

// sensostarTelegram is an Engelmann SensoStar A heat meter (51837294):
// 1115 kWh and 143.893 m³ of heating water, no due date set yet (00 00).
const sensostarTelegram = "" +
	"A944C5149472835100047AB8009025" + // header, CI 0x7A
	"2F2F046D0236583B" + // meter date and time
	"04065B040000" + // energy: 1115 kWh
	"041315320200" + "01FD1700" + // volume 143.893 m³, error flags
	"426C0000" + "440600000000" + // due date (unset), energy at it
	"C401064C010000C4020600000000C4030600000000C4040600000000C4050600000000" +
	"C4060600000000C4070600000000C4080600000000C4090600000000C40A0600000000" +
	"C40B0600000000C40C0600000000C40D0600000000C40E0600000000C40F0600000000" +
	"2F2F2F2F2F03FD0C05010002FD0B0111"

// waterstarColdTelegram is an Engelmann Waterstar M cold water meter
// (38461527) behind a short extended link layer (CI 0x8C): 3.692 m³, due
// date never set (FF FF).
const waterstarColdTelegram = "" +
	"A144C5142715463870078C20637A62009025" +
	"2F2F046DBA31583B04136C0E000001FD1700426CFFFF441300000000" +
	"44933C0000000084011389040000C401130000000084021300000000C40213FFFFFFFF" +
	"840313FFFFFFFFC40313FFFFFFFF840413FFFFFFFFC40413FFFFFFFF840513FFFFFFFF" +
	"C40513FFFFFFFF840613FFFFFFFFC40613FFFFFFFF840713FFFFFFFFC40713FFFFFFFF" +
	"840813FFFFFFFF2F2F2F2F"

func plaintextRecords(t *testing.T, ci byte, telegram string) []Record {
	t.Helper()
	raw, err := hex.DecodeString(telegram)
	if err != nil {
		t.Fatal(err)
	}
	records, ok, err := Standard(ci, raw)
	if !ok || err != nil {
		t.Fatalf("Standard: ok=%v err=%v", ok, err)
	}
	return records
}

func TestSensostarCurrentValueIsTheEnergyNotTheVolume(t *testing.T) {
	records := plaintextRecords(t, 0x7A, sensostarTelegram)
	got, field, ok, err := CurrentValueField(records)
	if err != nil || !ok {
		t.Fatalf("CurrentValueField: ok=%v err=%v", ok, err)
	}
	if got != (Reading{Value: 1115, Unit: UnitKWh}) {
		t.Errorf("CurrentValue = %+v, want 1115 kWh", got)
	}
	if field.Encoding != EncodingBinary || len(field.Data) != 4 {
		t.Errorf("field = %v, %d bytes; want binary, 4 bytes", field.Encoding, len(field.Data))
	}
}

func TestEngelmannUnsetDueDateIsNoDate(t *testing.T) {
	for _, tc := range []struct {
		name     string
		ci       byte
		telegram string
	}{
		{"SensoStar 00 00", 0x7A, sensostarTelegram},
		{"Waterstar M FF FF", 0x8C, waterstarColdTelegram},
	} {
		t.Run(tc.name, func(t *testing.T) {
			records := plaintextRecords(t, tc.ci, tc.telegram)
			if _, ok, err := BillingResetDate(records); !ok || err == nil {
				t.Errorf("BillingResetDate: ok=%v err=%v, want the record found and rejected", ok, err)
			}
		})
	}
}

func TestWaterstarCurrentValueIsTheVolume(t *testing.T) {
	records := plaintextRecords(t, 0x8C, waterstarColdTelegram)
	got, ok, err := CurrentValue(records)
	if err != nil || !ok {
		t.Fatalf("CurrentValue: ok=%v err=%v", ok, err)
	}
	if got != (Reading{Value: 3692, Unit: UnitLiters}) {
		t.Errorf("CurrentValue = %+v, want 3692 l", got)
	}
}

func TestEngelmannErrorFlagsClear(t *testing.T) {
	for _, tc := range []struct {
		name     string
		ci       byte
		telegram string
	}{
		{"SensoStar", 0x7A, sensostarTelegram},
		{"Waterstar M", 0x8C, waterstarColdTelegram},
	} {
		if ErrorFlagsSet(plaintextRecords(t, tc.ci, tc.telegram)) {
			t.Errorf("%s: error flags 00 reported as set", tc.name)
		}
	}
}
