package httpapi

import (
	"net/http"
	"strings"

	"mikvoc/internal/routeros"
)

// HandleVoucherPreview renders sample vouchers so operators can check a print
// template without generating real users.
func (a *App) HandleVoucherPreview(w http.ResponseWriter, r *http.Request) {
	routerName := "MikroTik Hotspot"
	savedTmpl := ""
	settings := map[string]string{}
	routerID := sessionRouterID(r)
	if rt := a.routerFor(r); rt != nil {
		routerName = rt.Name
		savedTmpl = rt.VoucherTemplate
	}
	if a.Template != nil {
		settings = a.Template.Settings(routerID)
	}

	// Allow live preview of unsaved custom CSS/HTML from the template editor.
	if customCSS := r.FormValue("custom_css"); customCSS != "" {
		settings["tpl_custom_voucher_css"] = customCSS
	}
	if customHTML := r.FormValue("custom_html"); customHTML != "" {
		settings["tpl_custom_voucher_html"] = customHTML
	}

	queryTmpl := strings.TrimSpace(r.URL.Query().Get("template"))
	if queryTmpl == "" {
		queryTmpl = strings.TrimSpace(r.FormValue("template"))
	}
	tmplID := voucherTemplateID(queryTmpl, r.URL.Query().Get("small"), savedTmpl, true)

	qrParam := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("qr")))
	if qrParam == "" {
		qrParam = strings.ToLower(strings.TrimSpace(r.FormValue("qr")))
	}
	withQR := qrParam == "" || qrParam == "yes" || qrParam == "1" || qrParam == "true" || qrParam == "on"

	sampleUsers := []routeros.HotspotUser{
		{ID: "*1", Name: "vc-4821", Password: "vc-4821", Profile: "1 Jam Unlimited", Comment: "preview-sample"},
		{ID: "*2", Name: "vc-4822", Password: "vc-4822", Profile: "3 Jam Hemat", Comment: "preview-sample"},
		{ID: "*3", Name: "usr-7731", Password: "pass88", Profile: "1 Hari Penuh", Comment: "preview-sample"},
		{ID: "*4", Name: "usr-7732", Password: "pass99", Profile: "1 Bulan Member", Comment: "preview-sample"},
	}
	profileMeta := map[string]voucherProfileMeta{
		"1 Jam Unlimited": {Price: "3000", Validity: "1 Jam"},
		"3 Jam Hemat":     {Price: "5000", Validity: "3 Jam"},
		"1 Hari Penuh":    {Price: "10000", Validity: "24 Jam"},
		"1 Bulan Member":  {Price: "50000", Validity: "30 Hari"},
	}

	html := generateVoucherPreviewHTML(tmplID, settings, routerName, sampleUsers, profileMeta, withQR)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Frame-Options", "SAMEORIGIN")
	w.Write([]byte(html))
}
