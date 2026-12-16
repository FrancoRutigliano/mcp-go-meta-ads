# --- build stage ---
FROM golang:1.26-alpine AS build

WORKDIR /src

# Cache de dependencias.
COPY go.mod go.sum ./
RUN go mod download

# Código y compilación estática (binario sin libc, ideal para distroless).
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o /out/server ./cmd/server

# --- ffmpeg ---
# Binarios estáticos de ffmpeg y ffprobe para mezclar el sonido de los videos
# (DECISIONES.md #50). Versión y digest fijos: nada cambia sin un commit.
FROM mwader/static-ffmpeg:9.1-1@sha256:52d9dd0ea1d6521e6205634f27bb187860b1c5a4bb8f7f1279aded27184ae138 AS ffmpeg

# --- runtime stage ---
# Imagen mínima, sin shell, usuario no root.
FROM gcr.io/distroless/static-debian12:nonroot

COPY --from=build /out/server /server
COPY --from=ffmpeg /ffmpeg /ffprobe /usr/local/bin/

# Puerto por defecto del transporte Streamable HTTP (la plataforma puede
# inyectar otro vía PORT).
EXPOSE 8080

USER nonroot:nonroot
ENTRYPOINT ["/server"]
