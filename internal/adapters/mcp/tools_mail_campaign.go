package mcp

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/mashats/meta-ads-manager/internal/app/campaignapp"
	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/mailcampaign"
)

// CampaignLinks arma los links donde Franco aprueba o frena un mail de campaña.
type CampaignLinks interface {
	CampaignApprove(id int64) (string, time.Time)
	CampaignStop(id int64) (string, time.Time)
}

const campaignDateLayout = "2006-01-02"

// mailCampaignTools son las del mail de campaña (DECISIONES.md #62).
func mailCampaignTools(svc *campaignapp.Service, links CampaignLinks) []server.ServerTool {
	return []server.ServerTool{
		{Tool: proposeMailCampaignTool(), Handler: proposeMailCampaignHandler(svc, links)},
		{Tool: getMailCampaignsTool(), Handler: getMailCampaignsHandler(svc)},
		{Tool: campaignStopLinkTool(), Handler: campaignStopLinkHandler(svc, links)},
		{Tool: sendTestMailTool(), Handler: sendTestMailHandler(svc, links)},
	}
}

func proposeMailCampaignTool() mcp.Tool {
	versionSchema := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"subject": map[string]any{"type": "string", "description": "Asunto, una línea, hasta 150 caracteres. Puede llevar {nombre}."},
			"body": map[string]any{"type": "string", "description": "Opcional con imagen: texto en texto plano, hasta 3000 caracteres, párrafos separados por una línea en blanco. " +
				"Sin saludo (con texto, el servidor pone \"¡Hola, María!\"), sin links y sin el código del cupón. Puede llevar {nombre}. " +
				"Va texto, imagen o las dos cosas; los mails que mejor funcionaron son imagen grande, poco texto y un solo botón."},
			"image_key": map[string]any{"type": "string", "description": fmt.Sprintf("Opcional: imagen principal, un archivo de uploads/ del bucket "+
				"(Franco la sube con /subir; ver list_creatives), .jpg, .png o .gif de hasta %d MB, idealmente 1200 px de ancho. "+
				"Va arriba, ocupa el ancho del mail y al tocarla lleva al mismo link que el botón.", mailcampaign.MaxImageBytes>>20)},
			"image_alt": map[string]any{"type": "string", "description": "Con image_key, obligatorio: qué muestra la imagen, en una línea de hasta 120 caracteres " +
				"(se lee si el mail no muestra imágenes; ej. \"Capelinas de verano con 20 % off\")."},
			"product_ids":   map[string]any{"type": "array", "items": map[string]any{"type": "number"}, "description": "Opcional: hasta 4 productos de Tiendanube con stock, con foto y precio."},
			"send_hour":     map[string]any{"type": "number", "description": "Hora de Argentina desde la que sale cada día, de 6 a 22."},
			"offer_kind":    map[string]any{"type": "string", "enum": []string{"descuento", "envio_gratis"}, "description": "Opcional: cupón de la mitad."},
			"offer_percent": map[string]any{"type": "number", "description": "Sólo descuento: de 5 a 50."},
			"coupon_code":   map[string]any{"type": "string", "description": "Con oferta: código de 4 a 20 letras y números, distinto en cada mitad (ej. VERANOB)."},
		},
		"required": []string{"subject", "send_hour"},
	}
	return newTool("propose_mail_campaign",
		fmt.Sprintf("Propone un mail de campaña a un grupo de clientes, con una versión o con dos (A y B) para probar UNA sola cosa. "+
			"NO manda nada ni crea cupones: la guarda pendiente y devuelve el link donde Franco ve las dos versiones y la aprueba con su código. "+
			"Al aprobar, el servidor congela el grupo (sólo los que aceptan novedades, sin los dados de baja ni los que recibieron otra "+
			"campaña en los últimos %d días), lo parte en dos mitades al azar, crea un cupón compartido por mitad en Tiendanube y "+
			"después manda solo, cada día, daily_limit mails repartidos mitad y mitad, desde la hora de cada versión, sin pasar el cupo "+
			"diario de mails de campaña (ver get_mail_quota; lo que no entra un día sale al siguiente). Se frena solo si rebota más del 3 %% o hay más de 1 queja cada 1000, "+
			"si los productos se quedan sin stock, si se borra la imagen o si el cupón ya no alcanza. Con dos versiones tienen que diferir sólo en variable: "+
			"asunto, contenido (texto, imagen y productos), oferta (cupón) u horario (send_hour). Los links llevan utm_campaign=campana-<id> y "+
			"utm_content=A/B. Los resultados por mitad (entregas, aperturas, clics, ventas de 7 días) salen en get_mail_campaigns. "+
			"Responde JSON {ok, data, error}.", mailcampaign.RecentlyMailedDays),
		registryWrite(),
		mcp.WithString("name", mcp.Required(), mcp.Description("Nombre corto, hasta 80 caracteres (ej. \"Semana 1: asunto\").")),
		mcp.WithString("variable", mcp.Enum("asunto", "contenido", "oferta", "horario"),
			mcp.Description("Lo único que cambia entre A y B. Obligatorio con dos versiones; sin variable con una sola.")),
		mcp.WithArray("versions", mcp.Required(), mcp.Items(versionSchema), mcp.MinItems(1), mcp.MaxItems(mailcampaign.MaxVersions),
			mcp.Description("Una o dos versiones; la primera es A.")),
		mcp.WithNumber("min_orders", mcp.Description("Grupo: compras pagadas mínimas.")),
		mcp.WithNumber("max_orders", mcp.Description("Grupo: compras pagadas máximas.")),
		mcp.WithNumber("bought_within_days", mcp.Description("Grupo: compraron en los últimos N días.")),
		mcp.WithNumber("not_bought_in_days", mcp.Description("Grupo: no compran hace más de N días.")),
		mcp.WithNumber("most_recent", mcp.Description(fmt.Sprintf("Grupo: sólo los N que compraron más recientemente (hasta %d).", mailcampaign.MaxRecipients))),
		mcp.WithString("start_date", mcp.Required(), mcp.Description("Primer día de envío, AAAA-MM-DD (Argentina), de hoy a 60 días.")),
		mcp.WithArray("skip_dates", mcp.WithStringItems(), mcp.Description("Opcional: días sin envío, AAAA-MM-DD (ej. 2027-01-01).")),
		mcp.WithNumber("daily_limit", mcp.Required(), mcp.Description("Mails por día entre las dos mitades, hasta el tope de campañas de get_mail_quota.")),
		mcp.WithString("button_text", mcp.Description("Opcional: texto del botón grande, corto y con ganas, hasta 40 caracteres (ej. \"Quiero el mío\"; por defecto \"Ver la tienda\").")),
		mcp.WithString("button_url", mcp.Description("Opcional: adónde lleva el botón, una página de la tienda (por defecto la portada).")),
		mcp.WithNumber("coupon_valid_days", mcp.Description(fmt.Sprintf("Con oferta: días que vale el cupón después del último envío, de 1 a %d.", mailcampaign.MaxCouponDays))),
	)
}

