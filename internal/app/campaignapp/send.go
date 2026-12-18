package campaignapp

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain/mailcampaign"
	"github.com/mashats/meta-ads-manager/internal/domain/mailquota"
	"github.com/mashats/meta-ads-manager/internal/domain/recovery"
	"github.com/mashats/meta-ads-manager/internal/domain/registry"
	"github.com/mashats/meta-ads-manager/internal/ports"
)

// errRetryLater: Resend pidió esperar (429). El mail seguro no salió y la
// persona volvió a la fila; la pasada se corta.
var errRetryLater = errors.New("Resend pidió esperar")

// RunResult cuenta lo que pasó en una pasada.
type RunResult struct {
	Sent       int
	Uncertain  int
	Skipped    int
	Failed     int
	Stuck      int
	Finished   []int64  // campañas que terminaron
	Stopped    []string // campañas frenadas solas, con el motivo
	CapReached bool
	RetryLater bool
}

// Run es una pasada del trabajo fijo: para cada campaña que sale, si ya es
// el día y la hora de cada mitad, manda lo que le toca hoy sin pasar el
// tope diario del servidor.
func (s *Service) Run(ctx context.Context) (RunResult, error) {
	var res RunResult
	var err error
	if res.Stuck, err = s.d.Store.MarkStuckCampaignRecipients(ctx, s.now().Add(-stuckAfter)); err != nil {
		return res, err
	}
	campaigns, err := s.d.Store.SendingMailCampaigns(ctx)
	if err != nil {
		return res, err
	}
	for _, c := range campaigns {
		if err := s.runCampaign(ctx, c.InLocation(s.loc), &res); err != nil {
			if errors.Is(err, errRetryLater) {
				res.RetryLater = true
				return res, nil
			}
			return res, err
		}
	}
	q, err := s.d.Quota.Kind(ctx, mailquota.KindCampaign)
	if err != nil {
		return res, fmt.Errorf("leer el cupo de mails de campaña: %w", err)
	}
	res.CapReached = q.Free == 0
	return res, nil
}

func (s *Service) runCampaign(ctx context.Context, c mailcampaign.Campaign, res *RunResult) error {
	if stopped, err := s.autoStop(ctx, c, res); stopped || err != nil {
		return err
	}
	var cards map[int64]ProductCard
	for _, v := range c.Versions {
		if !c.VersionDue(v, s.now()) {
			continue
		}
		if cards == nil {
			var err error
			if cards, err = s.loadProducts(ctx, c); err != nil {
				return err
			}
		}
		shown, ok := cardsFor(v, cards)
		if !ok {
			return s.halt(ctx, c, "se frenó sola: los productos de la versión "+v.Label+" se quedaron sin stock", res)
		}
		reason, err := s.imageGone(ctx, v)
		if err != nil {
			return err
		}
		if reason != "" {
			return s.halt(ctx, c, reason, res)
		}
		if err := s.runVersion(ctx, c, v, shown, res); err != nil {
			return err
		}
	}
	done, err := s.d.Store.FinishMailCampaign(ctx, c.ID)
	if done {
		res.Finished = append(res.Finished, c.ID)
	}
	return err
}

// autoStop frena la campaña si el rebote o las quejas pasan el límite, o si
// el cupón ya no le dura a quien lo recibe hoy.
func (s *Service) autoStop(ctx context.Context, c mailcampaign.Campaign, res *RunResult) (bool, error) {
	h, err := s.d.Store.CampaignHealth(ctx, c.ID)
	if err != nil {
		return false, err
	}
	reason := h.BrakeReason()
	if reason == "" && !c.CouponLastsFor(s.now()) {
		reason = "se frenó sola: el envío se atrasó y el cupón ya no dura los días prometidos"
	}
	if reason == "" {
		return false, nil
	}
	return true, s.halt(ctx, c, reason, res)
}

func (s *Service) halt(ctx context.Context, c mailcampaign.Campaign, reason string, res *RunResult) error {
	err := s.d.Store.StopMailCampaign(context.WithoutCancel(ctx), c.Stopped("servidor", reason, s.now()))
	switch {
	case errors.Is(err, registry.ErrConflict):
		return nil // ya no salía: Franco la frenó recién
	case err != nil:
		return fmt.Errorf("frenar la campaña %d: %w", c.ID, err)
	}
	res.Stopped = append(res.Stopped, fmt.Sprintf("campaña %d: %s", c.ID, reason))
	return nil
}

// runVersion manda lo que le falta hoy a la mitad v, de a una persona. La
// base cuida el cupo de la mitad y el de mails de campaña al tomar a cada
// una; lo que no entra hoy queda en la fila y sale el próximo día de envío.
func (s *Service) runVersion(ctx context.Context, c mailcampaign.Campaign, v mailcampaign.Version, cards []ProductCard, res *RunResult) error {
	for {
		r, ok, err := s.d.Store.ClaimCampaignRecipient(ctx, mailcampaign.Claim{CampaignID: c.ID, Label: v.Label, At: s.now(),
			VersionQuota: c.PerVersionQuota(), Gate: s.d.Quota.Gate(mailquota.KindCampaign, 1)})
		if err != nil || !ok {
			return err
		}
		status, err := s.sendOne(ctx, c, v, cards, r)
		if err != nil {
			return err
		}
		res.count(status)
		if err := s.sleep(ctx, s.cfg.Pace); err != nil {
			return err
		}
	}
}

