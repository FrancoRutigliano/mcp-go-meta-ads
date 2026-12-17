package campaignapp

import (
	"context"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/mailcampaign"
	"github.com/mashats/meta-ads-manager/internal/domain/recovery"
)

// VersionReport es el resultado de una mitad.
type VersionReport struct {
	mailcampaign.VersionStats
	Buyers     int          // personas del grupo que pagaron un pedido en los 7 días siguientes a su mail
	Orders     int          // esos pedidos
	Revenue    domain.Money // lo que pagaron
	CouponUses int          // usos del código de la mitad en Tiendanube (de cualquiera); -1 si no se pudo leer
}

// Report es la campaña con sus resultados por mitad.
type Report struct {
	Campaign mailcampaign.Campaign
	Versions []VersionReport
	// SalesError explica por qué faltan las ventas (Tiendanube no respondió).
	SalesError string
}

type sale struct {
	orders  int
	revenue int64
	buyer   bool
}

// Results cruza lo que avisó Resend y las ventas de Tiendanube, por mitad.
// Una compra cuenta si la pagó alguien del grupo hasta 7 días después de
// su mail (elegido por Franco el 17/12).
func (s *Service) Results(ctx context.Context, id int64) (Report, error) {
	c, err := s.Get(ctx, id)
	if err != nil {
		return Report{}, err
	}
	stats, err := s.d.Store.CampaignStats(ctx, id)
	if err != nil {
		return Report{}, err
	}
	rep := Report{Campaign: c}
	sales, err := s.sales(ctx, id)
	if err != nil {
		rep.SalesError = "no se pudieron leer las ventas de Tiendanube: " + err.Error()
	}
	for _, st := range stats {
		vr := VersionReport{VersionStats: st, CouponUses: -1}
		for _, sl := range sales[st.Label] {
			vr.Orders += sl.orders
			vr.Revenue.Cents += sl.revenue
			if sl.buyer {
				vr.Buyers++
			}
		}
		if v, ok := c.Version(st.Label); ok && v.Offer.CouponID != 0 {
			if n, err := s.d.Coupons.CouponUses(ctx, v.Offer.CouponID); err == nil {
				vr.CouponUses = n
			}
		} else {
			vr.CouponUses = 0
		}
		rep.Versions = append(rep.Versions, vr)
	}
	return rep, nil
}

// sales son las compras de cada persona del grupo, por mitad.
func (s *Service) sales(ctx context.Context, id int64) (map[string]map[int64]*sale, error) {
	sent, err := s.d.Store.CampaignSent(ctx, id)
	if err != nil || len(sent) == 0 {
		return nil, err
	}
	type mailed struct {
		label string
		at    time.Time
		id    int64
	}
	byEmail := map[string]mailed{}
	var first time.Time
	for _, r := range sent {
		at := r.ClaimedAt
		if r.SentAt != nil {
			at = r.SentAt
		}
		if at == nil {
			continue
		}
		byEmail[r.Email] = mailed{label: r.Version, at: *at, id: r.ID}
		if first.IsZero() || at.Before(first) {
			first = *at
		}
	}
	orders, err := s.d.Orders.ListPaidOrders(ctx, first)
	if err != nil {
		return nil, err
	}
	out := map[string]map[int64]*sale{}
	window := time.Duration(mailcampaign.SalesWindowDays) * 24 * time.Hour
	for _, o := range orders {
		m, ok := byEmail[recovery.NormalizeAddress(o.ContactEmail)]
		if !ok || o.PaidAt.Before(m.at) || o.PaidAt.Sub(m.at) > window {
			continue
		}
		if out[m.label] == nil {
			out[m.label] = map[int64]*sale{}
		}
		sl := out[m.label][m.id]
		if sl == nil {
			sl = &sale{buyer: true}
			out[m.label][m.id] = sl
		}
		sl.orders++
		sl.revenue += o.Total.Cents
	}
	return out, nil
}
