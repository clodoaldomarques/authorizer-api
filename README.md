# authorizer-api

> Serviço de autorização de transações de cartão (webhook Zero Balance Pismo)

## Visão geral

authorizer-api é um serviço HTTP em Go que expõe a API de authorizer. A estrutura segue arquitetura hexagonal com `cmd/main.go` como raiz de composição, configuração por ambiente, health checks, observabilidade via `core-sdk` e specs em `docs/specs/`.

O endpoint `POST /v1/authorizations` implementa o contrato do webhook **Zero Balance validations webhook** da Pismo: recebe o envelope `{id, entity, fields, card_metadata}` com os 65 campos documentados de `fields`, valida as regras `Y`/`N`/`C` e as variações conhecidas do sample, rejeita campos desconhecidos no envelope/`fields` e aceita chaves arbitrárias em `card_metadata`. O `id` Pismo é a chave única de duplicidade. O fluxo interno é **duplicidade → autenticação do portador (no-op) → antifraude → balances-api → MySQL → SNS** (somente aprovações), sem PIN nem `card-api`.

## Arquitetura

- `cmd/main.go` inicia o OpenTelemetry, carrega `config.New()`, abre o MySQL, monta repositório, authenticator no-op fixo (tipo não exportado que sempre aprova, sem chamada externa, credencial, flag ou variável de ambiente), clients HTTP `antifraud`/`balancesapi`, publisher/health SNS e o caso de uso `application.NewAuthorizeUseCase(repo, authenticator, fraud, balance, publisher)`, injeta o `ports.HealthChecker` composto (MySQL + SNS) no servidor Echo e faz o graceful shutdown (25s), fechando o DB.
- `internal/core/authorizer` concentra domínio puro (`domain.Authorization` como entidade única com `ID`, `Entity`, dados da requisição, `Decision` e `CreatedAt`, value objects `Decision`/`Scalar`, valores monetários em `shopspring/decimal`, decisões `00`, `05/03`, `51/02`, `94/03` e erros de domínio — sem JSON, tags de transporte, validação de payload nem terminologia Pismo), portas (`AuthorizeUseCase`, `Authenticator`, `FraudEvaluator`, `BalanceBlocker`, `AuthorizationRepository`, `EventPublisher`, `HealthChecker`) e caso de uso `Authorize` (duplicidade pelo `Authorization.ID` → autenticação do portador → antifraude → `balances-api` → persistência e SNS somente em aprovação na mesma transação com commit após o SNS; recusas de antifraude/saldo persistidas sem SNS; `1062` → `94/03`; deadline total de 2s), sem imports de adapters/infra.
- `internal/adapters/pismowire` é a camada anticorrupção do contrato Pismo Zero Balance: DTOs `Request`/`Fields`, decode estrito, tipos flexíveis, validação `Y`/`N`/`C` e de `card_metadata`, dono do literal/validação `entity="transaction"` e do mapeamento Pismo ↔ `domain.Authorization` com nomes enxutos (`DecodeAndValidate`/`FromDomain`).
- `internal/adapters/inbound/http/server` registra middlewares de tracer/logger (sem body), telemetria, autenticação por `x-tenant` (`core-sdk/pkg/auth`, health isento), health checks e `POST /v1/authorizations`; faz o bind do envelope via `pismowire`, resolve/gera `x-cid` e devolve no header em todas as respostas, inclusive erros.
- `internal/adapters/outbound` contém MySQL (repo transacional + health, mapeando `domain.Authorization` para as mesmas colunas SQL), clients HTTP (`antifraud`, `balancesapi` com helper `httpx` via `core-sdk/pkg/otel/httpclient`; antifraude envia o envelope via `pismowire`) e SNS (publisher próprio sem logar payload + health, evento montado via `pismowire`).
- `config` lê variáveis de ambiente uma vez (`sync.Once`), expõe opções `With...`/accessors e usa `loc=UTC` na conexão MySQL.

## Layout do projeto

