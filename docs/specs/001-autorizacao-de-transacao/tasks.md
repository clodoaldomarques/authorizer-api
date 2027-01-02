# Tarefas: `github.com/clodoaldomarques/authorizer-api` — Autorização de Transação (Webhook Zero Balance Pismo — revisão domínio `Authorization` única + autenticação porta/no-op)

**Repo**: `github.com/clodoaldomarques/authorizer-api`

**Branch**: `001-autorizacao-de-transacao`

**Entrada**: [spec.md](spec.md) e [plan.md](plan.md) deste diretório; `docs/plan/001-autorizacao-de-transacao/refinement.md` (revisão 2027-01-01), `docs/specs/constitution.md`, `docs/specs/platform.md` e código atual.

**Convenção**: caixa vazia `[ ]` = a fazer; caixa marcada com `x` = concluído **no código e verificado**. Cada checkpoint exige `go test ./...`, `go build ./...` e `go vet ./...` verdes (e `make arch-check` quando existir). Na Fase 1 o core fica verde, mas a compilação completa do repo só volta ao final da Fase 2, pois a troca `domain.Transaction` → `domain.Authorization` é breaking entre core e adapters; até lá, validar os pacotes já atualizados. O contrato externo Pismo, o schema SQL, o OpenAPI, os mocks e a configuração de ambiente **não** mudam nesta revisão.

## Fase 0: Baseline

- [x] T001 Rodar `gofmt -l .`, `go test ./...`, `go build ./...`, `go vet ./...` e `make arch-check` antes de qualquer alteração
- [x] T002 [P] Conferir o estado atual de `docs/plan/001-autorizacao-de-transacao/refinement.md`, `docs/specs/001-autorizacao-de-transacao/{spec.md,plan.md}`, `internal/core/authorizer/{domain,ports,application}`, `internal/adapters/{pismowire,inbound/http/server,outbound/http/antifraud,outbound/http/balancesapi,outbound/mysql,outbound/sns}`, `cmd/main.go`, `README.md`, `AGENTS.md` e `docs/specs/platform.md`; confirmar que `api/openapi.yaml`, `scripts/sql/init.sql`, `scripts/docker/mockserver/expectations.json`, `.env.example`, `docker-compose.yaml` e `scripts/k8s/configmap.yaml` permanecem inalterados nesta revisão

**Checkpoint**: suíte, build, vet, formatação e `make arch-check` verdes no estado inicial.

---

## Fase 1: Domínio, portas e caso de uso (core)

- [x] T003 [US7][US8][US9] Reescrever `internal/core/authorizer/domain/authorization.go`: entidade única `Authorization` com `ID`, `Entity`, dados de request com nomes enxutos DC47 (`AmountTransaction`→`Amount`, `TransactionTimestamp`→`Timestamp`, `TransactionType`→`Type`, `ChipTransactionDate`→`ChipDate`, `ChipTransactionType`→`ChipType`, `ChipTransactionCurrencyCode`→`ChipCurrencyCode`, `ChipApplicationTransactionCounter`→`ChipApplicationCounter`), `CardMetadata`, `Decision` e `CreatedAt`; manter `Scalar`/`Decision` como value objects; remover `Transaction` e `EntityTransaction`; fazer `AuthorizationID()` retornar `ID`; incluir constante de domínio para `55` e helper de decisão de recusa de autenticação (`55/03`), mantendo `00`, `05/03`, `51/02` e `94/03`
- [x] T004 [US7][US9] Atualizar `internal/core/authorizer/domain/authorization_test.go` para a entidade única `Authorization` (`AuthorizationID`, decisões incluindo `55/03`, `Decimal`/`Scalar`, ausência de `Transaction` e de identificadores com "Transaction") e revisar `internal/core/authorizer/domain/errors.go` mantendo os sentinelas existentes (`ErrDuplicate`, `ErrInsufficientBalance`, `ErrDependencyTimeout`, `ErrDependencyUnavailable`, `ErrInvalidDependencyResponse`, `ErrInternal`) sem novos sentinelas desnecessários
- [x] T005 [US8][US9][US10] Atualizar `internal/core/authorizer/ports/inbound.go` e `internal/core/authorizer/ports/outbound.go`: `AuthorizeInput{Authorization domain.Authorization, XCID, XTenant}`; `FraudEvaluator` recebe `domain.Authorization`; nova porta de saída `Authenticator(ctx, domain.Authorization, RequestMetadata) (bool, error)`; repositório/`Transaction.Insert`/`EventPublisher` recebem `domain.Authorization`; manter `BalanceBlocker`, `RequestMetadata`, `HealthChecker` e `ports.Transaction` como transação de banco
- [x] T006 [US8][US9][US10] Atualizar `internal/core/authorizer/application/authorize.go`: usar `input.Authorization`; executar duplicidade → autenticação → antifraude → `balances-api` → persistência/SNS; criar span próprio da autenticação; duplicidade retorna `94/03` sem chamar `Authenticator`/antifraude/`balances-api`; recusa de autenticação (`approved=false`) persiste decisão `55/03` sem SNS e sem chamar antifraude/`balances-api`; falha técnica da autenticação classifica `504`/`503`/`502`/`500` sem persistir/publicar; atualizar `NewAuthorizeUseCase(repo, authenticator, fraud, balance, publisher)`, helpers de `account_id`/`amount_settlement`/atributos de span/log para `domain.Authorization` e preservar aprovação+SNS transacional, rollback, `1062` e deadline de 2s
- [x] T007 [US7][US8][US9][US10][US11] Atualizar `internal/core/authorizer/application/authorize_test.go`: usar `domain.Authorization` e fake `Authenticator`; cobrir ordem duplicidade → autenticação → antifraude → `balances-api` → persistência/SNS, duplicidade sem autenticação/integrações, aprovação/recusas `05/03` e `51/02` preservadas, recusa de autenticação `55/03` persistida sem SNS/antifraude/`balances-api`, falhas técnicas da autenticação (`504`/`503`/`502`/`500`) sem persistência/SNS, rollback SNS e deadline, sem depender de serviços externos

