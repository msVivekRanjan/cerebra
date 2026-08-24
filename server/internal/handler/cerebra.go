package handler

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/multica-ai/multica/server/internal/cerebra"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

// CerebraRouting bundles the intelligent-model-routing state the claim and
// terminal-task handlers share: the availability cache, the tier router
// built on top of it, and the log scanner that feeds it. Constructed via
// newCerebraRouting; a nil *CerebraRouting disables routing entirely so
// tests and deployments can ignore the feature.
type CerebraRouting struct {
	Cache   *cerebra.UnavailabilityCache
	Router  *cerebra.Router
	Scanner cerebra.LogScanner
}

// newCerebraRouting builds the routing stack over one DB handle and
// hydrates the in-memory cache with still-active unavailability marks.
func newCerebraRouting(queries *db.Queries) *CerebraRouting {
	cache := cerebra.NewUnavailabilityCache().WithStore(&dbUnavailabilityStore{queries: queries})
	if err := cache.RestoreFromStore(context.Background()); err != nil {
		slog.Warn("cerebra: could not restore model unavailability cache", "error", err)
	}
	return &CerebraRouting{
		Cache:   cache,
		Router:  cerebra.NewRouter(cache),
		Scanner: cerebra.LogScanner{Cache: cache},
	}
}

// dbUnavailabilityStore adapts *db.Queries to cerebra.UnavailabilityStore.
type dbUnavailabilityStore struct {
	queries *db.Queries
}

func (s *dbUnavailabilityStore) SaveUnavailability(ctx context.Context, entry cerebra.UnavailabilityEntry) error {
	// The table stores a TTL relative to marked_at (set to now() by the
	// upsert), so persist whatever remains of the entry's window, clamped to
	// a sane ceiling.
	remaining := time.Until(entry.ExpiresAt)
	if remaining < time.Second {
		remaining = time.Second
	}
	ttlSeconds := int32(remaining / time.Second)
	if maxTTL := int32(24 * 3600); ttlSeconds > maxTTL {
		ttlSeconds = maxTTL
	}
	return s.queries.UpsertCerebraModelUnavailability(ctx, db.UpsertCerebraModelUnavailabilityParams{
		RuntimeID:  parseUUID(entry.RuntimeID),
		Model:      entry.Model,
		TtlSeconds: ttlSeconds,
	})
}

func (s *dbUnavailabilityStore) LoadUnavailability(ctx context.Context) ([]cerebra.UnavailabilityEntry, error) {
	rows, err := s.queries.ListActiveCerebraModelUnavailability(ctx)
	if err != nil {
		return nil, err
	}
	entries := make([]cerebra.UnavailabilityEntry, 0, len(rows))
	for _, row := range rows {
		expiresAt := time.Now().Add(time.Duration(row.TtlSeconds) * time.Second)
		if row.MarkedAt.Valid {
			expiresAt = row.MarkedAt.Time.Add(time.Duration(row.TtlSeconds) * time.Second)
		}
		entries = append(entries, cerebra.UnavailabilityEntry{
			RuntimeID: uuidToString(row.RuntimeID),
			Model:     row.Model,
			ExpiresAt: expiresAt,
		})
	}
	return entries, nil
}

// cerebraMu serializes lazy construction of a Handler's routing stack, so
// two concurrent claims on a hand-built Handler cannot create competing
// caches. Production Handlers are built eagerly in New and never take it.
var cerebraMu sync.Mutex

// cerebraRouting returns the Handler's shared routing stack, building it
// lazily for hand-constructed Handlers (tests). Returns nil when the Handler
// has no Queries — every call site treats that as routing disabled.
func (h *Handler) cerebraRouting() *CerebraRouting {
	if h.cerebra != nil || h.Queries == nil {
		return h.cerebra
	}
	cerebraMu.Lock()
	defer cerebraMu.Unlock()
	if h.cerebra == nil {
		h.cerebra = newCerebraRouting(h.Queries)
	}
	return h.cerebra
}

