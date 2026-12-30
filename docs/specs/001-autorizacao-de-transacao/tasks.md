# Tarefas: `github.com/clodoaldomarques/authorizer-api` — Autorização de Transação

**Repo**: `github.com/clodoaldomarques/authorizer-api`

**Branch**: `001-autorizacao-de-transacao`

**Revisão**: UUIDv5/MTI de 2026-12-29 (substitui a implementação anterior de reversão `0400`/chave composta)

**Entrada**: [spec.md](spec.md) e [plan.md](plan.md) deste diretório; `docs/specs/constitution.md`, `docs/specs/platform.md`, `docs/plan/001-autorizacao-de-transacao/refinement.md` e código atual.

**Convenção**: `[ ]` = a fazer; `[x]` = concluído **no código e verificado**. Nesta revisão todas as tarefas nascem `[ ]`. Cada checkpoint exige `go test ./...`, `go build ./...` e `go vet ./...` verdes (e `make arch-check` quando existir).

## Fase 0: Baseline

- [x] T001 Rodar `go test ./...`, `go build ./...`, `go vet ./...`, `make arch-check` e `gofmt -l .` antes de qualquer alteração
- [x] T002 [P] Conferir como pontos de atualização: `docs/plan/001-autorizacao-de-transacao/refinement.md`, `docs/specs/001-autorizacao-de-transacao/{spec.md,plan.md,tasks.md}`, `internal/core/authorizer/{domain/authorization.go,domain/errors.go,application/authorize.go,ports/inbound.go,ports/outbound.go}`, `internal/adapters/outbound/mysql/authorization_repository.go`, `internal/adapters/outbound/http/balancesapi/client.go`, `internal/adapters/outbound/http/pinauth/client.go`, `internal/adapters/outbound/http/antifraud/client.go`, `internal/adapters/outbound/sns/publisher.go`, `internal/adapters/inbound/http/server/authorization.go`, `scripts/sql/init.sql`, `api/openapi.yaml`, `scripts/docker/mockserver/expectations.json`, `README.md`, `AGENTS.md` e `docs/specs/platform.md`; confirmar que `cmd/main.go` e `config/config.go` não exigem novas variáveis nesta revisão

**Checkpoint**: suíte verde no estado inicial e pontos de atualização/contratos conferidos.

---

## Fase 1: Domínio e portas

- [x] T003 [US1][US2][US3][US4][US7][US8] Atualizar `internal/core/authorizer/domain/authorization.go` e `internal/core/authorizer/domain/errors.go`: validar `mti` com `^0[0-9]{3}$`; adicionar `Authorization.AuthorizationID` e cálculo determinístico do `authorization_id` UUIDv5 com `github.com/google/uuid` (`uuid.NewSHA1`), namespace constante `fb28686a-3a0a-54e7-99e6-4ae20c3bce32` e JSON compacto dos 9 campos na ordem `mti`, `processing_code`, `transaction_amount` (`int64` em centavos), `transmission_date_time`, `stan`, `card_sequence_number`, `terminal_id`, `merchant_id`, `rrn`; adicionar `ResponseMTI` (`"1"` + 3 últimos dígitos) e renomear o gerador aleatório para `GenerateAuthorizationIDResponse` (`[A-Z0-9]{6}`, `crypto/rand`); remover `DuplicateKey`, `DuplicateKey()`, `IsReversal`, `OriginalKey`, `MTIAuthorization` e `MTIReversal`; manter `TotalAuthorizationTimeout = 2 * time.Second`, conversão decimal e `MaskPAN`
- [x] T004 [P][US1][US2][US3][US4][US7][US8] Atualizar `internal/core/authorizer/ports/inbound.go` e `internal/core/authorizer/ports/outbound.go`: `AuthorizeResult` inclui `ResponseMTI`; `AuthorizationRepository` substitui `ExistsByDuplicateKey` por `ExistsByAuthorizationID(ctx, authorizationID string)`; remover `BalanceBlockRequest.Reversal` e ajustar comentários das portas (`BalanceBlocker` sempre bloqueia; sem reversão)
- [x] T005 [P][US1][US2][US3][US4][US7][US8] Atualizar `internal/core/authorizer/domain/authorization_test.go`: validar `mti` (`0100`, `0200`, `0400` aceitos; `1100`, ausente, 3/5 dígitos e não numérico rejeitados com `validation failed: mti`); vetor golden do UUIDv5 (`7f3583d1-5f41-513b-83f6-6d5a2922162c` para o payload do exemplo), determinismo (mesmos 9 campos = mesmo UUID; alterar qualquer um dos 9 = UUID diferente; alterar `pan`/demais campos fora dos 9 = mesmo UUID); `ResponseMTI` (`0100` → `0110`, `0200` → `0210`, `0400` → `0410`); formato do `authorization_id_response`; conversão `1234` → `"12.34"`; máscara de PAN; remover testes de `DuplicateKey`/reversão

