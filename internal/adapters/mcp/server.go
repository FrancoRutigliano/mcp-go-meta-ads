// Package mcp es el adaptador de entrada: expone los casos de uso como tools del
// protocolo MCP y traduce sus resultados/errores a mensajes en español.
package mcp

import (
	"github.com/mark3labs/mcp-go/server"

	"github.com/mashats/meta-ads-manager/internal/app"
	"github.com/mashats/meta-ads-manager/internal/app/campaignapp"
	"github.com/mashats/meta-ads-manager/internal/app/creativeapp"
	"github.com/mashats/meta-ads-manager/internal/app/customerapp"
	"github.com/mashats/meta-ads-manager/internal/app/maillearnings"
	"github.com/mashats/meta-ads-manager/internal/app/mailquotaapp"
	"github.com/mashats/meta-ads-manager/internal/app/mailresults"
	"github.com/mashats/meta-ads-manager/internal/app/purchasemailapp"
	"github.com/mashats/meta-ads-manager/internal/app/recoveryapp"
	"github.com/mashats/meta-ads-manager/internal/app/registryapp"
	"github.com/mashats/meta-ads-manager/internal/app/storeapp"
)

// Deps reúne los casos de uso que el servidor MCP expone como tools.
type Deps struct {
	ListCampaigns *app.ListCampaigns
	Insights      *app.GetInsights
	Audience      *app.GetAudienceBreakdown
	Funnel        *app.GetFunnel
	AdPerformance *app.GetAdPerformance
	AdSetPerf     *app.GetAdSetPerformance
	DailyTrend    *app.GetDailyTrend
	Recommend     *app.GetRecommendations
	Diagnosis     *app.GetAccountDiagnosis
	Budgets       *app.GetBudgets
	ProposeStatus *app.ProposeCampaignStatus
	// ProposeEntity pausa o activa conjuntos y anuncios. nil = no se publican.
	ProposeEntity *app.ProposeEntityStatus
	// Audiences lista públicos; ProposeAudience los crea. nil = no se publican.
	Audiences       *app.GetAudiences
	ProposeAudience *app.ProposeAudience
	// AdSetTargeting y SearchTargeting leen; ProposeTargeting propone el
	// cambio de segmentación. nil = no se publican.
	AdSetTargeting   *app.GetAdSetTargeting
	SearchTargeting  *app.SearchTargeting
	ProposeTargeting *app.ProposeTargeting
	// ProposeDuplicate propone copiar un anuncio o un conjunto (pausado).
	ProposeDuplicate *app.ProposeDuplicate
	// ProposeNewCampaign propone crear una campaña de ventas con su conjunto
	// (pausados).
	ProposeNewCampaign *app.ProposeNewCampaign
	// ProposeCopyChange propone cambiar el texto de un anuncio.
	ProposeCopyChange *app.ProposeCopyChange
	// ProposeNewAd propone crear un anuncio pausado; nil si falta la página
	// o Tiendanube.
	ProposeNewAd *app.ProposeNewAd
	// PixelStats cuenta visitas, carritos y compras del píxel. nil = no se publica.
	PixelStats    *app.GetPixelStats
	ProposeBudget *app.ProposeBudget
	Confirm       *app.ConfirmProposal
	// Store es la tienda (sección 5.3). nil = Tiendanube sin conectar: sus
	// herramientas no se publican.
	Store *storeapp.Service
	// Registry es el registro compartido (sección 5.5). nil = sin base: sus
	// herramientas no se publican.
	Registry *registryapp.Service
	// ApprovalLinks arma los links de la página de aprobación. nil = la página
	// está apagada y get_approval_link no se publica.
	ApprovalLinks ApprovalLinks
	// Recovery son los mails de carritos abandonados (DECISIONES.md #46). nil
	// (o sin RecoveryLinks) = sus herramientas no se publican.
	Recovery      *recoveryapp.Service
	RecoveryLinks RecoveryLinks
	// Creatives es el bucket privado de los anuncios (DECISIONES.md #48). nil
	// (o sin CreativeLinks) = sus herramientas no se publican.
	Creatives     *creativeapp.Service
	CreativeLinks CreativeLinks
	// Mixer pone música o voz a los videos con FFmpeg (DECISIONES.md #50).
	// nil = falta FFmpeg o el bucket y mix_creative_audio no se publica.
	Mixer *creativeapp.Mixer
	// Frames saca cuadros de los videos con FFmpeg (DECISIONES.md #56).
	// nil = falta FFmpeg o el bucket y get_creative_frames no se publica.
	Frames *creativeapp.FrameReader
	// MailResults son los resultados de los mails que avisa Resend
	// (DECISIONES.md #58). nil = sin Postgres o sin mails; no se publica.
	MailResults *mailresults.Service
	// MailLearnings son las lecciones de los mails (DECISIONES.md #59). nil
	// = sin Postgres o sin mails; no se publican.
	MailLearnings *maillearnings.Service
	// PurchaseMail es el mail post compra (DECISIONES.md #60). nil (o sin
	// PurchaseLinks) = sus herramientas no se publican.
	PurchaseMail  *purchasemailapp.Service
	PurchaseLinks PurchaseLinks
	// Customers es la copia de los clientes de Tiendanube (DECISIONES.md
	// #61). nil = falta Postgres o la clave de la app; no se publica.
	Customers *customerapp.Service
	// Campaigns es el mail de campaña A/B (DECISIONES.md #62). nil (o sin
	// CampaignLinks) = sus herramientas no se publican.
	Campaigns     *campaignapp.Service
	CampaignLinks CampaignLinks
	// MailQuota son los cupos de mails que comparten todos los tipos
	// (DECISIONES.md #65). nil (o sin MailQuotaLinks) = no se publica.
	MailQuota      *mailquotaapp.Service
	MailQuotaLinks MailQuotaLinks
}

