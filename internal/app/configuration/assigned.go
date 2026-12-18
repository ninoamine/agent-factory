package configuration

// AssignedCommands lists the enabled routing commands (in display order)
// whose assignment names the model.
func (c Config) AssignedCommands(modelID string) []string {
	if c.Strategies == nil {
		return nil
	}
	var out []string
	for _, cmd := range RoutingCommands {
		a, ok := c.Strategies.Commands[cmd]
		if !ok || !a.Enabled {
			continue
		}
		ids := a.Models
		if !a.Failover && len(ids) > 1 { // only the first is reachable (TUI-86)
			ids = ids[:1]
		}
		for _, id := range ids {
			if id == modelID {
				out = append(out, cmd)
				break
			}
		}
	}
	return out
}