**Checkpoint**: `go test ./internal/core/authorizer/...` e `make arch-check` verdes; `internal/core` sem `domain.Transaction`, `EntityTransaction` ou identificadores de domínio com "Transaction" e sem JSON/`pismowire`/validação de payload.

---

## Fase 2: Adaptadores, `pismowire`, composição e testes

- [x] T008 [US7][US11] Atualizar `internal/adapters/pismowire/request.go` e `internal/adapters/pismowire/request_test.go`: manter DTOs, tags JSON, decode estrito e validação Pismo inalterados; mover o literal/validação `entity="transaction"` para `pismowire`; fazer `DecodeAndValidate`/`ToDomain` retornarem/montarem `domain.Authorization` e `FromDomain` receber `domain.Authorization`, mapeando 1:1 os nomes enxutos DC47 para os campos wire (`amount_transaction`, `transaction_timestamp`, `transaction_type`, `chip_transaction_*`, `chip_application_transaction_counter`); atualizar testes de mapeamento/sample/variações
- [x] T009 [US8][US11] Atualizar `internal/adapters/inbound/http/server/authorization.go` e `authorization_test.go`: `bindAuthorization` retorna `domain.Authorization` via `pismowire.DecodeAndValidate`; manter contrato Pismo, limite 1 MiB, `x-cid`, deadline, respostas `200` essenciais e erros `400`/`5xx` inalterados; revisar `internal/adapters/inbound/http/server/server.go`/`server_test.go` apenas se necessário
- [x] T010 [US8][US9] Atualizar `internal/adapters/outbound/http/antifraud/client.go` e `client_test.go` para `EvaluateFraud` receber `domain.Authorization` e enviar o envelope Pismo completo via `pismowire.FromDomain`, mantendo URL/headers/timeout/resposta `{approved: bool}` e classificação de falhas
- [x] T011 [US11] Revisar `internal/adapters/outbound/http/balancesapi/client.go` e `client_test.go` (e `internal/adapters/outbound/http/httpx` se necessário) para confirmar que o contrato permanece inalterado (`account_id` string, `processing_code`, `amount_settlement` 2 casas, `org_id=x-tenant`, `400 ERR0003 -> ErrInsufficientBalance`) e que os testes seguem verdes
- [x] T012 [US11] Atualizar `internal/adapters/outbound/mysql/authorization_repository.go` e `authorization_repository_test.go` para `auth.ID` e os campos renomeados (DC47), mantendo mapeamento 1:1 para as MESMAS colunas SQL (incluindo `amount_transaction`, `transaction_timestamp`, `transaction_type`, `chip_transaction_*`, `chip_application_transaction_counter`, `network_response_code`, JSONs e decisão `55/03`), sem alterar `scripts/sql/init.sql`; preservar `ExistsByAuthorizationID`, `1062 -> domain.ErrDuplicate`, commit e rollback
- [x] T013 [US11] Atualizar `internal/adapters/outbound/sns/publisher.go` e `publisher_test.go` para receber `domain.Authorization` e usar `pismowire.FromDomain`, preservando `event_type="authorization.approved"`, `event_data` completo, omissão de `merchant_denial_code` vazio e ausência de log do payload
- [x] T014 [US8][US9][US11] Atualizar `cmd/main.go`: definir tipo não exportado no-op implementando `ports.Authenticator` (sempre `true, nil`, sem chamada externa, credencial, flag ou variável de ambiente) e injetá-lo em `application.NewAuthorizeUseCase(repo, authenticator, fraud, balance, publisher)`; criar `cmd/main_test.go` testando o no-op; manter MySQL, SNS, `healthCheckers` e graceful shutdown sem novas variáveis de ambiente
- [x] T015 [US11] Atualizar os testes restantes que referenciem `domain.Transaction`/`Domain.Authorization` antigos (ex.: `server_test.go`, `balancesapi`/`antifraud`/`pismowire` conforme necessário) e rodar `go test ./...` para restabelecer a compilação completa

