# Plano de Implementação: Autorização de Transação — `github.com/clodoaldomarques/authorizer-api`

**Branch**: `001-autorizacao-de-transacao` | **Data**: 2026-12-27 (revisão MTI 2026-12-29) | **Repo**: `github.com/clodoaldomarques/authorizer-api`

**Entrada**: [spec.md](spec.md), `docs/specs/constitution.md`, `docs/specs/platform.md`, `docs/plan/001-autorizacao-de-transacao/refinement.md`, `docs/stories/001-autorizacao-de-transacao.md`, `/home/clodoaldo/Projects/balances-api/api/openapi.yaml`.

**Nota**: este plano descreve o trabalho a executar. `[x]` em `tasks.md` só é marcado após a implementação real e a verificação correspondente.

## Resumo

Implementar o endpoint `POST /v1/authorizations` no `authorizer-api` com arquitetura hexagonal: domínio com validação dos 20 campos (incluindo `mti`), chave de duplicidade com `mti`, valor monetário em `shopspring/decimal` e regras de resposta; caso de uso orquestrando verificação de duplicidade, fluxo de autorização (incluindo merchant return `0100`/`200000`) com PIN → antifraude → consulta de `account_id` UUID string no `card-api` → bloqueio no `balances-api`, e fluxo de reversão `0400` (localiza original `0100` → `card-api` → estorno no `balances-api`, sem PIN nem antifraude), geração de `authorization_id_response`, persistência transacional em MySQL e publicação de evento `authorization.approved` no SNS; adapters HTTP, MySQL, SNS e health checks; configuração por ambiente; logs/spans sem dados sensíveis; atualização de schema, OpenAPI, documentação e infraestrutura local. O deadline total é fixo em 2 segundos, com timeout configurável por chamada (default `500ms`). Em falha do SNS após o insert, a transação sofre rollback e a resposta é `503` (decisão DC19). A revisão MTI de 2026-12-29 acrescenta `mti` ao payload, persistência, evento e chave de duplicidade e define as regras de `0400` e `0100`/`200000` (DC21–DC25).

## Contexto Técnico

- **Linguagem/Versão**: Go 1.27.1 (`go.mod`).
- **Dependências principais**: `github.com/clodoaldomarques/core-sdk` v0.9.0 (auth, env, otel, httpclient, zap/logger, aws/sns); `github.com/labstack/echo/v4` v4.16.0; `github.com/stretchr/testify` v1.12.1. A adicionar como diretas: `github.com/go-sql-driver/mysql` (driver MySQL, já previsto em `platform.md`), `github.com/shopspring/decimal` (valores monetários, exigido na constituição), `github.com/google/uuid` (já indireto v1.6.0, promovido a direto para `correlation_id`/`event_id`) e `github.com/aws/aws-sdk-go-v2/service/sns` (já transitivo via `core-sdk`, necessário ao publisher que não loga o payload). Versões exatas de mysql/decimal/SNS resolvidas por `go get`/`go mod tidy` na implementação.
- **Armazenamento**: MySQL `authorizer`, tabela `authorizations` (DDL em `scripts/sql/init.sql`) com `id BIGINT AUTO_INCREMENT`, 20 campos de entrada (incluindo `mti CHAR(4)`), `authorization_id_response`, `response_code`, `created_at DATETIME(3)` e `UNIQUE KEY uq_authorizations_duplicate (rrn, stan, terminal_id, merchant_id, mti)`; conexão com `loc=UTC`.
- **Autenticação/isolamento**: middleware existente `auth.InterceptorWithConfig` (rota não isenta; `x-tenant` obrigatório, health isento); `x-cid` e `x-tenant` propagados às integrações e ao evento.
- **Mensageria/integrações**: SNS configurado por `SNS_TOPIC_ARN` (`authorizer-api-sns-topic` no local); chamadas HTTP/JSON para autenticação (`/v1/pin-authentication`), antifraude (`/v1/fraud-evaluations`), `card-api` (`/v1/cards/lookup`) e `balances-api` (`/v1/balances/accounts/entries`), com URLs base e timeouts em variáveis de ambiente.
- **Testes**: `testify` + `httptest` + fakes em memória para as portas; cliente HTTP testado com `httptest.Server`; adapter MySQL testado com driver fake em memória via `database/sql/driver` (sem dependência externa); publisher SNS testado com fake/client stub; sem Docker/LocalStack/serviços externos.
- **Mocks**: Não se aplica geração por `mockgen`; fakes manuais nos testes, sem mocks gerados.
- **Plataforma alvo**: API HTTP Echo na porta `5001`; Docker (`scripts/docker/api/Dockerfile`), Compose local e Kubernetes (`scripts/k8s/`).
- **Restrições**: constituição completa (`internal/core` sem adapters/SDK/Echo/config/driver/gobreaker; domínio calcula, interface transporta; config singleton; observabilidade obrigatória; efeitos explícitos/ordenados; testes determinísticos; infra como código; diagramas de comportamento só no `spec.md`). `make arch-check` obrigatório; valores monetários com `shopspring/decimal`, sem `float64`; logs nunca com PIN Block, Track 2, EMV/ICC ou PAN completo.
- **Escopo neste repo**: 1 endpoint novo; 1 tabela; 2 portas de entrada/saída ampliadas; ~8 pacotes de adapters/core novos; 4 integrações HTTP + 1 publisher SNS; 2 health checkers; configuração; OpenAPI; documentação e infra local.

