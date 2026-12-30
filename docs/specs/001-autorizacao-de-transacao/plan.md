# Plano de Implementação: Autorização de Transação — `github.com/clodoaldomarques/authorizer-api`

**Branch**: `001-autorizacao-de-transacao` | **Data**: 2026-12-27 (revisão UUIDv5/MTI 2026-12-29) | **Repo**: `github.com/clodoaldomarques/authorizer-api`

**Entrada**: [spec.md](spec.md), `docs/specs/constitution.md`, `docs/specs/platform.md`, `docs/plan/001-autorizacao-de-transacao/refinement.md`, `docs/stories/001-autorizacao-de-transacao.md`, `/home/clodoaldo/Projects/balances-api/api/openapi.yaml`.

**Status**: Implementado e verificado em 2026-12-29 — todas as tarefas de `tasks.md` concluídas com `gofmt -l .`, `go test ./...`, `go build ./...`, `go vet ./...`, `make arch-check` e `docker compose config >/dev/null` verdes.

**Nota**: `[x]` em `tasks.md` foi marcado somente após a implementação real e a verificação correspondente; nesta revisão o `tasks.md` nasceu com todas as tarefas `[ ]`.

## Resumo

Implementar a revisão UUIDv5/MTI do endpoint `POST /v1/authorizations` no `authorizer-api` com arquitetura hexagonal: domínio com validação dos 20 campos (incluindo `mti` no formato `^0[0-9]{3}$`), cálculo determinístico do `authorization_id` UUIDv5 (namespace fixo + JSON canônico de 9 campos), derivação do `mti` de resposta (`1` + 3 últimos dígitos do request), valor monetário em `shopspring/decimal` e regras de resposta; caso de uso orquestrando a verificação de duplicidade pelo `authorization_id`, o fluxo padrão único de autorização (PIN → antifraude → consulta de `account_id` UUID string no `card-api` → bloqueio no `balances-api` → persistência → evento → resposta) para todo MTI aceito, incluindo `0400` e merchant return `0100`/`200000`, sem qualquer branch de reversão; geração de `authorization_id_response` (`[A-Z0-9]{6}`, `crypto/rand`), persistência transacional em MySQL com coluna `authorization_id CHAR(36) NOT NULL` e índice `UNIQUE`, e publicação de evento `authorization.approved` no SNS com `event_data` de 26 campos (20 campos com `mti` do request + `authorization_id` + `authorization_id_response` + `response_code` + `created_at` + `x_cid` + `x_tenant`); adapters HTTP, MySQL, SNS e health checks; configuração por ambiente; logs/spans sem dados sensíveis; atualização de schema, OpenAPI, documentação e infraestrutura local. O deadline total permanece fixo em 2 segundos, com timeout configurável por chamada (default `500ms`); em falha do SNS após o insert, a transação sofre rollback e a resposta é `503` (DC19). A revisão de 2026-12-29 substitui a struct `DuplicateKey`, a unique key composta `(rrn, stan, terminal_id, merchant_id, mti)` e o fluxo de reversão `0400` (DC26–DC32; D34–D40).

## Contexto Técnico

