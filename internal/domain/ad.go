package domain

// AdStatus es el estado configurado de un anuncio. Meta usa el mismo
// vocabulario que para campañas y conjuntos.
type AdStatus = CampaignStatus

// Ad es un anuncio puntual con su lugar en la cuenta (conjunto y campaña).
type Ad struct {
	ID         string
	Name       string
	Status     AdStatus
	AdSetID    string
	CampaignID string

	// EffectiveStatus es el estado de entrega real según Meta. Un anuncio
	// configurado como ACTIVE no entrega si su conjunto o su campaña están
	// pausados (ADSET_PAUSED, CAMPAIGN_PAUSED).
	EffectiveStatus string
}

// Editable indica si el anuncio admite cambios.
func (a Ad) Editable() bool {
	return a.Status != CampaignArchived && a.Status != CampaignDeleted
}

// IsPaused indica si el anuncio está pausado él mismo. Que su conjunto o su
// campaña estén pausados no alcanza: si alguien los reactiva, el anuncio
// vuelve a gastar.
func (a Ad) IsPaused() bool { return a.Status == CampaignPaused }

// AdInsight es el rendimiento de un anuncio (creativo) individual, con su
// contexto de campaña. Es lo que la usuaria piensa como "la publicación/anuncio".
type AdInsight struct {
	AdID         string
	AdName       string
	CampaignID   string
	CampaignName string
	Range        DateRange
	Metrics      Metrics
	// Rankings son los diagnósticos de relevancia; sólo existen por anuncio.
	Rankings AdRankings
}

// AdQuery parametriza la lectura de rendimiento por anuncio. CampaignID vacío
// opera a nivel de toda la cuenta.
type AdQuery struct {
	CampaignID string
	Range      DateRange
	Limit      int
}
