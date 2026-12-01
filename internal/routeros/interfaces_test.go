package routeros

import "testing"

func TestEnabledInterfacesExcludesDisabledAndNameless(t *testing.T) {
	rows := []map[string]string{
		{"name": "ether1", "type": "ether", "disabled": "false", "running": "true"},
		{"name": "bridge-hotspot", "type": "bridge", "disabled": "false", "running": "true"},
		{"name": "vlan20", "type": "vlan", "disabled": "true", "running": "false"},
		{"type": "ether", "disabled": "false"},
	}

	got := enabledInterfaces(rows)
	if len(got) != 2 {
		t.Fatalf("enabled interfaces = %v, want 2 entries", got)
	}
	if got[0]["name"] != "ether1" || got[1]["name"] != "bridge-hotspot" {
		t.Fatalf("enabled interfaces = %v", got)
	}
}

func TestEnabledInterfacesExcludesPPPoESessions(t *testing.T) {
	rows := []map[string]string{
		{"name": "ether1", "type": "ether", "disabled": "false"},
		{"name": "<pppoe-user1>", "type": "pppoe-in", "disabled": "false"},
		{"name": "pppoe-out1", "type": "pppoe-out", "disabled": "false"},
	}

	got := enabledInterfaces(rows)
	if len(got) != 1 || got[0]["name"] != "ether1" {
		t.Fatalf("enabled interfaces = %v, want only ether1", got)
	}
	if !IsPPPoEInterface("<pppoe-user1>", "") || !IsPPPoEInterface("pppoe-out1", "") || !IsPPPoEInterface("x", "pppoe-in") {
		t.Fatal("expected PPPoE interfaces to be detected")
	}
	if IsPPPoEInterface("ether1", "ether") {
		t.Fatal("expected ether1 not to be detected as PPPoE")
	}
}
