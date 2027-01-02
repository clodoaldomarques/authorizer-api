# Contexto Técnico — authorizer-api

Documento de apoio às specs, derivado de `go.mod`, `config/config.go`, `.env.example`, `Makefile`, `docker-compose.yaml` e `scripts/`.

## Stack

- **Linguagem**: Go 1.27.1 (`go.mod`)
- **HTTP**: Echo v4.16.0 + `core-sdk` (tracer/logger/otel/echo; auth quando habilitado)
- **Core SDK**: `github.com/clodoaldomarques/core-sdk` v0.9.0 (env, OTel, logging, auth)
- **Banco**: MySQL (`authorizer`, driver `go-sql-driver/mysql`, conexão `parseTime=True&loc=UTC`)
- **Mensageria**: SNS (`authorizer-api-sns-topic`), publisher próprio com `core-sdk/pkg/aws/sns.Event` (não usa `Publisher.Emit`, que loga o payload)
- **Testes**: `testify` (unitários, sem serviços externos) e `httptest` nos handlers/clientes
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
| `ANTIFRAUD_URL` | `""` | `http://localhost:1080` | URL base do serviço de antifraude (compose: `http://mockserver:1080`) |
| `BALANCES_API_URL` | `""` | `http://localhost:1080` | URL base do `balances-api` (compose: `http://mockserver:1080`) |
| `ANTIFRAUD_TIMEOUT` | `500ms` | `500ms` | Timeout por chamada ao antifraude (duração Go; default `500ms`, subordinado ao deadline total de 2s) |
| `BALANCES_API_TIMEOUT` | `500ms` | `500ms` | Timeout por chamada ao `balances-api` (duração Go; default `500ms`, subordinado ao deadline total de 2s) |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | — | `localhost:4317` | Endpoint OTLP (lido pelo `core-sdk`/OTel) |
| `OTEL_SERVICE_NAME` | — | `authorizer-api` | Nome do serviço na telemetria |

`config.New()` é singleton (`sync.Once`): a primeira chamada fixa os valores lidos do ambiente e as opções `With...` alteram a instância compartilhada — evite ou isole essa mutação em testes. O deadline total de `POST /v1/authorizations` é fixo em 2 segundos no código (`domain.TotalAuthorizationTimeout`) e prevalece sobre os timeouts por chamada. As variáveis legadas de PIN (`AUTH_SERVICE_*`) e `card-api` (`CARD_API_*`) foram removidas; não há variável nova obrigatória para `x-cid`.

### Schema e persistência

`scripts/sql/init.sql` substitui as colunas legadas na tabela `authorizations` pelo schema Pismo Zero Balance (breaking change, sem migração de dados):

- `id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY`;
- `authorization_id VARCHAR(255) NOT NULL` com `UNIQUE KEY uq_authorizations_authorization_id (authorization_id)` armazenando o `id` Pismo;
- `entity VARCHAR(32) NOT NULL`;
- colunas explícitas para os 65 campos de `fields`, com nulabilidade conforme `Req` (`Y` `NOT NULL`, `N`/`C` `NULL`), `fields.response_code` persistido como `network_response_code` (`CHAR(2) NOT NULL`) e `amount_transaction`/`amount_local`/`amount_settlement` em `DECIMAL(18,2)`; `transaction_timestamp DATETIME NOT NULL`;
- colunas JSON: `card_metadata`, `original_network_data` (`NOT NULL`), `validation_results`, `account_owner_data`, `additional_service_result_data`, `additional_service_request_data`;
- três campos essenciais da decisão: `is_approved BOOLEAN NOT NULL`, `response_code CHAR(2) NOT NULL`, `merchant_denial_code CHAR(2) NULL` (nulo na aprovação);
- `created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3)` em UTC;
- InnoDB/utf8mb4, sem colunas legadas.

Todas as decisões de negócio são persistidas (incluindo recusas internas de autenticação): aprovações (`true/00`, sem `merchant_denial_code`), recusas antifraude (`false/05/03`) e saldo insuficiente (`false/51/02`); o adapter no-op de autenticação sempre aprova, mantendo as respostas externas em `00/05/51/94`. Duplicidade, validação e falhas técnicas não persistem nem publicam evento. Aprovações inserem e publicam o evento SNS na mesma transação, com commit somente após sucesso do SNS; falha/timeout do SNS faz rollback e retorna `503`/`504`. Recusas são inseridas sem SNS. A duplicidade é verificada pelo `id` Pismo antes das integrações e também pelo conflito `1062` do índice único no insert (`200/94/03`, sem novo registro/SNS). Não há ferramenta de migração: um volume MySQL local antigo precisa ser recriado (`docker compose down -v`).

### Contrato HTTP, integrações e readiness

