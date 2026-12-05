package decode

import "testing"

// Decrypted Itron telegram (the AES-encrypted part already replaced by its
// plaintext). Structure as captured from a real device; meter numbers,
// readings, timestamp and manufacturer-specific bytes are made up.

// itronHeatTelegram is an Itron/Allmess heat meter with the hMIURF V2 radio
// module (73915246, manufacturer ITW, medium 0x04): 1238 kWh and 87.41 m³
// of heating water. Only three of its four blocks are encrypted (config
// word 30 A5): the enhanced identification at the end travels in the clear.
// Storage 1 holds a placeholder (FE FE FE FE, function "value during error
// state") beside a due date of 31.01.2000, which never matches a real
// period, so FindBillingReset refuses it.
const itronHeatTelegram = "" +
	"444497264652917300047A6C0030A5" + // header, CI 0x7A
	"2F2F" +
	"0406D6040000" + // energy: 1238 kWh, 32-bit integer
	"0C1441870000" + // volume: 87.41 m³, in 0.01 m³ (VIF 0x14)
	"066D2D0C09513B00" + // meter date and time: 17.11.2026 09:12:45
	"7406FEFEFEFE" + "426C1F01" + // energy at the due date (placeholder), due date
	"0D7FEB0E00000051030C627F0012" + // manufacturer-specific, 11 bytes
	"2F2F" +
	"0C7934261759" // enhanced identification, unencrypted

func TestItronHeatCurrentValueIsTheEnergy(t *testing.T) {
	records := plaintextRecords(t, 0x7A, itronHeatTelegram)
	got, field, ok, err := CurrentValueField(records)
	if err != nil || !ok {
		t.Fatalf("CurrentValueField: ok=%v err=%v", ok, err)
	}
	if got != (Reading{Value: 1238, Unit: UnitKWh}) {
		t.Errorf("CurrentValue = %+v, want 1238 kWh", got)
	}
	if field.Encoding != EncodingBinary || len(field.Data) != 4 {
		t.Errorf("field = %v, %d bytes; want binary, 4 bytes", field.Encoding, len(field.Data))
	}
}
