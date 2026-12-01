# Build multi-stage: compila em uma imagem Go e copia só o binário para uma imagem mínima.
# O mesmo Dockerfile gera os dois serviços: --build-arg SERVICO=agenda | notificacoes
FROM golang:1.24-alpine AS build
ARG SERVICO=agenda
WORKDIR /src

COPY go.mod go.sum* ./
COPY . .
# go mod tidy garante o go.sum mesmo antes do primeiro commit dele;
# depois de versionar o go.sum, pode trocar por "go mod download".
RUN go mod tidy && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /app ./cmd/${SERVICO}

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /app /app
USER nonroot
ENTRYPOINT ["/app"]
