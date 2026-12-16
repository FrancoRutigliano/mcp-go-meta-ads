// Package resend manda los mails de recuperación con Resend. Es el único que
// conoce RESEND_API_KEY.
package resend

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"

	resendsdk "github.com/resend/resend-go/v4"

	"github.com/mashats/meta-ads-manager/internal/domain/recovery"
	"github.com/mashats/meta-ads-manager/internal/ports"
)

const requestTimeout = 20 * time.Second

// Mailer implementa ports.Mailer.
type Mailer struct {
	client *resendsdk.Client
	from   string
}

var _ ports.Mailer = (*Mailer)(nil)

// New arma el mailer. from es la dirección del dominio verificado.
func New(apiKey, from string) *Mailer {
	client := resendsdk.NewCustomClient(&http.Client{Timeout: requestTimeout}, apiKey)
	return &Mailer{client: client, from: from}
}

// newWithBaseURL apunta un mailer nuevo a otra URL (tests). Se cambia la URL
// del mismo cliente: los servicios del SDK guardan un puntero a él.
func newWithBaseURL(apiKey, from, base string) (*Mailer, error) {
	m := New(apiKey, from)
	u, err := url.Parse(base)
	if err != nil {
		return nil, err
	}
	m.client.BaseURL = u
	return m, nil
}

// Send manda el mail con diseño y su versión en texto, con el pedido de baja en un clic
// (RFC 8058). Un 4xx de Resend (menos 409, un envío en curso con la misma
// llave) es un rechazo seguro: el mail no salió. Lo demás deja la duda.
func (m *Mailer) Send(ctx context.Context, out ports.OutgoingMail) (string, error) {
	req := &resendsdk.SendEmailRequest{
		From: m.from, To: []string{out.To}, Subject: out.Subject, Text: out.Text, Html: out.HTML,
		Headers: map[string]string{
			"List-Unsubscribe":      "<" + out.UnsubscribeURL + ">",
			"List-Unsubscribe-Post": "List-Unsubscribe=One-Click",
		},
	}
	resp, err := m.client.Emails.SendWithOptions(ctx, req, &resendsdk.SendEmailOptions{IdempotencyKey: out.IdempotencyKey})
	if err != nil {
		return "", classify(err)
	}
	if resp == nil || resp.Id == "" {
		return "", errors.New("Resend no devolvió el id del mail")
	}
	return resp.Id, nil
}

func classify(err error) error {
	var limited *resendsdk.RateLimitError
	if errors.As(err, &limited) {
		return fmt.Errorf("%w (429): %w: límite de envíos de Resend", recovery.ErrMailRejected, recovery.ErrMailRateLimited)
	}
	var re *resendsdk.ResendError
	if errors.As(err, &re) {
		code := re.StatusCode
		if code >= 400 && code < 500 && code != http.StatusConflict {
			return fmt.Errorf("%w (%d): %s", recovery.ErrMailRejected, code, re.Message)
		}
	}
	var missing *resendsdk.MissingRequiredFieldsError
	if errors.As(err, &missing) {
		return fmt.Errorf("%w: %v", recovery.ErrMailRejected, err)
	}
	return fmt.Errorf("no se sabe si Resend mandó el mail: %w", err)
}
