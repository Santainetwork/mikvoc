package service

import (
	"path/filepath"
	"testing"

	"mikvoc/internal/database"
)

func bulkTestDB(t *testing.T) {
	t.Helper()
	old := database.DB
	path := filepath.Join(t.TempDir(), "mikvoc.db")
	if err := database.Init(path, "test-secret"); err != nil {
		t.Fatalf("init db: %v", err)
	}
	t.Cleanup(func() {
		if database.DB != nil {
			_ = database.DB.Close()
		}
		database.DB = old
	})
}

func bulkAddRouter(t *testing.T, name string) int {
	t.Helper()
	r := &database.Router{Name: name, IP: "10.0.0.1", Port: "8728", Username: "admin", Password: "x"}
	if err := database.SaveRouter(r); err != nil {
		t.Fatalf("save router: %v", err)
	}
	return r.ID
}

func routerSettingValue(t *testing.T, routerID int, key string) (string, bool) {
	t.Helper()
	var v string
	err := database.DB.QueryRow(`SELECT value FROM router_settings WHERE router_id=? AND key=?`, routerID, key).Scan(&v)
	if err != nil {
		return "", false
	}
	return v, true
}

func TestBulkAssetUpdateAtomic(t *testing.T) {
	bulkTestDB(t)
	r1 := bulkAddRouter(t, "r1")
	r2 := bulkAddRouter(t, "r2")
	if err := database.SetRouterSetting(r1, "tpl_app_name", "keep-me"); err != nil {
		t.Fatal(err)
	}
	if err := database.SetRouterSetting(r2, "tpl_logo_url", "old-logo"); err != nil {
		t.Fatal(err)
	}

	svc := NewBulkOperations()
	res, err := svc.BulkAssetUpdate([]int{r1, r2}, "https://cdn.test/logo.png", "https://cdn.test/bg.png")
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if res.RolledBack || res.SuccessCount != 2 || res.FailureCount != 0 {
		t.Fatalf("bad result: %+v", res)
	}
	for _, id := range []int{r1, r2} {
		if v, ok := routerSettingValue(t, id, "tpl_logo_url"); !ok || v != "https://cdn.test/logo.png" {
			t.Fatalf("router %d logo = %q ok=%v", id, v, ok)
		}
		if v, ok := routerSettingValue(t, id, "tpl_bg_image"); !ok || v != "https://cdn.test/bg.png" {
			t.Fatalf("router %d bg = %q ok=%v", id, v, ok)
		}
	}
	if v, ok := routerSettingValue(t, r1, "tpl_app_name"); !ok || v != "keep-me" {
		t.Fatalf("unrelated setting changed: %q ok=%v", v, ok)
	}
	if v, ok := routerSettingValue(t, r1, "tpl_custom_assets_zip"); ok {
		t.Fatalf("unexpected assets key written: %q", v)
	}
}

func TestBulkAssetUpdateMissingRouterNoWrites(t *testing.T) {
	bulkTestDB(t)
	r1 := bulkAddRouter(t, "r1")
	svc := NewBulkOperations()
	res, err := svc.BulkAssetUpdate([]int{r1, 9999}, "https://cdn.test/logo.png", "")
	if err == nil {
		t.Fatal("expected error for missing router")
	}
	if !res.RolledBack || res.FailureCount == 0 {
		t.Fatalf("expected RolledBack with failure: %+v", res)
	}
	foundMissing := false
	for _, r := range res.Results {
		if r.RouterID == 9999 && r.Error != "" {
			foundMissing = true
		}
	}
	if !foundMissing {
		t.Fatalf("missing id not identified: %+v", res.Results)
	}
	if _, ok := routerSettingValue(t, r1, "tpl_logo_url"); ok {
		t.Fatal("write leaked to valid router despite abort")
	}
}

func TestBulkAssetUpdateInvalidID(t *testing.T) {
	bulkTestDB(t)
	r1 := bulkAddRouter(t, "r1")
	svc := NewBulkOperations()
	res, err := svc.BulkAssetUpdate([]int{r1, -3}, "https://cdn.test/logo.png", "")
	if err == nil {
		t.Fatal("expected error for invalid id")
	}
	if !res.RolledBack || res.FailureCount == 0 {
		t.Fatalf("expected RolledBack: %+v", res)
	}
	if _, ok := routerSettingValue(t, r1, "tpl_logo_url"); ok {
		t.Fatal("write leaked despite invalid id")
	}
}

func TestBulkAssetDeleteLogoOnly(t *testing.T) {
	bulkTestDB(t)
	r1 := bulkAddRouter(t, "r1")
	seed := map[string]string{
		"tpl_logo_url":          "logo.png",
		"tpl_bg_image":          "bg.png",
		"tpl_app_name":          "unrelated",
		"tpl_custom_assets_zip": "zip",
	}
	for k, v := range seed {
		if err := database.SetRouterSetting(r1, k, v); err != nil {
			t.Fatal(err)
		}
	}
	svc := NewBulkOperations()
	res, err := svc.BulkAssetDelete([]int{r1}, "logo")
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	if res.RolledBack || res.SuccessCount != 1 {
		t.Fatalf("bad result: %+v", res)
	}
	if _, ok := routerSettingValue(t, r1, "tpl_logo_url"); ok {
		t.Fatal("tpl_logo_url should be deleted")
	}
	for k, want := range map[string]string{"tpl_bg_image": "bg.png", "tpl_app_name": "unrelated", "tpl_custom_assets_zip": "zip"} {
		if v, ok := routerSettingValue(t, r1, k); !ok || v != want {
			t.Fatalf("key %s = %q ok=%v, want %q", k, v, ok, want)
		}
	}
}

