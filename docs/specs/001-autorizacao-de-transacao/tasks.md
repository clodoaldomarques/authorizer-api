# Tarefas: `github.com/clodoaldomarques/authorizer-api` — Autorização de Transação

**Repo**: `github.com/clodoaldomarques/authorizer-api`

**Branch**: `001-autorizacao-de-transacao`

**Entrada**: [spec.md](spec.md) e [plan.md](plan.md) deste diretório; `docs/specs/constitution.md`, `docs/specs/platform.md` e código atual.

**Convenção**: `[ ]` = a fazer; `[x]` = concluído **no código e verificado**. Cada checkpoint exige `go test ./...`, `go build ./...` e `go vet ./...` verdes (e `make arch-check` quando existir).

## Fase 0: Baseline

- [ ] T001 Rodar `go test ./...`, `go build ./...`, `go vet ./...`, `make arch-check` e `gofmt -l .` antes de qualquer alteração
- [ ] T002 [P] Conferir como pontos de atualização: `docs/plan/001-autorizacao-de-transacao/refinement.md`, `docs/stories/001-autorizacao-de-transacao.md`, `docs/specs/constitution.md`, `docs/specs/platform.md`, `config/config.go`, `cmd/main.go`, `internal/adapters/inbound/http/server/server.go`, `scripts/sql/init.sql`, `scripts/k8s/configmap.yaml`, `scripts/docker/mockserver/expectations.json` e `/home/clodoaldo/Projects/balances-api/api/openapi.yaml` (operação `processEntry`)

**Checkpoint**: suíte verde no estado inicial e contratos/documentos conferidos.

---

## Fase 1: Domínio e portas

- [ ] T003 [US1][US2][US3] Implementar `internal/core/authorizer/domain/authorization.go` e `internal/core/authorizer/domain/errors.go`: entidade `Authorization` com os 19 campos, `authorization_id_response`, `response_code` e `created_at`; `DuplicateKey`; validação de presença/tipo/formato/tamanho conforme a tabela do `spec.md`; `TotalAuthorizationTimeout = 2 * time.Second`; geração de `authorization_id_response` `[A-Z0-9]{6}` com `crypto/rand`; conversão de centavos para decimal em reais com `shopspring/decimal`; `MaskPAN` (6 primeiros + 4 últimos); erros sentinela de validação, negócio, duplicidade e integração
- [ ] T004 [P] Atualizar `internal/core/authorizer/ports/inbound.go` e `internal/core/authorizer/ports/outbound.go` com `AuthorizeUseCase`, `PinAuthenticator`, `FraudEvaluator`, `CardAccountLookup`, `BalanceBlocker`, `AuthorizationRepository` (verificação de duplicidade e transação com insert/commit/rollback), `EventPublisher` e `HealthChecker` (existente)
- [ ] T005 [US1][US2][US3][US4] Criar `internal/core/authorizer/domain/authorization_test.go` cobrindo todas as regras de validação (limites de tamanho, datas, dígitos, amount zero/negativo), `DuplicateKey`, formato do ID, conversão `1234` → `"12.34"` e máscara de PAN

**Checkpoint**: domínio e portas compilam; testes unitários do domínio passam; `internal/core` sem imports proibidos.

---

## Fase 2: Configuração, persistência e health

- [ ] T006 [US1][US4][US6] Atualizar `config/config.go` com `AuthServiceURL`, `AntifraudURL`, `CardAPIURL`, `BalancesAPIURL`, `AuthServiceTimeout`, `AntifraudTimeout`, `CardAPITimeout`, `BalancesAPITimeout` (duração Go, default `500ms`, URLs default `""`), opções `With...`, accessors e `GetMySQLConnectionString` com `loc=UTC`; criar `config/config_test.go` para defaults, parse de duração e options
- [ ] T007 [US1][US2][US4] Implementar `internal/adapters/outbound/mysql/connection.go`, `internal/adapters/outbound/mysql/authorization_repository.go` e `internal/adapters/outbound/mysql/health.go`: abertura do DB, `ExistsByDuplicateKey`, transação com insert/commit/rollback, mapeamento de erro MySQL `1062` para erro de duplicidade, `Health(ctx)` com `PingContext`
- [ ] T008 [US1][US4] Criar `internal/adapters/outbound/mysql/authorization_repository_test.go` com driver fake em memória (`database/sql/driver`, sem dependência externa) cobrindo insert/commit, rollback em erro, existência de duplicidade, conflito `1062` e health
- [ ] T009 [US1][US4] Atualizar `scripts/sql/init.sql` com o DDL da tabela `authorizations`, colunas, `PRIMARY KEY (id)` e `UNIQUE KEY uq_authorizations_duplicate (rrn, stan, terminal_id, merchant_id)` conforme o `spec.md`

**Checkpoint**: `go test ./config/... ./internal/adapters/outbound/mysql/...` e `go build ./...` verdes; DDL alinhado ao `spec.md`.

---

