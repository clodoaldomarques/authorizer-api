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
	"github.com/clodoaldomarques/authorizer-api/internal/adapters/outbound/http/antifraud"
	"github.com/clodoaldomarques/authorizer-api/internal/adapters/outbound/http/balancesapi"
	mysqladapter "github.com/clodoaldomarques/authorizer-api/internal/adapters/outbound/mysql"
	snsadapter "github.com/clodoaldomarques/authorizer-api/internal/adapters/outbound/sns"
	"github.com/clodoaldomarques/authorizer-api/internal/core/authorizer/application"
	"github.com/clodoaldomarques/authorizer-api/internal/core/authorizer/domain"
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

// noopAuthenticator is the default authenticator. It approves every
// authorization without performing any external call.
type noopAuthenticator struct{}

var _ ports.Authenticator = noopAuthenticator{}

func (noopAuthenticator) Authenticate(context.Context, domain.Authorization, ports.RequestMetadata) (bool, error) {
	return true, nil
}

func main() {
	ctx := context.Background()
	otel.Start(ctx)

	cfg := config.New()

	db, err := mysqladapter.Open(cfg)
	if err != nil {
		logger.Fatal(ctx, "fail on opening mysql connection", logger.Fields{"error": err.Error()})
	}

	repo := mysqladapter.NewAuthorizationRepository(db)
	fraudClient := antifraud.New(cfg.FraudURL(), cfg.FraudTimeout())
	balancesClient := balancesapi.New(cfg.BalancesURL(), cfg.BalancesTimeout())
	publisher := snsadapter.NewPublisher(ctx, cfg)

	useCase := application.NewAuthorizeUseCase(
		repo,
		noopAuthenticator{},
		fraudClient,
		balancesClient,
		publisher,
	)

	health := healthCheckers{
		mysqladapter.NewHealthChecker(db),
		publisher,
	}
	s := server.New(health, useCase)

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

	if err := db.Close(); err != nil {
		fmt.Printf("erro ao fechar a conexão com o MySQL: %v\n", err)
	}

	if err := otel.Shutdown(shutdownCtx); err != nil {
		fmt.Printf("erro no shutdown do opentelemetry: %v\n", err)
	}

	fmt.Println("Graceful shutdown concluído")
}
