package httpapi

import (
	"os"
	"strings"
	"testing"

	"mikvoc/internal/routeros"
)

func TestProfilesTemplateHasMikhmonFields(t *testing.T) {
	b, err := os.ReadFile("../../web/templates/pages/profiles.html")
	if err != nil {
		t.Fatal(err)
	}
	html := string(b)
	for _, field := range []string{
		`name="address_pool"`,
		`name="shared_users"`,
		`name="rate_limit"`,
		`name="expired_mode"`,
		`name="validity"`,
		`name="grace_period"`,
		`name="price"`,
		`name="sprice"`,
		`name="lock_mac"`,
		`name="parent_queue"`,
		`value="notice_record"`,
	} {
		if !strings.Contains(html, field) {
			t.Errorf("missing Mikhmon profile field %s", field)
		}
	}
}

func TestProfileVoucherPricePrefersMikhmonSellingPrice(t *testing.T) {
	p := routeros.HotspotUserProfile{Price: "2000", SellingPrice: "3000"}
	if got := profileVoucherPrice(p); got != "3000" {
		t.Fatalf("got %q", got)
	}
	p.SellingPrice = "0"
	if got := profileVoucherPrice(p); got != "2000" {
		t.Fatalf("fallback got %q", got)
	}
}

func TestProfileScriptPriceAndGraceValidation(t *testing.T) {
	for _, tc := range []struct {
		name string
		fn   func(string) bool
		bad  []string
		good []string
	}{
		{
			name: "price",
			fn:   validProfileScriptNumber,
			bad:  []string{"-1", "1.5", "1\n/system reboot", "1; /system reboot"},
			good: []string{"", "0", "2000", "999999"},
		},
		{
			name: "grace",
			fn:   validProfileScriptDuration,
			bad:  []string{"0m", "-1m", "5x", "5m\n/system reboot", "5m; /system reboot"},
			good: []string{"", "5m", "30s", "2h", "1d", "1w"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, value := range tc.bad {
				if tc.fn(value) {
					t.Errorf("accepted unsafe value %q", value)
				}
			}
			for _, value := range tc.good {
				if !tc.fn(value) {
					t.Errorf("rejected valid value %q", value)
				}
			}
		})
	}
}
