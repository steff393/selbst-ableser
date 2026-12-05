package webapp

import (
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"selbst-ableser/internal/archive"
	"selbst-ableser/internal/masterdata"
)

// uviMonthTestApp is one unit with one heat cost allocator and a tenant,
// readings on the given days, "today" at now
func uviMonthTestApp(t *testing.T, now string, readings map[string]int64) (*App, *httptest.Server) {
	t.Helper()
	app, mdPath := newTestApp(t)
	app.Now = func() time.Time { return mustDayTimeT(t, now) }

	key := [16]byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}
	md := masterdata.MasterData{
		Units: []masterdata.Unit{{ID: "u1", Name: "Wohnung A", AreaM2: 50}},
		MeterPoints: []masterdata.MeterPoint{
			{ID: "mp1", UnitID: "u1", Room: "Wohnzimmer", Kind: masterdata.KindHeatCostAllocator},
		},
		Meters: []masterdata.Meter{
			{Number: "90000001", MeterPointID: "mp1", AESKey: key, InstalledAt: mustDayT(t, "2024-01-01")},
		},
		Accesses: []masterdata.Access{
			{Token: "AAAA-BBBB-CCCC", UnitID: "u1", Start: mustDayT(t, "2020-01-01")},
		},
	}
	if err := masterdata.Save(mdPath, md, testPassword); err != nil {
		t.Fatalf("Save: %v", err)
	}
	for day, value := range readings {
		rawHex := buildEncryptedTelegramHexForExportTest(t, key, value)
		if _, err := app.Store.InsertHistorical(archive.Entry{MeterID: "90000001", Day: mustDayT(t, day), RawHex: rawHex}); err != nil {
			t.Fatalf("InsertHistorical: %v", err)
		}
	}
	if err := app.Vault.Unlock(mdPath, testPassword); err != nil {
		t.Fatalf("Unlock: %v", err)
	}
	srv := httptest.NewServer(app.Routes())
	t.Cleanup(srv.Close)
	return app, srv
}

func tenantClient(t *testing.T, srv *httptest.Server) *http.Client {
	t.Helper()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	resp, err := client.PostForm(srv.URL+"/login", url.Values{"credential": {"aaaa-bbbb-cccc"}})
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	resp.Body.Close()
	return client
}