**Checkpoint**: `gofmt -l .`, `go test ./...`, `go build ./...`, `go vet ./...` e `make arch-check` verdes; busca em `cmd/`, `config/` e `internal/` sem `domain.Transaction`, `EntityTransaction` ou identificadores de domínio com "Transaction" (exceções apenas em nomes wire/SQL e `ports.Transaction`); sem `AUTH_SERVICE_*`/`CARD_API_*`.

---

## Fase 3: Documentação de arquitetura e contrato preservado

- [x] T016 [US11] Atualizar `README.md` para refletir a entidade única `Authorization`, a porta `Authenticator`/adapter no-op fixo em `cmd/main.go` e a ordem duplicidade → autenticação (no-op) → antifraude → `balances-api` → MySQL → SNS, mantendo o contrato Pismo e as respostas externas apenas com `00/05/51/94` (sem `55/03` nas tabelas externas) e sem mudança de schema/configuração
- [x] T017 [P][US11] Atualizar `AGENTS.md` para refletir o wiring com authenticator no-op em `cmd/main.go`, o domínio com única entidade `Authorization` (sem `Transaction`) e nomes enxutos DC47, `pismowire` responsável por `entity="transaction"`/nomes wire e o contrato/schema inalterados
- [x] T018 [P][US11] Atualizar `docs/specs/platform.md` para refletir `Authorization` única, a porta `Authenticator`/no-op e a ordem do fluxo, mantendo stack/configuração/schema e tabelas externas apenas com `00/05/51/94` (sem `55/03`)
- [x] T019 [US11] Confirmar que `api/openapi.yaml`, `scripts/sql/init.sql`, `scripts/docker/mockserver/expectations.json`, `.env.example`, `docker-compose.yaml` e `scripts/k8s/configmap.yaml` não foram alterados contratualmente e não contêm `55/03`/`AUTH_SERVICE_*`/`CARD_API_*`; validar `docker compose config >/dev/null`

**Checkpoint**: documentação de arquitetura reflete o domínio único e a autenticação no-op; contrato externo, schema, OpenAPI, mocks e infraestrutura preservados.

---

## Fase 4: Fechamento

- [x] T020 Rodar `go mod tidy` somente se necessário e revisar `git diff go.mod go.sum` para confirmar que nenhuma dependência nova foi adicionada
- [x] T021 Rodar `gofmt -l .`, `go test ./...`, `go build ./...`, `go vet ./...`, `make arch-check` e `docker compose config >/dev/null` na raiz do repo
- [x] T022 [P] [US11] Buscar referências residuais em `internal/core/`, `cmd/` e adapters por `domain.Transaction`, `EntityTransaction`, `AmountTransaction`, `TransactionTimestamp`, `TransactionType`, `ChipTransaction`, `ChipApplicationTransactionCounter`, `AUTH_SERVICE_`, `CARD_API_`, `pinauth`, `cardapi`, corrigindo o que for funcional; confirmar `api/openapi.yaml`, `README.md` e `docs/specs/platform.md` sem `55/03` nas respostas externas
- [x] T023 Revisar `SC-001`–`SC-017` da spec e confirmar que comportamentos fora do escopo permanecem inalterados (health, autenticação da plataforma, observabilidade, graceful shutdown, contrato Pismo/65 campos/evento SNS/schema)
- [x] T024 Revisar `git status --porcelain`/`git diff --name-only` e confirmar que esta implementação se restringe ao escopo previsto (core, `pismowire`, adapters/handler/MySQL/SNS, `cmd/main.go`, testes e `README.md`/`AGENTS.md`/`docs/specs/platform.md`, além dos docs do sdd-plan); desconsiderar alterações pré-existentes não commitadas do refactor Pismo/refinamento e as deleções pré-existentes de `docs/specs/constitution.md`/`docs/stories/001-autorizacao-de-transacao.md`, e confirmar que `api/openapi.yaml`, `scripts/sql/init.sql`, mocks, `.env.example`, Compose e K8s não mudaram
- [x] T025 [US11] Atualizar `docs/specs/README.md` com o status da `001-autorizacao-de-transacao` para implementada/verificada em 2027-01-01, somente após T021 verde