## Verificação da Constituição

*GATE: aplicado antes da implementação e reavaliado no fechamento.*

| Princípio | Situação planejada | Evidência alvo neste repo |
|---|---|---|
| I. Regra de dependência via portas | Passa | Portas em `internal/core/authorizer/ports`; regras em `domain`/`application`; adapters em `internal/adapters/inbound/http` e `internal/adapters/outbound/{http,mysql,sns}`; composição em `cmd/main.go`; `make arch-check` verde. |
| II. O domínio calcula, a interface transporta | Passa | Validação, chave de duplicidade, geração de ID, resposta de negócio e orquestração em `internal/core/authorizer/{domain,application}`; handler em `internal/adapters/inbound/http/server` apenas faz bind/serialização/status. |
| III. Configuração por ambiente, singleton explícito | Passa | Novas variáveis em `config/config.go` via `env.GetString`/`env.GetInt` e opções `With...`; `config.New()` mantém `sync.Once`; nenhum segredo versionado. |
| IV. Observabilidade é parte da operação | Passa | Middlewares `tracer`/`logger`/`otelecho`/`auth` preservados; `logger.InterceptorWithConfig` com `LogRequestBody=false`; spans por etapa com atributos seguros; `x-cid`/`x-tenant` propagados; `pkg/otel/httpclient` nas integrações. |
| V. Efeitos colaterais explícitos e ordenados | Passa com ressalva aprovada (DC19) | Insert em transação MySQL, publicação no SNS dentro da transação e commit somente após sucesso do SNS; falha do SNS faz rollback e retorna `503`. Decisão explícita do usuário prevalece sobre a leitura estrita de "persistência concluída antes do efeito externo", para atender "sem gravar nem publicar em falha". |
| VI. Testes unitários determinísticos | Passa | `go test ./...` com `httptest`, fakes das portas e driver fake MySQL; sem Docker/LocalStack. |
| VII. Infraestrutura e distribuição como código | Passa | Atualizar `scripts/sql/init.sql`, `.env.example`, `docker-compose.yaml`, `scripts/k8s/configmap.yaml`, `scripts/docker/mockserver/expectations.json`, `docs/specs/platform.md` e `README.md`. |
| VIII. Diagramas são projeções, não fontes | Passa | Diagramas de comportamento ficam no `spec.md`; não há diagrama estrutural novo em `docs/model/`. |
| Restrições e Convenções | Passa | Go 1.27.1; Echo + `core-sdk`; `internal/core` sem imports proibidos; valores monetários com `shopspring/decimal`; erros externos mapeados sem vazar detalhes internos; Conventional Commits. |

## Estrutura do Projeto

### Documentação (esta funcionalidade, neste repo)

```text
docs/plan/001-autorizacao-de-transacao/
└── refinement.md                    # mantido em docs/plan; status atualizado e DCs registradas

docs/specs/001-autorizacao-de-transacao/
├── spec.md                          # comportamento, contratos, NFRs, critérios e diagramas
├── plan.md                          # este arquivo
└── tasks.md                         # tarefas [ ] com fases e checkpoints
```