func getBody(t *testing.T, client *http.Client, u string) string {
	t.Helper()
	resp, err := client.Get(u)
	if err != nil {
		t.Fatalf("GET %s: %v", u, err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return string(body)
}

// On the month's last day the archive holds the day before (the collector
// sends a day once it is over), and the closing reading's backward search
// would find it: the running month must not reach a tenant, by default or
// by URL, and an operator sees it only marked provisional.
func TestUVIRunningMonthOnlyForOperatorAndProvisional(t *testing.T) {
	app, srv := uviMonthTestApp(t, "2026-11-30", map[string]int64{
		"2026-09-30": 50, "2026-10-31": 100, "2026-11-29": 130,
	})

	tenant := tenantClient(t, srv)
	for _, path := range []string{"/uvi", "/uvi?month=2026-11"} {
		body := getBody(t, tenant, srv.URL+path)
		if strings.Contains(body, "November 2026") || !strings.Contains(body, "Oktober 2026") {
			t.Errorf("tenant %s: expected Oktober 2026, the last completed month, got: %s", path, body)
		}
		if strings.Contains(body, "Vorläufig") {
			t.Errorf("tenant %s: a completed month is not provisional", path)
		}
		if strings.Contains(body, `aria-label="Folgemonat"`) {
			t.Errorf("tenant %s: no step forward into the running month", path)
		}
	}

	operator, _ := operatorClient(t, app)
	for _, path := range []string{"/uvi", "/uvi?unit=u1"} {
		body := getBody(t, operator, srv.URL+path)
		if !strings.Contains(body, "Oktober 2026") || strings.Contains(body, "Vorläufig") {
			t.Errorf("operator %s: expected to land on Oktober 2026, not provisional, got: %s", path, body)
		}
	}
	for _, path := range []string{"/uvi?month=2026-11", "/uvi?month=2026-11&unit=u1"} {
		body := getBody(t, operator, srv.URL+path)
		if !strings.Contains(body, "Vorläufig: November 2026") || !strings.Contains(body, "Daten bis 29.11.2026") {
			t.Errorf("operator %s: expected the running month marked provisional, got: %s", path, body)
		}
	}
}

// The running month stays out of a tenant's year chart too, while their
// page shows a completed month of the same year.
func TestUVITenantChartLeavesOutRunningMonth(t *testing.T) {
	app, srv := uviMonthTestApp(t, "2026-12-30", map[string]int64{
		"2026-10-31": 100, "2026-11-30": 130, "2026-12-29": 150,
	})

	body := getBody(t, tenantClient(t, srv), srv.URL+"/uvi")
	if !strings.Contains(body, "November 2026") {
		t.Fatalf("tenant: expected November 2026, got: %s", body)
	}
	if !strings.Contains(body, `"month":"2026-12","value":0,"found":false`) {
		t.Errorf("tenant: the chart must not show December 2026, got: %s", body)
	}

	operator, _ := operatorClient(t, app)
	body = getBody(t, operator, srv.URL+"/uvi?month=2026-11&unit=u1")
	if strings.Contains(body, `"month":"2026-12","value":0,"found":false`) {
		t.Errorf("operator: the chart should still show December 2026, got: %s", body)
	}
}

// The readings table leads from the meter's display to the figure above:
// the raw reading, the month's raw consumption, the meter's factor and the
// consumption weighted by it.
func TestUVIReadingsShowFactorAndWeightedConsumption(t *testing.T) {
	for _, compact := range []bool{false, true} {
		app, mdPath := newTestApp(t)
		app.Now = func() time.Time { return mustDayTimeT(t, "2026-12-01") }
		key := [16]byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}
		md := masterdata.MasterData{
			Building: masterdata.Building{UVICompact: compact},
			Units:    []masterdata.Unit{{ID: "u1", Name: "Wohnung A", AreaM2: 50}},
			MeterPoints: []masterdata.MeterPoint{
				{ID: "mp1", UnitID: "u1", Room: "Wohnzimmer", Kind: masterdata.KindHeatCostAllocator},
			},
			Meters: []masterdata.Meter{
				{Number: "90000001", MeterPointID: "mp1", AESKey: key, InstalledAt: mustDayT(t, "2024-01-01"), Factor: 0.75},
			},
			Accesses: []masterdata.Access{
				{Token: "AAAA-BBBB-CCCC", UnitID: "u1", Start: mustDayT(t, "2020-01-01")},
			},
		}
		if err := masterdata.Save(mdPath, md, testPassword); err != nil {
			t.Fatalf("Save: %v", err)
		}
		for day, value := range map[string]int64{"2026-10-31": 100, "2026-11-30": 140} {
			rawHex := buildEncryptedTelegramHexForExportTest(t, key, value)
			if _, err := app.Store.InsertHistorical(archive.Entry{MeterID: "90000001", Day: mustDayT(t, day), RawHex: rawHex}); err != nil {
				t.Fatalf("InsertHistorical: %v", err)
			}
		}
		if err := app.Vault.Unlock(mdPath, testPassword); err != nil {
			t.Fatalf("Unlock: %v", err)
		}
		srv := httptest.NewServer(app.Routes())
		defer srv.Close()

		body := getBody(t, tenantClient(t, srv), srv.URL+"/uvi")
		for _, want := range []string{
			"<th>Typ / Raum</th><th>Zähler</th><th>Stand</th><th>Differenz</th><th>Faktor</th><th>Verbrauch</th>",
			`<td class="uvr-what">Heizung<span class="uvr-sub">Wohnzimmer</span></td>`,
			`<td data-label="Stand">140 Einheiten<span class="uvr-sub">30.11.2026</span></td>`,
			`<td data-label="Differenz">40 Einheiten</td>`, `<td data-label="Faktor">0,75</td>`,
			`<td data-label="Verbrauch">30 Einheiten</td>`} {
			if !strings.Contains(body, want) {
				t.Errorf("compact=%v: readings table lacks %q", compact, want)
			}
		}
		if strings.Contains(body, "davor") {
			t.Errorf("compact=%v: the prior reading's columns are gone", compact)
		}
	}
}

// The UVI writes decimals with a comma: water in m³, the comparison per m²,
// a factor and the area.
func TestUVIDecimalComma(t *testing.T) {
	for _, c := range []struct{ got, want string }{
		{consumptionLabel(masterdata.KindColdWater, int64(1234567)), "1234,567"},
		{consumptionLabel(masterdata.KindHotWater, 125.0), "0,125"},
		{consumptionLabel(masterdata.KindHeatCostAllocator, 140.0), "140"},
		{factorLabel(0.75), "0,75"},
		{templateFuncs["number"].(func(float64) string)(52.5), "52,5"},
		{decimalComma("1.2 statt 1.0 kWh/m²"), "1,2 statt 1,0 kWh/m²"},
	} {
		if c.got != c.want {
			t.Errorf("got %q, want %q", c.got, c.want)
		}
	}
}
