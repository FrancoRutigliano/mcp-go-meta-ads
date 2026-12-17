package mcp

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/app/maillearnings"
	"github.com/mashats/meta-ads-manager/internal/domain/maillearning"
)

type mailLearningMem struct {
	items  []maillearning.Learning
	unsent map[int64]bool
}

func (m *mailLearningMem) CreateMailLearning(_ context.Context, l maillearning.Learning) (maillearning.Learning, error) {
	l.ID = int64(len(m.items) + 1)
	m.items = append(m.items, l)
	return l, nil
}
func (m *mailLearningMem) GetMailLearning(_ context.Context, id int64) (maillearning.Learning, error) {
	return m.items[id-1], nil
}
func (m *mailLearningMem) UpdateMailLearning(_ context.Context, l maillearning.Learning, _ int) error {
	m.items[l.ID-1] = l
	return nil
}
func (m *mailLearningMem) ListMailLearnings(context.Context, maillearning.Variable, maillearning.Metric, float64) ([]maillearning.Learning, error) {
	return m.items, nil
}
func (m *mailLearningMem) UnsentEmails(_ context.Context, ids []int64) ([]int64, error) {
	var out []int64
	for _, id := range ids {
		if m.unsent[id] {
			out = append(out, id)
		}
	}
	return out, nil
}

func (m *mailLearningMem) UnsentCampaigns(context.Context, []int64) ([]int64, error) { return nil, nil }

func TestMailLearningTools_CampaignEvidence(t *testing.T) {
	svc := maillearnings.New(&mailLearningMem{}, func() time.Time { return time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC) })
	env, _ := callTool(t, upsertMailLearningHandler(svc), map[string]any{"variable": "subject", "metric": "sales",
		"statement": "El nombre vende más", "evidence_campaign_ids": []any{3.0}, "effect_pct": 25.0, "confidence": 0.6})
	if !env.OK || !strings.Contains(string(env.Data), `"evidence_campaign_ids":[3]`) {
		t.Fatalf("con campaña = %s %+v", env.Data, env.Error)
	}
	if env, _ := callTool(t, upsertMailLearningHandler(svc), map[string]any{"variable": "subject", "metric": "sales",
		"statement": "x", "effect_pct": 1.0, "confidence": 0.5}); env.OK {
		t.Fatal("sin evidencia tiene que rechazarse")
	}
}

func TestMailLearningTools_CreateAddAndList(t *testing.T) {
	mem := &mailLearningMem{unsent: map[int64]bool{99: true}}
	svc := maillearnings.New(mem, func() time.Time { return time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC) })

	env, _ := callTool(t, upsertMailLearningHandler(svc), map[string]any{"variable": "subject", "metric": "open_rate",
		"statement": "El nombre en el asunto abre más", "evidence_email_ids": []any{3.0}, "effect_pct": 12.0, "confidence": 0.6})
	if !env.OK || !strings.Contains(string(env.Data), `"metric":"open_rate"`) {
		t.Fatalf("crear = %s %+v", env.Data, env.Error)
	}
	env, _ = callTool(t, upsertMailLearningHandler(svc), map[string]any{"id": 1.0, "evidence_email_ids": []any{4.0}, "effect_pct": 8.0, "confidence": 0.7})
	if !env.OK || !strings.Contains(string(env.Data), `"n_tests":2`) || !strings.Contains(string(env.Data), `"effect_pct_avg":10`) {
		t.Fatalf("sumar = %s %+v", env.Data, env.Error)
	}
	if env, _ := callTool(t, upsertMailLearningHandler(svc), map[string]any{"variable": "offer", "metric": "sales",
		"statement": "x", "evidence_email_ids": []any{99.0}, "effect_pct": 1.0, "confidence": 0.5}); env.OK {
		t.Fatal("evidencia de un mail que no salió tendría que rechazarse")
	}
	for name, args := range map[string]map[string]any{
		"sin effect_pct":      {"id": 1.0, "evidence_email_ids": []any{5.0}, "confidence": 0.7},
		"effect_pct en texto": {"id": 1.0, "evidence_email_ids": []any{5.0}, "effect_pct": "10", "confidence": 0.7},
		"sin confidence":      {"id": 1.0, "evidence_email_ids": []any{5.0}, "effect_pct": 1.0},
	} {
		if env, _ := callTool(t, upsertMailLearningHandler(svc), args); env.OK {
			t.Errorf("%s tendría que rechazarse", name)
		}
	}
	if mem.items[0].NTests != 2 {
		t.Fatalf("un pedido rechazado cambió la lección: %+v", mem.items[0])
	}
	env, _ = callTool(t, getMailLearningsHandler(svc), map[string]any{"variable": "subject"})
	if !env.OK || !strings.Contains(string(env.Data), "El nombre en el asunto") {
		t.Fatalf("lista = %s %+v", env.Data, env.Error)
	}
	if env, _ := callTool(t, getMailLearningsHandler(svc), map[string]any{"min_confidence": 3.0}); env.OK {
		t.Fatal("min_confidence 3 tendría que rechazarse")
	}
}
