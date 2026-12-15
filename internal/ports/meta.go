// Package ports define las interfaces (puertos) del dominio hacia el exterior.
//
// Constitución, Principio III: el server es la única frontera con Meta. El
// dominio y los casos de uso dependen sólo de esta abstracción; el adaptador
// concreto que habla con la Graph API vive detrás de MetaReader y es el único
// que conoce el token y el cliente HTTP.
package ports

import (
	"context"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
)

// MetaReader expone las operaciones de SÓLO LECTURA contra Meta.
type MetaReader interface {
	// ListCampaigns devuelve las campañas de la cuenta configurada.
	ListCampaigns(ctx context.Context, q domain.CampaignQuery) ([]domain.Campaign, error)

	// GetCampaign devuelve una campaña puntual (para calcular el estado actual
	// en el paso propose).
	GetCampaign(ctx context.Context, id string) (domain.Campaign, error)

	// GetInsights devuelve el rendimiento por campaña para el período pedido.
	GetInsights(ctx context.Context, q domain.InsightQuery) ([]domain.Insight, error)

	// GetAudienceBreakdown devuelve el rendimiento segmentado por una dimensión
	// (edad, género, región, plataforma, posición) para el período pedido.
	GetAudienceBreakdown(ctx context.Context, q domain.AudienceQuery) (domain.AudienceBreakdown, error)

	// GetAdInsights devuelve el rendimiento por anuncio (creativo) para el
	// período pedido.
	GetAdInsights(ctx context.Context, q domain.AdQuery) ([]domain.AdInsight, error)

	// GetAdSets devuelve los conjuntos de anuncios de una campaña con su
	// presupuesto, para resolver dónde se administra la plata.
	GetAdSets(ctx context.Context, campaignID string) ([]domain.AdSet, error)

	// GetAdSet devuelve un conjunto de anuncios puntual.
	GetAdSet(ctx context.Context, id string) (domain.AdSet, error)

	// GetAd devuelve un anuncio puntual con su estado configurado y de entrega.
	GetAd(ctx context.Context, id string) (domain.Ad, error)

	// GetAdCopy devuelve un anuncio con el texto actual de su creativo.
	GetAdCopy(ctx context.Context, adID string) (domain.AdCopy, error)

	// ListAdSetAds lista los anuncios de un conjunto, con su estado.
	ListAdSetAds(ctx context.Context, adSetID string) ([]domain.Ad, error)

	// ListAdSets lista los conjuntos de una campaña (o de la cuenta) con su
	// estado de entrega, fase de aprendizaje y configuración de puja.
	ListAdSets(ctx context.Context, q domain.AdSetQuery) ([]domain.AdSet, error)

	// GetAdSetInsights devuelve el rendimiento por conjunto de anuncios.
	GetAdSetInsights(ctx context.Context, q domain.AdSetInsightQuery) ([]domain.AdSetInsight, error)

	// GetDailyInsights devuelve el rendimiento día por día del nivel pedido.
	GetDailyInsights(ctx context.Context, q domain.DailyQuery) (domain.DailySeries, error)

	// GetRecommendations devuelve las recomendaciones de Meta para la cuenta.
	// Una lista vacía es válida: Meta no encontró nada que mejorar.
	GetRecommendations(ctx context.Context) ([]domain.Recommendation, error)

	// GetOpportunityScore devuelve el puntaje de oportunidad (0 a 100) de la
	// cuenta, o nil si Meta no lo informa.
	GetOpportunityScore(ctx context.Context) (*float64, error)

	// GetAccountInfo devuelve el estado y el límite de gasto de la cuenta.
	GetAccountInfo(ctx context.Context) (domain.AccountInfo, error)

	// ListAdIssues devuelve los anuncios rechazados o con problemas.
	ListAdIssues(ctx context.Context) ([]domain.AdIssue, error)

	// ListActivities devuelve los cambios registrados en la cuenta desde since.
	ListActivities(ctx context.Context, since time.Time) ([]domain.Activity, error)

	// ListAudiences devuelve los públicos personalizados, similares y guardados.
	ListAudiences(ctx context.Context) ([]domain.AudienceInfo, error)

	// GetCustomAudience devuelve un público personalizado o similar puntual.
	GetCustomAudience(ctx context.Context, id string) (domain.AudienceInfo, error)

	// GetAudienceSources devuelve los píxeles y cuentas de Instagram de la
	// cuenta, de donde salen los públicos personalizados.
	GetAudienceSources(ctx context.Context) (domain.AudienceSources, error)

	// GetAdSetTargeting devuelve un conjunto con su segmentación entera.
	GetAdSetTargeting(ctx context.Context, id string) (domain.AdSetTargeting, error)

	// SearchTargeting busca intereses, regiones o ciudades para segmentar.
	SearchTargeting(ctx context.Context, s domain.TargetingSearch) ([]domain.TargetingOption, error)
}

