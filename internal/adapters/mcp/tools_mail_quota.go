package mcp

import (
	"context"
	"time"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/mashats/meta-ads-manager/internal/app/mailquotaapp"
	"github.com/mashats/meta-ads-manager/internal/domain/mailquota"
)

// MailQuotaLinks arma el link donde Franco cambia los cupos de mails.
type MailQuotaLinks interface {
	MailQuota() (string, time.Time)
}

// mailQuotaStatus lee los cupos (lo implementa *mailquotaapp.Service).
type mailQuotaStatus interface {
	Status(ctx context.Context) (mailquotaapp.Status, error)
}

const getMailQuotaName = "get_mail_quota"

// mailQuotaTool es la lectura de los cupos de mails (DECISIONES.md #65).
func mailQuotaTool(svc mailQuotaStatus, links MailQuotaLinks) server.ServerTool {
	return server.ServerTool{Tool: getMailQuotaTool(), Handler: getMailQuotaHandler(svc, links)}
}

func getMailQuotaTool() mcp.Tool {
	return newTool("get_mail_quota",
		"Lee los cupos diarios de mails: por tipo (carrito, post_compra, campana, prueba) cuántos salieron hoy, cuántos tiene "+
			"guardados (reserved: ningún otro tipo los puede usar, así una campaña nunca deja sin lugar a los carritos), su tope y "+
			"cuántos quedan ahora (free_now); el total del día y lo usado en el mes contra el plan de Resend. El día y el mes se "+
			"cuentan en hora argentina. A una campaña que no le alcanza el cupo, lo que falta le sale al día siguiente. "+
			"No cambia nada: devuelve change_link, la página donde Franco cambia los cupos con su código (vale desde el próximo "+
			"mail, sin redeploy). Responde JSON {ok, data, error}.",
		registryRead())
}

func getMailQuotaHandler(svc mailQuotaStatus, links MailQuotaLinks) server.ToolHandlerFunc {
	return func(ctx context.Context, _ mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		st, err := svc.Status(ctx)
		if err != nil {
			return jsonFail(getMailQuotaName, err), nil
		}
		link, expires := links.MailQuota()
		return jsonOK(mailQuotaData(st, link, expires), ""), nil
	}
}

func mailQuotaData(st mailquotaapp.Status, link string, expires time.Time) map[string]any {
	s := st.Settings
	return map[string]any{
		"today": st.Report,
		"settings": map[string]any{
			"plan_monthly": s.PlanMonthly, "plan_daily": s.PlanDaily, "daily_total": s.DailyTotal,
			"limits": s.Limits, "set_by": s.SetBy, "set_at": s.SetAt.Format(time.RFC3339),
		},
		"kinds":               mailquota.Kinds(),
		"change_link":         link,
		"change_link_expires": expires.Format(time.RFC3339),
	}
}
