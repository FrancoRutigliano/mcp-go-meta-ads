package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/mashats/meta-ads-manager/internal/adapters/memregistry"
	"github.com/mashats/meta-ads-manager/internal/app/registryapp"
	"github.com/mashats/meta-ads-manager/internal/domain"
)

type allowApprovals struct{}

func (allowApprovals) Verify(context.Context, registryapp.ApprovalRequest) (string, error) {
	return "franco", nil
}

type envelope struct {
	OK    bool            `json:"ok"`
	Data  json.RawMessage `json:"data"`
	Error *struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
	Warning string `json:"warning"`
}

func registryHandlers(t *testing.T, v registryapp.ApprovalVerifier) (map[string]server.ToolHandlerFunc, *memregistry.Store) {
	t.Helper()
	h, store, _ := registryFixture(t, v)
	return h, store
}

// registryFixture devuelve también el servicio: aprobar y fijar el tope ya no
// son herramientas (las hace Franco en la página), así que los tests los
// hacen directo sobre el servicio.
func registryFixture(t *testing.T, v registryapp.ApprovalVerifier) (map[string]server.ToolHandlerFunc, *memregistry.Store, *registryapp.Service) {
	t.Helper()
	loc, _ := time.LoadLocation("America/Argentina/Buenos_Aires")
	store := memregistry.New()
	svc := registryapp.New(store, v, loc, func() time.Time { return time.Date(2026, 12, 12, 15, 0, 0, 0, time.UTC) })
	out := map[string]server.ToolHandlerFunc{}
	for _, st := range registryTools(svc, fakeLinks{}) {
		out[st.Tool.Name] = st.Handler
	}
	return out, store, svc
}

type fakeLinks struct{}

var linkExpiry = time.Date(2026, 12, 14, 15, 0, 0, 0, time.UTC)

func (fakeLinks) Recommendation(id int64) (string, time.Time) {
	return fmt.Sprintf("https://mcp.example/aprobar?t=rec-%d", id), linkExpiry
}

func (fakeLinks) DailyCap() (string, time.Time) { return "https://mcp.example/tope?t=cap", linkExpiry }

func mustApprove(t *testing.T, svc *registryapp.Service, id int64) {
	t.Helper()
	if _, err := svc.ApproveRecommendation(context.Background(), id, "franco", "x"); err != nil {
		t.Fatal(err)
	}
}

func mustSetCap(t *testing.T, svc *registryapp.Service, pesos float64) {
	t.Helper()
	if _, err := svc.SetDailyCap(context.Background(), domain.MoneyFromPesos(pesos), "franco", "x"); err != nil {
		t.Fatal(err)
	}
}

func callTool(t *testing.T, h server.ToolHandlerFunc, args map[string]any) (envelope, *mcp.CallToolResult) {
	t.Helper()
	res, err := h(context.Background(), newRequest(args))
	if err != nil {
		t.Fatalf("el handler no debe devolver error de protocolo: %v", err)
	}
	var env envelope
	if err := json.Unmarshal([]byte(rawResultText(res)), &env); err != nil {
		t.Fatalf("respuesta no es JSON: %q", rawResultText(res))
	}
	return env, res
}

func recArgs() map[string]any {
	return map[string]any{
		"target_type": "ad", "target_id": "ad1", "type": "copy_change", "variable_changed": "copy",
		"main_value": `{"primary_text":"texto nuevo"}`, "hypothesis": "gancho de playa", "expected_effect": "CTR +20 %",
		"baseline_metrics": map[string]any{"ctr": 1.0, "cpa": 9000.0}, "cost_estimate": 0.0,
	}
}

