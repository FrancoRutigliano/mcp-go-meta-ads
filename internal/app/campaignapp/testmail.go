package campaignapp

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/mashats/meta-ads-manager/internal/domain/mailcampaign"
	"github.com/mashats/meta-ads-manager/internal/domain/mailquota"
	"github.com/mashats/meta-ads-manager/internal/domain/recovery"
	"github.com/mashats/meta-ads-manager/internal/ports"
)

// La prueba obligatoria (DECISIONES.md #63): cada versión de una campaña
// pendiente sale a los mails de confianza de Franco (TEST_MAIL_RECIPIENTS)
// por el mismo camino que el real y exactamente igual (mismo asunto, sin
// marca de prueba), con un nombre de ejemplo; primero A y después B. No arma el grupo,
// no crea cupones y no cuenta para los resultados ni el aprendizaje, pero sí
// para el tope diario de mails de campaña. Sin una prueba del contenido
// actual, marcada por Franco, la campaña no se aprueba.

// TestResult es lo que salió en una prueba. No lleva las direcciones: son
// de Franco y no pasan por Duet.
type TestResult struct {
	Test       mailcampaign.TestMail
	Versions   []string
	Recipients int
}

// TestState dice si la campaña tiene una prueba del contenido de hoy.
type TestState struct {
	Current string                // huella del contenido de hoy
	Last    mailcampaign.TestMail // última prueba que salió entera
	Found   bool
}

// Ready: la última prueba que salió es del contenido de hoy.
func (t TestState) Ready() bool { return t.Found && t.Last.Fingerprint == t.Current }

// sampleVersion es una versión con los productos que hoy se muestran.
type sampleVersion struct {
	version mailcampaign.Version
	cards   []ProductCard
}

// SendTest manda cada versión de la campaña pendiente a los mails de prueba.
func (s *Service) SendTest(ctx context.Context, id int64) (TestResult, error) {
	const op = "campaignapp.SendTest"
	c, err := s.Get(ctx, id)
	if err != nil {
		return TestResult{}, err
	}
	switch {
	case c.Status != mailcampaign.StatusPending:
		return TestResult{}, invalid(op, mailcampaign.ErrTestNotForPending)
	case c.Expired(s.now()):
		return TestResult{}, invalid(op, mailcampaign.ErrApprovalExpired)
	case len(s.cfg.TestRecipients) == 0:
		return TestResult{}, invalid(op, mailcampaign.ErrNoTestRecipients)
	}
	// Una campaña que no se puede aprobar por stock o imagen no vale la prueba.
	if err := s.checkImages(ctx, c); err != nil {
		return TestResult{}, err
	}
	cards, err := s.sellableProducts(ctx, c)
	if err != nil {
		return TestResult{}, err
	}
	versions, fingerprint, err := s.renderSample(c, cards)
	if err != nil {
		return TestResult{}, err
	}
	// Una prueba igual por día: repetirla sólo gasta cupo.
	last, found, err := s.d.Store.LatestCampaignTest(ctx, c.ID)
	if err != nil {
		return TestResult{}, fmt.Errorf("leer la prueba de la campaña %d: %w", c.ID, err)
	}
	if found && last.Fingerprint == fingerprint && !last.CreatedAt.Before(s.startOfDay()) {
		return TestResult{}, invalid(op, mailcampaign.ErrTestAlreadySent)
	}
	mails := len(versions) * len(s.cfg.TestRecipients)
	t, ok, err := s.d.Store.ReserveCampaignTest(ctx, mailcampaign.TestMail{CampaignID: c.ID, Fingerprint: fingerprint,
		Mails: mails, Status: mailcampaign.TestSending, CreatedAt: s.now()}, s.d.Quota.Gate(mailquota.KindTest, mails))
	if err != nil {
		return TestResult{}, fmt.Errorf("reservar la prueba de la campaña %d: %w", c.ID, err)
	}
	if !ok {
		return TestResult{}, invalid(op, mailcampaign.ErrTestCapReached)
	}
	return s.deliverTest(ctx, c, t, versions)
}

