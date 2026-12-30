# authorizer-api

> Serviço de autorização de transações de cartão

## Visão geral

authorizer-api é um serviço HTTP em Go que expõe a API de authorizer. A estrutura segue arquitetura hexagonal com `cmd/main.go` como raiz de composição, configuração por ambiente, health checks, observabilidade via `core-sdk` e specs em `docs/specs/`.

## Arquitetura

- `cmd/main.go` inicia o OpenTelemetry, carrega `config.New()`, abre o MySQL, monta repositório, clients HTTP, publisher/health SNS e o caso de uso, injeta o `ports.HealthChecker` composto (MySQL + SNS) no servidor Echo e faz o graceful shutdown (25s), fechando o DB.
- `internal/core/authorizer` concentra domínio (validação dos 20 campos incluindo `mti` no formato `^0[0-9]{3}$`, cálculo do `authorization_id` UUIDv5 determinístico, derivação do `mti` de resposta, geração do `authorization_id_response`, valor em `shopspring/decimal`, máscara de PAN), portas e caso de uso `Authorize` (validação → cálculo do UUIDv5 e verificação de duplicidade → fluxo padrão único para todo MTI aceito, incluindo `0400` e `0100`/`200000`: PIN → antifraude → `card-api` → `balances-api` com bloqueio `available` DEBIT / `blocked` CREDIT → transação insert/SNS/commit → resposta com `mti` derivado), sem imports de adapters/infra.
- `internal/adapters/inbound/http/server` registra middlewares de tracer/logger (sem body), telemetria, autenticação por `x-tenant` (`core-sdk/pkg/auth`, health isento), health checks e `POST /v1/authorizations`.
- `internal/adapters/outbound` contém MySQL (repo transacional + health), clients HTTP (`pinauth`, `antifraud`, `cardapi`, `balancesapi` com helper `httpx` via `core-sdk/pkg/otel/httpclient`) e SNS (publisher próprio sem logar payload + health).
- `config` lê variáveis de ambiente uma vez (`sync.Once`), expõe opções `With...`/accessors e usa `loc=UTC` na conexão MySQL.

## Layout do projeto

```text
cmd/                  composition root e graceful shutdown
config/               configuração por ambiente (singleton)
docs/                 specs (Spec Kit) e convenção de diagramas
internal/core/authorizer/
  domain/             Authorization, validação, AuthorizationID UUIDv5, ResponseMTI, geração do ID de resposta, valor decimal, MaskPAN, erros
  application/        casos de uso (Authorize)
  ports/              portas de entrada/saída (AuthorizeUseCase, integrações, repo, publisher, HealthChecker)
internal/adapters/inbound/http/  servidor Echo, health checks e handler de autorização
internal/adapters/outbound/
  mysql/              conexão, repositório transacional e health checker
  sns/                publisher authorization.approved e health checker do tópico
  http/               clientes das integrações externas (httpx, pinauth, antifraud, cardapi, balancesapi)
scripts/              Dockerfile, arch-check, k8s, SQL, MockServer e infra local
api/                  contrato OpenAPI
.github/workflows/    CI e release
```

## Execução e verificação

```bash
cp .env.example .env
make run
curl -i http://localhost:5001/health/live
curl -i http://localhost:5001/health/ready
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
| `AUTH_SERVICE_URL` | `""` | `http://localhost:1080` | URL base do serviço de autenticação de PIN (MockServer local) |
| `ANTIFRAUD_URL` | `""` | `http://localhost:1080` | URL base do serviço de antifraude (MockServer local) |
| `CARD_API_URL` | `""` | `http://localhost:1080` | URL base do `card-api` (MockServer local) |
| `BALANCES_API_URL` | `""` | `http://localhost:1080` | URL base do `balances-api` (MockServer local) |
| `AUTH_SERVICE_TIMEOUT` | `500ms` | `500ms` | Timeout por chamada ao serviço de PIN (duração Go) |
| `ANTIFRAUD_TIMEOUT` | `500ms` | `500ms` | Timeout por chamada ao serviço de antifraude (duração Go) |
| `CARD_API_TIMEOUT` | `500ms` | `500ms` | Timeout por chamada ao `card-api` (duração Go) |
| `BALANCES_API_TIMEOUT` | `500ms` | `500ms` | Timeout por chamada ao `balances-api` (duração Go) |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | — | `localhost:4317` | Endpoint OTLP (lido pelo `core-sdk`/OTel) |
| `OTEL_SERVICE_NAME` | — | `authorizer-api` | Nome do serviço na telemetria |

## Uso

Servidor HTTP na porta `5001` (configurável por `APP_PORT`):

| Método | Rota | Descrição |
|---|---|---|
| GET | `/health/live` | Liveness (processo no ar) |
| GET | `/health/ready` | Readiness (MySQL e SNS via `ports.HealthChecker`, timeout de 500ms) |
| POST | `/v1/authorizations` | Autoriza uma transação; exige `x-tenant` (middleware de auth) e propaga `x-cid` |

O contrato completo de `POST /v1/authorizations` (20 campos, respostas `201`/`400`/`500`/`502`/`503`/`504`, headers e exemplos) está em `api/openapi.yaml`. O campo `mti` é obrigatório no formato `^0[0-9]{3}$`; todo MTI aceito, incluindo `0400` e `0100` com `processing_code=200000`, segue o fluxo padrão único de autorização (PIN → antifraude → `card-api` → bloqueio no `balances-api` com `available` DEBIT e `blocked` CREDIT). O `authorization_id` é um UUIDv5 determinístico (namespace `fb28686a-3a0a-54e7-99e6-4ae20c3bce32` + JSON compacto de 9 campos), persistido com índice único e enviado em `event_data.authorization_id` (evento com 26 campos, `event_data.mti` igual ao do request); ele não aparece no JSON de resposta HTTP. Toda resposta `201` (aprovação, recusas de negócio e duplicidade) inclui o `mti` de resposta derivado do request (`0100` → `0110`, `0200` → `0210`, `0400` → `0410`), `response_code` e, apenas na aprovação, `authorization_id_response`; erros retornam apenas `{"error":"..."}` sem `mti`. O deadline total da autorização é fixo em 2 segundos, e falhas técnicas não persistem autorização nem publicam evento. Os dumps de MockServer para as 4 integrações ficam em `scripts/docker/mockserver/expectations.json`, e o schema MySQL em `scripts/sql/init.sql` (sem ferramenta de migração: recrie o volume local antigo para aplicar `authorization_id` e o novo índice).

## Documentação e SDD

- `docs/specs/` — constituição, contexto de plataforma e specs no formato Spec Kit (`spec.md`, `plan.md`, `tasks.md`).
- `docs/plan/` — planos de refinamento (`NNN-slug/refinement.md`) gerados pelo `sdd-refine`; excluídos apenas após o `sdd-implement`, mediante solicitação do usuário.
- `docs/model/` — convenção para diagramas estruturais (C4, domínio, DER).
- O fluxo de mudanças é `sdd-refine` → `sdd-plan` → `sdd-implement`.

## Licença

Uso interno / pessoal do repositório.
