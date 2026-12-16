package mcp

import (
	"context"
	"time"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/mashats/meta-ads-manager/internal/app/creativeapp"
	"github.com/mashats/meta-ads-manager/internal/domain/creative"
)

// mixTool pone música o voz en off al video crudo (DECISIONES.md #50). No
// gasta plata ni toca Meta: el final se publica después con propose_new_ad.
func mixTool(m *creativeapp.Mixer) server.ServerTool {
	return server.ServerTool{Tool: mixCreativeAudioTool(), Handler: mixCreativeAudioHandler(m)}
}

func mixCreativeAudioTool() mcp.Tool {
	return newTool("mix_creative_audio",
		"Pone sonido al video crudo de una recomendación con FFmpeg y lo deja en final/{recommendation_id}/final.mp4, "+
			"listo para propose_new_ad (creative_key). La imagen no se toca; el sonido se corta al largo del video, se empareja "+
			"el volumen y se apaga en el último segundo. Modos: music = una pista de music/ reemplaza el sonido del video (se "+
			"repite si es corta); voice = la voz en off audio/{recommendation_id}/voice.mp3, con music_key opcional de fondo bajito. "+
			"Necesita videos/{recommendation_id}/raw.mp4 en el bucket (list_creatives muestra qué hay, también en music/). "+
			"Rechaza si la voz dura más que el video, si la recomendación fue rechazada o si un anuncio ya usa el final; "+
			"si hay un final sin usar, lo reemplaza (replaced=true). No gasta plata ni cambia Meta. Tarda unos segundos. "+
			"Responde JSON {ok, data, error}.",
		[]mcp.ToolOption{mcp.WithReadOnlyHintAnnotation(false), mcp.WithDestructiveHintAnnotation(true),
			mcp.WithIdempotentHintAnnotation(true), mcp.WithOpenWorldHintAnnotation(false)},
		mcp.WithNumber("recommendation_id", mcp.Required(), mcp.Description("La recomendación dueña del video (su carpeta en el bucket).")),
		mcp.WithString("mode", mcp.Required(), mcp.Enum(string(creative.AudioMusic), string(creative.AudioVoice)),
			mcp.Description("music = sólo música; voice = voz en off, con música de fondo si se pasa music_key.")),
		mcp.WithString("music_key", mcp.Description("Pista de music/ (ej. music/playa-01.mp3). Obligatoria con music; opcional con voice.")),
	)
}

func mixCreativeAudioHandler(m *creativeapp.Mixer) server.ToolHandlerFunc {
	const tool = "mix_creative_audio"
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		got, err := m.Mix(ctx, creative.MixRequest{
			RecommendationID: int64(req.GetFloat("recommendation_id", 0)),
			Mode:             creative.AudioMode(req.GetString("mode", "")),
			MusicKey:         req.GetString("music_key", ""),
		})
		if err != nil {
			return jsonFail(tool, err), nil
		}
		warning := ""
		if got.Replaced {
			warning = "replaced_previous_final"
		}
		return jsonOK(map[string]any{
			"recommendation_id": got.Request.RecommendationID, "mode": string(got.Request.Mode), "music_key": got.Request.MusicKey,
			"final_key": got.FinalKey, "duration_seconds": got.Duration.Round(100 * time.Millisecond).Seconds(),
			"size": creative.SizeText(got.Size), "view_url": got.URL, "replaced": got.Replaced,
			"next_step": "Mirá el video con view_url (vence en 15 minutos). Para publicarlo, propose_new_ad con creative_key=" + got.FinalKey + ".",
		}, warning), nil
	}
}
