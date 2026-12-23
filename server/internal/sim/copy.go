package sim

import "maps"

// The game keeps its own copies, so a caller that edits a shared Level, or the maps of a
// Result, can't change a running game or what another caller sees (sim-auditor on PR #24).

func copyLevel(l Level) Level {
	l.Available = append([]BlockKind(nil), l.Available...)
	l.Required = append([]BlockKind(nil), l.Required...)
	blocks := make(map[BlockKind]BlockSpec, len(l.Blocks))
	for _, k := range blockOrder { // in the fixed order, though a map doesn't care
		if spec, ok := l.Blocks[k]; ok {
			spec.Catch = copyMap(spec.Catch)
			blocks[k] = spec
		}
	}
	l.Blocks = blocks
	l.BugMix = copyMap(l.BugMix)
	l.IncidentDelayMinutes = copyMap(l.IncidentDelayMinutes)
	l.BugPenalty = copyMap(l.BugPenalty)
	return l
}

func copyResult(r Result) Result {
	r.BugsInProd = copyMap(r.BugsInProd)
	r.Caught = copyMap(r.Caught)
	r.LeadTimeMinutes = copyPtr(r.LeadTimeMinutes)
	r.ChangeFailureRate = copyPtr(r.ChangeFailureRate)
	r.TimeToRestoreMinutes = copyPtr(r.TimeToRestoreMinutes)
	return r
}

func copyMap[K comparable, V any](m map[K]V) map[K]V { return maps.Clone(m) }

func copyPtr(p *int) *int {
	if p == nil {
		return nil
	}
	n := *p
	return &n
}
