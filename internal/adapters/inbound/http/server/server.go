package server

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/clodoaldomarques/authorizer-api/internal/core/authorizer/ports"
	"github.com/clodoaldomarques/core-sdk/pkg/auth"
	otelecho "github.com/clodoaldomarques/core-sdk/pkg/otel/echo"
	"github.com/clodoaldomarques/core-sdk/pkg/otel/tracer"
	"github.com/clodoaldomarques/core-sdk/pkg/zap/logger"
	"github.com/labstack/echo/v4"
)

type Server struct {
	http      *echo.Echo
	health    ports.HealthChecker
	authorize ports.AuthorizeUseCase
}

func New(health ports.HealthChecker, authorize ...ports.AuthorizeUseCase) *Server {
	var useCase ports.AuthorizeUseCase
	if len(authorize) > 0 {
		useCase = authorize[0]
	}
	s := Server{
		http:      echo.New(),
		health:    health,
		authorize: useCase,
	}
	s.routes()
	return &s
}

func (s *Server) routes() {
	// tracer interceptor
	s.http.Use(tracer.Interceptor())

	// logger interceptor: never log request bodies (they contain Pismo card and
	// cardholder data, including card_metadata, cvv_data and chip cryptogram).
	s.http.Use(logger.InterceptorWithConfig(logger.InterceptorConfig{
		LogRequestBody: false,
		SkipPaths:      []string{"/health/live", "/health/ready"},
	}))

	s.http.Use(otelecho.Interceptor())
	// auth interceptor: exige o x-tenant injetado pelo gateway (health isento).
	s.http.Use(auth.InterceptorWithConfig(auth.InterceptorConfig{
		SkipPaths: []string{"/health/live", "/health/ready"},
	}))

	// Health
	s.http.GET("/health/live", s.Liveness)
	s.http.GET("/health/ready", s.Readiness)

	// Authorization
	s.http.POST("/v1/authorizations", s.Authorize)
}

func (s *Server) Start(port int) error {
	return s.http.Start(fmt.Sprintf(":%d", port))
}

func (s *Server) Shutdown(ctx context.Context) error {
	return s.http.Shutdown(ctx)
}

func (s *Server) Liveness(c echo.Context) error {
	return c.NoContent(http.StatusOK)
}

func (s *Server) Readiness(c echo.Context) error {
	ctx, cancel := context.WithTimeout(
		c.Request().Context(),
		500*time.Millisecond,
	)
	defer cancel()

	if err := s.health.Health(ctx); err != nil {
		return c.NoContent(http.StatusServiceUnavailable)
	}

	return c.NoContent(http.StatusOK)
}
