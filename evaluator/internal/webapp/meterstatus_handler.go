package webapp

import (
	"net/http"

	"selbst-ableser/internal/access"
	"selbst-ableser/internal/billing"
)

type meterStatusRow struct {
	MeterPointID string
	Room         string
	UnitName     string
	MeterNumber  string
	LastSeen     string
	DaysSince    int
	NeverSeen    bool
}

type meterStatusPageData struct {
	Base
	ThresholdDays int
	NeverSeen     []meterStatusRow
	Silent        []meterStatusRow
	Error         []meterStatusRow
	OK            []meterStatusRow
}

const silentThresholdDays = 5 // matches billing.DefaultLookbackDays, FACH-01's default backward-search window

// handleMeterStatus is UI-07: which configured meters have gone quiet, and
// which report an error in their latest telegram. A meter that is silent
// is listed as silent only: its latest telegram is old news.
func (a *App) handleMeterStatus(w http.ResponseWriter, r *http.Request) {
	sess := a.session(r)
	if err := access.RequireOperator(sess); err != nil {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	md, ok := a.Vault.Get()
	if !ok {
		a.renderLocked(w, sess)
		return
	}

	units := make(map[string]string, len(md.Units))
	for _, u := range md.Units {
		units[u.ID] = u.Name
	}
	meterPoints := make(map[string]meterPointLite, len(md.MeterPoints))
	for _, mp := range md.MeterPoints {
		meterPoints[mp.ID] = meterPointLite{Room: mp.Room, UnitName: unitLabel(units, mp.UnitID)}
	}

	today := a.today()
	data := meterStatusPageData{Base: a.base("Zählerstatus", sess), ThresholdDays: silentThresholdDays}
	for _, m := range md.Meters {
		if m.RemovedAt != nil {
			continue // no longer expected to send
		}
		mp := meterPoints[m.MeterPointID]
		row := meterStatusRow{MeterPointID: m.MeterPointID, Room: mp.Room, UnitName: mp.UnitName, MeterNumber: m.Number}

		last, found, err := a.Store.LastSeen(m.Number)
		if err != nil {
			a.renderTechnicalError(w, sess, err)
			return
		}
		if !found {
			row.NeverSeen = true
			data.NeverSeen = append(data.NeverSeen, row)
			continue
		}
		row.LastSeen = formatDay(last)
		row.DaysSince = last.DaysUntil(today)
		if row.DaysSince >= silentThresholdDays {
			data.Silent = append(data.Silent, row)
			continue
		}
		reportsError, err := billing.MeterReportsError(a.Store, m.Number, m.AESKey)
		if err != nil {
			a.renderTechnicalError(w, sess, err)
			return
		}
		if reportsError {
			data.Error = append(data.Error, row)
		} else {
			data.OK = append(data.OK, row)
		}
	}

	a.render(w, "meterstatus.html", data)
}

// meterPointLite holds only the two fields the status table needs, so the
// handler doesn't have to carry the full masterdata.MeterPoint around.
type meterPointLite struct {
	Room     string
	UnitName string
}
