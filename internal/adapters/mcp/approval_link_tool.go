package mcp

import (
	"context"
	"fmt"
	"time"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/mashats/meta-ads-manager/internal/app/registryapp"
	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/registry"
)

// ApprovalLinks arma los links firmados de la página donde Franco aprueba con
// su código (lo implementa approvalweb.Links).
type ApprovalLinks interface {
	Recommendation(id int64) (url string, expires time.Time)
	DailyCap() (url string, expires time.Time)
}

const (
	linkForRecommendation = "recommendation"
	linkForDailyCap       = "daily_cap"
)

type approvalLinkDTO struct {
	URL            string  `json:"url"`
	ExpiresAt      string  `json:"expires_at"`
	Recommendation *recDTO `json:"recommendation,omitempty"`
	NextStep       string  `json:"next_step"`
}

func approvalLinkTool() mcp.Tool {
	return newTool("get_approval_link",
		"Devuelve el link donde Franco aprueba una recomendación o fija el tope de gasto diario con el código de Google Authenticator. El agente no aprueba ni ve el código: le manda el link a Franco y después consulta get_recommendations_log (o get_spend_guard) para saber si quedó aprobado. El link vence en 48 horas. Responde JSON.",
		registryRead(),
		mcp.WithString("for", mcp.Required(), mcp.Enum(linkForRecommendation, linkForDailyCap),
			mcp.Description("recommendation: aprobar una recomendación propuesta. daily_cap: fijar el tope de gasto diario.")),
		mcp.WithNumber("recommendation_id", mcp.Description("Id de la recomendación (obligatorio con for=recommendation).")),
	)
}

func approvalLinkHandler(svc *registryapp.Service, links ApprovalLinks) server.ToolHandlerFunc {
	const tool = "get_approval_link"
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		switch req.GetString("for", "") {
		case linkForDailyCap:
			url, expires := links.DailyCap()
			return jsonOK(approvalLinkDTO{URL: url, ExpiresAt: rfc3339(expires),
				NextStep: "Mandale el link a Franco. Cuando lo fije, get_spend_guard muestra el tope nuevo."}, ""), nil
		case linkForRecommendation:
			dto, err := recommendationLink(ctx, svc, links, req)
			if err != nil {
				return jsonFail(tool, err), nil
			}
			return jsonOK(dto, ""), nil
		default:
			return jsonFail(tool, invalidArg("for tiene que ser %q o %q", linkForRecommendation, linkForDailyCap)), nil
		}
	}
}

func recommendationLink(ctx context.Context, svc *registryapp.Service, links ApprovalLinks, req mcp.CallToolRequest) (approvalLinkDTO, error) {
	id, err := argID(req, "recommendation_id", true)
	if err != nil {
		return approvalLinkDTO{}, err
	}
	rec, err := svc.GetRecommendation(ctx, id)
	if err != nil {
		return approvalLinkDTO{}, err
	}
	if rec.Status != registry.StatusProposed {
		return approvalLinkDTO{}, domain.NewError(domain.KindInvalidInput, "mcp.get_approval_link",
			fmt.Errorf("la recomendación %d está en estado %s: sólo se aprueban las propuestas", id, rec.Status))
	}
	url, expires := links.Recommendation(id)
	dto := toRecDTO(rec)
	return approvalLinkDTO{URL: url, ExpiresAt: rfc3339(expires), Recommendation: &dto,
		NextStep: fmt.Sprintf("Mandale el link a Franco. Cuando apruebe, get_recommendations_log muestra la %d en estado approved; recién ahí se ejecuta.", id)}, nil
}

func rfc3339(t time.Time) string { return t.UTC().Format(time.RFC3339) }
