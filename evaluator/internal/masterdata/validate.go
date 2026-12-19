package masterdata

import (
	"fmt"
	"regexp"
	"time"

	"selbst-ableser/internal/telegram"
)

// Diagnostics is the result of validating a MasterData value. Errors block
// saving (STAMM-05: reject entirely rather than partially adopt); Warnings
// are reported but do not. Both are shown to the operator, so they are in
// German. The one remaining Warning case (a meter point
// with no meter at all yet) covers laying out an installation's rooms
// before its devices are actually mounted — an expected, if imperfect,
// starting state. A meter point that once had an active meter and now
// shows a gap before the next one is an Error instead: a swap is recorded
// once both ends are known, not the moment the old meter is physically
// pulled, so a saved gap means the removal and the next installation were
// entered inconsistently, not that time genuinely passed on-site.
type Diagnostics struct {
	Errors   []string
	Warnings []string
}

// OK reports whether md may be saved.
func (d Diagnostics) OK() bool { return len(d.Errors) == 0 }

var meterNumberPattern = regexp.MustCompile(`^\d{8}$`)

// Validate checks a MasterData value against STAMM-02 and STAMM-05.
func Validate(md MasterData) Diagnostics {
	var d Diagnostics

	units := make(map[string]Unit, len(md.Units))
	for _, u := range md.Units {
		if _, dup := units[u.ID]; dup {
			d.Errors = append(d.Errors, fmt.Sprintf("Wohnung „%s“ gibt es zweimal", u.ID))
		}
		units[u.ID] = u
	}

	meterPointsByID := make(map[string]MeterPoint, len(md.MeterPoints))
	metersByPoint := make(map[string][]Meter)
	for _, mp := range md.MeterPoints {
		if _, dup := meterPointsByID[mp.ID]; dup {
			d.Errors = append(d.Errors, fmt.Sprintf("Zählerplatz „%s“ gibt es zweimal", mp.ID))
		}
		meterPointsByID[mp.ID] = mp
		if !mp.Kind.Known() {
			d.Errors = append(d.Errors, fmt.Sprintf("Zählerplatz „%s“: unbekannte Zählerart %d", mp.ID, int(mp.Kind)))
		}
		// An empty UnitID is a house meter, not a mistake: it belongs to
		// no rentable unit and appears in no tenant's consumption
		// information. Only a unit that was named and does not exist is
		// an error.
		if mp.UnitID != "" {
			if _, ok := units[mp.UnitID]; !ok {
				d.Errors = append(d.Errors, fmt.Sprintf("Zählerplatz „%s“: Die Wohnung „%s“ gibt es nicht", mp.ID, mp.UnitID))
			}
		}
	}

	// Access grants were the one cross-reference nothing checked. A grant
	// pointing at a unit that was renamed or deleted does no visible
	// damage — the tenant simply sees nothing — which is precisely why it
	// would have gone unnoticed for as long as it took someone to
	// complain.
	seenTokens := make(map[string]bool, len(md.Accesses))
	for _, a := range md.Accesses {
		label := a.UnitID
		if label == "" {
			label = "ohne Angabe"
		}
		if a.Token == "" {
			d.Errors = append(d.Errors, fmt.Sprintf("Mieter von „%s“: Der Zugangscode fehlt", label))
			continue
		}
		if seenTokens[a.Token] {
			d.Errors = append(d.Errors, fmt.Sprintf("Mieter von „%s“: Den Zugangscode gibt es zweimal", label))
		}
		seenTokens[a.Token] = true
		if _, ok := units[a.UnitID]; !ok {
			d.Errors = append(d.Errors, fmt.Sprintf("Mieter mit Zugangscode %s: Die Wohnung „%s“ gibt es nicht", shortToken(a.Token), a.UnitID))
		}
		if a.End != nil && a.End.Before(a.Start) {
			d.Errors = append(d.Errors, fmt.Sprintf("Mieter von „%s“: Das Ende (%s) liegt vor dem Beginn (%s)", label, germanDay(*a.End), germanDay(a.Start)))
		}
	}

	meterNumbers := make(map[string]string) // number -> meter point ID it was first seen at
	for _, m := range md.Meters {
		if !meterNumberPattern.MatchString(m.Number) {
			d.Errors = append(d.Errors, fmt.Sprintf("Zähler „%s“: Die Nummer muss genau 8 Ziffern haben", m.Number))
		} else if firstPoint, seen := meterNumbers[m.Number]; seen && firstPoint != m.MeterPointID {
			d.Errors = append(d.Errors, fmt.Sprintf("Zähler „%s“ ist an zwei Zählerplätzen eingetragen, „%s“ und „%s“", m.Number, firstPoint, m.MeterPointID))
		} else {
			meterNumbers[m.Number] = m.MeterPointID
		}

		if _, ok := meterPointsByID[m.MeterPointID]; !ok {
			d.Errors = append(d.Errors, fmt.Sprintf("Zähler „%s“: Den Zählerplatz „%s“ gibt es nicht", m.Number, m.MeterPointID))
		}
		if (m.RemovedAt != nil) != (m.EndReading != nil) {
			d.Errors = append(d.Errors, fmt.Sprintf("Zähler „%s“: Ausbaudatum und Endstand gehören zusammen, eines davon fehlt", m.Number))
		}
		if m.FreezeMonth != 0 && (m.FreezeMonth < 1 || m.FreezeMonth > 12) {
			d.Errors = append(d.Errors, fmt.Sprintf("Zähler „%s“: Der Stichtagsmonat muss zwischen 1 und 12 liegen", m.Number))
		}

		metersByPoint[m.MeterPointID] = append(metersByPoint[m.MeterPointID], m)
	}

	for _, u := range md.Units {
		hasMeterPoint := false
		for _, mp := range md.MeterPoints {
			if mp.UnitID == u.ID {
				hasMeterPoint = true
				break
			}
		}
		if hasMeterPoint && u.AreaM2 <= 0 {
			d.Errors = append(d.Errors, fmt.Sprintf("Wohnung „%s“: Die Wohnfläche muss größer als 0 sein", u.ID))
		}
	}

	for _, mp := range md.MeterPoints {
		meters := metersByPoint[mp.ID]
		if len(meters) == 0 {
			// A warning, not an error (STAMM-02): a meter point with no
			// meter is a normal intermediate state — the operator lays out
			// the installation's rooms first and fills in device numbers
			// and keys as the devices are actually mounted, and a meter
			// point sits empty between a removal and its replacement.
			// Everything downstream treats such a point as having no
			// readings rather than assuming one exists.
			d.Warnings = append(d.Warnings, fmt.Sprintf("Zählerplatz „%s“ hat keinen Zähler", mp.ID))
			continue
		}
		sortMetersByInstall(meters)

		for i, m := range meters {
			if i == 0 {
				continue
			}
			prev := meters[i-1]
			// Strictly sequential: the previous meter must be fully closed
			// off (removal date and end reading) before the next one's
			// installation, with no overlap.
			switch {
			case prev.RemovedAt == nil:
				d.Errors = append(d.Errors, fmt.Sprintf(
					"Zählerplatz „%s“: Zähler „%s“ hat kein Ausbaudatum, obwohl danach Zähler „%s“ eingebaut wurde",
					mp.ID, prev.Number, m.Number))
			case m.InstalledAt.Before(*prev.RemovedAt):
				d.Errors = append(d.Errors, fmt.Sprintf(
					"Zählerplatz „%s“: Zähler „%s“ ist eingebaut, bevor Zähler „%s“ ausgebaut ist",
					mp.ID, m.Number, prev.Number))
			case prev.RemovedAt.Before(m.InstalledAt):
				d.Errors = append(d.Errors, fmt.Sprintf(
					"Zählerplatz „%s“: Zwischen dem Ausbau von Zähler „%s“ (%s) und dem Einbau von Zähler „%s“ (%s) ist eine Lücke",
					mp.ID, prev.Number, germanDay(*prev.RemovedAt), m.Number, germanDay(m.InstalledAt)))
			}
		}
	}

	return d
}

// germanDay is a day the way the pages write it
func germanDay(d telegram.Day) string {
	t, err := time.Parse(time.DateOnly, string(d))
	if err != nil {
		return string(d)
	}
	return t.Format("02.01.2006")
}

// shortToken names an access in a message without printing the token
// itself: it is a credential, and validation messages end up on screen
// and in the operator's log (SZ-4).
func shortToken(token string) string {
	if len(token) <= 4 {
		return "…"
	}
	return "…" + token[len(token)-4:]
}
