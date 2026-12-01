package routeros

import "strings"

func (c *Client) GetInterfaces() ([]map[string]string, error) {
	rows, err := c.Run("/interface/print", map[string]string{
		".proplist": "name,type,disabled,running",
	})
	if err != nil {
		return nil, err
	}
	return enabledInterfaces(rows), nil
}

func enabledInterfaces(rows []map[string]string) []map[string]string {
	interfaces := make([]map[string]string, 0, len(rows))
	for _, row := range rows {
		if row["name"] == "" || row["disabled"] == "true" {
			continue
		}
		if IsPPPoEInterface(row["name"], row["type"]) {
			continue
		}
		interfaces = append(interfaces, row)
	}
	return interfaces
}

// IsPPPoEInterface reports whether an interface is a dynamic PPPoE session.
// Traffic monitoring targets physical interfaces, and PPPoE sessions churn as
// subscribers connect and disconnect, so they are filtered out of dashboards.
func IsPPPoEInterface(name, ifaceType string) bool {
	n := strings.ToLower(name)
	t := strings.ToLower(ifaceType)
	return strings.Contains(n, "pppoe") || strings.Contains(t, "pppoe") || strings.HasPrefix(n, "<pppoe")
}