### Código-fonte alvo

```text
api/
└── openapi.yaml                     # NOVO: contrato POST /v1/authorizations, schemas e erros

cmd/
└── main.go                          # ATUALIZAR: abrir MySQL, montar clients/repo/publisher/use case,
                                     # health checkers (MySQL+SNS), injetar no server, fechar DB no shutdown

config/
├── config.go                        # ATUALIZAR: URLs/timeouts das integrações, options/accessors,
                                     # GetMySQLConnectionString com loc=UTC
└── config_test.go                   # NOVO: defaults (URLs vazias, timeout 500ms), parse de duração, options

internal/core/authorizer/
├── domain/
│   ├── doc.go                       # existente
│   ├── authorization.go             # NOVO: entidade Authorization, DuplicateKey com MTI, validação dos 20 campos,
│   │                                # TotalAuthorizationTimeout=2s, geração de authorization_id_response,
│   │                                # helpers IsReversal/OriginalKey, conversão de centavos para decimal e MaskPAN
│   ├── errors.go                    # NOVO: erros de validação, negócio, duplicidade e falhas de integração
│   └── authorization_test.go        # NOVO: validações, chave, ID, valor, máscara de PAN
├── application/
│   ├── doc.go                       # existente
│   ├── authorize.go                 # NOVO: caso de uso Authorize com ordem, deadline, transação e evento
│   └── authorize_test.go            # NOVO: US1–US6 com fakes das portas
└── ports/
    ├── inbound.go                   # ATUALIZAR: AuthorizeUseCase e tipos de entrada/saída
    └── outbound.go                  # ATUALIZAR: PinAuthenticator, FraudEvaluator, CardAccountLookup,
                                     # BalanceBlocker, AuthorizationRepository (+ Transaction),
                                     # EventPublisher; HealthChecker existente

internal/adapters/inbound/http/server/
├── server.go                        # ATUALIZAR: rota POST /v1/authorizations, logger sem body,
                                     # dependência do caso de uso no New
├── authorization.go                 # NOVO: handler, DTOs snake_case, deadline 2s, mapeamento status/corpo
├── authorization_test.go            # NOVO: respostas 201/400/500/502/503/504 e headers
└── server_test.go                   # ATUALIZAR: assinatura do New e health existente

internal/adapters/outbound/http/
├── httpx/
│   └── httpx.go                     # NOVO: helper de chamada JSON, headers x-cid/x-tenant, classificação
│                                    # de timeout/indisponível/resposta inválida, sem logar bodies
├── pinauth/
│   ├── client.go                    # NOVO: contrato /v1/pin-authentication
│   └── client_test.go               # NOVO: httptest (200 true/false, 4xx/5xx, timeout, corpo inválido)
├── antifraud/
│   ├── client.go                    # NOVO: contrato /v1/fraud-evaluations
│   └── client_test.go               # NOVO: httptest
├── cardapi/
│   ├── client.go                    # NOVO: contrato /v1/cards/lookup (200 account_id UUID string, 404, falhas)
│   └── client_test.go               # NOVO: httptest
└── balancesapi/
    ├── client.go                    # NOVO: contrato /v1/balances/accounts/entries, impactos, valores,
    │                                # ERR0003 insuficient balance -> ErrInsufficientBalance
    └── client_test.go               # NOVO: httptest

internal/adapters/outbound/mysql/
├── connection.go                    # NOVO: abrir DB e configurar pool
├── authorization_repository.go      # NOVO: ExistsByDuplicateKey, transação Insert/Commit/Rollback,
│                                    # mapeamento de erro 1062 -> ErrDuplicate
├── health.go                        # NOVO: HealthChecker com PingContext
└── authorization_repository_test.go # NOVO: driver fake em memória (insert, duplicate, commit/rollback)

internal/adapters/outbound/sns/
├── publisher.go                     # NOVO: EventPublisher usando client SNS do core-sdk, monta Event
│                                    # authorization.approved, publica sem logar payload; HealthChecker
└── publisher_test.go                # NOVO: envelope/event_data, x_cid/x_tenant, erro propaga

scripts/
├── sql/init.sql                     # ATUALIZAR: DDL da tabela authorizations e índice único
├── docker/mockserver/expectations.json  # ATUALIZAR: expectativas dos 4 endpoints externos
└── k8s/configmap.yaml               # ATUALIZAR: URLs das integrações e timeouts

.env.example                         # ATUALIZAR: URLs/timeouts das integrações
docker-compose.yaml                  # ATUALIZAR: URLs apontando para mockserver + timeouts
README.md                            # ATUALIZAR: rota POST /v1/authorizations e variáveis
AGENTS.md                            # ATUALIZAR: wiring de adapters, health checkers e nova rota
docs/specs/platform.md               # ATUALIZAR: variáveis, schema, readiness e integrações
```

