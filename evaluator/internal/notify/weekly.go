package notify

import (
	"fmt"
	"strings"
	"time"

	"selbst-ableser/internal/access"
	"selbst-ableser/internal/archive"
	"selbst-ableser/internal/backup"
	"selbst-ableser/internal/billing"
	"selbst-ableser/internal/masterdata"
	"selbst-ableser/internal/telegram"
)

// WeeklyStatusCounts is BENACHR-03's weekly summary: how many of the
// installation's meters fall into each of three states, whether this
// month's UVI reminder looks confirmed sent, and how old the last backup
// is. A fixed-shape count rather
// than an itemized list of the meters/units involved, so the report reads
// as a small, constant-size dashboard regardless of how many meters or
// tenants are configured.
type WeeklyStatusCounts struct {
	// Locked is true when the vault has not been unlocked since the last
	// restart — the counts below are then meaningless, since without
	// master data there is no way to know which meters even exist.
	Locked bool

	NeverReceived int
	Silent        int
	Error         int // received recently, latest telegram reports an error
	OK            int

	// MonthlyReminderConfirmed is true if the audit log records this
	// month's UVI reminder having gone out to every currently valid
	// access with an email on file — vacuously true if there is none, or
	// if audit is nil. See monthlyReminderConfirmed's own doc comment for
	// the caveats a soft, best-effort hint like this has.
	MonthlyReminderConfirmed bool

	// Backup and LastBackupAt describe the last full backup (BETRIEB-07),
	// filled in by SendWeeklyStatus via checkBackup rather than by
	// computeWeeklyStatus: they don't depend on master data, so they are
	// reported while the vault is locked too. LastBackupAt is only set for
	// BackupRecent and BackupOverdue.
	Backup       BackupStatus
	LastBackupAt time.Time
}

// BackupStatus is what the weekly status has to say about the last full
// backup. The zero value, BackupRecent, says nothing.
type BackupStatus int

const (
	// BackupRecent: the last backup lies within backupMaxAgeMonths.
	BackupRecent BackupStatus = iota
	// BackupOverdue: the last backup is older than backupMaxAgeMonths.
	BackupOverdue
	// BackupNever: no backup has ever been recorded for this installation.
	BackupNever
	// BackupUnknown: a backup was recorded, but its marker can't be read.
	BackupUnknown
)

// backupMaxAgeMonths is how many calendar months the last backup may lie
// back before the weekly status points it out. Losing masterdata.enc
// loses the AES keys for good, and with them every archived telegram, so a
// backup is worth a reminder long before it is worth an alarm.
const backupMaxAgeMonths = 3

// checkBackup reads the last-backup marker next to masterDataPath (see
// backup.LastBackup) and classifies it against now.
//
// An installation that has never been backed up gets a hint from its very
// first weekly status on, with no grace period: it is the worst case, not a
// harmless one, and the hint goes away with the first backup. A marker
// that exists but can't be read is reported as BackupUnknown rather than
// failing the whole mail — the same "err toward a false alarm" choice as
// monthlyReminderConfirmed; a new backup rewrites the marker.
func checkBackup(masterDataPath string, now time.Time) (BackupStatus, time.Time) {
	info, found, err := backup.LastBackup(masterDataPath)
	switch {
	case err != nil:
		return BackupUnknown, time.Time{}
	case !found:
		return BackupNever, time.Time{}
	case backupOverdue(info.At, now):
		return BackupOverdue, info.At
	default:
		return BackupRecent, info.At
	}
}

// backupOverdue reports whether a backup made at at is older than
// backupMaxAgeMonths calendar months at now. A backup exactly that old is
// not yet overdue.
func backupOverdue(at, now time.Time) bool {
	return at.Before(now.AddDate(0, -backupMaxAgeMonths, 0))
}

// computeWeeklyStatus inspects the archive, master data, and audit log for
// what BENACHR-03 asks the weekly status to report. It works even while
// the vault is locked: in that case it can only report the locked state
// itself, since everything else needs to know which meters and accesses
// are even configured.
//
// Feeds only SendWeeklyStatus. There used to also be an immediate,
// unthrottled "Störungsmeldung" the moment something was found wrong —
// removed deliberately: with no per-day dedup like the weekly/monthly
// mails have, it re-sent every hour for as long as a problem persisted,
// not just once. The locked-state case is already signaled by the startup
// notification (every restart begins locked); a silent meter surfaces,
// throttled, in the weekly status instead.
func computeWeeklyStatus(store *archive.Store, vault *masterdata.Vault, audit *access.AuditLog, today telegram.Day, silentThresholdDays int) (WeeklyStatusCounts, error) {
	md, unlocked := vault.Get()
	if !unlocked {
		return WeeklyStatusCounts{Locked: true}, nil
	}

	counts := WeeklyStatusCounts{MonthlyReminderConfirmed: true}
	for _, m := range md.Meters {
		if m.RemovedAt != nil {
			continue // no longer expected to send
		}
		last, found, err := store.LastSeen(m.Number)
		if err != nil {
			return WeeklyStatusCounts{}, err
		}
		if !found {
			counts.NeverReceived++
			continue
		}
		if days := last.DaysUntil(today); days >= silentThresholdDays {
			counts.Silent++
			continue
		}
		reportsError, err := billing.MeterReportsError(store, m.Number, m.AESKey)
		if err != nil {
			return WeeklyStatusCounts{}, err
		}
		if reportsError {
			counts.Error++
			continue
		}
		counts.OK++
	}
	if audit != nil {
		counts.MonthlyReminderConfirmed = monthlyReminderConfirmed(md, audit, today)
	}

	return counts, nil
}