- **Linguagem/Versão**: Go 1.27.1 (`go.mod`).
- **Dependências principais**: `github.com/clodoaldomarques/core-sdk` v0.9.0 (auth, env, otel, httpclient, zap/logger, aws/sns); `github.com/labstack/echo/v4` v4.16.0; `github.com/stretchr/testify` v1.12.1; `github.com/go-sql-driver/mysql` v1.10.1; `github.com/shopspring/decimal` v1.5.0; `github.com/google/uuid` v1.6.0 (usado para `correlation_id`, `event_id` e agora para `uuid.NewSHA1`/UUIDv5); `github.com/aws/aws-sdk-go-v2/service/sns` v1.42.6. **Nenhuma dependência nova é necessária nesta revisão.**
- **Armazenamento**: MySQL `authorizer`, tabela `authorizations` (DDL em `scripts/sql/init.sql`) com `id BIGINT AUTO_INCREMENT PRIMARY KEY`, 20 campos de entrada (incluindo `mti CHAR(4)`), `authorization_id CHAR(36) NOT NULL`, `authorization_id_response CHAR(6)`, `response_code CHAR(2)`, `created_at DATETIME(3)`, e `UNIQUE KEY uq_authorizations_authorization_id (authorization_id)`; a unique key composta `uq_authorizations_duplicate (rrn, stan, terminal_id, merchant_id, mti)` é removida. Conexão com `loc=UTC`.
- **Autenticação/isolamento**: middleware existente `auth.InterceptorWithConfig` (rota não isenta; `x-tenant` obrigatório, health isento); `x-cid` e `x-tenant` propagados às integrações e ao evento.
- **Mensageria/integrações**: SNS configurado por `SNS_TOPIC_ARN` (`authorizer-api-sns-topic` no local); chamadas HTTP/JSON para autenticação (`/v1/pin-authentication`), antifraude (`/v1/fraud-evaluations`), `card-api` (`/v1/cards/lookup`) e `balances-api` (`/v1/balances/accounts/entries`), com URLs base e timeouts em variáveis de ambiente. `mti` do request é enviado a PIN e antifraude; `balances-api` recebe sempre os impactos de bloqueio (`available` DEBIT com `consider_available_balance` e `blocked` CREDIT), sem impactos de estorno/reversão.
- **Testes**: `testify` + `httptest` + fakes em memória para as portas; cliente HTTP testado com `httptest.Server`; adapter MySQL testado com driver fake em memória via `database/sql/driver` (sem dependência externa); publisher SNS testado com fake/client stub; sem Docker/LocalStack/serviços externos.
- **Mocks**: Não se aplica geração por `mockgen`; fakes manuais nos testes, sem mocks gerados.
- **Plataforma alvo**: API HTTP Echo na porta `5001`; Docker (`scripts/docker/api/Dockerfile`), Compose local e Kubernetes (`scripts/k8s/`).
- **Restrições**: constituição completa (`internal/core` sem adapters/SDK/Echo/config/driver/gobreaker; domínio calcula, interface transporta; config singleton; observabilidade obrigatória; efeitos explícitos/ordenados; testes determinísticos; infra como código; diagramas de comportamento só no `spec.md`). `make arch-check` obrigatório; valores monetários com `shopspring/decimal`, sem `float64`; logs nunca com PIN Block, Track 2, EMV/ICC ou PAN completo.
- **Escopo neste repo**: revisão de 1 endpoint existente; 1 tabela (`authorizations`) com nova coluna/índice; ajuste de domínio, portas, caso de uso, repositório MySQL, cliente `balancesapi`, publisher SNS, handler HTTP, DDL, OpenAPI, MockServer e documentação. `cmd/main.go` e `config/config.go` não precisam de novas variáveis ou wiring nesta revisão.

## Verificação da Constituição

*GATE: aplicado antes da implementação e reavaliado no fechamento.*

