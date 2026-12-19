package archive

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"selbst-ableser/internal/telegram"
)

// backup.bin is the funk-ableser's own backup, downloaded from its web
// interface: for each meter the last telegram of each month, encrypted as
// received. An 8-byte head (magic, version, a reserved byte, the number of
// entries) is followed by the entries, each a 16-byte head and the raw
// wM-Bus telegram; all numbers are little-endian.
const (
	backupBinVersion  = 1
	backupBinHeadLen  = 8
	backupBinEntryLen = 16
)

var backupBinMagic = []byte("FABK")

var (
	// ErrNewerFormat is the answer to a backup.bin of a later format version.
	ErrNewerFormat = errors.New("archive: backup.bin has a newer format")
	// ErrDamaged is the answer to a backup.bin that is cut off or has
	// something after its last entry. Nothing of it is imported.
	ErrDamaged = errors.New("archive: backup.bin is damaged")
)

// EntriesFromBackupBin turns a complete backup.bin into archive entries.
// The same telegram stored for several months becomes one entry; a
// telegram that names no meter is reported as an issue.
func EntriesFromBackupBin(b []byte) ([]Entry, []MigrationIssue, error) {
	if len(b) < backupBinHeadLen || !bytes.HasPrefix(b, backupBinMagic) {
		return nil, nil, ErrUnknownFormat
	}
	if b[4] != backupBinVersion {
		return nil, nil, fmt.Errorf("%w: version %d", ErrNewerFormat, b[4])
	}
	n := int(binary.LittleEndian.Uint16(b[6:8]))
	var entries []Entry
	var issues []MigrationIssue
	seen := map[string]bool{}
	p := b[backupBinHeadLen:]
	for i := 1; i <= n; i++ {
		if len(p) < backupBinEntryLen {
			return nil, nil, fmt.Errorf("%w: entry %d of %d cut off", ErrDamaged, i, n)
		}
		size := backupBinEntryLen + int(binary.LittleEndian.Uint16(p[14:16]))
		if len(p) < size {
			return nil, nil, fmt.Errorf("%w: entry %d of %d cut off", ErrDamaged, i, n)
		}
		// p[0:4] is the month the device keeps the telegram for, p[8:12] its
		// offset to local time: the archive needs neither.
		at := time.Unix(int64(binary.LittleEndian.Uint32(p[4:8])), 0).UTC()
		rssi := int(int16(binary.LittleEndian.Uint16(p[12:14])))
		raw := p[backupBinEntryLen:size]
		p = p[size:]

		meter, err := meterOf(raw)
		if err != nil {
			issues = append(issues, MigrationIssue{File: fmt.Sprintf("telegram %d of %d", i, n), Err: err})
			continue
		}
		e := Entry{MeterID: meter, Day: telegram.DayOf(at), ReceivedAt: at, RSSI: rssi, RawHex: hex.EncodeToString(raw)}
		if key := e.MeterID + "|" + string(e.Day) + "|" + e.RawHex; !seen[key] {
			seen[key] = true
			entries = append(entries, e)
		}
	}
	if len(p) != 0 {
		return nil, nil, fmt.Errorf("%w: %d bytes after the last entry", ErrDamaged, len(p))
	}
	return entries, issues, nil
}

func meterOf(raw []byte) (string, error) {
	f, err := telegram.ParseWMBus(raw)
	if err != nil {
		return "", err
	}
	return f.MeterNumber()
}
