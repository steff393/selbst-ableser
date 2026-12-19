package archive

import (
	"encoding/binary"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// backupBinRaw is a telegram of meter 12345678 (address byte-reversed BCD), short header CI 0x7A
var backupBinRaw = []byte{0x0e, 0x44, 0x2d, 0x2c, 0x78, 0x56, 0x34, 0x12, 0x01, 0x07, 0x7a, 0x01, 0x00, 0x00, 0x00}

type binEntry struct {
	month uint32
	at    time.Time
	raw   []byte
}

func buildBackupBin(entries ...binEntry) []byte {
	b := append([]byte("FABK"), 1, 0)
	b = binary.LittleEndian.AppendUint16(b, uint16(len(entries)))
	for _, e := range entries {
		rssi := int16(-71)
		b = binary.LittleEndian.AppendUint32(b, e.month)
		b = binary.LittleEndian.AppendUint32(b, uint32(e.at.Unix()))
		b = binary.LittleEndian.AppendUint32(b, 7200)
		b = binary.LittleEndian.AppendUint16(b, uint16(rssi))
		b = binary.LittleEndian.AppendUint16(b, uint16(len(e.raw)))
		b = append(b, e.raw...)
	}
	return b
}

func TestImportFileReadsBackupBin(t *testing.T) {
	store, err := OpenStore(filepath.Join(t.TempDir(), "archive.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	at := time.Date(2026, 9, 30, 21, 59, 0, 0, time.UTC)
	unnamed := append([]byte(nil), backupBinRaw...)
	unnamed[4] = 0xAB // not BCD
	write := func(b []byte) string {
		path := filepath.Join(t.TempDir(), "upload.db") // told apart by content, not by name
		if err := os.WriteFile(path, b, 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}

	path := write(buildBackupBin(
		binEntry{202609, at, backupBinRaw},
		binEntry{202610, at, backupBinRaw}, // carried into October: the same telegram
		binEntry{202610, at, unnamed},
	))
	report, err := ImportFile(store, path)
	if err != nil || report.EntriesInserted != 1 || len(report.Issues) != 1 {
		t.Fatalf("report %+v, err %v", report, err)
	}
	e, found, err := store.Get("12345678", "2026-09-30")
	if err != nil || !found || e.RawHex != hex.EncodeToString(backupBinRaw) || e.RSSI != -71 || !e.ReceivedAt.Equal(at) {
		t.Fatalf("archived %+v, found %v, err %v", e, found, err)
	}

	// again: nothing new; another telegram of that day is never taken in its place
	if report, err = ImportFile(store, path); err != nil || report.EntriesInserted != 0 || report.EntriesUnchanged != 1 {
		t.Fatalf("second import %+v, err %v", report, err)
	}
	other := append([]byte(nil), backupBinRaw...)
	other[len(other)-1] = 1
	report, err = ImportFile(store, write(buildBackupBin(binEntry{202609, at.Add(-time.Minute), other})))
	if err != nil || len(report.Issues) != 1 || !errors.Is(report.Issues[0].Err, ErrConflict) {
		t.Fatalf("conflict %+v, err %v", report, err)
	}
}

func TestBackupBinRejects(t *testing.T) {
	good := buildBackupBin(binEntry{202609, time.Unix(1790000000, 0), backupBinRaw})
	newer := append([]byte(nil), good...)
	newer[4] = 2
	for name, c := range map[string]struct {
		b    []byte
		want error
	}{
		"empty":     {nil, ErrUnknownFormat},
		"magic":     {append([]byte("FABX"), good[4:]...), ErrUnknownFormat},
		"newer":     {newer, ErrNewerFormat},
		"head cut":  {good[:20], ErrDamaged},
		"entry cut": {good[:len(good)-1], ErrDamaged},
		"trailing":  {append(append([]byte(nil), good...), 0), ErrDamaged},
	} {
		if entries, _, err := EntriesFromBackupBin(c.b); !errors.Is(err, c.want) || entries != nil {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
}