| Princípio | Situação planejada | Evidência alvo neste repo |
|---|---|---|
| I. Regra de dependência via portas | Passa | Portas em `internal/core/authorizer/ports`; regras em `domain`/`application`; adapters em `internal/adapters/inbound/http` e `internal/adapters/outbound/{http,mysql,sns}`; composição em `cmd/main.go`; `make arch-check` verde. O cálculo do UUIDv5 e do `mti` de resposta fica no domínio, sem dependência de infraestrutura. |
| II. O domínio calcula, a interface transporta | Passa | Validação de `mti`, cálculo do `authorization_id` UUIDv5, derivação do `mti` de resposta, geração de `authorization_id_response`, regras de negócio e orquestração em `internal/core/authorizer/{domain,application}`; handler em `internal/adapters/inbound/http/server` apenas faz bind/serialização/status. |
| III. Configuração por ambiente, singleton explícito | Passa | Nenhuma variável de ambiente nova; namespace do UUIDv5 é constante literal no domínio; `config.New()` mantém `sync.Once` e as variáveis existentes; nenhum segredo versionado. |
| IV. Observabilidade é parte da operação | Passa | Middlewares `tracer`/`logger`/`otelecho`/`auth` preservados; `logger.InterceptorWithConfig` com `LogRequestBody=false`; spans por etapa com atributos seguros (`mti`, `rrn`, `stan`, `terminal_id`, `merchant_id`, `response_code`); `x-cid`/`x-tenant` propagados; `pkg/otel/httpclient` nas integrações. |
| V. Efeitos colaterais explícitos e ordenados | Passa com ressalva aprovada (DC19) | Insert em transação MySQL, publicação no SNS dentro da transação e commit somente após sucesso do SNS; falha do SNS faz rollback e retorna `503`. Decisão explícita do usuário prevalece sobre a leitura estrita de "persistência concluída antes do efeito externo", para atender "sem gravar nem publicar em falha". |
| VI. Testes unitários determinísticos | Passa | `go test ./...` com `httptest`, fakes das portas, driver fake MySQL e vetor golden do UUIDv5; sem Docker/LocalStack. |
| VII. Infraestrutura e distribuição como código | Passa | Atualizar `scripts/sql/init.sql`, `scripts/docker/mockserver/expectations.json`, `api/openapi.yaml`, `README.md`, `AGENTS.md` e `docs/specs/platform.md`; não há novas variáveis de ambiente nem mudança de Compose/K8s. |
| VIII. Diagramas são projeções, não fontes | Passa | Diagramas de comportamento atualizados no `spec.md`; não há diagrama estrutural novo em `docs/model/`. |
| Restrições e Convenções | Passa | Go 1.27.1; Echo + `core-sdk`; `internal/core` sem imports proibidos; valores monetários com `shopspring/decimal`; UUIDv5 com `github.com/google/uuid`; erros externos mapeados sem vazar detalhes internos; Conventional Commits. |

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
internal/core/authorizer/
├── domain/
│   ├── authorization.go             # ATUALIZAR: validação de mti (^0[0-9]{3}$), AuthorizationID UUIDv5
│   │                                # (namespace fixo + JSON canônico de 9 campos), Authorization.AuthorizationID,
│   │                                # ResponseMTI, GenerateAuthorizationIDResponse; remover DuplicateKey,
│   │                                # IsReversal, OriginalKey, MTIAuthorization/MTIReversal
│   ├── errors.go                    # existente: manter erros sentinela (revisar se necessário)
│   └── authorization_test.go        # ATUALIZAR: validação de mti, vetor golden UUIDv5, ResponseMTI, ID resposta,
│                                    # valor decimal, máscara de PAN; remover testes de reversão
├── application/
│   ├── authorize.go                 # ATUALIZAR: calcular/consultar authorization_id, remover branch de reversão
│   │                                # e OriginalKey; fluxo padrão único; incluir ResponseMTI no resultado
│   │                                # (aprovação e recusas); persistir AuthorizationID; evento com authorization_id
│   └── authorize_test.go            # ATUALIZAR: US1–US8 sem reversão; duplicidade por UUIDv5/1062; mti 0400 e
│                                    # 0100/200000 no fluxo padrão; mti de resposta; UUIDv5 determinístico
└── ports/
    ├── inbound.go                   # ATUALIZAR: AuthorizeResult inclui ResponseMTI
    └── outbound.go                  # ATUALIZAR: AuthorizationRepository.ExistsByAuthorizationID;
                                     # remover BalanceBlockRequest.Reversal

internal/adapters/inbound/http/server/
├── authorization.go                 # ATUALIZAR: DTO de resposta inclui `mti`; usar ResponseMTI em todo 201;
│                                    # erros 400/5xx sem mti; authorization_id nunca na resposta
└── authorization_test.go            # ATUALIZAR: mti de resposta em aprovação/recusa/duplicidade, ausência em erros,
                                     # ausência de authorization_id, remoção de cenários de reversão

