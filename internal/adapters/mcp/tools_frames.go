package mcp

import (
	"context"
	"encoding/base64"
	"fmt"
	"math"
	"time"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/mashats/meta-ads-manager/internal/app/creativeapp"
	"github.com/mashats/meta-ads-manager/internal/domain/creative"
)

// framesTool muestra cuadros de un video del bucket (DECISIONES.md #56): el
// canal de anuncios no puede reproducir video. Sólo lectura.
func framesTool(r *creativeapp.FrameReader) server.ServerTool {
	return server.ServerTool{Tool: creativeFramesTool(), Handler: creativeFramesHandler(r)}
}

func creativeFramesTool() mcp.Tool {
	return newTool("get_creative_frames",
		fmt.Sprintf("Muestra un video del bucket como imágenes, para revisarlo antes de propose_new_ad o de mix_creative_audio: "+
			"saca hasta %d cuadros JPEG de %d px de ancho repartidos en todo el video (en automático, %d cuadros, no más de uno por "+
			"segundo) y los devuelve como imágenes después del JSON, en orden. El JSON trae duración, resolución como se ve "+
			"(los videos del celular ya vienen enderezados), cuadros por segundo, si tiene sonido, tamaño y el momento de cada "+
			"cuadro. Sirve con .mp4, .mov, .m4v y .webm de uploads/, videos/, final/ o test/ (list_creatives muestra qué hay). "+
			"No escribe ni borra nada y no necesita aprobación. Tarda unos segundos. Responde JSON {ok, data, error}.",
			creative.MaxFrames, creative.FrameWidth, 6),
		registryRead(),
		mcp.WithString("key", mcp.Required(), mcp.Description("Ruta del video en el bucket, ej. uploads/20261216-121650-cd66bb06.mp4.")),
		mcp.WithNumber("every_seconds", mcp.Description(fmt.Sprintf(
			"Opcional: un cuadro cada tantos segundos (de %.1f a %.0f). Si daría más de %d cuadros, se reparten %d en todo el video.",
			creative.MinFrameEvery.Seconds(), creative.MaxFrameEvery.Seconds(), creative.MaxFrames, creative.MaxFrames))),
	)
}

func creativeFramesHandler(r *creativeapp.FrameReader) server.ToolHandlerFunc {
	const tool = "get_creative_frames"
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		every := req.GetFloat("every_seconds", 0)
		if every < 0 || math.IsNaN(every) || every > creative.MaxFrameEvery.Seconds() ||
			(every > 0 && every < creative.MinFrameEvery.Seconds()) {
			return jsonBadArg(fmt.Sprintf("every_seconds va de %.1f a %.0f", creative.MinFrameEvery.Seconds(), creative.MaxFrameEvery.Seconds())), nil
		}
		got, err := r.Frames(ctx, creative.FrameRequest{
			Key: req.GetString("key", ""), Every: time.Duration(every * float64(time.Second)),
		})
		if err != nil {
			return jsonFail(tool, err), nil
		}
		res := jsonOK(framesData(got), "")
		for _, f := range got.Frames {
			res.Content = append(res.Content, mcp.NewImageContent(base64.StdEncoding.EncodeToString(f.JPEG), "image/jpeg"))
		}
		return res, nil
	}
}

func framesData(s creativeapp.FrameSet) map[string]any {
	w, h := s.Info.DisplaySize()
	frames := make([]map[string]any, 0, len(s.Frames))
	for i, f := range s.Frames {
		frames = append(frames, map[string]any{"index": i + 1, "at_seconds": roundSeconds(f.At)})
	}
	data := map[string]any{
		"key": s.Key, "size": creative.SizeText(s.Size), "duration_seconds": roundSeconds(s.Info.Duration),
		"width": w, "height": h, "fps": math.Round(s.Info.FPS*100) / 100, "has_audio": s.Info.HasAudio,
		"every_seconds": roundSeconds(s.Every), "frames": frames,
		"next_step": "Los cuadros van como imágenes después de este JSON, en el mismo orden que frames.",
	}
	if s.Info.Duration <= 0 {
		data["note"] = "El archivo no dice cuánto dura: va sólo el primer cuadro."
	}
	return data
}

// roundSeconds deja los segundos con dos decimales.
func roundSeconds(d time.Duration) float64 { return math.Round(d.Seconds()*100) / 100 }
