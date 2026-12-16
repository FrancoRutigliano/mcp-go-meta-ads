// Package tiendanube es el adaptador contra la API pública de Tiendanube:
// productos, stock, pedidos y carritos abandonados. Es el único que conoce el
// token de la tienda. Lo único que escribe es el cupón de un carrito, y sólo
// lo llama el envío aprobado de un mail de recuperación (DECISIONES.md #46).
package tiendanube

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
)

const (
	defaultBaseURL   = "https://api.tiendanube.com/v1"
	defaultUserAgent = "Claude Duet Metrics"
	defaultPerPage   = 200
	// defaultMaxPages acota una consulta: 50 páginas de 200 son 10.000 pedidos.
	defaultMaxPages = 50
	requestTimeout  = 20 * time.Second
	// defaultRetryWait es la espera antes de repetir una página frenada (429).
	defaultRetryWait = 2 * time.Second
	maxBodyBytes     = 20 << 20
)

// Client habla con la API de Tiendanube de una sola tienda.
type Client struct {
	token     string // secreto — no debe loguearse jamás
	storeID   string
	baseURL   string
	userAgent string
	http      *http.Client
	perPage   int
	maxPages  int
	retryWait time.Duration
}

// Option configura el cliente.
type Option func(*Client)

// WithBaseURL cambia la URL de la API (tests).
func WithBaseURL(u string) Option { return func(c *Client) { c.baseURL = strings.TrimRight(u, "/") } }

// WithUserAgent cambia el User-Agent que exige Tiendanube.
func WithUserAgent(ua string) Option {
	return func(c *Client) {
		if ua != "" {
			c.userAgent = ua
		}
	}
}

// New arma el cliente para la tienda storeID.
func New(token, storeID string, opts ...Option) *Client {
	c := &Client{
		token: token, storeID: storeID, baseURL: defaultBaseURL, userAgent: defaultUserAgent,
		http: &http.Client{
			Timeout: requestTimeout,
			// El token va en un encabezado propio que Go no borra al redirigir:
			// una redirección se trata como error y el token no sale de la API.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		}, perPage: defaultPerPage, maxPages: defaultMaxPages, retryWait: defaultRetryWait,
	}
	for _, o := range opts {
		o(c)
	}
	return c
}

// apiError es el cuerpo de error de Tiendanube.
type apiError struct {
	Code        int    `json:"code"`
	Message     string `json:"message"`
	Description string `json:"description"`
}

// errLastPage marca el 404 que Tiendanube devuelve al pasarse de la última página.
var errLastPage = errors.New("última página")

// get pide path con params y decodifica la respuesta en out.
func (c *Client) get(ctx context.Context, op, path string, params url.Values, out any) error {
	u := fmt.Sprintf("%s/%s%s", c.baseURL, c.storeID, path)
	if len(params) > 0 {
		u += "?" + params.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return domain.NewError(domain.KindInvalidInput, op, err)
	}
	return c.do(req, op, out)
}

// post manda payload como JSON a path y decodifica la respuesta en out.
func (c *Client) post(ctx context.Context, op, path string, payload, out any) error {
	return c.send(ctx, op, http.MethodPost, path, payload, out)
}

// send hace un pedido con payload como JSON (nil = sin cuerpo) y decodifica
// la respuesta en out.
func (c *Client) send(ctx context.Context, op, method, path string, payload, out any) error {
	var body io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return domain.NewError(domain.KindInvalidInput, op, err)
		}
		body = bytes.NewReader(raw)
	}
	u := fmt.Sprintf("%s/%s%s", c.baseURL, c.storeID, path)
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return domain.NewError(domain.KindInvalidInput, op, err)
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return c.do(req, op, out)
}

