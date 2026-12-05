package notify

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"selbst-ableser/internal/access"
	"selbst-ableser/internal/archive"
	"selbst-ableser/internal/backup"
	"selbst-ableser/internal/masterdata"
)

// TestWeeklyStatusSendsEvenWithNothingWrong is the whole point of the
// weekly mail as opposed to the immediate alert: a quiet week must
// produce a message saying so, otherwise silence is ambiguous between
// "fine" and "the system is off".
func TestWeeklyStatusSendsEvenWithNothingWrong(t *testing.T) {
	dir := t.TempDir()
	store, err := archive.OpenStore(filepath.Join(dir, "archive.db"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	defer store.Close()
	audit, err := access.OpenAuditLog(filepath.Join(dir, "audit.db"))
	if err != nil {
		t.Fatalf("OpenAuditLog: %v", err)
	}
	defer audit.Close()

	mdPath := filepath.Join(dir, "masterdata.enc")
	if err := masterdata.Save(mdPath, masterdata.MasterData{}, "a long enough password"); err != nil {
		t.Fatalf("Save: %v", err)
	}
	var vault masterdata.Vault
	if err := vault.Unlock(mdPath, "a long enough password"); err != nil {
		t.Fatalf("Unlock: %v", err)
	}

	sender := &fakeSender{}
	monday := time.Date(2026, 8, 24, 10, 0, 0, 0, time.Local)

	sent, err := SendWeeklyStatus(sender, audit, store, &vault, mdPath, monday, 5, "betreiber@example.org", false)
	if err != nil {
		t.Fatalf("SendWeeklyStatus: %v", err)
	}
	if !sent {
		t.Fatal("the weekly status should go out even with nothing to report")
	}
	if len(sender.calls) != 1 || !strings.Contains(sender.calls[0].body, "0 Zähler: In Ordnung") {
		t.Errorf("unexpected message: %+v", sender.calls)
	}

	// Later the same day, past the sending hour: the window has already
	// closed for this week (WeeklyStatusDue is now only true within that
	// one hour — see schedule.go), so nothing goes out. That is a
	// different reason than the old "already sent this week" dedup, but
	// the same outward result.
	sent, err = SendWeeklyStatus(sender, audit, store, &vault, mdPath, monday.Add(26*time.Hour), 5, "betreiber@example.org", false)
	if err != nil {
		t.Fatalf("second SendWeeklyStatus: %v", err)
	}
	if sent || len(sender.calls) != 1 {
		t.Errorf("outside the sending hour, nothing should go out: %+v", sender.calls)
	}

	// The next week is a different period and sends again.
	sent, err = SendWeeklyStatus(sender, audit, store, &vault, mdPath, monday.AddDate(0, 0, 7), 5, "betreiber@example.org", false)
	if err != nil {
		t.Fatalf("next week: %v", err)
	}
	if !sent || len(sender.calls) != 2 {
		t.Errorf("the next week should send again, got %d messages", len(sender.calls))
	}
}

// TestWeeklyStatusHasNoDedupWithinItsOwnHour documents a deliberate
// consequence of no longer reading the audit log to decide whether to
// send (see schedule.go's note): calling this twice within the same
// sending hour really does send twice. Nothing here protects against
// that — what does, under normal operation, is that the hourly check
// loop (cmd/saEvaluator) only calls this once per hour in the first
// place.
func TestWeeklyStatusHasNoDedupWithinItsOwnHour(t *testing.T) {
	dir := t.TempDir()
	store, err := archive.OpenStore(filepath.Join(dir, "archive.db"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	defer store.Close()
	audit, err := access.OpenAuditLog(filepath.Join(dir, "audit.db"))
	if err != nil {
		t.Fatalf("OpenAuditLog: %v", err)
	}
	defer audit.Close()

	mdPath := filepath.Join(dir, "masterdata.enc")
	if err := masterdata.Save(mdPath, masterdata.MasterData{}, "a long enough password"); err != nil {
		t.Fatalf("Save: %v", err)
	}
	var vault masterdata.Vault
	if err := vault.Unlock(mdPath, "a long enough password"); err != nil {
		t.Fatalf("Unlock: %v", err)
	}

	sender := &fakeSender{}
	monday := time.Date(2026, 8, 24, 10, 0, 0, 0, time.Local)

	for i := 0; i < 2; i++ {
		sent, err := SendWeeklyStatus(sender, audit, store, &vault, mdPath, monday.Add(time.Duration(i)*time.Minute), 5, "betreiber@example.org", false)
		if err != nil {
			t.Fatalf("SendWeeklyStatus #%d: %v", i, err)
		}
		if !sent {
			t.Fatalf("SendWeeklyStatus #%d should send: still within the same sending hour", i)
		}
	}
	if len(sender.calls) != 2 {
		t.Errorf("expected two emails (no dedup within the function itself), got %d", len(sender.calls))
	}
}

func TestWeeklyStatusStaysQuietOutsideItsHour(t *testing.T) {
	sender := &fakeSender{}
	cases := []time.Time{
		time.Date(2026, 8, 24, 9, 0, 0, 0, time.Local),  // Monday, before the hour
		time.Date(2026, 8, 24, 11, 0, 0, 0, time.Local), // Monday, after the hour
		time.Date(2026, 8, 25, 10, 0, 0, 0, time.Local), // Tuesday, right hour but wrong day
	}
	for _, when := range cases {
		sent, err := SendWeeklyStatus(sender, nil, nil, nil, "", when, 5, "betreiber@example.org", false)
		if err != nil {
			t.Fatalf("SendWeeklyStatus(%s): %v", when, err)
		}
		if sent || len(sender.calls) != 0 {
			t.Errorf("nothing should be sent at %s, outside the sending hour", when)
		}
	}
}

// TestWeeklyStatusForce covers the operator's manual "send now" action: it
// bypasses WeeklyStatusDue and sends regardless of the day or hour.
func TestWeeklyStatusForce(t *testing.T) {
	dir := t.TempDir()
	store, err := archive.OpenStore(filepath.Join(dir, "archive.db"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	defer store.Close()
	audit, err := access.OpenAuditLog(filepath.Join(dir, "audit.db"))
	if err != nil {
		t.Fatalf("OpenAuditLog: %v", err)
	}
	defer audit.Close()

	mdPath := filepath.Join(dir, "masterdata.enc")
	if err := masterdata.Save(mdPath, masterdata.MasterData{}, "a long enough password"); err != nil {
		t.Fatalf("Save: %v", err)
	}
	var vault masterdata.Vault
	if err := vault.Unlock(mdPath, "a long enough password"); err != nil {
		t.Fatalf("Unlock: %v", err)
	}

	sender := &fakeSender{}
	tooEarly := time.Date(2026, 8, 24, 9, 0, 0, 0, time.Local) // Monday, before SendHour

	sent, err := SendWeeklyStatus(sender, audit, store, &vault, mdPath, tooEarly, 5, "betreiber@example.org", true)
	if err != nil {
		t.Fatalf("forced SendWeeklyStatus: %v", err)
	}
	if !sent || len(sender.calls) != 1 {
		t.Fatalf("forced send should go out even before the scheduled hour, got sent=%v calls=%d", sent, len(sender.calls))
	}
}

// weeklyFixture is an installation with an empty, unlocked master data file
// and no backup yet, for the backup-hint tests below.
type weeklyFixture struct {
	store  *archive.Store
	audit  *access.AuditLog
	vault  *masterdata.Vault
	mdPath string
}

func newWeeklyFixture(t *testing.T) weeklyFixture {
	t.Helper()
	dir := t.TempDir()
	store, err := archive.OpenStore(filepath.Join(dir, "archive.db"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	t.Cleanup(func() { store.Close() })
	audit, err := access.OpenAuditLog(filepath.Join(dir, "audit.db"))
	if err != nil {
		t.Fatalf("OpenAuditLog: %v", err)
	}
	t.Cleanup(func() { audit.Close() })

	mdPath := filepath.Join(dir, "masterdata.enc")
	if err := masterdata.Save(mdPath, masterdata.MasterData{}, "a long enough password"); err != nil {
		t.Fatalf("Save: %v", err)
	}
	vault := &masterdata.Vault{}
	if err := vault.Unlock(mdPath, "a long enough password"); err != nil {
		t.Fatalf("Unlock: %v", err)
	}
	return weeklyFixture{store: store, audit: audit, vault: vault, mdPath: mdPath}
}

// backUp runs a real backup, which records its marker next to f.mdPath
// with the current time, and returns that time as recorded.
func (f weeklyFixture) backUp(t *testing.T) time.Time {
	t.Helper()
	if err := backup.Run(f.store, f.audit, f.mdPath, "", "", t.TempDir()); err != nil {
		t.Fatalf("backup.Run: %v", err)
	}
	info, found, err := backup.LastBackup(f.mdPath)
	if err != nil || !found {
		t.Fatalf("LastBackup after Run: found=%v err=%v", found, err)
	}
	return info.At
}

// weeklyBody sends a forced weekly status at now and returns its body.
func (f weeklyFixture) weeklyBody(t *testing.T, now time.Time) string {
	t.Helper()
	sender := &fakeSender{}
	sent, err := SendWeeklyStatus(sender, f.audit, f.store, f.vault, f.mdPath, now, 5, "betreiber@example.org", true)
	if err != nil {
		t.Fatalf("SendWeeklyStatus: %v", err)
	}
	if !sent || len(sender.calls) != 1 {
		t.Fatalf("expected one weekly status, got sent=%v calls=%d", sent, len(sender.calls))
	}
	return sender.calls[0].body
}

const (
	overdueHint = "älter als 3 Monate"
	neverHint   = "Es wurde noch keine Sicherung erstellt."
	unknownHint = "Der Zeitpunkt der letzten Sicherung ließ sich nicht lesen."
)

// TestWeeklyStatusBackupHint covers the backup hint end to end, with a
// marker written by a real backup.Run: none within three months of the
// last backup, a hint with the backup's date after that.
func TestWeeklyStatusBackupHint(t *testing.T) {
	f := newWeeklyFixture(t)
	at := f.backUp(t)

	if body := f.weeklyBody(t, at.Add(time.Hour)); strings.Contains(body, "Sicherung") {
		t.Errorf("a fresh backup needs no hint, got:\n%s", body)
	}
	if body := f.weeklyBody(t, at.AddDate(0, 3, -1)); strings.Contains(body, "Sicherung") {
		t.Errorf("a backup just under three months old needs no hint, got:\n%s", body)
	}

	body := f.weeklyBody(t, at.AddDate(0, 4, 0))
	if !strings.Contains(body, overdueHint) {
		t.Errorf("a backup four months old should be pointed out, got:\n%s", body)
	}
	if !strings.Contains(body, at.Format("02.01.2006")) {
		t.Errorf("the hint should name the last backup's date %s, got:\n%s", at.Format("02.01.2006"), body)
	}
	if !strings.Contains(body, "0 Zähler: In Ordnung") {
		t.Errorf("the hint comes in addition to the meter counts, not instead of them:\n%s", body)
	}
}

// TestWeeklyStatusBackupHintNeverBackedUp: an installation that has never
// been backed up gets the hint from its first weekly status on — there is
// no grace period, since no backup at all is the worst case.
func TestWeeklyStatusBackupHintNeverBackedUp(t *testing.T) {
	f := newWeeklyFixture(t)
	body := f.weeklyBody(t, time.Date(2026, 8, 24, 10, 0, 0, 0, time.Local))
	if !strings.Contains(body, neverHint) {
		t.Errorf("expected the never-backed-up hint, got:\n%s", body)
	}
	if strings.Contains(body, overdueHint) {
		t.Errorf("never backed up is not the same as overdue:\n%s", body)
	}
}

// TestWeeklyStatusBackupHintWhileLocked: the backup's age doesn't depend
// on master data, so it is reported next to the locked-vault message too.
func TestWeeklyStatusBackupHintWhileLocked(t *testing.T) {
	f := newWeeklyFixture(t)
	f.vault.Lock()
	body := f.weeklyBody(t, time.Date(2026, 8, 24, 10, 0, 0, 0, time.Local))
	if !strings.Contains(body, "gesperrt") || !strings.Contains(body, neverHint) {
		t.Errorf("expected both the locked message and the backup hint, got:\n%s", body)
	}
}

// TestWeeklyStatusBackupHintUnreadableMarker: a marker that can't be read
// still lets the mail go out, with its own hint rather than silence.
func TestWeeklyStatusBackupHintUnreadableMarker(t *testing.T) {
	f := newWeeklyFixture(t)
	// The marker's name is backup's own; a test may know it.
	marker := filepath.Join(filepath.Dir(f.mdPath), "last-backup.json")
	if err := os.WriteFile(marker, []byte("not json"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	body := f.weeklyBody(t, time.Date(2026, 8, 24, 10, 0, 0, 0, time.Local))
	if !strings.Contains(body, unknownHint) {
		t.Errorf("expected the unreadable-marker hint, got:\n%s", body)
	}
}

// TestBackupOverdue pins down the boundary: three calendar months to the
// minute are not yet overdue, a minute more is.
func TestBackupOverdue(t *testing.T) {
	now := time.Date(2026, 12, 5, 10, 0, 0, 0, time.Local)
	cases := []struct {
		at   time.Time
		want bool
	}{
		{now, false},
		{time.Date(2026, 9, 5, 10, 0, 0, 0, time.Local), false},  // exactly three months
		{time.Date(2026, 9, 5, 9, 59, 0, 0, time.Local), true},   // a minute more
		{time.Date(2026, 9, 6, 0, 0, 0, 0, time.Local), false},   // under three months
		{time.Date(2025, 12, 5, 10, 0, 0, 0, time.Local), true},  // a year
		{time.Date(2026, 12, 6, 10, 0, 0, 0, time.Local), false}, // clock behind the marker
	}
	for _, c := range cases {
		if got := backupOverdue(c.at, now); got != c.want {
			t.Errorf("backupOverdue(%s, %s) = %v, want %v", c.at, now, got, c.want)
		}
	}
}

// TestBackupHintText covers each status's line on its own, the recent one
// included: it must stay silent.
func TestBackupHintText(t *testing.T) {
	at := time.Date(2026, 8, 1, 12, 0, 0, 0, time.Local)
	if got := backupHint(BackupRecent, at); got != "" {
		t.Errorf("BackupRecent should produce no hint, got %q", got)
	}
	if got := backupHint(BackupOverdue, at); !strings.Contains(got, "01.08.2026") || !strings.Contains(got, overdueHint) || !strings.Contains(got, "„Backup“") {
		t.Errorf("unexpected overdue hint: %q", got)
	}
	if got := backupHint(BackupNever, time.Time{}); !strings.Contains(got, neverHint) {
		t.Errorf("unexpected never hint: %q", got)
	}
	if got := backupHint(BackupUnknown, time.Time{}); !strings.Contains(got, unknownHint) {
		t.Errorf("unexpected unknown hint: %q", got)
	}
}