func proposeMailCampaignHandler(svc *campaignapp.Service, links CampaignLinks) server.ToolHandlerFunc {
	const tool = "propose_mail_campaign"
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		d, msg := campaignDraft(req, svc.Location())
		if msg != "" {
			return jsonBadArg(msg), nil
		}
		p, err := svc.Propose(ctx, d)
		if err != nil {
			return jsonFail(tool, err), nil
		}
		url, expires := links.CampaignApprove(p.Campaign.ID)
		out := campaignData(p.Campaign)
		products := make([]map[string]any, 0, len(p.Products))
		for _, c := range p.Products {
			products = append(products, map[string]any{"product_id": c.ID, "name": c.Name, "price": c.Price})
		}
		out["audience_today"] = p.Audience
		out["per_version"] = p.PerVersion
		out["days_needed"] = p.DaysNeeded
		out["last_send_day"] = p.LastDay.Format(campaignDateLayout)
		out["products"] = products
		out["approval_url"] = url
		out["expires_at"] = expires.UTC().Format(time.RFC3339)
		out["next_step"] = "Mandá la prueba con send_test_mail y después pasale el link a Franco: no la puede aprobar hasta que la prueba " +
			"le llegue y marque que la vio. Hasta que la apruebe con su código no sale nada; el grupo final se arma al aprobar."
		return jsonOK(out, ""), nil
	}
}