internal/adapters/outbound/http/balancesapi/
├── client.go                        # ATUALIZAR: remover branch Reversal; sempre available DEBIT / blocked CREDIT
└── client_test.go                   # ATUALIZAR: remover estorno; confirmar mesmo bloqueio para mti 0400

internal/adapters/outbound/http/pinauth/
├── client.go                        # existente: mti já propagado; revisar
└── client_test.go                   # ATUALIZAR/VERIFICAR: mti do request no payload (inclui 0400)

internal/adapters/outbound/http/antifraud/
├── client.go                        # existente: mti já propagado; revisar
└── client_test.go                   # ATUALIZAR/VERIFICAR: mti do request no payload (inclui 0400)

internal/adapters/outbound/mysql/
├── authorization_repository.go      # ATUALIZAR: ExistsByAuthorizationID(authorization_id); insert com
│                                    # authorization_id (24 args); 1062 -> ErrDuplicate
└── authorization_repository_test.go # ATUALIZAR: existência por authorization_id, insert com authorization_id,
                                     # conflito 1062, commit/rollback, health; remover busca por chave composta

internal/adapters/outbound/sns/
├── publisher.go                     # ATUALIZAR: event_data com authorization_id (26 campos); mti do request
└── publisher_test.go                # ATUALIZAR: asserir authorization_id e mti do request, event_type, 26 campos,
                                     # sem logar payload
                                      # (remover asserções de reversão)

scripts/
├── sql/init.sql                     # ATUALIZAR: authorization_id CHAR(36) NOT NULL + UNIQUE
│                                    # uq_authorizations_authorization_id; remover unique composta; manter id PK
└── docker/mockserver/expectations.json # ATUALIZAR/VERIFICAR: contratos com mti e impactos de bloqueio (sem estorno)

api/
└── openapi.yaml                     # ATUALIZAR: remover reversão; resposta 201 com mti; regra mti ^0[0-9]{3}$;
                                     # descrição do UUIDv5; exemplos atualizados

README.md                            # ATUALIZAR: rota, regras MTI/UUIDv5, resposta com mti, schema/índice
AGENTS.md                            # ATUALIZAR: banco (authorization_id UNIQUE), SNS (26 campos/authorization_id),
                                     # regras de MTI sem reversão, integrações sem estorno
docs/specs/platform.md               # ATUALIZAR: schema com authorization_id UNIQUE, regras MTI sem reversão,
                                     # event_data com authorization_id, resposta HTTP com mti