## Fase 3: Integrações externas e publisher SNS

- [ ] T010 [US1][US2][US5] Implementar `internal/adapters/outbound/http/httpx/httpx.go` (cliente HTTP com `core-sdk/pkg/otel/httpclient`, headers `x-cid`/`x-tenant`, timeout por chamada, classificação de timeout/indisponível/resposta inválida, sem logar bodies) e `internal/adapters/outbound/http/pinauth/client.go` (contrato `/v1/pin-authentication`); criar `client_test.go` com `httptest` cobrindo `approved` true/false, `4xx`, `5xx`, timeout e corpo inválido
- [ ] T011 [P][US1][US2][US5] Implementar `internal/adapters/outbound/http/antifraud/client.go` (contrato `/v1/fraud-evaluations`) e `client_test.go` com `httptest` cobrindo aprovação, recusa, falhas técnicas e headers
- [ ] T012 [P][US1][US2][US5] Implementar `internal/adapters/outbound/http/cardapi/client.go` (contrato `/v1/cards/lookup`: `200` com `account_id` UUID string, `404` como cartão não encontrado, falhas técnicas) e `client_test.go` com `httptest`
- [ ] T013 [P][US1][US2][US5] Implementar `internal/adapters/outbound/http/balancesapi/client.go` (contrato `/v1/balances/accounts/entries`: `correlation_id` UUID, `processing_code`, `account_id` UUID string, `org_id`, impactos `available` DEBIT com `consider_available_balance` e `blocked` CREDIT, valor decimal em reais; `200` sucesso; `400` `ERR0003` com `insuficient balance` → erro de saldo insuficiente; outras falhas técnicas) e `client_test.go` com `httptest`
- [ ] T014 [US1][US5] Implementar `internal/adapters/outbound/sns/publisher.go` com `EventPublisher` e `HealthChecker`: usar `sns.NewSNSClient` do `core-sdk`, montar `Event` `{event_id, event_type: "authorization.approved", event_data, event_date}` com `created_at` RFC3339 UTC, publicar em `SNS_TOPIC_ARN` sem logar o payload; `Health(ctx)` via atributos do tópico; criar `internal/adapters/outbound/sns/publisher_test.go` cobrindo envelope, `x_cid`/`x_tenant`, erro propagado e ausência de log do payload

**Checkpoint**: `go test ./internal/adapters/outbound/http/... ./internal/adapters/outbound/sns/...` e `go build ./...` verdes, sem chamadas a serviços reais.

---

## Fase 4: Caso de uso

- [ ] T015 [US1][US2][US3][US4][US5][US6] Implementar `internal/core/authorizer/application/authorize.go`: orquestrar validação, verificação de duplicidade, chamadas na ordem PIN → antifraude → `card-api` → `balances-api`, geração de ID, transação insert → publish SNS → commit/rollback, mapeamento de recusas (`55`, `05`, `51`, `94`) e falhas (`504`, `503`, `502`, `500`), respeitando o contexto/deadline e sem efeitos colaterais em falha/recusa; retornar dados para o handler
- [ ] T016 [US1][US2][US3][US4][US5][US6] Criar `internal/core/authorizer/application/authorize_test.go` com fakes das portas cobrindo: aprovação completa e ordem das chamadas; PIN inválido `55`; antifraude recusa `05`; `card-api` `404` → `05`; saldo insuficiente `51`; validação inválida sem chamadas; duplicidade prévia e corrida no insert `94`; recusa anterior permite reenvio; timeout/indisponibilidade/resposta inválida em cada serviço; falha do SNS com rollback/`503`; falha interna; deadline de 2s cancelando sem persistir/publicar; headers propagados

**Checkpoint**: `go test ./internal/core/authorizer/...` verde e `make arch-check` verde.

---

## Fase 5: Handler HTTP e composition root

- [ ] T017 [US1][US2][US3][US4][US5][US6] Atualizar `internal/adapters/inbound/http/server/server.go` (registrar `POST /v1/authorizations`, injetar caso de uso e configurar `logger.InterceptorWithConfig` com `LogRequestBody=false` e `SkipPaths` de health) e criar `internal/adapters/inbound/http/server/authorization.go` (DTOs `snake_case`, bind/JSON inválido → `400 invalid payload`, validação via domínio, deadline total de 2s, extração de `x-cid`/`x-tenant`, respostas `201` com/sem `authorization_id_response` e erros padronizados); criar `authorization_test.go` e ajustar `server_test.go` para a nova assinatura, cobrindo todos os status/corpos, omissão do ID nas recusas, headers e preservação dos health checks
- [ ] T018 [US1][US5] Atualizar `cmd/main.go`: abrir conexão MySQL, criar repositório MySQL, clients das 4 integrações, publisher/health SNS, health checker MySQL, instanciar o caso de uso e injetar no servidor; registrar `healthCheckers` com MySQL e SNS e fechar o DB no shutdown