// applyModelRouting runs claim-time intelligent model routing for a claimed
// task, overwriting resp.Agent.Model when a better selection exists. It is
// best-effort: any failure leaves the agent's configured model untouched.
//
// Flow (see the cerebra package for each half):
//  1. Score the task text into a complexity tier.
//  2. Session affinity: an issue/chat session already pinned to a model
//     stays on it unless the tier escalates to heavy.
//  3. Router: map the tier through the runtime's tier_model_map, falling
//     back across other runtimes carrying the same model when the primary
//     pair is marked unavailable.
//  4. Persist the chosen model back onto the session for affinity and so
//     terminal callbacks can attribute quota signals to a model.
func (h *Handler) applyModelRouting(r *http.Request, task *db.AgentTaskQueue, runtime db.AgentRuntime, resp *AgentTaskResponse) {
	routing := h.cerebraRouting()
	if routing == nil || resp.Agent == nil {
		return
	}
	ctx := r.Context()

	sessionRef, ok := cerebraSessionRef(task)
	if !ok {
		return
	}

	storedModel, err := h.getSessionModel(ctx, sessionRef)
	if err != nil {
		slog.Warn("cerebra: load session model failed; keeping configured model",
			"task_id", uuidToString(task.ID), "error", err)
		return
	}

	taskText, err := h.taskRoutingText(ctx, task, resp.ThreadName)
	if err != nil {
		slog.Warn("cerebra: load task text failed; keeping configured model",
			"task_id", uuidToString(task.ID), "error", err)
		return
	}
	tier := cerebra.ScoreClassify(taskText)

	switch cerebra.ResolveAffinity(tier, storedModel) {
	case cerebra.AffinityKept:
		resp.Agent.Model = storedModel
		slog.Info("model router: session affinity kept",
			"task_id", uuidToString(task.ID), "tier", tier, "model", storedModel)
		return
	default:
		// AffinityNone / AffinityEscalated both re-route below.
	}

	modelsByRuntime, err := h.runtimeTierMaps(ctx)
	if err != nil || len(modelsByRuntime) == 0 {
		if err != nil {
			slog.Warn("cerebra: load tier model maps failed; keeping configured model",
				"task_id", uuidToString(task.ID), "error", err)
		}
		return
	}
	primaryID := uuidToString(runtime.ID)
	primary, others := splitTierMaps(modelsByRuntime, primaryID)
	if len(primary.TierModelMap) == 0 {
		return
	}

	routedRuntimeID, routedModel := routing.Router.Select(primary, others, tier)
	if routedModel == "" {
		// Every candidate pair unavailable (or nothing mapped): keep the
		// agent's own model rather than dispatching nothing.
		slog.Info("model router: no available candidate; keeping configured model",
			"task_id", uuidToString(task.ID), "tier", tier)
		return
	}
	resp.Agent.Model = routedModel

	if err := h.setSessionModel(ctx, sessionRef, routedModel); err != nil {
		// Affinity write is advisory; the run proceeds with the routed model.
		slog.Warn("cerebra: persist session model failed",
			"task_id", uuidToString(task.ID), "model", routedModel, "error", err)
	}
	slog.Info("model router: routed",
		"task_id", uuidToString(task.ID), "tier", tier,
		"runtime_id", routedRuntimeID, "primary_runtime_id", primaryID,
		"model", routedModel, "previous_session_model", storedModel)
}

// observeTaskQuotaSignals scans a finished task's captured output/error text
// for provider quota-exhaustion signals and marks the (runtime, model) pair
// unavailable when one is found. Best-effort by design: a scan must never
// influence the completion outcome.
func (h *Handler) observeTaskQuotaSignals(r *http.Request, task *db.AgentTaskQueue, text string) {
	if task == nil || strings.TrimSpace(text) == "" {
		return
	}
	routing := h.cerebraRouting()
	if routing == nil {
		return
	}
	ctx := r.Context()
	sessionRef, ok := cerebraSessionRef(task)
	if !ok {
		return
	}
	model, err := h.getSessionModel(ctx, sessionRef)
	if err != nil || model == "" {
		return
	}
	lines := strings.Split(text, "\n")
	if routing.Scanner.Observe(ctx, uuidToString(task.RuntimeID), model, lines) {
		slog.Info("cerebra: runtime model marked unavailable",
			"task_id", uuidToString(task.ID),
			"runtime_id", uuidToString(task.RuntimeID), "model", model)
	}
}