// NewServer construye el servidor MCP con las tools registradas: lectura y el
// par propose/confirm para escritura (Constitución, Principio II).
func NewServer(name, version string, d Deps) *server.MCPServer {
	s := server.NewMCPServer(
		name,
		version,
		server.WithToolCapabilities(true),
		server.WithRecovery(),
	)

	// Lectura.
	s.AddTool(campaignsTool(), campaignsHandler(d.ListCampaigns))
	s.AddTool(insightsTool(), insightsHandler(d.Insights))
	s.AddTool(audienceTool(), audienceHandler(d.Audience))
	s.AddTool(funnelTool(), funnelHandler(d.Funnel))
	s.AddTool(adPerformanceTool(), adPerformanceHandler(d.AdPerformance))
	s.AddTool(adSetPerformanceTool(), adSetPerformanceHandler(d.AdSetPerf))
	s.AddTool(dailyTrendTool(), dailyTrendHandler(d.DailyTrend))
	s.AddTool(recommendationsTool(), recommendationsHandler(d.Recommend))
	s.AddTool(diagnosisTool(), diagnosisHandler(d.Diagnosis))
	s.AddTool(budgetsTool(), budgetsHandler(d.Budgets))
	if d.PixelStats != nil {
		s.AddTool(pixelStatsTool(), pixelStatsHandler(d.PixelStats))
	}

	// Escritura: dos pasos (propose sin efecto → confirm aplica).
	s.AddTool(proposeCampaignStatusTool(), proposeCampaignStatusHandler(d.ProposeStatus))
	s.AddTool(proposeBudgetTool(), proposeBudgetHandler(d.ProposeBudget))
	if d.ProposeEntity != nil {
		s.AddTool(proposeAdSetStatusTool(), proposeAdSetStatusHandler(d.ProposeEntity))
		s.AddTool(proposeAdStatusTool(), proposeAdStatusHandler(d.ProposeEntity))
	}
	if d.Audiences != nil {
		s.AddTool(getAudiencesTool(), getAudiencesHandler(d.Audiences))
	}
	if d.ProposeAudience != nil {
		s.AddTool(proposeAudienceTool(), proposeAudienceHandler(d.ProposeAudience))
	}
	if d.AdSetTargeting != nil {
		s.AddTool(getAdSetTargetingTool(), getAdSetTargetingHandler(d.AdSetTargeting))
	}
	if d.SearchTargeting != nil {
		s.AddTool(searchTargetingTool(), searchTargetingHandler(d.SearchTargeting))
	}
	if d.ProposeTargeting != nil {
		s.AddTool(proposeAudienceChangeTool(), proposeAudienceChangeHandler(d.ProposeTargeting))
	}
	if d.ProposeDuplicate != nil {
		s.AddTool(proposeDuplicateTool(), proposeDuplicateHandler(d.ProposeDuplicate))
	}
	if d.ProposeNewCampaign != nil {
		s.AddTool(proposeNewCampaignTool(), proposeNewCampaignHandler(d.ProposeNewCampaign))
	}
	if d.ProposeCopyChange != nil {
		s.AddTool(proposeCopyChangeTool(), proposeCopyChangeHandler(d.ProposeCopyChange))
	}
	if d.ProposeNewAd != nil {
		s.AddTool(proposeNewAdTool(), proposeNewAdHandler(d.ProposeNewAd))
	}
	s.AddTool(confirmActionTool(), confirmActionHandler(d.Confirm))

	// Registro compartido: memoria común de Duet (escribe sólo en la base).
	if d.Registry != nil {
		s.AddTools(registryTools(d.Registry, d.ApprovalLinks)...)
	}

	// Tiendanube: sólo lectura.
	if d.Store != nil {
		s.AddTools(storeTools(d.Store)...)
	}

	// Carritos abandonados: leer y proponer; el mail sale con el código de Franco.
	if d.Recovery != nil && d.RecoveryLinks != nil {
		s.AddTools(recoveryTools(d.Recovery, d.RecoveryLinks)...)
	}

	// Bucket: listar y proponer borrados; se borra con el código de Franco.
	if d.Creatives != nil && d.CreativeLinks != nil {
		s.AddTools(creativeTools(d.Creatives, d.CreativeLinks)...)
	}
	if d.Mixer != nil {
		s.AddTools(mixTool(d.Mixer))
	}
	if d.Frames != nil {
		s.AddTools(framesTool(d.Frames))
	}
	if d.MailResults != nil {
		s.AddTools(mailResultsTool(d.MailResults))
	}
	if d.PurchaseMail != nil && d.PurchaseLinks != nil {
		s.AddTools(purchaseMailTools(d.PurchaseMail, d.PurchaseLinks)...)
	}
	if d.Campaigns != nil && d.CampaignLinks != nil {
		s.AddTools(mailCampaignTools(d.Campaigns, d.CampaignLinks)...)
	}
	if d.MailQuota != nil && d.MailQuotaLinks != nil {
		s.AddTools(mailQuotaTool(d.MailQuota, d.MailQuotaLinks))
	}
	if d.MailLearnings != nil {
		s.AddTools(mailLearningTools(d.MailLearnings)...)
	}
	if d.Customers != nil {
		s.AddTools(customerTools(d.Customers)...)
	}

	return s
}