docs/specs/README.md                 # ATUALIZAR: status/descrição da spec 001 (Especificada nesta revisão; T018 atualiza após implementação)
```

## Decisões de Implementação

| Decisão | Justificativa |
|---|---|
| Handler aplica `context.WithTimeout` com `domain.TotalAuthorizationTimeout` (2s) no início do processamento; todos os passos recebem esse contexto | Atende FR-015/DC13 (deadline total fixo cobrindo validação, cálculo do UUIDv5, integrações, persistência, publicação e resposta). |
| Timeouts por chamada obtidos de `config` (duração Go, default `500ms`) e derivados do contexto pai via `context.WithTimeout` | Atende NFR-004/DC13; o menor prazo (timeout da chamada ou deadline total) prevalece. |
| Clientes HTTP usam `core-sdk/pkg/otel/httpclient.Client()` e definem `Content-Type`, `x-cid`, `x-tenant` por requisição; nunca logam request/response body | Propagação de trace/headers (FR-016/NFR-003) e proteção de dados sensíveis (NFR-002). |
| Publisher SNS próprio em `internal/adapters/outbound/sns` usando `sns.NewSNSClient`/`sns.Publish` do AWS SDK com `Event` do `core-sdk`, sem chamar `sns.Publisher.Emit` | `core-sdk/pkg/aws/sns/publisher.go` loga o evento completo (`logger.Fields{"event": e}`), violando NFR-002; o adapter próprio publica o mesmo envelope sem logar o payload. |
| Porta `AuthorizationRepository` expõe `RunInTransaction(ctx, func(tx) error)` com `tx.Insert`; o caso de uso chama `tx.Insert` e `EventPublisher.Publish` dentro do callback | Implementa DC19 (insert → SNS → commit; rollback se SNS falhar) mantendo a transação sob controle do adapter MySQL. |
| UUIDv5 calculado no domínio com `uuid.NewSHA1(namespaceUUID, []byte(payload))`, onde `namespaceUUID` é a constante literal `fb28686a-3a0a-54e7-99e6-4ae20c3bce32` e `payload` é o JSON compacto de um struct com os 9 campos na ordem `mti`, `processing_code`, `transaction_amount` (`int64`), `transmission_date_time`, `stan`, `card_sequence_number`, `terminal_id`, `merchant_id`, `rrn` (demais `string`), sem espaços, em UTF-8 | Atende FR-003/RN-16/DC27/D34; o struct com tags na ordem exata e `json.Marshal` garante serialização determinística e compacta. Exemplo golden no `spec.md`: payload do exemplo gera `7f3583d1-5f41-513b-83f6-6d5a2922162c`. |
| `mti` validado no domínio como `^0[0-9]{3}$`; `ResponseMTI(mti)` no domínio retorna `"1"` + `mti[1:]` para MTI válido e é incluído em `AuthorizeResult.ResponseMTI` em toda resposta de negócio (aprovação e recusas), não em erros | Atende FR-002/FR-012/RN-18/DC26/D36; mantém a regra no domínio (princípio II). O handler apenas serializa `mti` no DTO de resposta `201`; erros continuam usando `errorResponse`. |
| `authorization_id_response` (`[A-Z0-9]{6}`, `crypto/rand`) passa a ser gerado por `domain.GenerateAuthorizationIDResponse`; o `authorization_id` UUIDv5 é calculado por helper de domínio (`AuthorizationID`/`ComputeAuthorizationID`) e armazenado em `Authorization.AuthorizationID` | Evita ambiguidade de nomes entre o UUIDv5 técnico e o ID de resposta; atende DC1/DC27/DC29/D35. |
| Domínio remove `DuplicateKey`, `DuplicateKey()`, `IsReversal`, `OriginalKey`, `MTIAuthorization`/`MTIReversal`; `AuthorizationRepository` expõe `ExistsByAuthorizationID(ctx, authorizationID string)`; o caso de uso remove o branch `0400` e o lookup de original | Atende FR-004/FR-005/FR-021/DC28/DC30/D38; todo MTI aceito segue o fluxo padrão único e a duplicidade usa o índice `UNIQUE` de `authorization_id`. |
| MySQL: `existsByDuplicateKeyQuery` substituída por `SELECT 1 FROM authorizations WHERE authorization_id = ? LIMIT 1`; insert inclui a coluna `authorization_id` como primeiro argumento (24 args: 20 campos + `authorization_id` + `authorization_id_response` + `response_code` + `created_at`) e mantém o mapeamento de erro `1062` para `domain.ErrDuplicate` | Atende FR-010/FR-017/DC28/DC31/D40; conflito de índice único em corrida vira `201`/`94` sem evento. |
| `balancesapi` sempre envia `available` DEBIT com `consider_available_balance` e `blocked` CREDIT; `BalanceBlockRequest.Reversal` é removido; sem branch de estorno no cliente ou no caso de uso | Atende FR-009/FR-021/DC30/D38; `mti=0400` é tratado como qualquer autorização. |
| Evento SNS: `event_type` permanece `authorization.approved`; `event_data` passa a ter 26 campos (20 campos com `mti` do request + `authorization_id` UUIDv5 + `authorization_id_response` + `response_code` + `created_at` + `x_cid` + `x_tenant`) | Atende FR-011/FR-016/RN-12/RN-21/DC18/DC29/DC31/D16. |
| Resposta HTTP `201`: DTO com `mti` (obrigatório em todo `201`), `authorization_id_response` (`omitempty`, presente só na aprovação) e `response_code`; `authorization_id` UUIDv5 nunca é incluído no JSON de resposta | Atende FR-012/DC26/DC29/RN-17/RN-18; contratos de erro permanecem `{"error":"..."}` sem `mti`. |
| Duplicidade prévia via `ExistsByAuthorizationID` antes das integrações; conflito de índice único (MySQL `1062`) mapeado para erro de duplicidade no insert | Atende FR-004, FR-017 e US4, inclusive corrida concorrente (DC31). |
| `authorization_id_response` gerado no domínio com `crypto/rand` sobre alfabeto `A-Z0-9` (6 caracteres) | Atende DC1 e US1.4; erro de geração vira falha interna `500`. |
| `correlation_id` do `balances-api` gerado com `github.com/google/uuid` por requisição; `processing_code` replicado da transação; `amount` formatado com `shopspring/decimal` em reais (`StringFixed(2)`) | Atende DC7 e FR-009; mantém precisão monetária sem `float64`. |
| Validação no domínio recebe DTO convertido pelo handler; handler diferencia JSON/type inválido (`400 invalid payload`) de campo inválido (`400 validation failed: <field>`) | Atende FR-002/FR-020 e princípio II (domínio valida regras; interface só converte). |
| Logger configurado em `server.go` com `logger.InterceptorWithConfig(logger.InterceptorConfig{LogRequestBody:false, SkipPaths: []string{"/health/live","/health/ready"}})` | O padrão do `core-sdk` loga o body cru e `redactSensitive` é no-op; desligar o body evita exposição de PAN/PIN/Track2/EMV (NFR-002). |
| Logs de negócio e spans incluem apenas `x-cid`, `x-tenant`, `mti`, `rrn`, `stan`, `terminal_id`, `merchant_id`, `response_code`; PAN só mascarado (6+4) via helper de domínio | Atende NFR-002/NFR-003 e D18. |
| MySQL com `loc=UTC`; `created_at` gerado em UTC e gravado em `DATETIME(3)`; evento usa RFC3339 UTC | Atende DC20 e evita ambiguidade de fuso. |
| Health checkers MySQL (`PingContext`) e SNS (`GetTopicAttributes` com contexto) permanecem registrados em `cmd/main.go`; nenhuma alteração de wiring necessária nesta revisão | Atende FR-018/DC15; readiness já retorna 503 quando `ports.HealthChecker` falha. |
| Erros de integração classificados em sentinelas de domínio: timeout/context deadline → `504`; indisponível/conexão/5xx → `503`; resposta inválida/4xx inesperado → `502`; falha SNS → `503`; falha interna → `500` | Atende FR-014/FR-020/DC9/DC10 sem vazar detalhes internos. |
| Testes do adapter MySQL com driver fake em memória implementando `database/sql/driver` | Mantém suíte determinística sem novas dependências (constituição VI). |
| OpenAPI, README, AGENTS, `docs/specs/platform.md` e MockServer atualizados na mesma alteração; `docs/model/` não recebe diagramas estruturais novos | Atende NFR-007/SC-009/DC32; constituição VII/VIII. |

## Riscos e Mitigações

| Risco | Mitigação |
|---|---|
| Transação MySQL aberta durante chamada ao SNS (decisão DC19) prender conexão/lock | Deadline total de 2s limita a duração; `context` propagado ao insert e ao publish; rollback garantido em qualquer erro/cancelamento; teste de deadline com publisher lento. |
| Deadline expirar durante a publicação no SNS e deixar dúvida sobre entrega | Publicação recebe contexto com deadline; commit só ocorre após retorno de sucesso; se o contexto expirar, rollback e resposta `504`; comportamento validado com fake determinístico. |
| Dados sensíveis vazarem em logs do `core-sdk` (body do request ou evento SNS) | `LogRequestBody=false` no logger da rota; publisher próprio sem logar payload; clientes HTTP sem log de body; testes e revisão de logs. |
| Concorrência entre duas requisições com o mesmo `authorization_id` UUIDv5 | Índice único `uq_authorizations_authorization_id (authorization_id)` e mapeamento do erro MySQL 1062 para `201`/`94`, sem evento nem persistência duplicada. |
| Divergência na serialização canônica do UUIDv5 (ordem de campos, tipo de `transaction_amount`, espaços) gerando UUID diferente do esperado | Struct dedicado no domínio com campos na ordem exata e `json.Marshal` (compacto), namespace constante e teste golden com o vetor do `spec.md` (`7f3583d1-5f41-513b-83f6-6d5a2922162c`); testes de alteração dos 9 campos e de campos não canônicos. |
| Remoção de `DuplicateKey`/chave composta deixar referências residuais em código, testes ou docs | Checklist de fechamento com busca por `DuplicateKey`, `ExistsByDuplicateKey`, `IsReversal`, `OriginalKey`, `MTIReversal`, `Reversal`, `uq_authorizations_duplicate` e descrições de reversão em `api/`, `internal/`, `scripts/`, `README.md`, `AGENTS.md`, `docs/specs/platform.md`; revisão de `git diff`. |
| Mudança de contrato da resposta HTTP (campo `mti`) quebrar consumidores existentes | Contrato documentado em `spec.md` e `api/openapi.yaml`; testes do handler para todos os `201` (aprovação, recusas, duplicidade) e erros sem `mti`; `mti` de resposta derivado de forma determinística e documentado. |
| `mti=0400` passar a seguir o fluxo padrão de autorização (bloqueio de saldo em vez de estorno) | Decisão explícita registrada no refinamento (D30/D38/DC30); documentação e testes deixam claro que a reversão futura será tratada por worker consumidor do evento, fora do escopo desta API. |
| Projeto não usa ferramenta de migração; ambientes locais com volume MySQL antigo continuarem com o schema antigo | Alteração feita em `scripts/sql/init.sql` (DC28); orientar no fechamento/README (se aplicável) que o ambiente local precisa recriar o schema/volume para refletir a nova coluna e o índice único, sem criar migração automática nesta história. |
| Divergência de contrato com serviços externos/MockServer | Contratos documentados no `spec.md` e exercitados por testes `httptest`; expectativas do MockServer atualizadas na mesma alteração. |
| Mutação do singleton `config.New()` vazar entre testes | Opções `With...` usadas apenas em testes isolados; seguir orientação do `AGENTS.md`; evitar chamadas concorrentes a `New` com opções. |
| `go.mod` ganhar dependências além das aprovadas | Nenhuma dependência nova nesta revisão (`github.com/google/uuid` já é direto); revisar `git diff go.mod go.sum` no fechamento. |

## Fases de Execução

1. **Fase 0 — Baseline**: rodar `go test ./...`, `go build ./...`, `go vet ./...`, `make arch-check` e `gofmt -l .`; conferir `refinement.md`, `spec.md`, `plan.md`, domínio/portas/caso de uso, repositório MySQL, handler, clientes `pinauth`/`antifraud`/`balancesapi`, publisher SNS, `scripts/sql/init.sql`, `api/openapi.yaml`, MockServer, README, AGENTS e `docs/specs/platform.md`.
2. **Fase 1 — Domínio e portas**: implementar validação `mti` `^0[0-9]{3}$`, cálculo determinístico do `authorization_id` UUIDv5, `Authorization.AuthorizationID`, `ResponseMTI`, `GenerateAuthorizationIDResponse`; remover `DuplicateKey`, `IsReversal`, `OriginalKey` e constantes de reversão; atualizar `AuthorizeResult`/portas (`ExistsByAuthorizationID`, remover `BalanceBlockRequest.Reversal`); atualizar testes do domínio (incluindo vetor golden UUIDv5).
3. **Fase 2 — Persistência MySQL e DDL**: atualizar `authorization_repository.go` para `ExistsByAuthorizationID` e insert com `authorization_id` (24 args), mantendo `1062 -> ErrDuplicate`; atualizar testes do repositório; atualizar `scripts/sql/init.sql` com `authorization_id CHAR(36) NOT NULL`, `UNIQUE KEY uq_authorizations_authorization_id` e remoção da unique composta.
4. **Fase 3 — Integrações externas e SNS**: remover `Reversal`/impactos de estorno de `balancesapi` e confirmar sempre o bloqueio; revisar `pinauth`/`antifraud` para propagação de `mti` (incluindo `0400`); adicionar `authorization_id` a `event_data` no publisher SNS (26 campos) e ajustar testes.
5. **Fase 4 — Caso de uso**: remover o branch de reversão e o lookup de original; usar `ExistsByAuthorizationID`; executar o fluxo padrão único para todo MTI aceito; incluir `ResponseMTI` em `AuthorizeResult` (aprovação e recusas); persistir `Authorization.AuthorizationID`; publicar evento com `authorization_id`; manter mapeamento de recusas/falhas, deadline e rollback `503`; atualizar testes US1–US8 incluindo `0400` e `0100/200000` no fluxo padrão.
6. **Fase 5 — Handler HTTP**: atualizar `authorizeResponse` com `mti`, usar `result.ResponseMTI` em todo `201`, manter `authorization_id_response` omitido nas recusas, erros `400/5xx` sem `mti` e nenhuma exposição de `authorization_id`; atualizar testes do handler.
7. **Fase 6 — Contrato, infraestrutura e documentação**: atualizar `api/openapi.yaml` (mti de resposta, `^0[0-9]{3}$`, UUIDv5, remoção da reversão), `scripts/docker/mockserver/expectations.json`, `README.md`, `AGENTS.md`, `docs/specs/platform.md` e conferir `docs/specs/README.md`.
8. **Fase 7 — Fechamento**: `gofmt -l .`, `go test ./...`, `go build ./...`, `go vet ./...`, `make arch-check`, `docker compose config >/dev/null`; revisar `SC-001`–`SC-014`; buscar referências residuais a `DuplicateKey`/reversão; revisar `git diff --name-only` e `git diff go.mod go.sum`; confirmar que health e middleware auth permanecem inalterados.

## Verificação

```bash
# executar na raiz do repo
gofmt -l .
go test ./...
go build ./...
go vet ./...
make arch-check
docker compose config >/dev/null
```

Verificações focadas:

- `go test ./internal/core/authorizer/...` cobre validação (incluindo `mti` `^0[0-9]{3}$`), vetor golden do UUIDv5 (`7f3583d1-5f41-513b-83f6-6d5a2922162c`), determinismo (9 campos vs campos não canônicos), `ResponseMTI`, valor decimal, geração de `authorization_id_response`, caso de uso e cenários US1–US8 (duplicidade prévia/1062, `0400` e `0100/200000` no fluxo padrão, `mti` de resposta em aprovação e recusas, deadline, rollback SNS).
- `go test ./internal/adapters/...` cobre handler HTTP (`mti` em todo `201` e ausente em erros, ausência de `authorization_id`), clientes com `httptest` (`mti` em PIN/antifraude, `balances-api` sempre com bloqueio e sem estorno), repositório MySQL com driver fake (busca/insert por `authorization_id`, conflito `1062`) e publisher SNS (`authorization_id` e `mti` do request em `event_data`, 26 campos).
- `gofmt -l .` sem saída; `make arch-check` confirma que `internal/core` não importa adapters/infra.
- `docker compose config >/dev/null` valida o YAML do Compose existente.
- Busca por `DuplicateKey`, `ExistsByDuplicateKey`, `IsReversal`, `OriginalKey`, `MTIReversal`, `BalanceBlockRequest.Reversal`, `uq_authorizations_duplicate` e descrições de reversão em `api/`, `internal/`, `scripts/`, `README.md`, `AGENTS.md` e `docs/specs/platform.md` deve retornar apenas referências históricas permitidas (por exemplo, em `docs/plan/` ou em explicações explícitas de remoção), sem uso funcional.
- Revisão manual de `git diff --name-only` confirmando que só foram alterados arquivos de código/config/infra/docs previstos neste plano e na spec.