## Decisões de Implementação

| Decisão | Justificativa |
|---|---|
| Handler aplica `context.WithTimeout` com `domain.TotalAuthorizationTimeout` (2s) no início do processamento; todos os passos recebem esse contexto | Atende FR-014/DC13 (deadline total fixo cobrindo validação, integrações, persistência, publicação e resposta). |
| Timeouts por chamada obtidos de `config` (duração Go, default `500ms`) e derivados do contexto pai via `context.WithTimeout` | Atende NFR-004/DC13; o menor prazo (timeout da chamada ou deadline total) prevalece. |
| Clientes HTTP usam `core-sdk/pkg/otel/httpclient.Client()` e definem `Content-Type`, `x-cid`, `x-tenant` por requisição; nunca logam request/response body | Propagação de trace/headers (FR-015/NFR-003) e proteção de dados sensíveis (NFR-002). |
| Publisher SNS próprio em `internal/adapters/outbound/sns` usando `sns.NewSNSClient`/`sns.Publish` do AWS SDK com `Event` do `core-sdk`, sem chamar `sns.Publisher.Emit` | `core-sdk/pkg/aws/sns/publisher.go` loga o evento completo (`logger.Fields{"event": e}`), violando NFR-002; o adapter próprio publica o mesmo envelope sem logar o payload. |
| Porta `AuthorizationRepository` expõe `RunInTransaction(ctx, func(tx) error)` com `tx.Insert`; o caso de uso chama `tx.Insert` e `EventPublisher.Publish` dentro do callback | Implementa DC19 (insert → SNS → commit; rollback se SNS falhar) mantendo a transação sob controle do adapter MySQL. |
| Duplicidade prévia via `ExistsByDuplicateKey` antes das integrações; conflito de índice único (MySQL 1062) mapeado para erro de duplicidade no insert | Atende FR-003, FR-016 e US4, inclusive corrida concorrente. |
| `authorization_id_response` gerado no domínio com `crypto/rand` sobre alfabeto `A-Z0-9` (6 caracteres) | Atende DC1 e US1.3; erro de geração vira falha interna `500`. |
| `correlation_id` do `balances-api` gerado com `github.com/google/uuid` por requisição; `processing_code` replicado da transação; `amount` formatado com `shopspring/decimal` em reais (`StringFixed(2)`) | Atende DC7 e FR-008; mantém precisão monetária sem `float64`. |
| Validação no domínio recebe DTO convertido pelo handler; handler diferencia JSON/type inválido (`400 invalid payload`) de campo inválido (`400 validation failed: <field>`) | Atende FR-002/FR-017 e princípio II (domínio valida regras; interface só converte). |
| Logger configurado em `server.go` com `logger.InterceptorWithConfig(logger.InterceptorConfig{LogRequestBody:false, SkipPaths: []string{"/health/live","/health/ready"}})` | O padrão do `core-sdk` loga o body cru e `redactSensitive` é no-op; desligar o body evita exposição de PAN/PIN/Track2/EMV (NFR-002). |
| Logs de negócio e spans incluem apenas `x-cid`, `x-tenant`, `rrn`, `stan`, `terminal_id`, `merchant_id`, `response_code`; PAN só mascarado (6+4) via helper de domínio | Atende NFR-002/NFR-003 e D18. |
| MySQL com `loc=UTC`; `created_at` gerado em UTC e gravado em `DATETIME(3)`; evento usa RFC3339 UTC | Atende DC20 e evita ambiguidade de fuso. |
| Health checkers MySQL (`PingContext`) e SNS (`GetTopicAttributes` com contexto) registrados em `cmd/main.go` em `healthCheckers` | Atende FR-018/DC15; readiness já retorna 503 quando `ports.HealthChecker` falha. |
| Erros de integração classificados em sentinelas de domínio: timeout/context deadline → `504`; indisponível/conexão/5xx → `503`; resposta inválida/4xx inesperado → `502`; falha SNS → `503`; falha interna → `500` | Atende FR-013/FR-017/DC9/DC10 sem vazar detalhes internos. |
| Testes do adapter MySQL com driver fake em memória implementando `database/sql/driver` | Mantém suíte determinística sem novas dependências (constituição VI). |
| `mti` obrigatório (`[0-9]{4}`) no domínio, persistido na coluna `mti`, incluído em `event_data` do SNS, nos payloads de PIN/antifraude e na chave de duplicidade `(rrn, stan, terminal_id, merchant_id, mti)` | Atende DC21, DC22 e DC25; permite que a reversão `0400` use o mesmo `rrn`/`stan`/`terminal_id`/`merchant_id` da original `0100` sem colidir na chave única. |
| Reversão `0400` no caso de uso: após duplicidade, verifica existência da original `0100` (`ExistsByDuplicateKey` com `OriginalKey`), usa `card-api` com o PAN da requisição e chama `balances-api` com `BalanceBlockRequest.Reversal=true`; não chama PIN nem antifraude; original ausente → `201`/`05` | Atende FR-021, DC23 e US7; o cliente `balancesapi` troca os impactos para `available` CREDIT (sem regras) e `blocked` DEBIT (`consider_blocked_balance`). |
| Merchant return `0100` com `processing_code=200000` segue o mesmo branch de autorização (qualquer MTI diferente de `0400`) | Atende FR-022, DC24 e US8 sem branch adicional; o `processing_code` continua sendo propagado ao `balances-api` e persistido. |
| Evento SNS de reversão mantém `event_type` `authorization.approved` e leva `mti` em `event_data` | Mantém o contrato do tópico e permite ao consumidor distinguir `0100`/`0400` por `mti` (DC22, DC23). |

