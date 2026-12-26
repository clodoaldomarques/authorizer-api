package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/clodoaldomarques/authorizer-api/config"
	"github.com/clodoaldomarques/authorizer-api/internal/adapters/inbound/http/server"
	"github.com/clodoaldomarques/authorizer-api/internal/core/authorizer/ports"
	"github.com/clodoaldomarques/core-sdk/pkg/otel"
	"github.com/clodoaldomarques/core-sdk/pkg/zap/logger"
)

// healthCheckers preserva a ordem das dependências verificadas no /health/ready.
type healthCheckers []ports.HealthChecker

var _ ports.HealthChecker = healthCheckers(nil)

func (h healthCheckers) Health(ctx context.Context) error {
	for _, checker := range h {
		if err := checker.Health(ctx); err != nil {
			return err
		}
	}
	return nil
}

func main() {
	ctx := context.Background()
	otel.Start(ctx)

	cfg := config.New()

	// Composition root: adicione aqui os adapters de domínio quando a primeira
	// spec os definir (ex.: repositório, publisher, consumers) e injete as portas.
	var health healthCheckers
	s := server.New(health)

	go func() {
		err := s.Start(cfg.AppPort)
		if err != http.ErrServerClosed {
			logger.Fatal(ctx, err.Error(), logger.Fields{})
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit
	fmt.Println("Recebido sinal de desligamento, iniciando graceful shutdown...")

	shutdownCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()

	if err := s.Shutdown(shutdownCtx); err != nil {
		fmt.Printf("Erro no shutdown do servidor HTTP: %v\n", err)
	} else {
		fmt.Println("Servidor HTTP finalizado com sucesso")
	}

	if err := otel.Shutdown(shutdownCtx); err != nil {
		fmt.Printf("erro no shutdown do opentelemetry: %v\n", err)
	}

	fmt.Println("Graceful shutdown concluído")
}
