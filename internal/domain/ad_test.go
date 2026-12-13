package domain

import "testing"

func TestAdIsPaused(t *testing.T) {
	cases := []struct {
		name string
		ad   Ad
		want bool
	}{
		{"pausado por configuración", Ad{Status: CampaignPaused, EffectiveStatus: "PAUSED"}, true},
		{"activo pero con el conjunto pausado", Ad{Status: CampaignActive, EffectiveStatus: "ADSET_PAUSED"}, false},
		{"activo pero con la campaña pausada", Ad{Status: CampaignActive, EffectiveStatus: "CAMPAIGN_PAUSED"}, false},
		{"activo y entregando", Ad{Status: CampaignActive, EffectiveStatus: "ACTIVE"}, false},
		{"activo en revisión", Ad{Status: CampaignActive, EffectiveStatus: "PENDING_REVIEW"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.ad.IsPaused(); got != tc.want {
				t.Errorf("IsPaused() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestAdEditable(t *testing.T) {
	if (Ad{Status: CampaignArchived}).Editable() || (Ad{Status: CampaignDeleted}).Editable() {
		t.Error("un anuncio archivado o eliminado no admite cambios")
	}
	if !(Ad{Status: CampaignPaused}).Editable() {
		t.Error("un anuncio pausado admite cambios")
	}
}

func TestProposalKindIsStatusChange(t *testing.T) {
	for _, k := range []ProposalKind{ProposalCampaignStatus, ProposalAdSetStatus, ProposalAdStatus} {
		if !k.IsStatusChange() {
			t.Errorf("%s es un cambio de estado", k)
		}
	}
	if ProposalBudget.IsStatusChange() {
		t.Error("un cambio de presupuesto no es un cambio de estado")
	}
	if LevelAd.Valid() {
		t.Error("un anuncio no es un nivel de presupuesto")
	}
}

func TestValidMetaID(t *testing.T) {
	for id, want := range map[string]bool{
		"6894648358663": true, "": false, "a1": false, "123/insights": false, "12?x=1": false,
		"1234567890123456789012345": true, "12345678901234567890123456": false,
	} {
		if got := ValidMetaID(id); got != want {
			t.Errorf("ValidMetaID(%q) = %v, want %v", id, got, want)
		}
	}
}