// campaignDraft lee los argumentos; msg no vacío es un error para Duet.
func campaignDraft(req mcp.CallToolRequest, loc *time.Location) (mailcampaign.Draft, string) {
	args := req.GetArguments()
	d := mailcampaign.Draft{
		Name: req.GetString("name", ""), Variable: mailcampaign.Variable(req.GetString("variable", "")),
		ButtonText: req.GetString("button_text", ""), ButtonURL: req.GetString("button_url", campaignapp.DefaultStoreURL),
	}
	seg, msg := campaignSegment(args)
	if msg != "" {
		return d, msg
	}
	d.Segment = seg
	for key, dst := range map[string]*int{"daily_limit": &d.DailyLimit, "coupon_valid_days": &d.CouponValidDays} {
		if raw, ok := args[key]; ok && raw != nil {
			n, ok := intArg(raw)
			if !ok {
				return d, key + " tiene que ser un número entero"
			}
			*dst = n
		}
	}
	var err error
	if d.StartDate, err = time.ParseInLocation(campaignDateLayout, req.GetString("start_date", ""), loc); err != nil {
		return d, "start_date tiene que ser una fecha AAAA-MM-DD"
	}
	if d.SkipDates, msg = campaignDates(args["skip_dates"], loc); msg != "" {
		return d, msg
	}
	d.Versions, msg = campaignVersions(args["versions"])
	return d, msg
}

func campaignSegment(args map[string]any) (mailcampaign.Segment, string) {
	var s mailcampaign.Segment
	for _, p := range []struct {
		key string
		dst **int
	}{
		{"min_orders", &s.MinOrders}, {"max_orders", &s.MaxOrders},
		{"bought_within_days", &s.BoughtWithinDays}, {"not_bought_in_days", &s.NotBoughtInDays},
	} {
		raw, ok := args[p.key]
		if !ok || raw == nil {
			continue
		}
		n, ok := intArg(raw)
		if !ok {
			return s, p.key + " tiene que ser un número entero"
		}
		*p.dst = &n
	}
	if raw, ok := args["most_recent"]; ok && raw != nil {
		n, ok := intArg(raw)
		if !ok {
			return s, "most_recent tiene que ser un número entero"
		}
		s.MostRecent = n
	}
	return s, ""
}

func campaignDates(raw any, loc *time.Location) ([]time.Time, string) {
	if raw == nil {
		return nil, ""
	}
	list, ok := raw.([]any)
	if !ok || len(list) > mailcampaign.MaxSkipDates {
		return nil, fmt.Sprintf("skip_dates es una lista de hasta %d fechas AAAA-MM-DD", mailcampaign.MaxSkipDates)
	}
	out := make([]time.Time, 0, len(list))
	for _, v := range list {
		s, _ := v.(string)
		t, err := time.ParseInLocation(campaignDateLayout, s, loc)
		if err != nil {
			return nil, fmt.Sprintf("skip_dates: %q no es una fecha AAAA-MM-DD", s)
		}
		out = append(out, t)
	}
	return out, ""
}

func campaignVersions(raw any) ([]mailcampaign.Version, string) {
	list, ok := raw.([]any)
	if !ok || len(list) == 0 || len(list) > mailcampaign.MaxVersions {
		return nil, fmt.Sprintf("versions es una lista de 1 a %d versiones", mailcampaign.MaxVersions)
	}
	out := make([]mailcampaign.Version, 0, len(list))
	for i, item := range list {
		v, msg := campaignVersion(item)
		if msg != "" {
			return nil, fmt.Sprintf("versión %d: %s", i+1, msg)
		}
		out = append(out, v)
	}
	return out, ""
}

func campaignVersion(item any) (mailcampaign.Version, string) {
	m, ok := item.(map[string]any)
	if !ok {
		return mailcampaign.Version{}, "tiene que ser un objeto"
	}
	str := func(k string) string { s, _ := m[k].(string); return s }
	v := mailcampaign.Version{Subject: str("subject"), Body: str("body"), ImageKey: str("image_key"), ImageAlt: str("image_alt"),
		Offer: mailcampaign.Offer{Kind: mailcampaign.OfferKind(str("offer_kind")), Code: strings.ToUpper(strings.TrimSpace(str("coupon_code")))}}
	hour, ok := intArg(m["send_hour"])
	if !ok {
		return v, "send_hour tiene que ser un número entero"
	}
	v.SendHour = hour
	if raw, present := m["offer_percent"]; present && raw != nil {
		if v.Offer.Percent, ok = intArg(raw); !ok {
			return v, "offer_percent tiene que ser un número entero"
		}
	}
	if raw, present := m["product_ids"]; present && raw != nil {
		ids, ok := raw.([]any)
		if !ok {
			return v, "product_ids tiene que ser una lista de ids"
		}
		for _, id := range ids {
			n, ok := intArg(id)
			if !ok || n <= 0 {
				return v, "product_ids sólo admite ids enteros positivos"
			}
			v.ProductIDs = append(v.ProductIDs, int64(n))
		}
	}
	return v, ""
}

