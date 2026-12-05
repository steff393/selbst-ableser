package telegram

// TransportHeader describes, for a given CI value, the layout of a
// telegram's transport header: where its data-record area begins, and —
// for header types that carry one — where the two-byte encryption config
// word sits.
type TransportHeader struct {
	HasConfigWord    bool
	ConfigWordOffset int // offset into Frame.Raw; valid only if HasConfigWord
	DataOffset       int // offset into Frame.Raw where data records begin

	// AccessNumberOffset is where the transport header's access counter
	// (ACC) sits in Frame.Raw, or -1 for a header that has none. It is
	// the byte the decryption IV repeats (see internal/crypto), and it
	// does not sit at a fixed distance from the CI field: a short header
	// starts with it, a long header carries eight bytes of its own
	// identification first.
	AccessNumberOffset int
}

// ciOffset is where the CI field sits in Frame.Raw, right after the link
// layer's L C M(2) A(6)
const ciOffset = 10

// ellShortLength is the length of a short extended link layer (CI 0x8C)
// including its CI: CI CC ACC. The transport layer's own CI follows it.
const ellShortLength = 3

// IdentifyTransportHeader looks up the transport header layout of a
// telegram with CI value ci. raw is the whole telegram (Frame.Raw, or a
// payload of the same shape); it is only read behind a short extended link
// layer (CI 0x8C), whose layout depends on the transport layer's CI that
// follows it. ok is false for manufacturer-specific (0xA0-0xB7) and unknown
// CI values, which do not have this self-describing structure.
func IdentifyTransportHeader(ci byte, raw []byte) (h TransportHeader, ok bool) {
	if ci != 0x8C {
		return transportHeaderAt(ci, ciOffset)
	}
	// Short extended link layer, CI CC ACC (EN 13757-4), as an Engelmann
	// water meter sends it: 8C 20 92 7A 91 00 90 25 ... Its own ACC is the
	// link layer's; the access number the IV repeats is the transport
	// header's, behind it. Only a short or no transport header may follow:
	// behind a long one (0x72) the device identification would come from
	// that header, which Frame.Identity does not look for there.
	inner := ciOffset + ellShortLength
	if len(raw) <= inner || raw[inner] == 0x72 {
		return TransportHeader{}, false
	}
	return transportHeaderAt(raw[inner], inner)
}

// transportHeaderAt is the layout of a transport header whose CI field ci
// sits at offset at in Frame.Raw
func transportHeaderAt(ci byte, at int) (TransportHeader, bool) {
	switch ci {
	case 0x78: // no transport header
		return TransportHeader{DataOffset: at + 1, AccessNumberOffset: -1}, true
	case 0x7A: // short header: ACC STS CW CW
		return TransportHeader{HasConfigWord: true, ConfigWordOffset: at + 3, DataOffset: at + 5, AccessNumberOffset: at + 1}, true
	case 0x72: // long header: ID(4) MFCT(2) VER MED ACC STS CW CW
		return TransportHeader{HasConfigWord: true, ConfigWordOffset: at + 11, DataOffset: at + 13, AccessNumberOffset: at + 9}, true
	default:
		return TransportHeader{}, false
	}
}

// ManufacturerSpecificCI reports whether ci marks a manufacturer-specific
// telegram: no standard transport header, no self-describing data
// records, and — since there is no transport layer to carry a config word
// — never encrypted at the transport level.
func ManufacturerSpecificCI(ci byte) bool {
	return ci >= 0xA0 && ci <= 0xB7
}
