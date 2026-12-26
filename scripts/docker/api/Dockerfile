## build
FROM golang:1.27.1-alpine AS build

WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o /authorizer-api ./cmd

## deploy
FROM alpine:3.20

RUN apk add --no-cache ca-certificates tzdata

COPY --from=build /authorizer-api /authorizer-api

EXPOSE 5001

ENTRYPOINT [ "/authorizer-api" ]