func TestRegistryToolNames(t *testing.T) {
	h, _ := registryHandlers(t, allowApprovals{})
	want := []string{"log_recommendation", "get_recommendations_log", "get_approval_link", "reject_recommendation",
		"log_outcome", "get_learnings", "upsert_learning", "set_ad_state", "get_ad_states", "get_spend_guard"}
	for _, name := range want {
		if h[name] == nil {
			t.Errorf("falta la herramienta %s", name)
		}
	}
	if len(h) != len(want) {
		t.Errorf("hay %d herramientas, se esperaban %d", len(h), len(want))
	}
}

func TestLogRecommendationTool(t *testing.T) {
	h, _ := registryHandlers(t, allowApprovals{})

	env, res := callTool(t, h["log_recommendation"], recArgs())

	if !env.OK || res.IsError {
		t.Fatalf("respuesta: %+v", env)
	}
	var data struct {
		ID          int64              `json:"id"`
		Status      string             `json:"status"`
		Fingerprint string             `json:"fingerprint"`
		Baseline    map[string]float64 `json:"baseline_metrics"`
	}
	_ = json.Unmarshal(env.Data, &data)
	if data.ID == 0 || data.Status != "proposed" || len(data.Fingerprint) != 64 || data.Baseline["cpa"] != 9000 {
		t.Errorf("datos: %+v", data)
	}
}

func TestLogRecommendationToolRejectsInvalid(t *testing.T) {
	h, _ := registryHandlers(t, allowApprovals{})
	tests := []struct {
		name   string
		mutate func(map[string]any)
	}{
		{"variable que no corresponde", func(a map[string]any) { a["variable_changed"] = "budget" }},
		{"línea base que no es objeto", func(a map[string]any) { a["baseline_metrics"] = "ctr=1" }},
		{"línea base con texto", func(a map[string]any) { a["baseline_metrics"] = map[string]any{"ctr": "alto"} }},
		{"costo negativo", func(a map[string]any) { a["cost_estimate"] = -5.0 }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			args := recArgs()
			tt.mutate(args)
			env, res := callTool(t, h["log_recommendation"], args)
			if env.OK || !res.IsError || env.Error == nil || env.Error.Code != "invalid_input" {
				t.Fatalf("respuesta: %+v", env)
			}
		})
	}
}

func TestAgentCannotApproveOrSetCap(t *testing.T) {
	// Franco aprueba y fija el tope en la página con su código: ninguna
	// herramienta acepta un código ni aprueba (DECISIONES.md #35).
	loc, _ := time.LoadLocation("UTC")
	svc := registryapp.New(memregistry.New(), allowApprovals{}, loc, time.Now)
	for _, st := range registryTools(svc, fakeLinks{}) {
		if st.Tool.Name == "approve_recommendation" || st.Tool.Name == "set_daily_cap" {
			t.Errorf("%s no puede estar al alcance del agente", st.Tool.Name)
		}
		for name := range st.Tool.InputSchema.Properties {
			if name == "proof" || name == "code" {
				t.Errorf("%s acepta %q: el código lo pone sólo Franco", st.Tool.Name, name)
			}
		}
	}
}

func TestApprovalLinkForPendingRecommendation(t *testing.T) {
	h, _, _ := registryFixture(t, allowApprovals{})
	callTool(t, h["log_recommendation"], recArgs())

	env, _ := callTool(t, h["get_approval_link"], map[string]any{"for": "recommendation", "recommendation_id": 1.0})

	var data map[string]any
	_ = json.Unmarshal(env.Data, &data)
	if !env.OK || data["url"] != "https://mcp.example/aprobar?t=rec-1" || data["expires_at"] != "2026-12-14T15:00:00Z" {
		t.Fatalf("respuesta: %+v %v", data, env.Error)
	}
	rec, _ := data["recommendation"].(map[string]any)
	if rec["main_value"] != `{"primary_text":"texto nuevo"}` || rec["status"] != "proposed" {
		t.Errorf("recomendación: %+v", rec)
	}
	if !strings.Contains(fmt.Sprint(data["next_step"]), "get_recommendations_log") {
		t.Errorf("tiene que decirle al agente cómo enterarse de la aprobación: %v", data["next_step"])
	}
}

