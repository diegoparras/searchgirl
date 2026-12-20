# syntax=docker/dockerfile:1

# ---- build: a single static binary, no CGO ----
# Base pinneada por digest (build reproducible). Actualizar junto con el tag:
#   docker buildx imagetools inspect golang:1.26.12 | grep Digest
FROM golang:1.26.12@sha256:32e4116251cf38ec753a68834050bf4c973d3fd6678ffc02a0d932d1bcd4b0f3 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
# COPY . . trae el CHANGELOG.md: va embebido en el binario (//go:embed) y de
# ahi salen la version y las novedades del cartel de arranque y de la UI.
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -buildvcs=false -ldflags="-s -w" -o /searchgirl ./cmd/searchgirl

# ---- runtime: scratch + CA roots ----
# A diferencia de COGO, Searchgirl hace TLS saliente (url_read, LLM remotos):
# sin los CA certificates, toda conexión https fallaría con x509 errors.
FROM scratch
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /searchgirl /searchgirl
EXPOSE 8080
# Default: servicio HTTP largo (UI + API + MCP en /mcp).
# Para MCP por stdio local:  docker run -i searchgirl serve
ENTRYPOINT ["/searchgirl"]
CMD ["serve", "-http", ":8080"]