```text
cmd/                  composition root e graceful shutdown
config/               configuração por ambiente (singleton)
docs/                 specs (Spec Kit) e convenção de diagramas
internal/core/authorizer/
  domain/             Authorization (entidade única), Decision, Scalar, códigos de resposta, timeout e erros (sem JSON/Pismo)
  application/        casos de uso (Authorize)
  ports/              portas de entrada/saída (AuthorizeUseCase, Authenticator, FraudEvaluator, BalanceBlocker, repo, publisher, HealthChecker)
internal/adapters/pismowire/     DTOs, decode/validação e mapper do contrato Pismo
internal/adapters/inbound/http/  servidor Echo, health checks e handler de autorização
internal/adapters/outbound/
  mysql/              conexão, repositório transacional e health checker
  sns/                publisher authorization.approved e health checker do tópico
  http/               clientes das integrações externas (httpx, antifraud, balancesapi)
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

Verificação: `go test ./...`, `go build ./...`, `go vet ./...`, `make arch-check`, `docker compose config >/dev/null`.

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
| `ANTIFRAUD_URL` | `""` | `http://localhost:1080` | URL base do serviço de antifraude (MockServer local) |
| `BALANCES_API_URL` | `""` | `http://localhost:1080` | URL base do `balances-api` (MockServer local) |
| `ANTIFRAUD_TIMEOUT` | `500ms` | `500ms` | Timeout por chamada ao antifraude (duração Go; subordinado ao deadline total de 2s) |
| `BALANCES_API_TIMEOUT` | `500ms` | `500ms` | Timeout por chamada ao `balances-api` (duração Go; subordinado ao deadline total de 2s) |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | — | `localhost:4317` | Endpoint OTLP (lido pelo `core-sdk`/OTel) |
| `OTEL_SERVICE_NAME` | — | `authorizer-api` | Nome do serviço na telemetria |

As variáveis legadas de PIN (`AUTH_SERVICE_URL`/`AUTH_SERVICE_TIMEOUT`) e `card-api` (`CARD_API_URL`/`CARD_API_TIMEOUT`) foram removidas. Não há variável nova obrigatória para `x-cid` (UUID gerado em runtime quando ausente).

## Uso

Servidor HTTP na porta `5001` (configurável por `APP_PORT`):

| Método | Rota | Descrição |
|---|---|---|
| GET | `/health/live` | Liveness (processo no ar) |
| GET | `/health/ready` | Readiness (MySQL e SNS via `ports.HealthChecker`, timeout de 500ms) |
| POST | `/v1/authorizations` | Autoriza uma transação Pismo Zero Balance; exige `x-tenant` (middleware de auth) e propaga/devolve `x-cid` |

O contrato completo de `POST /v1/authorizations` (envelope `{id, entity, fields, card_metadata}`, 65 campos de `fields`, regras `Y`/`N`/`C`, variações, respostas `200`/`400`/`401`/`500`/`502`/`503`/`504`, headers e exemplos) está em `api/openapi.yaml`.

### Contrato e fluxo