// monthlyReminderConfirmed looks for an audit-log record that this month's
// tenant reminder (BENACHR-01, see monthly.go) went out to every currently
// valid access with an email — true if there is no such access at all,
// vacuously. This is a soft, best-effort hint, not a guarantee, and
// deliberately triggers no automatic resend of its own — see schedule.go's
// note on why sending itself no longer reads the audit log at all. Two
// things can make this report false without anything actually being
// wrong: an access that only became current after this month's run, and
// an audit log that was cleared or restored from an older backup
// (BETRIEB-01/BETRIEB-07: audit.db is meant to stay freely deletable).
// Either way, the honest response is a hint the operator can act on by
// hand (Benachrichtigungen page, "Manueller Versand"), not a second
// automatic send that might really be a duplicate.
func monthlyReminderConfirmed(md masterdata.MasterData, audit *access.AuditLog, today telegram.Day) bool {
	month := string(today)[:7]
	for _, acc := range md.Accesses {
		if acc.Email == "" || !accessCurrentOn(acc, today) {
			continue
		}
		detail := fmt.Sprintf("unit %s month %s", acc.UnitID, month)
		found, err := audit.HasEvent(access.EventNotificationSent, detail)
		if err != nil || !found {
			// A read failure is treated the same as "not confirmed" —
			// this is only a hint, so erring toward a false alarm is
			// safer than erring toward silence.
			return false
		}
	}
	return true
}

// weeklyStatusBody renders c as the fixed-shape summary BENACHR-03 asks
// for, plus a backup hint at the end when there is one to give.
func weeklyStatusBody(c WeeklyStatusCounts) string {
	var body strings.Builder
	if c.Locked {
		body.WriteString("Stammdaten sind gesperrt — seit dem letzten Neustart wurde nicht entsperrt; " +
			"Nutzer sehen bis dahin keine Auswertung.\n")
	} else {
		fmt.Fprintf(&body, "%d Zähler: Nie empfangen\n", c.NeverReceived)
		fmt.Fprintf(&body, "%d Zähler: Seit längerem stumm\n", c.Silent)
		fmt.Fprintf(&body, "%d Zähler: Fehler gemeldet\n", c.Error)
		fmt.Fprintf(&body, "%d Zähler: In Ordnung\n", c.OK)
		body.WriteString("\n")
		if c.MonthlyReminderConfirmed {
			body.WriteString("Die monatliche Mail (UVI) wurde versendet.\n")
		} else {
			body.WriteString("Die monatliche Mail (UVI) wurde möglicherweise noch nicht versendet. " +
				"Bitte prüfen und ggf. manuell senden.\n")
		}
	}
	if hint := backupHint(c.Backup, c.LastBackupAt); hint != "" {
		body.WriteString("\n" + hint)
	}
	return body.String()
}

// backupHint is the weekly status's line about the last backup, or "" if
// it is recent enough to need none.
func backupHint(status BackupStatus, lastAt time.Time) string {
	const action = "Bitte eine neue Sicherung erstellen (Seite „Backup“).\n"
	switch status {
	case BackupOverdue:
		return fmt.Sprintf("Die letzte Sicherung ist vom %s und damit älter als %d Monate. ",
			lastAt.Format("02.01.2006"), backupMaxAgeMonths) + action
	case BackupNever:
		return "Es wurde noch keine Sicherung erstellt. " + action
	case BackupUnknown:
		return "Der Zeitpunkt der letzten Sicherung ließ sich nicht lesen. " + action
	default:
		return ""
	}
}

// SendWeeklyStatus is the regular Monday report (see WeeklyStatusDue): it
// goes out whether or not anything is wrong, so a quiet week reads as
// "the system is fine" rather than "the system is off". Recorded in the
// audit log under the week it covers afterward, purely as that log's own
// evidentiary trail — nothing reads it back to decide whether to send (see
// schedule.go's note on why), so calling this twice within the same hour
// really does send twice; the hourly check loop calling it is what keeps
// that from happening in practice.
//
// masterDataPath is where the backup marker is looked up (see checkBackup).
//
// force skips the WeeklyStatusDue gate — the operator's manual "send now"
// action (Benachrichtigungen page) always sends when force is true,
// regardless of what day or hour it is.
func SendWeeklyStatus(sender Sender, audit *access.AuditLog, store *archive.Store, vault *masterdata.Vault, masterDataPath string, now time.Time, silentThresholdDays int, operatorEmail string, force bool) (bool, error) {
	if operatorEmail == "" {
		return false, nil
	}
	if !force && !WeeklyStatusDue(now) {
		return false, nil
	}

	counts, err := computeWeeklyStatus(store, vault, audit, telegram.DayOf(now), silentThresholdDays)
	if err != nil {
		return false, err
	}
	counts.Backup, counts.LastBackupAt = checkBackup(masterDataPath, now)

	if err := sender.Send(operatorEmail, "selbst-ableser: Wöchentlicher Status", weeklyStatusBody(counts)); err != nil {
		return false, err
	}
	if audit != nil {
		if err := audit.Record(access.Event{Type: access.EventNotificationSent, At: now, Actor: "system", Detail: WeeklyStatusKey(now)}); err != nil {
			return true, err
		}
	}
	return true, nil
}