// cerebraSessionRef maps a queued task onto the session row that carries its
// model affinity. Quick-create tasks have neither an issue nor a chat
// session and are skipped by routing entirely.
func cerebraSessionRef(task *db.AgentTaskQueue) (cerebra.SessionModelRef, bool) {
	switch {
	case task.IssueID.Valid:
		return cerebra.SessionModelRef{Kind: cerebra.SessionKindIssue, ID: uuidToString(task.IssueID)}, true
	case task.ChatSessionID.Valid:
		return cerebra.SessionModelRef{Kind: cerebra.SessionKindChat, ID: uuidToString(task.ChatSessionID)}, true
	default:
		return cerebra.SessionModelRef{}, false
	}
}

func (h *Handler) getSessionModel(ctx context.Context, ref cerebra.SessionModelRef) (string, error) {
	switch ref.Kind {
	case cerebra.SessionKindIssue:
		id := parseUUID(ref.ID)
		model, err := h.Queries.GetIssueSessionModel(ctx, id)
		if err != nil {
			return "", err
		}
		return model.String, nil
	case cerebra.SessionKindChat:
		id := parseUUID(ref.ID)
		model, err := h.Queries.GetChatSessionModel(ctx, id)
		if err != nil {
			return "", err
		}
		return model.String, nil
	default:
		return "", nil
	}
}

func (h *Handler) setSessionModel(ctx context.Context, ref cerebra.SessionModelRef, model string) error {
	switch ref.Kind {
	case cerebra.SessionKindIssue:
		return h.Queries.SetIssueSessionModel(ctx, db.SetIssueSessionModelParams{
			ID:    parseUUID(ref.ID),
			Model: model,
		})
	case cerebra.SessionKindChat:
		return h.Queries.SetChatSessionModel(ctx, db.SetChatSessionModelParams{
			ID:    parseUUID(ref.ID),
			Model: model,
		})
	default:
		return nil
	}
}

// taskRoutingText gathers the text scored by the complexity heuristic: issue
// tasks use title + description; chat tasks use the conversation title plus
// the thread name fallback.
func (h *Handler) taskRoutingText(ctx context.Context, task *db.AgentTaskQueue, threadName string) (string, error) {
	if task.IssueID.Valid {
		issue, err := h.Queries.GetIssue(ctx, task.IssueID)
		if err != nil {
			return "", err
		}
		description := ""
		if issue.Description.Valid {
			description = issue.Description.String
		}
		return issue.Title + "\n" + description, nil
	}
	session, err := h.Queries.GetChatSession(ctx, task.ChatSessionID)
	if err != nil {
		return "", err
	}
	title := session.Title
	if title == "" {
		title = threadName
	}
	return title, nil
}

// runtimeTierMaps loads every runtime's tier→model routing table, parsed.
func (h *Handler) runtimeTierMaps(ctx context.Context) (map[string]cerebra.TierModelMap, error) {
	rows, err := h.Queries.GetAllRuntimeTierModelMaps(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]cerebra.TierModelMap, len(rows))
	for _, row := range rows {
		parsed, err := parseTierModelMap(row.TierModelMap)
		if err != nil {
			slog.Warn("cerebra: ignoring malformed tier_model_map",
				"runtime_id", uuidToString(row.RuntimeID), "error", err)
			continue
		}
		out[uuidToString(row.RuntimeID)] = parsed
	}
	return out, nil
}

func parseTierModelMap(raw []byte) (cerebra.TierModelMap, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return cerebra.TierModelMap{}, nil
	}
	var decoded map[string]string
	if err := json.Unmarshal([]byte(trimmed), &decoded); err != nil {
		return cerebra.TierModelMap{}, err
	}
	out := make(cerebra.TierModelMap, len(decoded))
	for tier, model := range decoded {
		if _, ok := cerebra.ParseTier(tier); !ok {
			continue
		}
		out[tier] = strings.TrimSpace(model)
	}
	return out, nil
}

func splitTierMaps(all map[string]cerebra.TierModelMap, primaryID string) (cerebra.RuntimeTierModelMap, []cerebra.RuntimeTierModelMap) {
	primary := cerebra.RuntimeTierModelMap{RuntimeID: primaryID, TierModelMap: all[primaryID]}
	others := make([]cerebra.RuntimeTierModelMap, 0, len(all))
	for id, m := range all {
		if id == primaryID {
			continue
		}
		others = append(others, cerebra.RuntimeTierModelMap{RuntimeID: id, TierModelMap: m})
	}
	return primary, others
}
