package mcp

import (
	"log/slog"
	"time"

	"github.com/mark3labs/mcp-go/mcp"

	"github.com/mashats/meta-ads-manager/internal/app"
	"github.com/mashats/meta-ads-manager/internal/domain"
)

// Las tools que antes respondían texto ahora usan el mismo sobre JSON que las
// nuevas (DECISIONES.md #52). El código del error sale de classify; el mensaje
// es el texto en español que ya tenían, pensado para que Duet se lo pase a
// Franco sin exponer detalles técnicos.

// jsonFailMsg arma el error con un mensaje propio y deja el detalle en el log.
func jsonFailMsg(tool string, err error, message string) *mcp.CallToolResult {
	code, _ := classify(err)
	slog.Error("herramienta falló", "tool", tool, "code", code,
		"kind", domain.KindOf(err), "error", err.Error())
	return encode(jsonEnvelope{OK: false, Error: &jsonError{Code: code, Message: message}}, true)
}

// jsonFailES es el caso común: el mensaje sale de messageForError.
func jsonFailES(tool string, err error) *mcp.CallToolResult {
	return jsonFailMsg(tool, err, messageForError(err))
}

// jsonBadArg rechaza un argumento mal formado antes de llamar al caso de uso.
func jsonBadArg(message string) *mcp.CallToolResult {
	return encode(jsonEnvelope{OK: false, Error: &jsonError{Code: "invalid_input", Message: message}}, true)
}

// periodDTO es el período que se aplicó, en días de la cuenta.
type periodDTO struct {
	Since string `json:"since"`
	Until string `json:"until"`
}

func toPeriodDTO(r domain.DateRange) periodDTO {
	return periodDTO{Since: r.Since.Format(dateLayout), Until: r.Until.Format(dateLayout)}
}

// proposalDTO es la parte común de toda respuesta propose_*: el id para
// confirm_action, cuándo vence y el resumen en español para mostrarle a Franco
// antes de que apruebe. Detail lleva los datos propios de cada tipo.
type proposalDTO struct {
	ProposalID string    `json:"proposal_id"`
	Kind       string    `json:"kind"`
	TargetID   string    `json:"target_id"`
	TargetName string    `json:"target_name,omitempty"`
	CampaignID string    `json:"campaign_id,omitempty"`
	ExpiresAt  time.Time `json:"expires_at"`
	Detail     any       `json:"detail,omitempty"`
	Summary    string    `json:"summary"`
	NextStep   string    `json:"next_step"`
}

const confirmNextStep = "registrar la recomendación (log_recommendation), que Franco la apruebe y llamar a confirm_action con proposal_id y recommendation_id"

func toProposalDTO(p domain.Proposal, detail any, summary string) proposalDTO {
	target := p.EntityID
	if target == "" {
		target = p.CampaignID
	}
	name := p.EntityName
	if name == "" && target == p.CampaignID {
		name = p.CampaignName
	}
	return proposalDTO{
		ProposalID: p.ID, Kind: string(p.Kind), TargetID: target, TargetName: name,
		CampaignID: p.CampaignID, ExpiresAt: p.ExpiresAt, Detail: detail,
		Summary: summary, NextStep: confirmNextStep,
	}
}

// jsonProposal responde una propuesta con la recomendación exacta a aprobar.
// Si no se puede armar, la propuesta no se podría confirmar: se responde error
// en vez de una propuesta sin approve_as.
func jsonProposal(p domain.Proposal, detail map[string]any, summary string) *mcp.CallToolResult {
	approval, err := app.ApprovalFor(p)
	if err != nil {
		return jsonFailMsg("propose_"+string(p.Kind), err,
			"Armé la propuesta pero no pude calcular qué recomendación hay que aprobar, así que no se podría confirmar: "+messageForError(err))
	}
	out := make(map[string]any, len(detail)+1)
	for k, v := range detail {
		out[k] = v
	}
	out["approve_as"] = toApproveAsDTO(approval)
	return jsonOK(toProposalDTO(p, out, summary), "")
}

// pesos convierte un monto a número en la moneda de la cuenta.
func pesos(m domain.Money) float64 { return m.Pesos() }