## Riscos e Mitigações

| Risco | Mitigação |
|---|---|
| Transação MySQL aberta durante chamada ao SNS (decisão DC19) prender conexão/lock | Deadline total de 2s limita a duração; `context` propagado ao insert e ao publish; rollback garantido em qualquer erro/cancelamento; teste de deadline com publisher lento. |
| Deadline expirar durante a publicação no SNS e deixar dúvida sobre entrega | Publicação recebe contexto com deadline; commit só ocorre após retorno de sucesso; se o contexto expirar, rollback e resposta `504`; comportamento validado com fake determinístico. |
| Dados sensíveis vazarem em logs do `core-sdk` (body do request ou evento SNS) | `LogRequestBody=false` no logger da rota; publisher próprio sem logar payload; clientes HTTP sem log de body; testes e revisão de logs. |
| Concorrência entre duas requisições com a mesma chave de duplicidade | Índice único `(rrn, stan, terminal_id, merchant_id, mti)` e mapeamento do erro MySQL 1062 para `201`/`94`. |
| Reversão `0400` chegando antes da persistência da autorização original `0100` | O fluxo verifica a original após a duplicidade e responde `201`/`05` sem estornar nem persistir; a bandeira pode reenviar a reversão posteriormente (não há recusa persistida). |
| Divergência de contrato com serviços externos/MockServer | Contratos documentados no `spec.md` e exercitados por testes `httptest`; expectativas do MockServer atualizadas na mesma alteração. |
| Mutação do singleton `config.New()` vazar entre testes | Opções `With...` usadas apenas em testes isolados; seguir orientação do `AGENTS.md`; evitar chamadas concorrentes a `New` com opções. |
| Timeout default `500ms` insuficiente para algum ambiente | Timeout configurável por variável de ambiente, sempre subordinado ao deadline total de 2s. |
| `go.mod` ganhar dependências além das aprovadas | Limitar a `mysql`, `decimal`, `uuid` (já indireto) e SNS AWS (já transitivo via `core-sdk`); revisar `git diff go.mod` no fechamento. |

