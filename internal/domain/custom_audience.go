package domain

import "strings"

// AudienceListKind distingue los públicos que lista get_audiences.
type AudienceListKind string

const (
	AudienceListCustom    AudienceListKind = "custom"    // personalizado (sitio, Instagram, lista)
	AudienceListLookalike AudienceListKind = "lookalike" // similar
	AudienceListSaved     AudienceListKind = "saved"     // guardado (segmentación)
)

// AudienceInfo es un público de la cuenta.
type AudienceInfo struct {
	ID        string
	Name      string
	Kind      AudienceListKind
	Subtype   string // WEBSITE, ENGAGEMENT, CUSTOM, LOOKALIKE...
	SizeLow   int64  // -1: Meta no informa el tamaño
	SizeHigh  int64
	Ready     bool   // Meta lo puede usar para entregar
	Status    string // explicación de Meta cuando hay algo que avisar
	AccountID string // cuenta dueña, sin "act_"
}

// SizeKnown indica si Meta informó el tamaño.
func (a AudienceInfo) SizeKnown() bool { return a.SizeLow >= 0 }

// CanSeedLookalike indica si sirve de origen para un similar de esa cuenta: es
// personalizado (no otro similar ni un guardado) y es de la cuenta.
func (a AudienceInfo) CanSeedLookalike(accountID string) bool {
	return a.Kind == AudienceListCustom && a.AccountID == strings.TrimPrefix(accountID, "act_")
}

// UsableIn indica si se puede incluir o excluir en un conjunto de esa cuenta:
// es de la cuenta, no es un guardado y Meta lo puede usar.
func (a AudienceInfo) UsableIn(accountID string) bool {
	return a.Kind != AudienceListSaved && a.Ready && a.AccountID != "" && a.AccountID == strings.TrimPrefix(accountID, "act_")
}

// AudienceSources son las fuentes de la cuenta para crear públicos.
type AudienceSources struct {
	PixelIDs     []string // píxeles disponibles
	InstagramIDs []string // cuentas de Instagram vinculadas
}

// NewAudience es lo que se manda a Meta para crear un público.
type NewAudience struct {
	Spec        AudienceSpec
	Name        string
	Description string
	SourceID    string // píxel, cuenta de Instagram o público de origen
}