**Checkpoint**: todos os comandos de verificação verdes, `SC-001`–`SC-017` revisados, `55/03` restrito à spec/refinamento/domínio/testes, documentação/status atualizados e diff revisado.

---

## Dependências e Ordem de Execução

- Fase 0 bloqueia as demais.
- Na Fase 1, T003–T005 (domínio/portas) orientam T006–T007; o checkpoint do core antecede a Fase 2.
- Na Fase 2, T008 (`pismowire`) orienta T009–T015; T014 (`cmd/main.go`) depende de T005/T006; a compilação completa só fica verde após T015.
- A Fase 3 depende da Fase 2 concluída para a documentação refletir o código real; T019 valida a preservação do contrato/infra.
- T020–T021 bloqueiam T025; T022–T024 são de revisão final.

## Rastreabilidade

| Requisito | Tarefas |
|---|---|
| FR-001 | T002, T008, T009, T019 |
| FR-002 | T002, T008, T009 |
| FR-003 | T002, T008, T009 |
| FR-004 | T005, T006, T007, T012, T015 |
| FR-005 | T006, T007, T012 |
| FR-006 | T005, T006, T007, T010 |
| FR-007 | T006, T007, T013 |
| FR-008 | T005, T006, T007, T011 |
| FR-009 | T006, T007, T012, T013 |
| FR-010 | T003, T006, T007, T012 |
| FR-011 | T006, T007, T013 |
| FR-012 | T003, T006, T007, T009, T015 |
| FR-013 | T006, T007, T009 |
| FR-014 | T006, T007, T009 |
| FR-015 | T002, T005, T014, T019, T022 |
| FR-016 | T002, T012, T019 |
| FR-017 | T008, T009, T015, T016, T017, T018, T019 |
| FR-018 | T014, T015, T023 |
| FR-019 | T009, T015 |
| FR-020 | T006, T007, T009, T013, T016, T017, T018 |
| FR-021 | T008, T012 |
| FR-022 | T008, T012 |
| FR-023 | T003, T006, T011 |
| FR-024 | T005, T006, T011, T016, T018 |
| FR-025 | T003, T004, T008, T009, T012, T013 |
| FR-026 | T003, T004, T008, T012 |
| FR-027 | T005, T008, T009, T010, T012, T013, T014 |
| FR-028 | T005, T006, T007, T015 |
| FR-029 | T014, T015, T022 |
| FR-030 | T003, T006, T007, T009 |
| FR-031 | T016, T017, T018, T019, T022, T024 |
| FR-032 | T008, T009, T010, T011, T012, T013, T014, T015, T016, T017, T018, T021, T025 |
| SC-001 | T002, T008, T009, T015 |
| SC-002 | T006, T007, T009, T010, T011, T013, T015 |
| SC-003 | T006, T007, T013, T015 |
| SC-004 | T006, T007, T012, T015 |
| SC-005 | T006, T007, T009, T010, T015 |
| SC-006 | T006, T009, T015 |
| SC-007 | T012, T019 |
| SC-008 | T006, T013 |
| SC-009 | T008, T009, T015, T016, T017, T018 |
| SC-010 | T014, T015, T019, T022 |
| SC-011 | T007, T013, T014, T016, T017, T018 |
| SC-012 | T021 |
| SC-013 | T003, T004, T005, T008, T021, T022 |
| SC-014 | T005, T008, T009, T010, T012, T013, T014, T021 |
| SC-015 | T005, T006, T007, T015 |
| SC-016 | T003, T006, T007, T014, T015 |
| SC-017 | T016, T017, T018, T019, T021, T022, T024 |