**Checkpoint**: `go test ./...`, `go build ./...`, `go vet ./...` e `make arch-check` verdes; composition root funcional e health checks preservados.

---

## Fase 6: Contrato, infraestrutura e documentação

- [ ] T019 [P] Criar `api/openapi.yaml` com `POST /v1/authorizations`, schemas de requisição/resposta, headers `x-tenant`/`x-cid`, respostas `201`/`400`/`500`/`502`/`503`/`504` e contratos descritos na spec
- [ ] T020 [P] Atualizar `.env.example`, `docker-compose.yaml` e `scripts/k8s/configmap.yaml` com `AUTH_SERVICE_URL`, `ANTIFRAUD_URL`, `CARD_API_URL`, `BALANCES_API_URL`, `AUTH_SERVICE_TIMEOUT`, `ANTIFRAUD_TIMEOUT`, `CARD_API_TIMEOUT`, `BALANCES_API_TIMEOUT` (defaults vazios no código; MockServer local em `http://localhost:1080` / `http://mockserver:1080` e timeouts `500ms`)
- [ ] T021 [P][US1][US2][US5] Atualizar `scripts/docker/mockserver/expectations.json` com expectativas para `/v1/pin-authentication`, `/v1/fraud-evaluations`, `/v1/cards/lookup` e `/v1/balances/accounts/entries`, incluindo respostas de aprovação/recusa e erro de saldo insuficiente coerentes com os contratos
- [ ] T022 [P] Atualizar `README.md` (rota, env vars, arquitetura), `AGENTS.md` (wiring dos adapters, health checkers MySQL/SNS e rota), `docs/specs/platform.md` (novas variáveis, schema `authorizations`, readiness e integrações) e conferir `docs/specs/README.md` (índice da spec 001)

**Checkpoint**: contrato, documentação e infraestrutura local refletem o código e o schema; `docker compose config` válido.

---

## Fase 7: Fechamento

- [ ] T023 Rodar `go mod tidy` e revisar `git diff go.mod go.sum` limitando as novas dependências diretas a `go-sql-driver/mysql`, `shopspring/decimal`, `google/uuid` e AWS SNS (este já transitivo via `core-sdk`)
- [ ] T024 Rodar `gofmt -l .`, `go test ./...`, `go build ./...`, `go vet ./...` e `make arch-check`
- [ ] T025 Revisar os critérios de sucesso `SC-001` a `SC-009` da spec, executar `docker compose config >/dev/null` e confirmar que comportamentos existentes fora do escopo (`/health/live`, `/health/ready` com timeout de 500ms, middleware de auth) permanecem inalterados

**Checkpoint final**: todos os comandos de verificação verdes; SC-001–SC-009 atendidos; nenhuma alteração fora do escopo.

---

## Dependências e Ordem de Execução

- Fase 0 bloqueia todas as demais.
- Fase 1 (domínio/portas) bloqueia Fases 2, 3, 4 e 5.
- Fase 2 (config/MySQL/DDL) e Fase 3 (clientes/publisher) podem avançar em paralelo após a Fase 1.
- Fase 4 (caso de uso) depende de Fases 1, 2 e 3.
- Fase 5 (handler/composition root) depende da Fase 4.
- Fase 6 (contrato/infra/docs) pode começar após a definição dos contratos (Fases 1–3), mas deve ser concluída antes do fechamento.
- Fase 7 depende de todas as anteriores.

## Rastreabilidade

| Requisito | Tarefas |
|---|---|
| FR-001 | T017, T019 |
| FR-002 | T003, T005, T015, T016, T017 |
| FR-003 | T003, T007, T015, T016 |
| FR-004 | T015, T016 |
| FR-005 | T010, T015, T016 |
| FR-006 | T011, T015, T016 |
| FR-007 | T012, T015, T016 |
| FR-008 | T013, T015, T016 |
| FR-009 | T003, T007, T009, T015, T016 |
| FR-010 | T014, T015, T016, T021 |
| FR-011 | T017, T019 |
| FR-012 | T003, T015, T016, T017 |
| FR-013 | T010, T011, T012, T013, T015, T016, T017 |
| FR-014 | T003, T006, T015, T016, T017 |
| FR-015 | T010, T011, T012, T013, T014, T015, T016 |
| FR-016 | T007, T008, T015, T016 |
| FR-017 | T003, T015, T016, T017 |
| FR-018 | T007, T014, T018 |
| FR-019 | T006, T018, T020, T022 |
| SC-001 | T003, T007, T014, T015, T016, T017, T024 |
| SC-002 | T015, T016, T017, T024 |
| SC-003 | T003, T005, T015, T016, T017, T024 |
| SC-004 | T007, T008, T015, T016, T024 |
| SC-005 | T010, T011, T012, T013, T014, T015, T016, T017, T024 |
| SC-006 | T006, T015, T016, T017, T024 |
| SC-007 | T005, T014, T016, T017, T024 |
| SC-008 | T023, T024 |
| SC-009 | T019, T020, T021, T022, T025 |
