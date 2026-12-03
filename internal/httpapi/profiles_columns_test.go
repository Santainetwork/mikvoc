package httpapi

import (
	"os"
	"strings"
	"testing"
)

// The profiles table must show the cost and the selling price as two columns.
// A single "Harga" column hid the margin, which is the whole point of storing
// both prices.
func TestProfilesTableShowsBothPrices(t *testing.T) {
	for _, path := range []string{
		"web/templates/pages/profiles.html",
		"web/templates/pages/profiles_v2.html",
	} {
		body, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		src := string(body)
		if !strings.Contains(src, "Harga Modal") || !strings.Contains(src, "Harga Jual") {
			t.Errorf("%s must label both price columns", path)
		}
		if strings.Contains(src, "Harga Modal / Jual") || strings.Contains(src, "Harga / Jual") {
			t.Errorf("%s must not merge the two prices into one column", path)
		}
	}
}
