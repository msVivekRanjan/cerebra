package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// patchTierModelMap is a small helper that PATCHes /api/runtimes/:id with a
// tier_model_map body as the given actor and returns the recorder.
func patchTierModelMap(actorID, runtimeID string, body map[string]any) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	req := newRequestAs(actorID, http.MethodPatch, "/api/runtimes/"+runtimeID, body)
	req = withURLParam(req, "runtimeId", runtimeID)
	testHandler.UpdateAgentRuntime(w, req)
	return w
}

// TestUpdateAgentRuntime_TierModelMapPatch covers the intelligent-routing map
// (cerebra): a PATCH with a well-formed tier→model map stores it (echoed back
// by RETURNING), an empty object clears it, malformed maps are rejected with
// 400 before any mutation, and plain members cannot edit someone else's
// runtime.
func TestUpdateAgentRuntime_TierModelMapPatch(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}

	runtimeID, runtimeOwnerID, plainMemberID := runtimeVisibilityFixture(t)

	// Owner sets a full routing map.
	w := patchTierModelMap(runtimeOwnerID, runtimeID, map[string]any{
		"tier_model_map": map[string]any{"simple": "gpt-4o-mini", "standard": "gpt-4o", "heavy": "claude-opus"},
	})
	if w.Code != http.StatusOK {
		t.Fatalf("PATCH tier_model_map: expected 200, got %d: %s", w.Code, w.Body.String())
	}
	var resp AgentRuntimeResponse
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	stored, ok := resp.TierModelMap.(map[string]any)
	if !ok || len(stored) != 3 {
		t.Fatalf("tier_model_map should round-trip with 3 tiers, got %v", resp.TierModelMap)
	}
	if stored["heavy"] != "claude-opus" {
		t.Fatalf("tier_model_map[heavy]: got %v, want \"claude-opus\"", stored["heavy"])
	}

	// Partial update replaces the whole map.
	w = patchTierModelMap(runtimeOwnerID, runtimeID, map[string]any{
		"tier_model_map": map[string]any{"simple": "gpt-4o-mini"},
	})
	if w.Code != http.StatusOK {
		t.Fatalf("PATCH partial tier_model_map: expected 200, got %d: %s", w.Code, w.Body.String())
	}
	resp = AgentRuntimeResponse{}
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	stored, ok = resp.TierModelMap.(map[string]any)
	if !ok || len(stored) != 1 || stored["simple"] != "gpt-4o-mini" {
		t.Fatalf("tier_model_map should be replaced wholesale, got %v", resp.TierModelMap)
	}

	// Empty object clears routing.
	w = patchTierModelMap(runtimeOwnerID, runtimeID, map[string]any{"tier_model_map": map[string]any{}})
	if w.Code != http.StatusOK {
		t.Fatalf("PATCH clear tier_model_map: expected 200, got %d: %s", w.Code, w.Body.String())
	}
	resp = AgentRuntimeResponse{}
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	stored, ok = resp.TierModelMap.(map[string]any)
	if !ok || len(stored) != 0 {
		t.Fatalf("empty tier_model_map should clear routing, got %v", resp.TierModelMap)
	}

	// Unknown tier key is rejected before any mutation.
	w = patchTierModelMap(runtimeOwnerID, runtimeID, map[string]any{
		"tier_model_map": map[string]any{"complex": "gpt-4o"},
	})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("PATCH unknown tier: expected 400, got %d: %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "unknown tier") {
		t.Fatalf("unknown-tier error should name the problem, got: %s", w.Body.String())
	}

	// Empty model value is rejected.
	w = patchTierModelMap(runtimeOwnerID, runtimeID, map[string]any{
		"tier_model_map": map[string]any{"simple": "   "},
	})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("PATCH empty model: expected 400, got %d: %s", w.Code, w.Body.String())
	}

	// Plain member cannot reroute someone else's runtime.
	w = patchTierModelMap(plainMemberID, runtimeID, map[string]any{
		"tier_model_map": map[string]any{"simple": "gpt-4o-mini"},
	})
	if w.Code != http.StatusForbidden {
		t.Fatalf("PATCH tier_model_map as plain member: expected 403, got %d: %s", w.Code, w.Body.String())
	}
}