## Fases de Execução

1. **Fase 0 — Baseline**: rodar `go test ./...`, `go build ./...`, `go vet ./...`, `make arch-check` e `gofmt -l .`; conferir documentos, contratos, config, server, main, scripts SQL/K8s/MockServer e o OpenAPI do `balances-api`.
2. **Fase 1 — Domínio e portas**: implementar entidade/validação/erros/gerador/valor/máscara de PAN em `domain`; ampliar portas de entrada/saída; testes unitários do domínio.
3. **Fase 2 — Configuração, persistência e health**: adicionar URLs/timeouts e `loc=UTC` em `config`; implementar adapter MySQL (conexão, repositório transacional, unique/1062, health) e seus testes; adicionar DDL em `scripts/sql/init.sql`.
4. **Fase 3 — Integrações externas e SNS**: implementar helper HTTP e clientes de autenticação, antifraude, `card-api` e `balances-api`; implementar publisher/health SNS sem logar payload; testes com `httptest`/stub.
5. **Fase 4 — Caso de uso**: implementar `application/authorize.go` com ordem, deadline, integrações, geração de ID, transação insert→SNS→commit/rollback e mapeamento de erros; testes US1–US6 com fakes.
6. **Fase 5 — Handler HTTP e composition root**: adaptar `server.go`, criar `authorization.go` com DTOs/deadline/mapeamento de status/corpo; atualizar `cmd/main.go` com adapters, use case e health checkers; testes do handler e ajuste de `server_test.go`.
7. **Fase 6 — Contrato, infraestrutura e documentação**: criar `api/openapi.yaml`; atualizar `.env.example`, `docker-compose.yaml`, `scripts/k8s/configmap.yaml`, `scripts/docker/mockserver/expectations.json`, `README.md`, `AGENTS.md` e `docs/specs/platform.md`.
8. **Fase 7 — Fechamento**: `go mod tidy`, revisão das dependências, `gofmt -l .`, `go test ./...`, `go build ./...`, `go vet ./...`, `make arch-check`, `docker compose config`, revisão de `SC-001`–`SC-012` e confirmação de que comportamento existente (health e middleware auth) permanece inalterado.
9. **Fase 8 — Revisão MTI (2026-12-29)**: adicionar `mti` ao domínio (`AuthorizationInput`/`Authorization`, `DuplicateKey`, validação `[0-9]{4}`, constantes `MTIAuthorization`/`MTIReversal`, `IsReversal`/`OriginalKey`), portas (`BalanceBlockRequest.Reversal`), caso de uso (branch de reversão `0400` sem PIN/antifraude, merchant return `0100`/`200000` no fluxo padrão), handler DTO, clientes `pinauth`/`antifraud` (propagação de `mti`), `balancesapi` (impactos de estorno), repositório MySQL (`mti` na coluna/insert/consulta e unique key), publisher SNS (`event_data.mti`), DDL, OpenAPI, MockServer, README/AGENTS/platform e testes; atualizar spec/plan/tasks/refinement.

## Verificação

```bash
# executar na raiz do repo
go mod tidy
gofmt -l .
go test ./...
go build ./...
go vet ./...
make arch-check
docker compose config >/dev/null
```

Verificações focadas:

- `go test ./internal/core/authorizer/...` cobre validação (incluindo `mti`), chave de duplicidade com `mti`, valor decimal, geração de ID, caso de uso, cenários US1–US6 e US7/US8 (reversão `0400` aprovada/recusada/falha e merchant return `0100`/`200000`).
- `go test ./internal/adapters/...` cobre handler HTTP (DTO com `mti`), clients com `httptest` (incluindo impactos de estorno no `balances-api` e `mti` em PIN/antifraude), repositório MySQL com driver fake (insert com `mti` e busca da original) e publisher SNS (`mti` em `event_data`).
- `gofmt -l .` sem saída; `make arch-check` confirma que `internal/core` não importa adapters/infra.
- `docker compose config` valida o YAML do Compose com as novas variáveis.
- Revisão manual de `git diff --name-only` confirmando que só foram alterados arquivos de código/config/infra/docs previstos neste plano e na spec.