func getMailCampaignsTool() mcp.Tool {
	return newTool("get_mail_campaigns",
		fmt.Sprintf("Sin campaign_id: las últimas campañas de mail (hasta %d) con estado y personas. Con campaign_id: la campaña "+
			"y sus resultados por versión A/B: personas, enviados, pendientes, omitidos, fallidos, entregados, abiertos, con clic, "+
			"rebotados, quejas y bajas (lo que avisa Resend), y las ventas de Tiendanube: personas del grupo que pagaron un pedido "+
			"hasta %d días después de su mail, pedidos y monto, y usos del cupón de la mitad. Para elegir ganadora mirá clics y "+
			"ventas, no aperturas (Apple las infla). No escribe nada. Responde JSON {ok, data, error}.",
			campaignapp.MaxList, mailcampaign.SalesWindowDays),
		registryRead(),
		mcp.WithNumber("campaign_id", mcp.Description("Opcional: la campaña a mirar en detalle.")),
		mcp.WithNumber("limit", mcp.Description(fmt.Sprintf("Opcional, sin campaign_id: cuántas (1 a %d, por defecto 10).", campaignapp.MaxList))),
	)
}

func getMailCampaignsHandler(svc *campaignapp.Service) server.ToolHandlerFunc {
	const (
		tool         = "get_mail_campaigns"
		defaultLimit = 10
	)
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		id, err := argID(req, "campaign_id", false)
		if err != nil {
			return jsonFail(tool, err), nil
		}
		if id == 0 {
			limit, ok := intArg(req.GetFloat("limit", defaultLimit))
			if !ok {
				return jsonBadArg("limit tiene que ser un número entero"), nil
			}
			cs, err := svc.List(ctx, limit)
			if err != nil {
				return jsonFail(tool, err), nil
			}
			out := make([]map[string]any, 0, len(cs))
			for _, c := range cs {
				out = append(out, campaignData(c))
			}
			dailyCap, err := svc.DailyCap(ctx)
			if err != nil {
				return jsonFail(tool, err), nil
			}
			return jsonOK(map[string]any{"campaigns": out, "daily_cap": dailyCap}, ""), nil
		}
		rep, err := svc.Results(ctx, id)
		if err != nil {
			return jsonFail(tool, err), nil
		}
		return jsonOK(campaignReportData(rep), rep.SalesError), nil
	}
}

func campaignData(c mailcampaign.Campaign) map[string]any {
	versions := make([]map[string]any, 0, len(c.Versions))
	for _, v := range c.Versions {
		versions = append(versions, map[string]any{
			"label": v.Label, "subject": v.Subject, "body": v.Body, "product_ids": v.ProductIDs, "send_hour": v.SendHour,
			"offer_kind": string(v.Offer.Kind), "offer_percent": v.Offer.Percent, "coupon_code": v.Offer.Code,
			"image_key": v.ImageKey, "image_alt": v.ImageAlt,
		})
	}
	skip := make([]string, len(c.SkipDates))
	for i, d := range c.SkipDates {
		skip[i] = d.Format(campaignDateLayout)
	}
	out := map[string]any{
		"campaign_id": c.ID, "name": c.Name, "variable": string(c.Variable), "status": string(c.Status), "detail": c.Detail,
		"group": c.Segment.Describe(), "versions": versions, "start_date": c.StartDate.Format(campaignDateLayout), "skip_dates": skip,
		"daily_limit": c.DailyLimit, "per_version_per_day": c.PerVersionQuota(), "button_text": c.ButtonText, "button_url": c.ButtonURL,
		"coupon_valid_days": c.CouponValidDays, "recipients": c.Recipients, "created_at": c.CreatedAt.UTC().Format(time.RFC3339),
		"approved_at": optionalTime(c.ApprovedAt), "stopped_at": optionalTime(c.StoppedAt),
	}
	if c.CouponEnd != nil {
		out["coupon_end"] = c.CouponEnd.Format(campaignDateLayout)
	}
	return out
}

