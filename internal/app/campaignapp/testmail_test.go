package campaignapp

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/mailcampaign"
	"github.com/mashats/meta-ads-manager/internal/domain/mailquota"
	"github.com/mashats/meta-ads-manager/internal/domain/recovery"
)

// tested manda la prueba de la campaña y devuelve la huella que Franco
// marca en la página. Limpia los mails de prueba del fake.
func (e *env) tested(t *testing.T, id int64) string {
	t.Helper()
	if _, err := e.svc.SendTest(context.Background(), id); err != nil {
		t.Fatalf("SendTest: %v", err)
	}
	c, err := e.svc.Get(context.Background(), id)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	st, err := e.svc.TestState(context.Background(), c)
	if err != nil || !st.Ready() {
		t.Fatalf("TestState: %+v %v", st, err)
	}
	e.mailer.sent = nil
	return st.Current
}

func TestSendTestMailsEveryVersionToTrustedAddresses(t *testing.T) {
	e := newEnv(t)
	e.svc.cfg.TestRecipients = []string{"franco@x.com", "socia@x.com"}
	p := e.propose(t, offerDraft())

	res, err := e.svc.SendTest(context.Background(), p.Campaign.ID)
	if err != nil {
		t.Fatalf("SendTest: %v", err)
	}
	if len(e.mailer.sent) != 4 || res.Recipients != 2 || strings.Join(res.Versions, ",") != "A,B" {
		t.Fatalf("mails %d, resultado %+v", len(e.mailer.sent), res)
	}
	to := map[string]int{}
	for _, m := range e.mailer.sent {
		to[m.To]++
		if strings.Contains(m.Subject, "Prueba") || m.IdempotencyKey == "" || !strings.Contains(m.UnsubscribeURL, "/baja-prueba") {
			t.Errorf("mail de prueba mal armado: %+v", m)
		}
		if !strings.Contains(m.HTML, "María") || !strings.Contains(m.HTML, "utm_content=") {
			t.Errorf("la prueba tiene que verse como el mail real: %s", m.HTML)
		}
	}
	if to["franco@x.com"] != 2 || to["socia@x.com"] != 2 {
		t.Fatalf("destinatarios %v", to)
	}
	if !strings.Contains(e.mailer.sent[3].HTML, "ENVIOB") || !strings.Contains(e.mailer.sent[3].HTML, "utm_content=B") {
		t.Fatalf("la versión B lleva su cupón: %s / %s", e.mailer.sent[3].Subject, e.mailer.sent[3].HTML)
	}
	if len(e.coupons.created) != 0 || len(e.store.recipients) != 0 {
		t.Fatal("la prueba no crea cupones ni arma el grupo")
	}
	if res.Test.Status != mailcampaign.TestSent || res.Test.Mails != 4 || res.Test.Fingerprint == "" {
		t.Fatalf("prueba guardada %+v", res.Test)
	}
	if got, _ := e.svc.Get(context.Background(), p.Campaign.ID); got.Status != mailcampaign.StatusPending {
		t.Fatal("la prueba no aprueba la campaña")
	}
}

func TestSendTestRefusals(t *testing.T) {
	t.Run("sin mails de prueba", func(t *testing.T) {
		e := newEnv(t)
		e.svc.cfg.TestRecipients = nil
		p := e.propose(t, subjectDraft())
		if _, err := e.svc.SendTest(context.Background(), p.Campaign.ID); !errors.Is(err, mailcampaign.ErrNoTestRecipients) {
			t.Fatalf("sin destinatarios: %v", err)
		}
	})
	t.Run("campaña que ya sale", func(t *testing.T) {
		e := newEnv(t)
		c := e.approve(t, subjectDraft())
		if _, err := e.svc.SendTest(context.Background(), c.ID); !errors.Is(err, mailcampaign.ErrTestNotForPending) {
			t.Fatalf("no pendiente: %v", err)
		}
	})
	t.Run("sin stock", func(t *testing.T) {
		e := newEnv(t)
		p := e.propose(t, subjectDraft())
		e.products.products[2] = product(2, 0)
		if _, err := e.svc.SendTest(context.Background(), p.Campaign.ID); !errors.Is(err, mailcampaign.ErrOutOfStock) {
			t.Fatalf("sin stock: %v", err)
		}
	})
	t.Run("no entra en el cupo de pruebas", func(t *testing.T) {
		e := newEnv(t)
		p := e.propose(t, subjectDraft())
		e.store.setTestCap(1)
		_, err := e.svc.SendTest(context.Background(), p.Campaign.ID)
		if !errors.Is(err, mailcampaign.ErrTestCapReached) || len(e.mailer.sent) != 0 {
			t.Fatalf("tope: %v, %d mails", err, len(e.mailer.sent))
		}
	})
	t.Run("la misma prueba dos veces el mismo día", func(t *testing.T) {
		e := newEnv(t)
		p := e.propose(t, subjectDraft())
		e.tested(t, p.Campaign.ID)
		if _, err := e.svc.SendTest(context.Background(), p.Campaign.ID); !errors.Is(err, mailcampaign.ErrTestAlreadySent) ||
			len(e.mailer.sent) != 0 {
			t.Fatalf("repetida: %v, %d mails", err, len(e.mailer.sent))
		}
		e.now = e.now.AddDate(0, 0, 1)
		if _, err := e.svc.SendTest(context.Background(), p.Campaign.ID); err != nil {
			t.Fatalf("al día siguiente se puede repetir: %v", err)
		}
	})
	for _, err := range []error{recovery.ErrMailRejected, errors.New("rechazado: franco@x.com no existe")} {
		t.Run("Resend falla: "+err.Error(), func(t *testing.T) {
			e := newEnv(t)
			p := e.propose(t, subjectDraft())
			e.mailer.err = err
			got := func() error { _, err := e.svc.SendTest(context.Background(), p.Campaign.ID); return err }()
			if got == nil || strings.Contains(got.Error(), "franco@x.com") || strings.Contains(e.store.tests[0].Detail, "franco@x.com") {
				t.Fatalf("tenía que fallar sin mostrar la dirección: %v / %q", got, e.store.tests[0].Detail)
			}
			if e.store.tests[0].Status != mailcampaign.TestFailed || e.store.tests[0].Mails != 1 {
				t.Fatalf("prueba fallida %+v", e.store.tests[0])
			}
			c, _ := e.svc.Get(context.Background(), p.Campaign.ID)
			if st, _ := e.svc.TestState(context.Background(), c); st.Ready() {
				t.Fatal("una prueba fallida no habilita la aprobación")
			}
		})
	}
}

