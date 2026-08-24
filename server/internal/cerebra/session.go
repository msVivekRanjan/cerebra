package cerebra

// AffinityResult is what session affinity decided for this task.
type AffinityResult int

const (
	// AffinityNone: the session has no stored model yet. The caller should
	// use the router-selected model and persist it as the new affinity.
	AffinityNone AffinityResult = iota
	// AffinityKept: a stored model exists and the task's tier does not
	// escalate. The caller should use the stored model and leave the
	// stored value untouched.
	AffinityKept
	// AffinityEscalated: the task's tier escalates past what affinity
	// preserves. The caller should switch to the router-selected model
	// and overwrite the stored value.
	AffinityEscalated
)

// EscalatingTier is the tier at which session affinity yields: heavy
// tasks always re-route. simple/standard work stays sticky on whatever
// model the session already uses, keeping context, tool-call style and
// output consistency stable within one conversation.
const EscalatingTier = TierHeavy

// ResolveAffinity decides whether a task keeps its session's stored
// model or re-routes.
//
// storedModel empty -> AffinityNone (nothing to keep).
// tier == EscalatingTier -> AffinityEscalated.
// otherwise -> AffinityKept.
func ResolveAffinity(tier Tier, storedModel string) AffinityResult {
	if storedModel == "" {
		return AffinityNone
	}
	if tier == EscalatingTier {
		return AffinityEscalated
	}
	return AffinityKept
}

// SessionModelStore reads and writes the persisted session_model column.
// Two kinds of sessions carry affinity: issues (agent task threads) and
// chat sessions.
type SessionKind string

const (
	SessionKindIssue SessionKind = "issue"
	SessionKindChat  SessionKind = "chat"
)

// SessionModelRef identifies one affinity-bearing row.
type SessionModelRef struct {
	Kind SessionKind
	ID   string
}
