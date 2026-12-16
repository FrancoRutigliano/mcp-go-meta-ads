package app

import (
	"testing"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/registry"
)

// Cada tipo de propuesta se registra sobre un nivel válido de Meta, y es el
// que corresponde a lo que cambia (DECISIONES.md #52).
func TestApprovalTarget_EveryProposalKind(t *testing.T) {
	cases := []struct {
		name string
		p    domain.Proposal
		want registry.TargetType
	}{
		{"estado de campaña", domain.Proposal{Kind: domain.ProposalCampaignStatus}, registry.TargetCampaign},
		{"presupuesto de campaña", domain.Proposal{Kind: domain.ProposalBudget, Level: domain.LevelCampaign}, registry.TargetCampaign},
		{"presupuesto de conjunto", domain.Proposal{Kind: domain.ProposalBudget, Level: domain.LevelAdSet}, registry.TargetAdSet},
		{"estado de conjunto", domain.Proposal{Kind: domain.ProposalAdSetStatus}, registry.TargetAdSet},
		{"estado de anuncio", domain.Proposal{Kind: domain.ProposalAdStatus}, registry.TargetAd},
		{"público nuevo", domain.Proposal{Kind: domain.ProposalNewAudience}, registry.TargetAccount},
		{"segmentación", domain.Proposal{Kind: domain.ProposalTargeting}, registry.TargetAdSet},
		{"copia de anuncio", domain.Proposal{Kind: domain.ProposalDuplicate,
			Duplicate: &domain.DuplicateDraft{Level: domain.LevelAd}}, registry.TargetAd},
		{"copia de conjunto", domain.Proposal{Kind: domain.ProposalDuplicate,
			Duplicate: &domain.DuplicateDraft{Level: domain.LevelAdSet}}, registry.TargetAdSet},
		{"campaña nueva", domain.Proposal{Kind: domain.ProposalNewCampaign}, registry.TargetAccount},
		{"texto", domain.Proposal{Kind: domain.ProposalCopyChange}, registry.TargetAd},
		{"anuncio nuevo", domain.Proposal{Kind: domain.ProposalNewAd}, registry.TargetAdSet},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := approvalTarget(c.p)
			if got != c.want || !got.Valid() {
				t.Errorf("approvalTarget = %q, se esperaba %q", got, c.want)
			}
		})
	}
}

func TestApprovalFor_MatchesWhatConfirmVerifies(t *testing.T) {
	p := domain.Proposal{Kind: domain.ProposalBudget, Level: domain.LevelCampaign, CampaignID: "c1",
		Budget: &domain.BudgetDelta{Type: domain.BudgetDaily, Before: domain.MoneyFromPesos(3000), After: domain.MoneyFromPesos(5000)}}

	a, err := ApprovalFor(p)
	want, _ := changeFor(p)
	if err != nil || a.Change.Type != want.Type || a.Change.MainValue != want.MainValue || a.Change.Cost != want.Cost ||
		a.TargetType != registry.TargetCampaign {
		t.Errorf("ApprovalFor = %+v, err=%v; changeFor = %+v", a, err, want)
	}
}

func TestApprovalFor_ActivationWithoutDailyCostFails(t *testing.T) {
	p := domain.Proposal{Kind: domain.ProposalCampaignStatus, CampaignID: "c1",
		Before: string(domain.CampaignPaused), After: string(domain.CampaignActive)}

	if _, err := ApprovalFor(p); err == nil {
		t.Error("activar sin saber el gasto diario no se puede aprobar")
	}
}
