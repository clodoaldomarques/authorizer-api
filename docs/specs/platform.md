# Contexto Técnico — authorizer-api

Documento de apoio às specs, derivado de `go.mod`, `config/config.go`, `.env.example`, `Makefile`, `docker-compose.yaml` e `scripts/`.

## Stack

- **Linguagem**: Go 1.27.1 (`go.mod`)
- **HTTP**: Echo v4.16.0 + `core-sdk` (tracer/logger/otel/echo; auth quando habilitado)
- **Core SDK**: `github.com/clodoaldomarques/core-sdk` v0.9.0 (env, OTel, logging)
- **Banco**: MySQL (`authorizer`, driver `go-sql-driver/mysql`, conexão `parseTime=True&loc=UTC`)
- **Mensageria**: SNS (`authorizer-api-sns-topic`), publisher próprio com `core-sdk/pkg/aws/sns.Event` (não usa `Publisher.Emit`, que loga o payload)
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
| `AUTH_SERVICE_URL` | `""` | `http://localhost:1080` | URL base do serviço de autenticação de PIN (compose: `http://mockserver:1080`) |
| `ANTIFRAUD_URL` | `""` | `http://localhost:1080` | URL base do serviço de antifraude (compose: `http://mockserver:1080`) |
| `CARD_API_URL` | `""` | `http://localhost:1080` | URL base do `card-api` (compose: `http://mockserver:1080`) |
| `BALANCES_API_URL` | `""` | `http://localhost:1080` | URL base do `balances-api` (compose: `http://mockserver:1080`) |
| `AUTH_SERVICE_TIMEOUT` | `500ms` | `500ms` | Timeout por chamada ao PIN (duração Go; default `500ms`) |
| `ANTIFRAUD_TIMEOUT` | `500ms` | `500ms` | Timeout por chamada ao antifraude (duração Go; default `500ms`) |
| `CARD_API_TIMEOUT` | `500ms` | `500ms` | Timeout por chamada ao `card-api` (duração Go; default `500ms`) |
| `BALANCES_API_TIMEOUT` | `500ms` | `500ms` | Timeout por chamada ao `balances-api` (duração Go; default `500ms`) |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | — | `localhost:4317` | Endpoint OTLP (lido pelo `core-sdk`/OTel) |
| `OTEL_SERVICE_NAME` | — | `authorizer-api` | Nome do serviço na telemetria |

`config.New()` é singleton (`sync.Once`): a primeira chamada fixa os valores lidos do ambiente e as opções `With...` alteram a instância compartilhada — evite ou isole essa mutação em testes. O deadline total de `POST /v1/authorizations` é fixo em 2 segundos no código (`domain.TotalAuthorizationTimeout`) e prevalece sobre os timeouts por chamada.

### Schema e persistência

`scripts/sql/init.sql` cria a tabela `authorizations` com os 20 campos de entrada (incluindo `mti CHAR(4) NOT NULL`), `authorization_id CHAR(36) NOT NULL`, `authorization_id_response CHAR(6)`, `response_code CHAR(2)`, `created_at DATETIME(3)` (UTC), `PRIMARY KEY (id)` e `UNIQUE KEY uq_authorizations_authorization_id (authorization_id)` (InnoDB/utf8mb4); não há unique composta. Apenas autorizações aprovadas são gravadas. O insert ocorre em transação, o evento SNS é publicado dentro da transação e o commit só acontece após sucesso do SNS; falha do SNS ou expiração do deadline faz rollback. O `authorization_id` é um UUIDv5 determinístico calculado no domínio com namespace fixo `fb28686a-3a0a-54e7-99e6-4ae20c3bce32` e JSON compacto dos 9 campos canônicos (`mti`, `processing_code`, `transaction_amount` em centavos, `transmission_date_time`, `stan`, `card_sequence_number`, `terminal_id`, `merchant_id`, `rrn`). `mti` é obrigatório (`^0[0-9]{3}$`) e todo MTI aceito, incluindo `0400` e `0100` com `processing_code=200000`, segue o fluxo padrão único de autorização, sem branch por valor de MTI. A duplicidade é verificada por `authorization_id` antes das integrações e também pelo conflito `1062` do índice único no insert (`201`/`94`). Toda resposta HTTP `201` (aprovação, recusas de negócio e duplicidade) inclui o `mti` de resposta derivado do request (`0100` → `0110`, `0200` → `0210`, `0400` → `0410`), enquanto erros `400`/`5xx` retornam apenas `{"error":"..."}` sem `mti`; o `authorization_id` UUIDv5 não aparece no JSON de resposta. Não há ferramenta de migração: um volume MySQL local antigo precisa ser recriado para aplicar a nova coluna e o índice único.

### Integrações e readiness

- `POST /v1/authorizations` fica atrás do middleware `auth` (`x-tenant` obrigatório; health isento) e propaga `x-cid`/`x-tenant` às integrações HTTP e ao evento SNS (`x_cid`/`x_tenant`); `mti` do request é persistido, mantido em `event_data.mti` e enviado nos payloads de PIN e antifraude. O `event_data` do evento `authorization.approved` tem 26 campos: os 20 campos de entrada (incluindo `mti` do request), `authorization_id` UUIDv5, `authorization_id_response`, `response_code`, `created_at`, `x_cid` e `x_tenant`.
- Contratos: PIN `POST {AUTH_SERVICE_URL}/v1/pin-authentication` (`{mti, pan, pin_data, card_sequence_number, track_2_data, icc_emv_system_related_data}`); antifraude `POST {ANTIFRAUD_URL}/v1/fraud-evaluations` (`mti` + dados da transação); `card-api` `POST {CARD_API_URL}/v1/cards/lookup` (`404` → `05`); `balances-api` `POST {BALANCES_API_URL}/v1/balances/accounts/entries` (`400 ERR0003` com `insuficient balance` → `51`; bloqueio sempre com `available` DEBIT e `consider_available_balance` + `blocked` CREDIT). Os dumps locais ficam em `scripts/docker/mockserver/expectations.json`.
- `/health/ready` verifica MySQL (`PingContext`) e SNS (`GetTopicAttributes`) via `ports.HealthChecker` composto em `cmd/main.go`, com timeout de 500ms; `/health/live` não consulta dependências.
- O logger da aplicação roda com `LogRequestBody=false` (evita PAN/PIN/Track 2/EMV em logs); o publisher SNS não loga o payload. O contrato HTTP está em `api/openapi.yaml`.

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
