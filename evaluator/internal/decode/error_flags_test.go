package decode

import "testing"

func TestErrorFlagsSet(t *testing.T) {
	for _, tc := range []struct {
		name    string
		records []Record
		want    bool
	}{
		{"none", nil, false},
		{"8 bit clear", []Record{{DIF: 0x01, VIF: 0xFD, VIFE: []byte{0x17}, Data: []byte{0x00}}}, false},
		{"16 bit clear", []Record{{DIF: 0x02, VIF: 0xFD, VIFE: []byte{0x17}, Data: []byte{0x00, 0x00}}}, false},
		{"16 bit high byte set", []Record{{DIF: 0x02, VIF: 0xFD, VIFE: []byte{0x17}, Data: []byte{0x00, 0x01}}}, true},
		{"other FD record", []Record{{DIF: 0x01, VIF: 0xFD, VIFE: []byte{0x48}, Data: []byte{0x1D}}}, false},
	} {
		if got := ErrorFlagsSet(tc.records); got != tc.want {
			t.Errorf("%s: ErrorFlagsSet = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestStatusReportsError(t *testing.T) {
	for _, tc := range []struct {
		status byte
		want   bool
	}{
		{0x00, false},
		{0x01, false}, // application busy
		{0x02, true},  // any application error
		{0x03, true},  // abnormal condition
		{0x04, true},  // power low
		{0x08, true},  // permanent error
		{0x10, true},  // temporary error
		{0xE0, false}, // manufacturer-specific bits only
	} {
		if got := StatusReportsError(tc.status); got != tc.want {
			t.Errorf("StatusReportsError(0x%02X) = %v, want %v", tc.status, got, tc.want)
		}
	}
}