// MetaWriter expone las operaciones de ESCRITURA contra Meta. Está separado de
// MetaReader a propósito: sólo el caso de uso de confirm (tras un propose
// válido) lo usa, nunca las tools de lectura (Constitución, Principios II y III).
type MetaWriter interface {
	// UpdateCampaignStatus pausa o activa una campaña (operación irreversible
	// sobre el estado real).
	UpdateCampaignStatus(ctx context.Context, campaignID string, status domain.CampaignStatus) error

	// UpdateCampaignBudget fija el presupuesto de una campaña que administra su
	// propio presupuesto. Mueve gasto real: sólo el confirm puede invocarlo.
	UpdateCampaignBudget(ctx context.Context, campaignID string, budget domain.Budget) error

	// UpdateAdSetBudget fija el presupuesto de un conjunto de anuncios. Mueve
	// gasto real: sólo el confirm puede invocarlo.
	UpdateAdSetBudget(ctx context.Context, adSetID string, budget domain.Budget) error

	// UpdateAdSetStatus pausa o activa un conjunto de anuncios.
	UpdateAdSetStatus(ctx context.Context, adSetID string, status domain.AdSetStatus) error

	// UpdateAdStatus pausa o activa un anuncio.
	UpdateAdStatus(ctx context.Context, adID string, status domain.AdStatus) error

	// CreateCustomAudience crea un público personalizado o similar y devuelve
	// su id. No gasta: el público se usa recién cuando un conjunto lo incluye.
	CreateCustomAudience(ctx context.Context, in domain.NewAudience) (string, error)

	// UpdateAdSetTargeting reemplaza la segmentación entera de un conjunto.
	UpdateAdSetTargeting(ctx context.Context, adSetID string, t domain.Targeting) error

	// CopyAd copia un anuncio a otro conjunto, pausado. Devuelve el id nuevo.
	CopyAd(ctx context.Context, adID, destAdSetID string) (string, error)

	// UpdateAdCopy cambia el texto de un anuncio: arma un creativo igual con
	// el texto nuevo y se lo pone al anuncio. Devuelve el id del creativo nuevo.
	UpdateAdCopy(ctx context.Context, adID string, change domain.CopyChange) (string, error)

	// CopyAdSet copia sólo el conjunto (sin sus anuncios) a una campaña,
	// pausado. Devuelve el id del conjunto nuevo. Los anuncios se copian
	// aparte con CopyAd: Meta copia menos de 3 objetos por pedido.
	CopyAdSet(ctx context.Context, adSetID, destCampaignID string) (string, error)

	// CreateCampaign crea una campaña de ventas pausada, sin presupuesto
	// propio. Devuelve el id nuevo.
	CreateCampaign(ctx context.Context, name string) (string, error)

	// CreateAdSet crea el conjunto de una campaña nueva, pausado y optimizado
	// para compras del píxel. Devuelve el id nuevo.
	CreateAdSet(ctx context.Context, in domain.NewAdSet) (string, error)

	// UploadAdImage sube una imagen a la cuenta y devuelve su hash.
	UploadAdImage(ctx context.Context, name string, data []byte) (string, error)

	// UploadAdVideo le pide a Meta que baje un video de una URL y devuelve su
	// id. Meta lo procesa después (VideoStatus).
	UploadAdVideo(ctx context.Context, name, fileURL string) (string, error)

	// VideoStatus es el estado del procesamiento del video: ready,
	// processing o error.
	VideoStatus(ctx context.Context, videoID string) (string, error)

	// CreateAd crea el creativo y el anuncio pausado. Devuelve el id del anuncio.
	CreateAd(ctx context.Context, ad domain.NewAd) (string, error)
}
