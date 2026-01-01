# Multi-stage build para otimizar tamanho da imagem
FROM golang:1.21-alpine AS builder

WORKDIR /app

# Instala dependências de build
RUN apk add --no-cache git gcc musl-dev

# Copia go.mod e go.sum
COPY go.mod go.sum ./
RUN go mod download

# Copia código fonte
COPY . .

# Build com otimizações
RUN CGO_ENABLED=1 GOOS=linux go build -a -installsuffix cgo \
    -ldflags="-w -s" \
    -o /app/cost-api ./cmd/server

# Stage final - imagem mínima
FROM alpine:latest

RUN apk --no-cache add ca-certificates tzdata

WORKDIR /root/

# Copia binário do builder
COPY --from=builder /app/cost-api .

# Cria diretório para arquivos temporários
RUN mkdir -p /tmp

EXPOSE 8080

CMD ["./cost-api"]