func campaignReportData(rep campaignapp.Report) map[string]any {
	out := campaignData(rep.Campaign)
	versions := make([]map[string]any, 0, len(rep.Versions))
	for _, v := range rep.Versions {
		row := map[string]any{
			"label": v.Label, "recipients": v.Recipients, "pending": v.Pending, "sent": v.Sent, "skipped": v.Skipped, "failed": v.Failed,
			"delivered": v.Delivered, "opened": v.Opened, "clicked": v.Clicked, "bounced": v.Bounced, "complained": v.Complained,
			"unsubscribed": v.Unsubscribed, "buyers": v.Buyers, "orders": v.Orders, "revenue": pesosText(v.Revenue),
		}
		if v.CouponUses >= 0 {
			row["coupon_uses"] = v.CouponUses
		}
		versions = append(versions, row)
	}
	out["results"] = versions
	return out
}

func campaignStopLinkTool() mcp.Tool {
	return newTool("get_campaign_stop_link",
		"Devuelve el link donde Franco frena con su código una campaña de mail que se está mandando. No frena nada: hasta que "+
			"Franco lo confirme siguen saliendo los mails. Los cupones que ya salieron siguen valiendo. Responde JSON {ok, data, error}.",
		registryRead(),
		mcp.WithNumber("campaign_id", mcp.Required(), mcp.Description("La campaña a frenar.")),
	)
}

func campaignStopLinkHandler(svc *campaignapp.Service, links CampaignLinks) server.ToolHandlerFunc {
	const tool = "get_campaign_stop_link"
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		id, err := argID(req, "campaign_id", true)
		if err != nil {
			return jsonFail(tool, err), nil
		}
		c, err := svc.Get(ctx, id)
		if err != nil {
			return jsonFail(tool, err), nil
		}
		if c.Status != mailcampaign.StatusSending {
			return jsonFail(tool, domain.NewError(domain.KindInvalidInput, tool, mailcampaign.ErrNotSending)), nil
		}
		url, expires := links.CampaignStop(id)
		return jsonOK(map[string]any{
			"campaign_id": id, "stop_url": url, "expires_at": expires.UTC().Format(time.RFC3339),
			"next_step": "Mandale el link a Franco: con su código frena el resto del envío.",
		}, ""), nil
	}
}

func sendTestMailTool() mcp.Tool {
	return newTool("send_test_mail",
		"Manda la prueba obligatoria de un mail de campaña pendiente: cada versión (A y B) sale, armada igual que el mail real "+
			"(nombre de ejemplo, productos con foto, precio y stock, botón, cupón y link de baja), sólo a los mails de confianza que "+
			"Franco cargó en el servidor; no recibe direcciones. Sale exactamente como el real, mismo asunto y remitente, primero A y "+
			"después B (versions dice el orden). No crea cupones, no "+
			"arma el grupo y no cuenta para la prueba A/B, los resultados ni el aprendizaje, pero sí para el tope diario de mails de "+
			"campaña. Sin una prueba del contenido actual, que Franco marque como vista en la página de aprobación, la campaña no se "+
			"aprueba; si el contenido cambia (precio, foto o stock de un producto), hay que mandar otra. Responde JSON {ok, data, error}.",
		registryWrite(),
		mcp.WithNumber("campaign_id", mcp.Required(), mcp.Description("La campaña pendiente a probar.")),
	)
}

func sendTestMailHandler(svc *campaignapp.Service, links CampaignLinks) server.ToolHandlerFunc {
	const tool = "send_test_mail"
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		id, err := argID(req, "campaign_id", true)
		if err != nil {
			return jsonFail(tool, err), nil
		}
		res, err := svc.SendTest(ctx, id)
		if err != nil {
			return jsonFail(tool, err), nil
		}
		url, expires := links.CampaignApprove(id)
		return jsonOK(map[string]any{
			"campaign_id": id, "versions": res.Versions, "mails_sent": res.Test.Mails, "recipients": res.Recipients,
			"sent_at": res.Test.CreatedAt.UTC().Format(time.RFC3339), "approval_url": url, "expires_at": expires.UTC().Format(time.RFC3339),
			"next_step": "Avisale a Franco que revise su mail y le pasás el link: en la página tiene que marcar que vio la prueba y " +
				"está bien, y recién ahí poner su código. Si cambia el contenido de la campaña, hay que mandar otra prueba.",
		}, ""), nil
	}
}