// deliverTest manda los mails de la prueba reservada y guarda cómo terminó.
// El primer error corta: una prueba a medias no habilita la aprobación.
func (s *Service) deliverTest(ctx context.Context, c mailcampaign.Campaign, t mailcampaign.TestMail, versions []sampleVersion) (TestResult, error) {
	keep := context.WithoutCancel(ctx)
	unsubscribe := s.testUnsubscribeURL(t.ID)
	attempted, total := 0, len(versions)*len(s.cfg.TestRecipients)
	labels := make([]string, 0, len(versions))
	for _, v := range versions {
		labels = append(labels, v.version.Label)
		msg, err := s.renderFor(c, v.version, v.cards, sampleName, unsubscribe)
		if err != nil {
			return TestResult{}, errors.Join(err, s.d.Store.FinishCampaignTest(keep,
				t.Finished(mailcampaign.TestFailed, attempted, err.Error())))
		}
		for i, to := range s.cfg.TestRecipients {
			attempted++
			_, err := s.d.Mailer.Send(ctx, ports.OutgoingMail{
				To: to, Subject: msg.Subject, Text: msg.Text, HTML: msg.HTML,
				UnsubscribeURL: unsubscribe,
				IdempotencyKey: "mail-campaign-test-" + strconv.FormatInt(t.ID, 10) + "-" + v.version.Label + "-" + strconv.Itoa(i),
			})
			if err != nil {
				// El error de Resend puede traer la dirección: no se guarda ni se devuelve.
				detail := testFailure(err)
				return TestResult{}, errors.Join(fmt.Errorf("la prueba de la campaña %d no salió entera: %s", c.ID, detail),
					s.d.Store.FinishCampaignTest(keep, t.Finished(mailcampaign.TestFailed, attempted, detail)))
			}
			if attempted == total {
				break
			}
			if err := s.sleep(ctx, s.cfg.Pace); err != nil {
				return TestResult{}, errors.Join(err, s.d.Store.FinishCampaignTest(keep,
					t.Finished(mailcampaign.TestFailed, attempted, "se cortó a la mitad")))
			}
		}
	}
	sent := t.Finished(mailcampaign.TestSent, attempted, "")
	if err := s.d.Store.FinishCampaignTest(keep, sent); err != nil {
		return TestResult{}, fmt.Errorf("la prueba de la campaña %d salió pero no se pudo guardar: %w", c.ID, err)
	}
	return TestResult{Test: sent, Versions: labels, Recipients: len(s.cfg.TestRecipients)}, nil
}

// TestState compara la última prueba con el contenido de hoy.
func (s *Service) TestState(ctx context.Context, c mailcampaign.Campaign) (TestState, error) {
	cards, err := s.loadProducts(ctx, c)
	if err != nil {
		return TestState{}, err
	}
	return s.testState(ctx, c, cards)
}

func (s *Service) testState(ctx context.Context, c mailcampaign.Campaign, cards map[int64]ProductCard) (TestState, error) {
	_, current, err := s.renderSample(c, cards)
	if err != nil {
		return TestState{}, err
	}
	last, found, err := s.d.Store.LatestCampaignTest(ctx, c.ID)
	if err != nil {
		return TestState{}, fmt.Errorf("leer la prueba de la campaña %d: %w", c.ID, err)
	}
	return TestState{Current: current, Last: last, Found: found}, nil
}

// checkTest es el check obligatorio de Approve, antes del código.
func (s *Service) checkTest(ctx context.Context, c mailcampaign.Campaign, cards map[int64]ProductCard, seen string) error {
	st, err := s.testState(ctx, c, cards)
	if err != nil {
		return err
	}
	if err := mailcampaign.CheckTest(st.Last, st.Found, st.Current, seen); err != nil {
		return invalid("campaignapp.checkTest", err)
	}
	return nil
}

// renderSample arma cada versión como la ve una clienta de ejemplo (la
// misma vista previa de la página) y la huella de todo ese contenido. El
// link de baja queda afuera: cada prueba lleva el suyo.
func (s *Service) renderSample(c mailcampaign.Campaign, cards map[int64]ProductCard) ([]sampleVersion, string, error) {
	out := make([]sampleVersion, 0, len(c.Versions))
	parts := []string{strconv.FormatInt(c.ID, 10)}
	for _, v := range c.Versions {
		shown, _ := cardsFor(v, cards)
		m, err := s.renderFor(c, v, shown, sampleName, "#")
		if err != nil {
			return nil, "", err
		}
		out = append(out, sampleVersion{version: v, cards: shown})
		parts = append(parts, v.Label, m.Subject, m.HTML, m.Text)
	}
	return out, mailcampaign.Fingerprint(parts...), nil
}

func (s *Service) testUnsubscribeURL(testID int64) string {
	if s.d.Links == nil {
		return "#"
	}
	return s.d.Links.CampaignTestUnsubscribe(testID)
}

// testFailure dice por qué no salió un mail de prueba, sin el texto de
// Resend (que puede traer la dirección de Franco).
func testFailure(err error) string {
	switch {
	case errors.Is(err, recovery.ErrMailRateLimited):
		return "Resend pidió esperar: probá de nuevo en unos minutos"
	case errors.Is(err, recovery.ErrMailRejected):
		return "Resend rechazó un mail de la prueba: revisá TEST_MAIL_RECIPIENTS y el remitente en Railway"
	default:
		return "no se sabe si un mail de la prueba salió (falló la conexión con Resend): probá de nuevo"
	}
}