// sendOne manda el mail a r. Lo que se guarda usa un contexto que no se
// corta: un deploy en el medio no deja a la persona sin estado.
func (s *Service) sendOne(ctx context.Context, c mailcampaign.Campaign, v mailcampaign.Version, cards []ProductCard,
	r mailcampaign.Recipient) (mailcampaign.RecipientStatus, error) {
	keep := context.WithoutCancel(ctx)
	if r.Email == "" {
		return s.finish(keep, r.WithStatus(mailcampaign.RecipientSkipped, "sin mail (pidió borrar sus datos)"))
	}
	out, err := s.d.Unsubs.IsUnsubscribed(ctx, r.Email)
	if err != nil {
		// No se sabe si se dio de baja: vuelve a la fila y la pasada se corta.
		if rerr := s.d.Store.ReleaseCampaignRecipient(keep, r.ID); rerr != nil {
			return s.finish(keep, r.WithStatus(mailcampaign.RecipientFailed, "no se pudo revisar la baja ni devolver a la fila"))
		}
		return "", fmt.Errorf("revisar la baja del mail de campaña %d: %w", r.ID, err)
	}
	if out {
		return s.finish(keep, r.WithStatus(mailcampaign.RecipientSkipped, "la persona se dio de baja"))
	}
	msg, err := s.render(c, v, cards, r)
	if err != nil {
		return s.finish(keep, r.WithStatus(mailcampaign.RecipientFailed, err.Error()))
	}
	providerID, err := s.d.Mailer.Send(ctx, ports.OutgoingMail{
		To: r.Email, Subject: msg.Subject, Text: msg.Text, HTML: msg.HTML,
		UnsubscribeURL: s.unsubscribeURL(r), IdempotencyKey: "mail-campaign-" + strconv.FormatInt(r.ID, 10),
	})
	switch {
	case errors.Is(err, recovery.ErrMailRateLimited):
		if rerr := s.d.Store.ReleaseCampaignRecipient(keep, r.ID); rerr != nil {
			return s.finish(keep, r.WithStatus(mailcampaign.RecipientFailed, "Resend pidió esperar y no se pudo devolver a la fila: "+rerr.Error()))
		}
		return "", errRetryLater
	case errors.Is(err, recovery.ErrMailRejected):
		return s.finish(keep, r.WithStatus(mailcampaign.RecipientFailed, err.Error()))
	case err != nil:
		return s.finish(keep, r.WithStatus(mailcampaign.RecipientUncertain, err.Error()))
	}
	sent := r.WithStatus(mailcampaign.RecipientSent, "")
	at := s.now()
	sent.SentAt, sent.ProviderID = &at, providerID
	return s.finish(keep, sent)
}

func (s *Service) finish(ctx context.Context, r mailcampaign.Recipient) (mailcampaign.RecipientStatus, error) {
	if err := s.d.Store.UpdateCampaignRecipient(ctx, r); err != nil {
		return r.Status, fmt.Errorf("el mail de campaña %d quedó %s pero no se pudo guardar: %w", r.ID, r.Status, err)
	}
	return r.Status, nil
}

func (s *Service) unsubscribeURL(r mailcampaign.Recipient) string {
	if r.ID == 0 || s.d.Links == nil {
		return "#"
	}
	return s.d.Links.CampaignUnsubscribe(r.ID)
}

func (r *RunResult) count(st mailcampaign.RecipientStatus) {
	switch st {
	case mailcampaign.RecipientSent:
		r.Sent++
	case mailcampaign.RecipientUncertain:
		r.Uncertain++
	case mailcampaign.RecipientSkipped:
		r.Skipped++
	case mailcampaign.RecipientFailed:
		r.Failed++
	}
}

// Every corre una pasada ahora y después cada interval, hasta que ctx termine.
func (s *Service) Every(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		s.runAndLog(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *Service) runAndLog(ctx context.Context) {
	res, err := s.Run(ctx)
	if err != nil {
		slog.Error("mail de campaña: la pasada falló", "error", err)
		return
	}
	for _, msg := range res.Stopped {
		slog.Warn("mail de campaña: frenada sola", "motivo", msg)
	}
	if res.Stuck > 0 {
		slog.Warn("mail de campaña: mails colgados pasaron a en duda", "cantidad", res.Stuck)
	}
	if res.RetryLater {
		slog.Warn("mail de campaña: Resend pidió esperar; sigue en la próxima pasada", "enviados", res.Sent)
	}
	if n := res.Sent + res.Uncertain + res.Skipped + res.Failed; n > 0 || len(res.Finished) > 0 {
		slog.Info("mail de campaña: pasada", "enviados", res.Sent, "en_duda", res.Uncertain, "omitidos", res.Skipped,
			"fallidos", res.Failed, "terminadas", res.Finished, "tope_alcanzado", res.CapReached)
	}
}