- Arquitetura: `internal/core/authorizer/domain` é puro (entidade única `domain.Authorization`, value objects `Decision`/`Scalar`, regras e códigos de decisão, sem JSON, tags de transporte, validação de payload ou termos Pismo); `internal/adapters/pismowire` é a camada anticorrupção que detém `entity="transaction"`/nomes wire, decodifica/valida o webhook Pismo e mapeia Pismo ↔ `domain.Authorization`; handler, antifraude, MySQL e SNS mapeiam para/de seus próprios formatos. A autenticação do portador usa a porta `ports.Authenticator`, injetada como adapter no-op fixo em `cmd/main.go` (sempre aprova, sem chamada externa/credencial/variável de ambiente).
- `POST /v1/authorizations` recebe o envelope Pismo `{id, entity, fields, card_metadata}` (corpo máximo de 1 MiB; campos desconhecidos no envelope/`fields` rejeitados com `400`; `card_metadata` é objeto livre com validação dos blocos condicionais conhecidos). Os 65 campos de `fields` seguem `Y`/`N`/`C`, aceitando as variações do sample: `processing_code` `"00"` ou 6 dígitos, `entry_mode` opcional, `cardholder_postal_code`/`cardholder_street_number`/`network_score` string ou número, `transaction_timestamp` com `T` ou espaço sem TZ, `original_network_data` objeto obrigatório (pode ser `{}`). O contrato legado de 20 campos é rejeitado com `400`.
- A rota fica atrás do middleware `auth` (`x-tenant` obrigatório; health isento). `x-cid` é opcional na requisição; se ausente, é gerado um UUID, propagado ao antifraude, `balances-api` e evento, e devolvido no header `x-cid` de todas as respostas, inclusive erros.
- Fluxo: validação no adapter de entrada (`pismowire`) → duplicidade por `id` Pismo → autenticação do portador (`ports.Authenticator`, no-op em `cmd/main.go`) → antifraude → `balances-api` → persistência → SNS (somente aprovação). Não há PIN nem `card-api`.
- **Antifraude**: `POST {ANTIFRAUD_URL}/v1/fraud-evaluations` com o envelope Pismo completo (`{id, entity, fields, card_metadata}`) e headers `x-cid`/`x-tenant`; resposta HTTP `200 {"approved": bool}`. Qualquer outro status, timeout ou resposta inválida é falha técnica.
- **balances-api**: `POST {BALANCES_API_URL}/v1/balances/accounts/entries` com `correlation_id` UUID, `processing_code` = `fields.processing_code`, `account_id` = `fields.account_id` inteiro convertido para string, `org_id` = `x-tenant`, impactos `available` DEBIT (`consider_available_balance`) e `blocked` CREDIT de `amount_settlement` em decimal com 2 casas; headers `x-cid`/`x-tenant`. HTTP `200` confirma o bloqueio; HTTP `400` `ERR0003` contendo `insuficient balance` resulta em `51/02`; demais falhas são técnicas. Dependência externa: o `balances-api` precisa aceitar `account_id` Pismo (string de inteiro) em mudança separada em outro repositório.
- **Resposta HTTP 200** (essencial): `{"is_approved":true,"response_code":"00"}` na aprovação; `{"is_approved":false,"response_code":"05","merchant_denial_code":"03"}` antifraude; `{"is_approved":false,"response_code":"51","merchant_denial_code":"02"}` saldo insuficiente; `{"is_approved":false,"response_code":"94","merchant_denial_code":"03"}` duplicidade. Não retorna `mti`, `authorization_id`, `authorization_id_response` nem campos não essenciais. Erros retornam `400`/`504`/`503`/`502`/`500` com `{"error":"..."}`.
- **Evento SNS**: somente aprovações no tópico `SNS_TOPIC_ARN` com envelope `{event_id, event_type: "authorization.approved", event_data, event_date}`; `event_data` contém o envelope Pismo completo (`id`, `entity`, `fields`, `card_metadata`), `is_approved`, `response_code`, `merchant_denial_code` omitido quando vazio, `created_at` RFC3339 UTC, `x_cid` e `x_tenant`. O publisher não loga o payload.
- **Readiness**: `/health/ready` verifica MySQL (`PingContext`) e SNS (`GetTopicAttributes`) via `ports.HealthChecker` composto em `cmd/main.go`, com timeout de 500ms; `/health/live` não consulta dependências.
- O logger da aplicação roda com `LogRequestBody=false` (evita `cvv_data`, `chip_cryptogram_information_data`, `card_metadata` e dados do portador em logs); o publisher SNS não loga o payload. O contrato HTTP está em `api/openapi.yaml` e os dumps locais em `scripts/docker/mockserver/expectations.json`.

## Ambiente local e deploy

`docker compose up -d --build` (`make up`) sobe infra local no `docker-compose.yaml` (OTel Collector, Zipkin, Prometheus, MockServer, LocalStack e Stackport, MySQL) e a aplicação `authorizer-api` na porta `5001`. O compose carrega `.env` via `env_file` e sobrescreve endpoints para nomes de containers.

`scripts/docker/localstack/init.sh` cria os recursos locais (idempotente): `authorizer-api-sns-topic`.

Kubernetes: `make apply` aplica `scripts/k8s/` (Deployment, Service e ConfigMap `authorizer-api-env`, sem variáveis de PIN/`card-api`; não há ConfigMap de schema). Recursos AWS do lab (quando houver) são provisionados pelo `infra-local`.

## Verificação

```bash
go test ./...                 # suíte unitária, sem serviços externos
make arch-check               # falha se internal/core importar adapters/infra
make test                     # suíte completa
make cover                    # grava cover.out e abre o HTML no navegador
gofmt -l . && go vet ./... && go build ./...
docker compose config >/dev/null
```

O workflow `.github/workflows/ci.yml` roda `go build ./...`, `go vet ./...`, `go test ./...` e `bash scripts/check-architecture.sh` a cada push/PR.

Não há linter ou typecheck separado configurado.