- **Requisição**: `POST /v1/authorizations` com `Content-Type: application/json`, corpo máximo de 1 MiB. Envelope `id` (string, chave única de duplicidade), `entity` (`transaction`), `fields` (65 campos Pismo) e `card_metadata` (objeto livre opcional). Campos desconhecidos no envelope/`fields` são rejeitados com `400`; chaves arbitrárias em `card_metadata` são aceitas, com validação dos blocos condicionais conhecidos (`account_owner_data`, `additional_service_result_data`, `additional_service_request_data`). O contrato legado de 20 campos é rejeitado com `400` (breaking change).
- **Validação**: campos `Y` obrigatórios (`mti`, `card_id`, `account_id`, `amount_local`, `amount_settlement`, `transaction_timestamp`, `processing_code`, `currency`, `cardholder_postal_code`, `authorization_code`, `response_code`, `original_network_data`, `cardholder_street_number`, `cardholder_street_address`), `N`/`C` opcionais quando presentes; `processing_code` aceita `"00"` ou 6 dígitos; `entry_mode` é opcional; `transaction_timestamp` aceita `yyyy-MM-ddThh:mm:ss` ou `yyyy-MM-dd hh:mm:ss` sem TZ; `cardholder_postal_code`, `cardholder_street_number` e `network_score` aceitam string ou número; `original_network_data` é objeto obrigatório (pode ser `{}`).
- **Fluxo**: validação → duplicidade por `id` Pismo (`authorization_id` na tabela `authorizations`) → autenticação do portador (porta `Authenticator` com adapter no-op fixo em `cmd/main.go`) → antifraude `POST {ANTIFRAUD_URL}/v1/fraud-evaluations` com o envelope completo e headers `x-cid`/`x-tenant` (resposta `200 {"approved": bool}`) → se aprovado, `balances-api` `POST {BALANCES_API_URL}/v1/balances/accounts/entries` com `correlation_id` UUID, `processing_code` do payload, `account_id` inteiro Pismo convertido para string, `org_id=x-tenant`, impactos `available` DEBIT (`consider_available_balance`) e `blocked` CREDIT de `amount_settlement` em decimal com 2 casas → persistência → SNS somente em aprovações. Recusas de antifraude (`05/03`) e saldo insuficiente (`51/02`, quando `balances-api` retorna `400` `ERR0003` com `insuficient balance`) são persistidas sem SNS; o adapter no-op de autenticação sempre aprova, mantendo as respostas externas em `00/05/51/94`. Duplicidade (`94/03`) não cria novo registro nem publica evento. O deadline total é de 2 segundos.
- **Persistência**: tabela `authorizations` com `id` PK, `authorization_id VARCHAR(255) NOT NULL` único (id Pismo), `entity`, colunas explícitas dos 65 campos Pismo (com `network_response_code` para `fields.response_code` e valores monetários `DECIMAL(18,2)`), colunas JSON (`card_metadata`, `original_network_data`, `validation_results`, `account_owner_data`, `additional_service_result_data`, `additional_service_request_data`), decisão (`is_approved`, `response_code`, `merchant_denial_code` nulo na aprovação) e `created_at DATETIME(3)` UTC. Aprovações inserem e publicam o evento SNS na mesma transação, com commit após o sucesso do SNS (falha do SNS faz rollback e retorna `503`). Não há ferramenta de migração: recrie o volume MySQL local (`docker compose down -v`) para aplicar o novo schema.
- **Resposta HTTP 200**: apenas `is_approved`, `response_code` e `merchant_denial_code` (omitido na aprovação): aprovação `{"is_approved":true,"response_code":"00"}`; antifraude `{"is_approved":false,"response_code":"05","merchant_denial_code":"03"}`; saldo insuficiente `{"is_approved":false,"response_code":"51","merchant_denial_code":"02"}`; duplicidade `{"is_approved":false,"response_code":"94","merchant_denial_code":"03"}`. Não são retornados `mti`, `authorization_id`, `authorization_id_response` nem campos não essenciais. Erros retornam `400`/`504`/`503`/`502`/`500` com `{"error":"..."}` sem persistência nem evento.
- **x-cid**: opcional na requisição; quando ausente, um UUID é gerado. O valor recebido/gerado é propagado ao antifraude, `balances-api` e evento, e sempre devolvido no header `x-cid` da resposta (inclusive erros).
- **Evento SNS**: somente aprovações no tópico `SNS_TOPIC_ARN` (`authorization-api-sns-topic` no local), envelope `{event_id, event_type: "authorization.approved", event_data, event_date}`. `event_data` contém o envelope Pismo completo (`id`, `entity`, `fields`, `card_metadata`), `is_approved`, `response_code`, `merchant_denial_code` omitido quando vazio, `created_at` RFC3339 UTC, `x_cid` e `x_tenant`. O publisher não loga o payload.
- **Dependência externa**: o `authorizer-api` envia `account_id` Pismo (inteiro stringificado); o `balances-api` precisa ser adaptado em outro repositório para aceitar esse identificador. Os dumps locais de MockServer para antifraude e `balances-api` ficam em `scripts/docker/mockserver/expectations.json`; o schema MySQL em `scripts/sql/init.sql`.
- **Remoção**: PIN (`pinauth`) e `card-api` (`cardapi`) foram removidos do código, configuração, mocks e documentação.

## Documentação e SDD

- `docs/specs/` — constituição, contexto de plataforma e specs no formato Spec Kit (`spec.md`, `plan.md`, `tasks.md`).
- `docs/plan/` — planos de refinamento (`NNN-slug/refinement.md`) gerados pelo `sdd-refine`; excluídos apenas após o `sdd-implement`, mediante solicitação do usuário.
- `docs/model/` — convenção para diagramas estruturais (C4, domínio, DER).
- O fluxo de mudanças é `sdd-refine` → `sdd-plan` → `sdd-implement`.

## Licença

Uso interno / pessoal do repositório.
