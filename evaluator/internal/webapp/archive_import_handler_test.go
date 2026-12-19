package webapp

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"selbst-ableser/internal/archive"
	"selbst-ableser/internal/telegram"
)

func buildImportUpload(t *testing.T, csrfToken string, dbPath string) (*bytes.Buffer, string) {
	t.Helper()
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	if err := w.WriteField("csrf_token", csrfToken); err != nil {
		t.Fatal(err)
	}
	part, err := w.CreateFormFile("file", "backup.db")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(raw); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return &body, w.FormDataContentType()
}

func TestArchiveImportInsertsEntriesFromUpload(t *testing.T) {
	app, _ := newTestApp(t)

	sourcePath := filepath.Join(t.TempDir(), "backup.db")
	source, err := archive.OpenStore(sourcePath)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	day, err := telegram.ParseDay("2025-03-01")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := source.InsertHistorical(archive.Entry{MeterID: "90000099", Day: day, RawHex: "aabbcc"}); err != nil {
		t.Fatal(err)
	}
	source.Close()

	srv := httptest.NewServer(app.Routes())
	defer srv.Close()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	loginAsOperator(t, client, srv.URL)
	sess := lookupSession(t, app, jar, srv.URL)

	body, contentType := buildImportUpload(t, sess.CSRFToken, sourcePath)
	resp, err := client.Post(srv.URL+"/operator/archive/import", contentType, body)
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	respBody := string(raw)
	if !strings.Contains(respBody, "1 neu eingefügt") {
		t.Errorf("expected the import report to show 1 inserted entry, got: %s", respBody)
	}

	entry, found, err := app.Store.Get("90000099", day)
	if err != nil || !found {
		t.Fatalf("imported entry not found in the live archive: found=%v err=%v", found, err)
	}
	if entry.RawHex != "aabbcc" {
		t.Errorf("RawHex = %q, want aabbcc", entry.RawHex)
	}
}

func TestArchiveImportReportsConflictsWithoutOverwriting(t *testing.T) {
	app, _ := newTestApp(t)

	day, err := telegram.ParseDay("2025-03-01")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.Store.InsertHistorical(archive.Entry{MeterID: "90000099", Day: day, RawHex: "original"}); err != nil {
		t.Fatal(err)
	}

	sourcePath := filepath.Join(t.TempDir(), "backup.db")
	source, err := archive.OpenStore(sourcePath)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	if _, err := source.InsertHistorical(archive.Entry{MeterID: "90000099", Day: day, RawHex: "conflicting"}); err != nil {
		t.Fatal(err)
	}
	source.Close()

	srv := httptest.NewServer(app.Routes())
	defer srv.Close()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	loginAsOperator(t, client, srv.URL)
	sess := lookupSession(t, app, jar, srv.URL)

	body, contentType := buildImportUpload(t, sess.CSRFToken, sourcePath)
	resp, err := client.Post(srv.URL+"/operator/archive/import", contentType, body)
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	respBody := string(raw)
	if !strings.Contains(respBody, "Konflikt") {
		t.Errorf("expected the conflict to be reported, got: %s", respBody)
	}

	entry, _, err := app.Store.Get("90000099", day)
	if err != nil {
		t.Fatal(err)
	}
	if entry.RawHex != "original" {
		t.Errorf("existing entry was overwritten: RawHex = %q, want %q", entry.RawHex, "original")
	}
}

func TestArchiveImportRejectsBadFileWithoutCrashing(t *testing.T) {
	app, _ := newTestApp(t)

	badPath := filepath.Join(t.TempDir(), "not-a-database.db")
	if err := os.WriteFile(badPath, []byte("not sqlite"), 0o644); err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(app.Routes())
	defer srv.Close()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	loginAsOperator(t, client, srv.URL)
	sess := lookupSession(t, app, jar, srv.URL)

	body, contentType := buildImportUpload(t, sess.CSRFToken, badPath)
	resp, err := client.Post(srv.URL+"/operator/archive/import", contentType, body)
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want 200 with an inline error message", resp.StatusCode)
	}
	raw, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(raw), "weder eine Archiv-Datenbank") {
		t.Errorf("expected the invalid-file error message, got: %s", string(raw))
	}
}

func TestArchiveImportRequiresLogin(t *testing.T) {
	app, _ := newTestApp(t)
	srv := httptest.NewServer(app.Routes())
	defer srv.Close()

	resp, err := http.Post(srv.URL+"/operator/archive/import", "multipart/form-data", strings.NewReader(""))
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer resp.Body.Close()
	if resp.Request.URL.Path != "/login" {
		t.Errorf("expected a redirect to /login, ended up at %s", resp.Request.URL.Path)
	}
}

// A funk-ableser's backup.bin goes through the same form; a broken one says what is wrong with it
func TestArchiveImportTakesBackupBin(t *testing.T) {
	app, _ := newTestApp(t)
	srv := httptest.NewServer(app.Routes())
	defer srv.Close()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	loginAsOperator(t, client, srv.URL)
	sess := lookupSession(t, app, jar, srv.URL)

	telegramOfMeter := "\x0e\x44\x2d\x2c\x78\x56\x34\x12\x01\x07\x7a\x01\x00\x00\x00"
	good := "FABK\x01\x00\x01\x00" + // one entry: month, 2026-09-21 as Unix time, offset, RSSI, length
		"\x00\x00\x00\x00" + "\x80\x3f\xb1\x6a" + "\x00\x00\x00\x00" + "\xb9\xff" + "\x0f\x00" + telegramOfMeter
	for _, c := range []struct{ name, content, want string }{
		{"damaged", good[:len(good)-1], "unvollständig oder beschädigt"},
		{"newer", strings.Replace(good, "\x01", "\x02", 1), "neueren Firmware"},
		{"something else", "nope", "Backup des funk-ableser (.bin)"},
		{"good", good, "1 neu eingefügt"},
	} {
		path := filepath.Join(t.TempDir(), "backup.bin")
		if err := os.WriteFile(path, []byte(c.content), 0o600); err != nil {
			t.Fatal(err)
		}
		body, contentType := buildImportUpload(t, sess.CSRFToken, path)
		resp, err := client.Post(srv.URL+"/operator/archive/import", contentType, body)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if !strings.Contains(string(raw), c.want) {
			t.Errorf("%s: answer lacks %q", c.name, c.want)
		}
	}
	if d, found, err := app.Store.LastSeen("12345678"); err != nil || !found {
		t.Errorf("not archived: %v %v", d, err)
	}
}
