package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestVoucherPreviewRendersSamplesWithoutPrintDialog(t *testing.T) {
	app := &App{}
	rec := httptest.NewRecorder()
	app.HandleVoucherPreview(rec, httptest.NewRequest(http.MethodGet, "/template/voucher-preview?template=classic&qr=yes", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %q", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if strings.Contains(body, `onload="window.print()"`) {
		t.Fatal("preview must not auto-open the print dialog")
	}
	if !strings.Contains(body, "vc-4821") {
		t.Fatal("preview should render sample vouchers")
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Fatalf("Content-Type = %q", ct)
	}
}

func TestVoucherPreviewRejectsNothingButHonoursTemplateQuery(t *testing.T) {
	app := &App{}
	rec := httptest.NewRecorder()
	app.HandleVoucherPreview(rec, httptest.NewRequest(http.MethodGet, "/template/voucher-preview?template=thermal&small=yes", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "thermal") && !strings.Contains(rec.Body.String(), "180px") {
		t.Fatalf("expected thermal template markers, body %q", rec.Body.String())
	}
}