**Checkpoint**: `go test ./internal/core/authorizer/domain/...` e `go build ./...` verdes; `internal/core` sem imports proibidos e sem símbolos de reversão/chave composta.

---

## Fase 2: Configuração, persistência e DDL

- [x] T006 [US1][US4][US7] Atualizar `internal/adapters/outbound/mysql/authorization_repository.go`: substituir `ExistsByDuplicateKey` por `ExistsByAuthorizationID(ctx, authorizationID string)` com `SELECT 1 FROM authorizations WHERE authorization_id = ? LIMIT 1`; incluir `authorization_id` no `INSERT` (24 argumentos: 20 campos de entrada, `authorization_id`, `authorization_id_response`, `response_code`, `created_at`); manter mapeamento do erro MySQL `1062` para `domain.ErrDuplicate` e remover a query por `(rrn, stan, terminal_id, merchant_id, mti)`
- [x] T007 [P][US1][US4][US7] Atualizar `internal/adapters/outbound/mysql/authorization_repository_test.go` com driver fake em memória: existência/inexistência por `authorization_id`, insert com 24 argumentos incluindo `authorization_id`, conflito `1062` → `domain.ErrDuplicate`, commit/rollback e health; remover casos de busca por `DuplicateKey`/original
- [x] T008 [US1][US4][US7] Atualizar `scripts/sql/init.sql`: adicionar `authorization_id CHAR(36) NOT NULL`, criar `UNIQUE KEY uq_authorizations_authorization_id (authorization_id)`, remover `UNIQUE KEY uq_authorizations_duplicate (rrn, stan, terminal_id, merchant_id, mti)` e manter `PRIMARY KEY (id)` e as demais colunas (incluindo `mti CHAR(4) NOT NULL`)

**Checkpoint**: `go test ./internal/adapters/outbound/mysql/...` e `go build ./...` verdes; DDL alinhado ao `spec.md` (unique apenas em `authorization_id`).

---

## Fase 3: Integrações externas e publisher SNS

- [x] T009 [US1][US8] Atualizar `internal/adapters/outbound/http/balancesapi/client.go` e `internal/adapters/outbound/http/balancesapi/client_test.go`: remover o campo/branch `Reversal` e os impactos de estorno; enviar sempre `available` DEBIT com `consider_available_balance` e `blocked` CREDIT; manter `correlation_id`, `processing_code`, `account_id` UUID string, `org_id`, valor decimal e tratamento `400 ERR0003`/`insuficient balance`; adicionar/ajustar teste de `mti=0400` confirmando que o bloqueio é idêntico ao fluxo padrão
- [x] T010 [P][US1][US2][US5][US8] Revisar `internal/adapters/outbound/http/pinauth/client.go` e `internal/adapters/outbound/http/antifraud/client.go` e ajustar seus `client_test.go` para garantir que o `mti` do request (incluindo `0400`) é enviado nos payloads das duas integrações; confirmar que `card-api` permanece inalterado
- [x] T011 [P][US1][US7][US8] Atualizar `internal/adapters/outbound/sns/publisher.go` e `internal/adapters/outbound/sns/publisher_test.go`: adicionar `authorization_id` ao `event_data` (26 campos: 20 campos com `mti` do request + `authorization_id` + `authorization_id_response` + `response_code` + `created_at` + `x_cid` + `x_tenant`), manter `event_type` `authorization.approved`, `event_data.mti` igual ao MTI do request e o publisher sem logar o payload; remover asserções de reversão

**Checkpoint**: `go test ./internal/adapters/outbound/http/... ./internal/adapters/outbound/sns/...` e `go build ./...` verdes, sem chamadas a serviços reais.

---

## Fase 4: Caso de uso

