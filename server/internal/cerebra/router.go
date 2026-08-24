package cerebra

// TierModelMap maps a complexity tier to the model ID that tier should
// run on, e.g. {"simple": "gpt-5-mini", "standard": "gpt-5", "heavy":
// "gpt-5-high"}. It is the in-memory form of agent_runtime.tier_model_map.
type TierModelMap map[string]string

// ModelFor returns the configured model for tier, falling back to the
// standard entry when tier has no explicit mapping (an unmapped heavy
// task still deserves a real model rather than an empty selection).
func (m TierModelMap) ModelFor(tier Tier) string {
	if model := m[string(tier)]; model != "" {
		return model
	}
	return m[string(TierStandard)]
}

// RuntimeTierModelMap is one runtime's routing table plus its identity,
// used both for the primary runtime and for fallback candidates.
type RuntimeTierModelMap struct {
	RuntimeID    string
	TierModelMap TierModelMap
}

// Router selects a (runtime, model) pair for a scored task. Selection is
// pure: it consults the unavailability cache but never writes to it;
// marking happens through UnavailabilityCache.MarkUnavailable by whoever
// observes quota signals (see LogScanner).
type Router struct {
	Cache *UnavailabilityCache
}

// NewRouter returns a router reading availability from cache. A nil
// cache means everything is treated as available — useful for tests and
// for deployments that disabled log-driven unavailability.
func NewRouter(cache *UnavailabilityCache) *Router {
	return &Router{Cache: cache}
}

func (r *Router) available(runtimeID, model string) bool {
	if r.Cache == nil || model == "" {
		return true
	}
	return r.Cache.IsAvailable(runtimeID, model)
}

// Select resolves the (runtimeID, modelID) for a task of the given tier.
//
// Primary path: the primary runtime's map picks the model for tier; if
// that pair is marked unavailable, other runtimes are scanned IN THE
// GIVEN ORDER for the first one whose same-tier model is available
// (cross-runtime fallback keeps the model choice stable across runtimes
// so session history stays coherent).
//
// Returns ("", "") only when nothing can be selected: empty map input or
// every candidate pair unavailable. Callers must treat that as "keep the
// existing agent-configured model" rather than as an error.
func (r *Router) Select(primary RuntimeTierModelMap, others []RuntimeTierModelMap, tier Tier) (string, string) {
	model := primary.TierModelMap.ModelFor(tier)
	if model == "" {
		return "", ""
	}
	if r.available(primary.RuntimeID, model) {
		return primary.RuntimeID, model
	}
	for _, candidate := range others {
		if candidate.RuntimeID == primary.RuntimeID {
			continue
		}
		candidateModel := candidate.TierModelMap.ModelFor(tier)
		if candidateModel == "" {
			continue
		}
		// Cross-runtime fallback requires the SAME model ID: switching
		// runtimes but also swapping models would silently change output
		// quality mid-session.
		if candidateModel != model {
			continue
		}
		if r.available(candidate.RuntimeID, candidateModel) {
			return candidate.RuntimeID, candidateModel
		}
	}
	return "", ""
}
