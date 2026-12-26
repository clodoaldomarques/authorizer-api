# authorizer-api

> Serviço de exemplo

## Visão geral

authorizer-api é um serviço HTTP em Go que expõe a API de authorizer. A estrutura segue arquitetura hexagonal com `cmd/main.go` como raiz de composição, configuração por ambiente, health checks, observabilidade via `core-sdk` e specs em `docs/specs/`.

## Arquitetura

- `cmd/main.go` inicia o OpenTelemetry, carrega `config.New()`, monta o servidor Echo e faz o graceful shutdown (25s).
- `internal/adapters/inbound/http/server` registra middlewares de tracer/logger/telemetria, autenticação por `x-tenant` (`core-sdk/pkg/auth`, health isento) e as rotas `/health/live` e `/health/ready`.
- `internal/core/authorizer/ports` define as portas; regras de negócio e adapters entram pelas specs (`sdd-plan`/`sdd-implement`).
- `config` lê variáveis de ambiente uma vez (`sync.Once`) e expõe opções `With...`.

## Layout do projeto

```text
cmd/                  composition root e graceful shutdown
config/               configuração por ambiente (singleton)
docs/                 specs (Spec Kit) e convenção de diagramas
internal/core/authorizer/
  domain/             entidades e regras de negócio (a partir das specs)
  application/        casos de uso (a partir das specs)
  ports/              portas (HealthChecker e futuras portas)
internal/adapters/inbound/http/  servidor Echo e health checks
scripts/              Dockerfile, arch-check, k8s, infra local
.github/workflows/    CI e release
```

## Execução e verificação

```bash
cp .env.example .env
make run
curl -i http://localhost:5001/health/live
```

Verificação: `go test ./...`, `go build ./...`, `go vet ./...`, `make arch-check`.

## Configuração

Configuração em `config/config.go` (singleton `sync.Once`) e `.env.example`:

| Variável | Default no código | Valor de desenvolvimento | Observação |
|---|---|---|---|
| `APP_PORT` | `5001` | `5001` | Porta HTTP/health |
| `MYSQL_HOST` | `""` | `localhost` | Host do MySQL |
| `MYSQL_PORT` | `""` | `3306` | Porta do MySQL |
| `MYSQL_DATABASE` | `""` | `authorizer` | Nome do banco |
| `MYSQL_USER` | `""` | `admin` | Usuário do MySQL |
| `MYSQL_PASSWORD` | `""` | `adminpassword` | Senha do MySQL (segredo — não versionar valor real) |
| `AWS_ADDRESS` | `""` | `http://localhost:4566` | Endpoint AWS (LocalStack ou real) |
| `AWS_REGION` | `""` | `us-east-1` | Região AWS |
| `AWS_ACCESS_KEY_ID` | `""` | `test` | Access key (credencial de teste no LocalStack) (segredo — não versionar valor real) |
| `AWS_SECRET_ACCESS_KEY` | `""` | `test` | Secret key (credencial de teste no LocalStack) (segredo — não versionar valor real) |
| `SNS_TOPIC_ARN` | `""` | `arn:aws:sns:us-east-1:000000000000:authorizer-api-sns-topic` | ARN do tópico SNS |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | — | `localhost:4317` | Endpoint OTLP (lido pelo `core-sdk`/OTel) |
| `OTEL_SERVICE_NAME` | — | `authorizer-api` | Nome do serviço na telemetria |

## Uso

Servidor HTTP na porta `5001` (configurável por `APP_PORT`):

| Método | Rota | Descrição |
|---|---|---|
| GET | `/health/live` | Liveness (processo no ar) |
| GET | `/health/ready` | Readiness (dependências via `ports.HealthChecker`) |

Rotas de negócio serão adicionadas pela primeira spec em `docs/specs/`.
O `api/openapi.yaml` pode ser criado/atualizado na primeira spec que expor contrato HTTP.

## Documentação e SDD

- `docs/specs/` — constituição, contexto de plataforma e specs no formato Spec Kit (`spec.md`, `plan.md`, `tasks.md`).
- `docs/plan/` — planos de refinamento (`NNN-slug/refinement.md`) gerados pelo `sdd-refine`; excluídos apenas após o `sdd-implement`, mediante solicitação do usuário.
- `docs/model/` — convenção para diagramas estruturais (C4, domínio, DER).
- O fluxo de mudanças é `sdd-refine` → `sdd-plan` → `sdd-implement`.

## Licença

Uso interno / pessoal do repositório.
