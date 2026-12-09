package agentcfg

import "paddock/internal/modelinfo"

// StrongestModel is the strongest of models by modelinfo's ranking ("" for
// none), for the callers that ask agentcfg.
func StrongestModel(models []string) string { return modelinfo.Strongest(models) }