// do firma el pedido con el token y decodifica una respuesta 200/201/204.
func (c *Client) do(req *http.Request, op string, out any) error {
	req.Header.Set("Authentication", "bearer "+c.token)
	req.Header.Set("User-Agent", c.userAgent)
	resp, err := c.http.Do(req)
	if err != nil {
		return domain.NewError(domain.KindUpstream, op, fmt.Errorf("Tiendanube no respondió: %w", err))
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	if err != nil {
		return domain.NewError(domain.KindUpstream, op, fmt.Errorf("no se pudo leer la respuesta: %w", err))
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusNoContent {
		return statusError(op, resp.StatusCode, body)
	}
	if len(bytes.TrimSpace(body)) == 0 {
		return nil // p. ej. un DELETE sin cuerpo
	}
	if err := json.Unmarshal(body, out); err != nil {
		return domain.NewError(domain.KindUpstream, op, fmt.Errorf("respuesta ilegible de Tiendanube: %w", err))
	}
	return nil
}

func statusError(op string, status int, body []byte) error {
	var ae apiError
	_ = json.Unmarshal(body, &ae) // si no es JSON, queda el código HTTP
	detail := fmt.Errorf("Tiendanube respondió %d: %s", status,
		strings.TrimSpace(ae.Message+" "+ae.Description+" "+fieldErrors(body)))
	switch {
	case status == http.StatusNotFound && strings.HasPrefix(ae.Description, "Last page is"):
		return errLastPage
	case status == http.StatusNotFound:
		return domain.NewError(domain.KindNotFound, op, detail)
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return domain.NewError(domain.KindUnauthorized, op, detail)
	case status == http.StatusTooManyRequests:
		return domain.NewError(domain.KindRateLimited, op, detail)
	case status == http.StatusBadRequest || status == http.StatusUnprocessableEntity:
		return domain.NewError(domain.KindInvalidInput, op, detail)
	}
	return domain.NewError(domain.KindUpstream, op, detail)
}

// fieldErrors junta los errores por campo de un 422 de Tiendanube
// ({"code": ["The code has already been taken."]}), ordenados por campo.
func fieldErrors(body []byte) string {
	var fields map[string]json.RawMessage
	if json.Unmarshal(body, &fields) != nil {
		return ""
	}
	keys := make([]string, 0, len(fields))
	for k := range fields {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var parts []string
	for _, k := range keys {
		var msgs []string
		if json.Unmarshal(fields[k], &msgs) == nil && len(msgs) > 0 {
			parts = append(parts, k+": "+strings.Join(msgs, " "))
		}
	}
	return strings.Join(parts, "; ")
}

// pages recorre las páginas de path hasta la última y junta los elementos.
func pages[T any](ctx context.Context, c *Client, op, path string, params url.Values) ([]T, error) {
	return pagesUpTo[T](ctx, c, op, path, params, c.maxPages, 0)
}

// pagesUpTo es pages con otro tope de páginas: la copia diaria de clientes
// recorre la tienda entera (DECISIONES.md #61). Con retries, una página que
// Tiendanube frena por exceso de pedidos (429) se vuelve a pedir, hasta
// retries veces, esperando c.retryWait y el doble cada vez (2, 4, 8 s).
func pagesUpTo[T any](ctx context.Context, c *Client, op, path string, params url.Values, maxPages, retries int) ([]T, error) {
	var all []T
	for page := 1; ; page++ {
		p := url.Values{}
		for k, v := range params {
			p[k] = v
		}
		p.Set("per_page", strconv.Itoa(c.perPage))
		p.Set("page", strconv.Itoa(page))
		var batch []T
		err := c.get(ctx, op, path, p, &batch)
		for try := 0; try < retries && err != nil && domain.KindOf(err) == domain.KindRateLimited; try++ {
			if waitErr := sleepCtx(ctx, c.retryWait<<try); waitErr != nil {
				return nil, domain.NewError(domain.KindUpstream, op, waitErr)
			}
			batch = nil
			err = c.get(ctx, op, path, p, &batch)
		}
		if errors.Is(err, errLastPage) {
			return all, nil
		}
		if err != nil {
			return nil, err
		}
		all = append(all, batch...)
		if len(batch) < c.perPage {
			return all, nil
		}
		if page == maxPages {
			return nil, domain.NewError(domain.KindInvalidInput, op,
				fmt.Errorf("la consulta trae más de %d resultados: acotá el período", maxPages*c.perPage))
		}
	}
}

// sleepCtx espera d o hasta que se cancele ctx.
func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
