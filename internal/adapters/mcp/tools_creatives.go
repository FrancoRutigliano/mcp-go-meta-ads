package mcp

import (
	"context"
	"time"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/mashats/meta-ads-manager/internal/app/creativeapp"
	"github.com/mashats/meta-ads-manager/internal/domain/creative"
)

// CreativeLinks arma los links de la página del bucket: aprobar un borrado y
// subir archivos.
type CreativeLinks interface {
	CreativeDeletion(id int64) (url string, expires time.Time)
	Upload() (url string, expires time.Time)
}

// creativeTools son los archivos del bucket privado (DECISIONES.md #48):
// listar y proponer borrar. Nada se borra sin el código de Franco.
func creativeTools(svc *creativeapp.Service, links CreativeLinks) []server.ServerTool {
	return []server.ServerTool{
		{Tool: listCreativesTool(), Handler: listCreativesHandler(svc)},
		{Tool: proposeDeleteCreativeTool(), Handler: proposeDeleteCreativeHandler(svc, links)},
		{Tool: uploadLinkTool(), Handler: uploadLinkHandler(links)},
	}
}

func uploadLinkTool() mcp.Tool {
	return newTool("get_upload_link",
		"Devuelve el link de la página donde Franco sube desde el celular sus fotos y videos para anuncios (quedan en "+
			"uploads/, para propose_new_ad con creative_key) o música sin derechos (queda en music/, para mix_creative_audio "+
			"con music_key). Cada archivo pide su código de Google Authenticator; el agente nunca ve el código. El link sirve "+
			"para varias subidas y vence en 48 horas. Después, list_creatives muestra lo subido. Responde JSON {ok, data, error}.",
		registryRead(),
	)
}

func uploadLinkHandler(links CreativeLinks) server.ToolHandlerFunc {
	return func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		url, expires := links.Upload()
		return jsonOK(map[string]string{"url": url, "expires_at": rfc3339(expires),
			"next_step": "Mandale el link a Franco. Cuando suba, list_creatives con folder=uploads o folder=music muestra la clave."}, ""), nil
	}
}

func listCreativesTool() mcp.Tool {
	return newTool("list_creatives",
		"Lista los archivos del bucket privado de los anuncios, del más nuevo al más viejo: clave, tamaño, fecha, un link "+
			"para verlo que vence en 15 minutos y los anuncios que lo usan con su estado en Meta (active=true si puede gastar). "+
			"Carpetas: videos/{recommendation_id}/raw.mp4 (video crudo de Higgsfield), audio/{id}/voice.mp3, "+
			"final/{id}/final.mp4 (listo para el anuncio), music/ (pistas con licencia), uploads/ (fotos y videos que subió Franco), voice-ref/ y test/. "+
			"Sólo lectura. Responde JSON {ok, data, error}.",
		registryRead(),
		mcp.WithString("folder", mcp.Description("Carpeta: videos, audio, final, music, uploads, voice-ref o test. Vacío = todo el bucket.")),
	)
}

func listCreativesHandler(svc *creativeapp.Service) server.ToolHandlerFunc {
	const tool = "list_creatives"
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		got, err := svc.List(ctx, req.GetString("folder", ""))
		if err != nil {
			return jsonFail(tool, err), nil
		}
		files := make([]creativeDTO, 0, len(got))
		var total int64
		for _, l := range got {
			files = append(files, toCreativeDTO(l))
			total += l.Size
		}
		return jsonOK(map[string]any{"count": len(files), "total_size": creative.SizeText(total), "files": files}, ""), nil
	}
}

func proposeDeleteCreativeTool() mcp.Tool {
	return newTool("propose_delete_creative",
		"Propone borrar un archivo del bucket que no funcionó, para ahorrar espacio. NO borra nada: guarda el pedido y "+
			"devuelve el link donde Franco lo aprueba con su código; recién ahí se borra, y no se puede deshacer. Rechaza si un "+
			"anuncio activo usa el archivo (pausalo o cambiale el creativo antes) o si no se puede confirmar en Meta. "+
			"Un pedido pendiente por archivo: si ya hay uno, devuelve ese con su link (already_pending=true). Vence a las 48 horas. Responde JSON {ok, data, error}.",
		registryWrite(),
		mcp.WithString("key", mcp.Required(), mcp.Description("Clave del archivo, tal como la da list_creatives (ej. final/13/final.mp4).")),
		mcp.WithString("reason", mcp.Required(), mcp.Description("Por qué se borra, con números si los hay (ej. gastó 15.000 pesos sin vender). Hasta 500 caracteres.")),
	)
}

func proposeDeleteCreativeHandler(svc *creativeapp.Service, links CreativeLinks) server.ToolHandlerFunc {
	const tool = "propose_delete_creative"
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		d, err := svc.ProposeDelete(ctx, req.GetString("key", ""), req.GetString("reason", ""))
		if err != nil {
			return jsonFail(tool, err), nil
		}
		url, expires := links.CreativeDeletion(d.ID)
		next := "Mandale el link a Franco. Se borra sólo cuando él lo aprueba con su código; no hay que llamar a nada más."
		if d.AlreadyPending {
			next = "Ya había un pedido pendiente para este archivo: es este, con su motivo original. " + next
		}
		return jsonOK(map[string]any{
			"deletion_id": d.ID, "status": string(d.Status), "already_pending": d.AlreadyPending, "key": d.Key,
			"size": creative.SizeText(d.Size), "reason": d.Reason, "approval_url": url, "expires_at": expires.UTC().Format(time.RFC3339),
			"next_step": next,
		}, ""), nil
	}
}

type creativeAdDTO struct {
	AdID   string `json:"ad_id"`
	Status string `json:"status"`
	Active bool   `json:"active"`
}

type creativeDTO struct {
	Key          string          `json:"key"`
	SizeBytes    int64           `json:"size_bytes"`
	Size         string          `json:"size"`
	LastModified string          `json:"last_modified"`
	ViewURL      string          `json:"view_url"`
	Ads          []creativeAdDTO `json:"ads"`
	InActiveAd   bool            `json:"in_active_ad"`
}

func toCreativeDTO(l creativeapp.Listed) creativeDTO {
	ads := make([]creativeAdDTO, 0, len(l.Ads))
	for _, a := range l.Ads {
		status := a.Status
		if status == "" {
			status = "desconocido"
		}
		ads = append(ads, creativeAdDTO{AdID: a.AdID, Status: status, Active: a.Active})
	}
	return creativeDTO{
		Key: l.Key, SizeBytes: l.Size, Size: creative.SizeText(l.Size), LastModified: l.LastModified.UTC().Format(time.RFC3339),
		ViewURL: l.URL, Ads: ads, InActiveAd: len(creative.ActiveAds(l.Ads)) > 0,
	}
}