func TestBulkAssetDeleteAssets(t *testing.T) {
	bulkTestDB(t)
	r1 := bulkAddRouter(t, "r1")
	for k, v := range map[string]string{
		"tpl_custom_assets_zip":      "zip",
		"tpl_custom_assets_manifest": "m.txt",
		"tpl_logo_url":               "logo.png",
	} {
		if err := database.SetRouterSetting(r1, k, v); err != nil {
			t.Fatal(err)
		}
	}
	svc := NewBulkOperations()
	if _, err := svc.BulkAssetDelete([]int{r1}, "assets"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	for _, k := range []string{"tpl_custom_assets_zip", "tpl_custom_assets_manifest"} {
		if _, ok := routerSettingValue(t, r1, k); ok {
			t.Fatalf("key %s should be deleted", k)
		}
	}
	if v, ok := routerSettingValue(t, r1, "tpl_logo_url"); !ok || v != "logo.png" {
		t.Fatalf("logo should be untouched: %q ok=%v", v, ok)
	}
}

func TestBulkAssetDeleteInvalidType(t *testing.T) {
	bulkTestDB(t)
	r1 := bulkAddRouter(t, "r1")
	if err := database.SetRouterSetting(r1, "tpl_logo_url", "logo.png"); err != nil {
		t.Fatal(err)
	}
	svc := NewBulkOperations()
	res, err := svc.BulkAssetDelete([]int{r1}, "bogus")
	if err == nil {
		t.Fatal("expected error for invalid asset type")
	}
	if !res.RolledBack {
		t.Fatal("expected RolledBack on validation failure")
	}
	if v, ok := routerSettingValue(t, r1, "tpl_logo_url"); !ok || v != "logo.png" {
		t.Fatal("invalid type must not write anything")
	}
}

func TestBulkAssetDuplicateIDs(t *testing.T) {
	bulkTestDB(t)
	r1 := bulkAddRouter(t, "r1")
	svc := NewBulkOperations()
	res, err := svc.BulkAssetUpdate([]int{r1, r1, r1}, "https://cdn.test/logo.png", "")
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if res.SuccessCount != 1 || len(res.Results) != 1 {
		t.Fatalf("expected 1 result for unique id: %+v", res)
	}
}

func TestBulkAssetEmptyInputs(t *testing.T) {
	bulkTestDB(t)
	svc := NewBulkOperations()
	res, err := svc.BulkAssetUpdate(nil, "https://cdn.test/logo.png", "")
	if err != nil || res.SuccessCount != 0 || len(res.Results) != 0 {
		t.Fatalf("no ids should be no-op: %+v err=%v", res, err)
	}
	r1 := bulkAddRouter(t, "r1")
	res, err = svc.BulkAssetUpdate([]int{r1}, "", "")
	if err != nil || res.SuccessCount != 0 || res.RolledBack {
		t.Fatalf("empty values should be no-op success: %+v err=%v", res, err)
	}
	if _, ok := routerSettingValue(t, r1, "tpl_logo_url"); ok {
		t.Fatal("no-op must not write")
	}
}

func TestBulkAssetUpdateURLValidation(t *testing.T) {
	bulkTestDB(t)
	svc := NewBulkOperations()
	cases := []struct {
		name string
		logo string
		bg   string
		ok   bool
	}{
		{"https", "https://cdn.test/logo.png", "", true},
		{"http", "http://cdn.test/logo.png", "", true},
		{"data", "data:image/png;base64,iVBORw0KGgo=", "", false},
		{"javascript", "javascript:alert(1)", "", false},
		{"protocol-relative", "//example.com/logo.png", "", false},
		{"relative", "/static/logo.png", "", false},
		{"malformed", "http://exa mple.com/logo.png", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := bulkAddRouter(t, "r-"+tc.name)
			res, err := svc.BulkAssetUpdate([]int{r}, tc.logo, tc.bg)
			if tc.ok {
				if err != nil || res.RolledBack {
					t.Fatalf("want accept, got err=%v res=%+v", err, res)
				}
				return
			}
			if err == nil || !res.RolledBack {
				t.Fatalf("want reject, got err=%v res=%+v", err, res)
			}
			if _, ok := routerSettingValue(t, r, "tpl_logo_url"); ok {
				t.Fatal("invalid URL must not write")
			}
		})
	}
}

func TestBulkAssetUpdateInvalidBgKeepsLogo(t *testing.T) {
	bulkTestDB(t)
	r1 := bulkAddRouter(t, "r1")
	svc := NewBulkOperations()
	res, err := svc.BulkAssetUpdate([]int{r1}, "https://cdn.test/logo.png", "javascript:alert(1)")
	if err == nil || !res.RolledBack {
		t.Fatalf("want reject, got err=%v res=%+v", err, res)
	}
	if _, ok := routerSettingValue(t, r1, "tpl_logo_url"); ok {
		t.Fatal("valid logo must not be written when bg invalid")
	}
	if _, ok := routerSettingValue(t, r1, "tpl_bg_image"); ok {
		t.Fatal("invalid bg must not be written")
	}
}

func TestBulkAssetNilDB(t *testing.T) {
	old := database.DB
	database.DB = nil
	t.Cleanup(func() { database.DB = old })
	svc := NewBulkOperations()
	if _, err := svc.BulkAssetUpdate([]int{1}, "https://cdn.test/logo.png", ""); err == nil {
		t.Fatal("expected error with nil DB")
	}
	if _, err := svc.BulkAssetDelete([]int{1}, "logo"); err == nil {
		t.Fatal("expected error with nil DB")
	}
}
