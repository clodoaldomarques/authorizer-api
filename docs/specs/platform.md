# Contexto Técnico — authorizer-api

Documento de apoio às specs, derivado de `go.mod`, `config/config.go`, `.env.example`, `Makefile`, `docker-compose.yaml` e `scripts/`.

## Stack

- **Linguagem**: Go 1.27.1 (`go.mod`)
- **HTTP**: Echo v4.16.0 + `core-sdk` (tracer/logger/otel/echo; auth quando habilitado)
- **Core SDK**: `github.com/clodoaldomarques/core-sdk` v0.9.0 (env, OTel, logging)
- **Banco**: MySQL (`authorizer`, driver `go-sql-driver/mysql` a ser adicionado pela spec)
- **Mensageria**: SNS (`authorizer-api-sns-topic`)
- **Testes**: `testify` (unitários, sem serviços externos) e `httptest` nos handlers
- **Observabilidade**: OpenTelemetry via `core-sdk` (`.env.example` configura endpoint e service name)

## Configuração

Fonte: `config/config.go` e `.env.example` (o `.env` real é gitignored). `make run` exporta o `.env` antes de executar a aplicação; `go run` direto não carrega o arquivo.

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

`config.New()` é singleton (`sync.Once`): a primeira chamada fixa os valores lidos do ambiente e as opções `With...` alteram a instância compartilhada — evite ou isole essa mutação em testes.

## Ambiente local e deploy

`docker compose up -d --build` (`make up`) sobe infra local no `docker-compose.yaml` (OTel Collector, Zipkin, Prometheus, MockServer, LocalStack e Stackport, MySQL) e a aplicação `authorizer-api` na porta `5001`. O compose carrega `.env` via `env_file` e sobrescreve endpoints para nomes de containers.

`scripts/docker/localstack/init.sh` cria os recursos locais (idempotente): `authorizer-api-sns-topic`.

Kubernetes: `make apply` aplica `scripts/k8s/` (Deployment, Service e ConfigMap `authorizer-api-env`). Recursos AWS do lab (quando houver) são provisionados pelo `infra-local`.

## Verificação

```bash
go test ./...                 # suíte unitária, sem serviços externos
make arch-check               # falha se internal/core importar adapters/infra
make test                     # suíte completa
make cover                    # grava cover.out e abre o HTML no navegador
gofmt -l . && go vet ./... && go build ./...
```

O workflow `.github/workflows/ci.yml` roda `go build ./...`, `go vet ./...`, `go test ./...` e `bash scripts/check-architecture.sh` a cada push/PR.

Não há linter ou typecheck separado configurado.