func TestApprovalLinkErrors(t *testing.T) {
	h, _, svc := registryFixture(t, allowApprovals{})
	callTool(t, h["log_recommendation"], recArgs())
	mustApprove(t, svc, 1)

	tests := []struct {
		name string
		args map[string]any
		code string
	}{
		{"ya aprobada", map[string]any{"for": "recommendation", "recommendation_id": 1.0}, "invalid_input"},
		{"inexistente", map[string]any{"for": "recommendation", "recommendation_id": 99.0}, "not_found"},
		{"sin id", map[string]any{"for": "recommendation"}, "invalid_input"},
		{"tipo de link desconocido", map[string]any{"for": "todo"}, "invalid_input"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env, _ := callTool(t, h["get_approval_link"], tt.args)
			if env.OK || env.Error.Code != tt.code {
				t.Errorf("respuesta: %+v", env.Error)
			}
		})
	}
}

func TestApprovalLinkForDailyCap(t *testing.T) {
	h, _, _ := registryFixture(t, allowApprovals{})

	env, _ := callTool(t, h["get_approval_link"], map[string]any{"for": "daily_cap"})

	var data map[string]any
	_ = json.Unmarshal(env.Data, &data)
	if !env.OK || data["url"] != "https://mcp.example/tope?t=cap" {
		t.Fatalf("respuesta: %+v %v", data, env.Error)
	}
}

func TestApproveRejectAndList(t *testing.T) {
	h, _, svc := registryFixture(t, allowApprovals{})
	callTool(t, h["log_recommendation"], recArgs())
	callTool(t, h["log_recommendation"], recArgs())

	mustApprove(t, svc, 1)
	if env, _ := callTool(t, h["reject_recommendation"], map[string]any{"id": 2.0, "reason": "repetida"}); !env.OK {
		t.Fatalf("rechazar: %+v", env.Error)
	}
	env, _ := callTool(t, h["get_recommendations_log"], map[string]any{"status": "approved"})
	var list []map[string]any
	_ = json.Unmarshal(env.Data, &list)
	if !env.OK || len(list) != 1 || list[0]["approved_by"] != "franco" {
		t.Errorf("lista: %+v", list)
	}
	if env, _ := callTool(t, h["get_recommendations_log"], map[string]any{"since": "ayer"}); env.Error.Code != "invalid_input" {
		t.Errorf("fecha inválida: %+v", env.Error)
	}
}

func TestLogOutcomeTool(t *testing.T) {
	h, store, svc := registryFixture(t, allowApprovals{})
	callTool(t, h["log_recommendation"], recArgs())
	mustApprove(t, svc, 1)

	env, _ := callTool(t, h["log_outcome"], map[string]any{"recommendation_id": 1.0, "window_days": 7.0, "primary_metric": "ctr", "metrics_after": map[string]any{"ctr": 1.3}})
	if env.OK || env.Error.Code != "invalid_input" {
		t.Fatalf("sin ejecutar no se mide: %+v", env)
	}

	mustSetCap(t, svc, 1000)
	if err := store.ClaimExecution(context.Background(), 1, "2026-12-12", domain.Money{}); err != nil {
		t.Fatal(err)
	}
	env, _ = callTool(t, h["log_outcome"], map[string]any{"recommendation_id": 1.0, "window_days": 7.0, "primary_metric": "ctr", "metrics_after": map[string]any{"ctr": 1.3}})
	var data map[string]any
	_ = json.Unmarshal(env.Data, &data)
	if !env.OK || data["verdict"] != "improved" || data["confidence"] != 0.5 {
		t.Errorf("medición: %+v %v", data, env.Error)
	}
}