- [x] T012 [US1][US2][US3][US4][US5][US6][US7][US8] Atualizar `internal/core/authorizer/application/authorize.go`: calcular o `authorization_id` UUIDv5 via domínio e verificar duplicidade com `ExistsByAuthorizationID`; remover o branch `IsReversal`/`OriginalKey` e a busca de autorização original; executar o fluxo padrão único (PIN → antifraude → `card-api` → `balances-api` bloqueio → persistência → evento → resposta) para todo MTI aceito, incluindo `0400` e `0100`/`200000`; incluir `ResponseMTI` em `AuthorizeResult` na aprovação e em todas as recusas de negócio (`55`, `05`, `51`, `94`); persistir `Authorization.AuthorizationID`; manter geração de `authorization_id_response`, transação insert → publish SNS → commit/rollback (`503` em falha SNS), mapeamento de erros (`504`/`503`/`502`/`500`), deadline de 2s e 1062 → `94` sem efeitos
- [x] T013 [US1][US2][US3][US4][US5][US6][US7][US8] Atualizar `internal/core/authorizer/application/authorize_test.go` com fakes das portas: aprovação completa e ordem das chamadas; `authorization_id` UUIDv5 determinístico enviado à verificação e persistido; duplicidade prévia e corrida no insert (`1062`) → `201`/`94` com `mti` de resposta e sem evento; recusa anterior permite reenvio; `mti=0400` e `0100`/`200000` no fluxo padrão (sem busca de original, sem estorno, com PIN/antifraude/`card-api`/bloqueio); `mti` de resposta em aprovação e recusas; PIN inválido `55`, antifraude `05`, `card-api` `404` → `05`, saldo insuficiente `51`; falhas técnicas/timeout em cada serviço; falha do SNS com rollback/`503`; falha interna; deadline de 2s cancelando sem persistir/publicar; headers propagados; remover testes de reversão

**Checkpoint**: `go test ./internal/core/authorizer/...` verde e `make arch-check` verde.

---

## Fase 5: Handler HTTP e composition root

- [x] T014 [US1][US2][US4][US8] Atualizar `internal/adapters/inbound/http/server/authorization.go`: adicionar `mti` ao DTO de resposta `201` usando `result.ResponseMTI` (aprovação, recusas de negócio e duplicidade), manter `authorization_id_response` com `omitempty` (somente aprovação), manter `response_code`, nunca incluir `authorization_id` no JSON de resposta e manter erros `400`/`5xx` com `{"error":"..."}` sem `mti`; atualizar `internal/adapters/inbound/http/server/authorization_test.go` cobrindo `mti` de resposta (`0100` → `0110`, `0400` → `0410`), ausência de `mti` em erros, ausência de `authorization_id` e remoção de cenários de reversão; revisar `server_test.go` (sem mudança de assinatura esperada)
- [x] T015 [US1][US5] Verificar `cmd/main.go` e `internal/adapters/inbound/http/server/server.go` após as mudanças de portas: wiring de MySQL/clients/publisher/use case/health checkers e middlewares permanecem válidos sem novas variáveis de ambiente; ajustar somente se a compilação/testes exigirem

**Checkpoint**: `go test ./internal/adapters/inbound/http/... ./cmd/...`, `go build ./...`, `go vet ./...` e `make arch-check` verdes; composition root funcional e health checks preservados.

---

## Fase 6: Contrato, infraestrutura e documentação

- [x] T016 [P][US1][US7][US8] Atualizar `api/openapi.yaml`: descrição sem reversão; `mti` de requisição com `^0[0-9]{3}$` e sem tratamento especial; documentar `authorization_id` UUIDv5 (namespace/payload canônico) e que não aparece na resposta HTTP; schema de resposta `201` com `mti` obrigatório, `authorization_id_response` opcional (apenas aprovação) e `response_code`; exemplos de aprovação/recusa com `mti` de resposta; erros sem `mti`; remover schemas/exemplos/descrições de reversão e de impactos de estorno
- [x] T017 [P][US1][US8] Atualizar/verificar `scripts/docker/mockserver/expectations.json` para refletir `mti` nos payloads de PIN/antifraude e impactos de bloqueio `available` DEBIT/`blocked` CREDIT no `balances-api`, sem expectativas de estorno/reversão
- [x] T018 [P][US1][US7][US8] Atualizar `docs/specs/platform.md`, `README.md` e `AGENTS.md`: schema `authorizations` com `authorization_id CHAR(36) NOT NULL` e `UNIQUE KEY uq_authorizations_authorization_id` (sem unique composta); regra `mti` `^0[0-9]{3}$`; `authorization_id` UUIDv5 persistido/evento e não exposto na resposta; `mti` de resposta em todo `201`; `event_data` com 26 campos incluindo `authorization_id` e `mti` do request; remoção da reversão `0400` e dos impactos de estorno; atualizar também o status da spec em `docs/specs/README.md` para refletir a implementação verificada
- [x] T019 [P][US1][US7][US8] Conferir `docs/specs/001-autorizacao-de-transacao/{spec.md,plan.md,tasks.md}` e `docs/plan/001-autorizacao-de-transacao/refinement.md` após a implementação: diagramas Mermaid, decisões, status e rastreabilidade coerentes com `mti` de resposta, UUIDv5 e ausência de reversão; não excluir `docs/plan/001-autorizacao-de-transacao/refinement.md`

