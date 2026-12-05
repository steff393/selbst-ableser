package decode

// vifeErrorFlags is the VIF extension (behind VIF 0xFD) of EN 13757-3's
// "error flags (binary)" record: a device-specific bit field, 0 meaning no
// error. Which bit means what is up to the manufacturer.
const vifeErrorFlags = 0x17

// ErrorFlagsSet reports whether records carry an error-flags record (VIF
// 0xFD 0x17) with any bit set. The bits are not interpreted: their meaning
// differs per manufacturer, and the operator only needs to know that the
// device reports something.
func ErrorFlagsSet(records []Record) bool {
	for _, r := range records {
		if r.VIF != 0xFD || len(r.VIFE) == 0 || r.VIFE[0]&0x7F != vifeErrorFlags {
			continue
		}
		for _, b := range r.Data {
			if b != 0 {
				return true
			}
		}
	}
	return false
}

// StatusReportsError reports whether a transport header's status byte (EN
// 13757-7) signals an error: application status "any application error"
// or "abnormal condition" (bits 0-1 = 10 or 11), power low (bit 2),
// permanent error (bit 3) or temporary error (bit 4). Application status
// 01 ("busy") and the manufacturer-specific bits 5-7 are not errors.
func StatusReportsError(status byte) bool {
	return status&0x03 >= 0x02 || status&0x1C != 0
}