func TestLearningsTools(t *testing.T) {
	h, _ := registryHandlers(t, allowApprovals{})

	env, _ := callTool(t, h["upsert_learning"], map[string]any{"variable": "creative", "statement": "Playa > estudio",
		"evidence_ids": []any{1.0, 2.0}, "effect_pct": 35.0, "confidence": 0.6})
	if !env.OK {
		t.Fatalf("crear: %+v", env.Error)
	}
	env, _ = callTool(t, h["upsert_learning"], map[string]any{"id": 1.0, "evidence_ids": []any{3.0}, "effect_pct": -10.0, "confidence": 0.5})
	if !env.OK {
		t.Fatalf("sumar evidencia: %+v", env.Error)
	}
	env, _ = callTool(t, h["get_learnings"], map[string]any{"variable": "creative", "min_confidence": 0.4})
	var list []map[string]any
	_ = json.Unmarshal(env.Data, &list)
	if len(list) != 1 || list[0]["n_tests"] != 3.0 || list[0]["contradictions"] != 1.0 {
		t.Errorf("lecciones: %+v", list)
	}
	if env, _ := callTool(t, h["upsert_learning"], map[string]any{"variable": "creative", "statement": "x", "evidence_ids": []any{"uno"}, "confidence": 0.5}); env.Error.Code != "invalid_input" {
		t.Errorf("evidencia con texto: %+v", env.Error)
	}
}

func TestAdStateTools(t *testing.T) {
	h, _ := registryHandlers(t, allowApprovals{})

	if env, _ := callTool(t, h["set_ad_state"], map[string]any{"ad_id": "ad1", "state": "learning", "reason": "nuevo"}); !env.OK {
		t.Fatalf("fijar: %+v", env.Error)
	}
	if env, _ := callTool(t, h["set_ad_state"], map[string]any{"ad_id": "ad1", "state": "dormido", "reason": "x"}); env.Error.Code != "invalid_input" {
		t.Errorf("estado inválido: %+v", env.Error)
	}
	env, _ := callTool(t, h["get_ad_states"], nil)
	var list []map[string]any
	_ = json.Unmarshal(env.Data, &list)
	if len(list) != 1 || list[0]["state"] != "learning" || list[0]["spend_since_state"] != 0.0 {
		t.Errorf("estados: %+v", list)
	}
}

func TestSpendGuardTools(t *testing.T) {
	h, _, svc := registryFixture(t, allowApprovals{})

	env, _ := callTool(t, h["get_spend_guard"], nil)
	var empty map[string]any
	_ = json.Unmarshal(env.Data, &empty)
	if !env.OK || empty["cap_set"] != false {
		t.Fatalf("sin tope: %+v", empty)
	}

	mustSetCap(t, svc, 15000)
	env, _ = callTool(t, h["get_spend_guard"], nil)
	var g map[string]any
	_ = json.Unmarshal(env.Data, &g)
	if g["daily_cap"] != 15000.0 || g["date"] != "2026-12-12" || g["brake_triggered"] != false || g["cap_set"] != true {
		t.Errorf("tope: %+v", g)
	}
}

func TestRegistryToolAnnotations(t *testing.T) {
	loc, _ := time.LoadLocation("UTC")
	svc := registryapp.New(memregistry.New(), registryapp.DenyAll{}, loc, time.Now)
	readOnly := map[string]bool{"get_recommendations_log": true, "get_learnings": true, "get_ad_states": true, "get_spend_guard": true, "get_approval_link": true}
	for _, st := range registryTools(svc, fakeLinks{}) {
		a := st.Tool.Annotations
		if readOnly[st.Tool.Name] {
			assertReadOnly(t, st.Tool)
			continue
		}
		if a.ReadOnlyHint == nil || *a.ReadOnlyHint {
			t.Errorf("%s escribe en el registro: ReadOnlyHint debe ser false", st.Tool.Name)
		}
		if a.DestructiveHint == nil || *a.DestructiveHint {
			t.Errorf("%s no toca Meta: DestructiveHint debe ser false", st.Tool.Name)
		}
	}
}
