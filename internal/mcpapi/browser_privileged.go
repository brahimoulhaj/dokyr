package mcpapi

import (
	"context"
	"encoding/json"
	"slices"

	"app/internal/store"
)

// retirePanelDomain records old as a former panel hostname and drops current, the one in
// use now, from the list.
func (s *Server) retirePanelDomain(ctx context.Context, old, current string) error {
	hosts, err := s.retiredPanelDomains(ctx)
	if err != nil {
		return err
	}
	if old != "" && !slices.Contains(hosts, old) {
		hosts = append(hosts, old)
	}
	hosts = slices.DeleteFunc(hosts, func(h string) bool { return h == current })
	if len(hosts) > 50 { // keep the newest; a list this long is not bookmarks any more
		hosts = hosts[len(hosts)-50:]
	}
	raw, err := json.Marshal(hosts)
	if err != nil {
		return err
	}
	return s.store.SetSetting(ctx, store.SettingPanelRetired, string(raw))
}