**Checkpoint**: contrato, documentação e infraestrutura local refletem o código e o schema; `docker compose config` válido.

---

## Fase 7: Fechamento

- [x] T020 Rodar `gofmt -l .`, `go test ./...`, `go build ./...`, `go vet ./...`, `make arch-check` e `docker compose config >/dev/null`
- [x] T021 [P][US1][US4][US7][US8] Buscar referências residuais a `DuplicateKey`, `ExistsByDuplicateKey`, `IsReversal`, `OriginalKey`, `MTIReversal`, `BalanceBlockRequest.Reversal`, `uq_authorizations_duplicate` e descrições de reversão em `api/`, `internal/`, `scripts/`, `README.md`, `AGENTS.md` e `docs/specs/platform.md`, garantindo que não reste uso funcional/artefato de reversão ou chave composta; revisar `git diff --name-only` e `git diff go.mod go.sum`
- [x] T022 [P][US1][US2][US3][US4][US5][US6][US7][US8] Revisar os critérios de sucesso `SC-001` a `SC-014` da spec, confirmando `mti` de resposta em todos os `201`, ausência de `mti` nos erros, UUIDv5 determinístico, ausência de `authorization_id` na resposta HTTP, `0400`/`0100`/`200000` no fluxo padrão e preservação dos comportamentos existentes (`/health/live`, `/health/ready` com timeout de 500ms, middleware de auth)

**Checkpoint final**: todos os comandos de verificação verdes; SC-001–SC-014 atendidos; nenhuma alteração fora do escopo; sem artefatos funcionais de reversão ou chave composta.

---

## Dependências e Ordem de Execução

- Fase 0 bloqueia todas as demais.
- Fase 1 (domínio/portas) bloqueia Fases 2, 3, 4 e 5.
- Fase 2 (MySQL/DDL) e Fase 3 (clientes/publisher) podem avançar em paralelo após a Fase 1.
- Fase 4 (caso de uso) depende de Fases 1, 2 e 3.
- Fase 5 (handler/composition root) depende da Fase 4.
- Fase 6 (contrato/infra/docs) pode começar após a definição dos contratos (Fases 1–3), mas deve ser concluída antes do fechamento.
- Fase 7 depende de todas as anteriores.

## Rastreabilidade

| Requisito | Tarefas |
|---|---|
| FR-001 | T014, T016 |
| FR-002 | T003, T005, T012, T013, T014 |
| FR-003 | T003, T005, T012, T013 |
| FR-004 | T003, T006, T007, T012, T013 |
| FR-005 | T012, T013, T014 |
| FR-006 | T010, T012, T013 |
| FR-007 | T010, T012, T013 |
| FR-008 | T012, T013 |
| FR-009 | T009, T012, T013 |
| FR-010 | T003, T006, T008, T012, T013 |
| FR-011 | T011, T012, T013, T017 |
| FR-012 | T003, T014, T016 |
| FR-013 | T003, T012, T013, T014 |
| FR-014 | T012, T013, T014 |
| FR-015 | T003, T012, T013, T014 |
| FR-016 | T003, T010, T011, T012, T013 |
| FR-017 | T006, T007, T008, T012, T013 |
| FR-018 | T001, T002, T020, T022 |
| FR-019 | T002, T020 |
| FR-020 | T003, T012, T014 |
| FR-021 | T003, T004, T009, T012, T013, T016, T018, T021 |
| FR-022 | T012, T013, T016 |
| SC-001 | T003, T006, T008, T011, T012, T013, T014, T020 |
| SC-002 | T012, T013, T014, T020 |
| SC-003 | T003, T005, T012, T013, T014, T020 |
| SC-004 | T003, T006, T007, T008, T012, T013, T020 |
| SC-005 | T012, T013, T014, T020 |
| SC-006 | T012, T013, T014, T020 |
| SC-007 | T005, T011, T013, T014, T020 |
| SC-008 | T020 |
| SC-009 | T016, T017, T018, T019, T021 |
| SC-010 | T003, T010, T011, T012, T013, T016, T020 |
| SC-011 | T003, T004, T009, T012, T013, T016, T018, T021 |
| SC-012 | T012, T013, T016 |
| SC-013 | T003, T005, T006, T007, T008, T011, T012, T013, T016 |
| SC-014 | T003, T014, T016, T020 |