func TestTestMailsCountForTheTestQuota(t *testing.T) {
	e := newEnv(t)
	p := e.propose(t, subjectDraft())
	e.tested(t, p.Campaign.ID)
	q, err := e.svc.d.Quota.Kind(context.Background(), mailquota.KindTest)
	if err != nil || q.Used != 2 {
		t.Fatalf("la prueba cuenta para el cupo de pruebas: %+v, %v", q, err)
	}
	if c, _ := e.svc.d.Quota.Kind(context.Background(), mailquota.KindCampaign); c.Used != 0 {
		t.Fatalf("la prueba no gasta el cupo de las campañas: %+v", c)
	}
}

func TestApproveNeedsTheTestAndTheCheck(t *testing.T) {
	t.Run("sin prueba no se gasta el código", func(t *testing.T) {
		e := newEnv(t)
		p := e.propose(t, subjectDraft())
		_, err := e.svc.Approve(context.Background(), p.Campaign.ID, "123456", "")
		if !errors.Is(err, mailcampaign.ErrTestMissing) || domain.KindOf(err) != domain.KindInvalidInput || len(e.verifier.got) != 0 {
			t.Fatalf("sin prueba: %v, códigos %d", err, len(e.verifier.got))
		}
	})
	t.Run("con prueba y sin check", func(t *testing.T) {
		e := newEnv(t)
		p := e.propose(t, subjectDraft())
		e.tested(t, p.Campaign.ID)
		if _, err := e.svc.Approve(context.Background(), p.Campaign.ID, "123456", ""); !errors.Is(err, mailcampaign.ErrTestNotChecked) ||
			len(e.verifier.got) != 0 {
			t.Fatalf("sin check: %v", err)
		}
	})
	t.Run("si la campaña cambia, el check se borra", func(t *testing.T) {
		e := newEnv(t)
		p := e.propose(t, subjectDraft())
		seen := e.tested(t, p.Campaign.ID)
		changed := product(1, 3)
		changed.Name = "Sombrero nuevo"
		e.products.products[1] = changed
		if _, err := e.svc.Approve(context.Background(), p.Campaign.ID, "123456", seen); !errors.Is(err, mailcampaign.ErrTestOutdated) ||
			len(e.verifier.got) != 0 {
			t.Fatalf("contenido cambiado: %v", err)
		}
		c, _ := e.svc.Get(context.Background(), p.Campaign.ID)
		if st, _ := e.svc.TestState(context.Background(), c); st.Ready() || !st.Found {
			t.Fatalf("la prueba vieja ya no vale: %+v", st)
		}
		again := e.tested(t, p.Campaign.ID)
		if again == seen {
			t.Fatal("la huella tenía que cambiar")
		}
		if _, err := e.svc.Approve(context.Background(), p.Campaign.ID, "123456", again); err != nil {
			t.Fatalf("con la prueba nueva: %v", err)
		}
	})
	t.Run("el check de otra campaña no sirve", func(t *testing.T) {
		e := newEnv(t)
		first := e.propose(t, subjectDraft())
		second := e.propose(t, offerDraft())
		seen := e.tested(t, first.Campaign.ID)
		e.tested(t, second.Campaign.ID)
		if _, err := e.svc.Approve(context.Background(), second.Campaign.ID, "123456", seen); !errors.Is(err, mailcampaign.ErrTestOutdated) {
			t.Fatalf("check cruzado: %v", err)
		}
	})
}
