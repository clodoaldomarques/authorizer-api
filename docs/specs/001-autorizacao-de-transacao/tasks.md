# Tarefas: `github.com/clodoaldomarques/authorizer-api` — Autorização de Transação (Webhook Zero Balance Pismo)

**Repo**: `github.com/clodoaldomarques/authorizer-api`

**Branch**: `001-autorizacao-de-transacao`

**Entrada**: [spec.md](spec.md) e [plan.md](plan.md) deste diretório; `docs/plan/001-autorizacao-de-transacao/refinement.md`, `docs/specs/constitution.md`, `docs/specs/platform.md` e código atual.

**Convenção**: caixa vazia = a fazer; caixa marcada com `x` = concluído **no código e verificado**. Cada checkpoint exige `go test ./...`, `go build ./...` e `go vet ./...` verdes (e `make arch-check` quando existir). Na Fase 1 a compilação completa só fica verde ao final da fase, pois a substituição de contrato/portas é breaking; até o checkpoint, validar os pacotes já atualizados.

## Fase 0: Baseline

- [x] T001 Rodar `gofmt -l .`, `go test ./...`, `go build ./...`, `go vet ./...` e `make arch-check` antes de qualquer alteração
- [x] T002 [P] Conferir `docs/plan/001-autorizacao-de-transacao/refinement.md`, `docs/specs/001-autorizacao-de-transacao/{spec.md,plan.md}`, `api/openapi.yaml`, `scripts/sql/init.sql`, `scripts/k8s/configmap.yaml`, `scripts/docker/mockserver/expectations.json`, `.env.example`, `docker-compose.yaml`, `README.md`, `AGENTS.md` e `docs/specs/platform.md` como pontos de atualização

**Checkpoint**: suíte, build, vet e `make arch-check` verdes no estado inicial.

---

## Fase 1: Implementação do contrato Pismo (código e testes)

- [x] T003 [US1][US6] Reescrever `internal/core/authorizer/domain/authorization.go` com os tipos do envelope Pismo (`id`, `entity`, `fields`, `card_metadata`), `PismoFields` com os 65 campos, valores monetários em `shopspring/decimal`, `card_metadata`/objetos/listas em `json.RawMessage`, constantes de decisão (`00`, `05/03`, `51/02`, `94/03`) e helpers de decisão; remover UUIDv5, `ResponseMTI`, `AuthorizationIDResponse`, PIN e `MaskPAN`
- [x] T004 [US1] Implementar no domínio (`internal/core/authorizer/domain/authorization.go`) a validação do envelope/`fields`/`card_metadata`: `entity="transaction"`, regras `Y`/`N`/`C`, `original_network_data` objeto obrigatório, `processing_code` `"00"`/6 dígitos, `entry_mode` opcional, `transaction_timestamp` com `T` ou espaço sem TZ (DC43), `cardholder_postal_code`/`cardholder_street_number`/`network_score` string ou número, blocos condicionais de `account_name_request` (`Y`/`I`) e rejeição de campos desconhecidos no envelope/`fields` com `ValidationError`
- [x] T005 [US1][US2][US3][US4] Reescrever `internal/core/authorizer/domain/authorization_test.go` cobrindo o sample Pismo, variações conhecidas, todos os campos `Y`, `N`/`C` opcionais, campos desconhecidos, `card_metadata` livre/condicional, tipos inválidos, `decimal` e regras de decisão; remover testes legados de UUIDv5/MTI/PIN
- [x] T006 [US1][US2] Atualizar `internal/core/authorizer/domain/errors.go` mantendo os sentinelas de validação/duplicidade/saldo/dependência/interno e removendo `ErrCardNotFound` e resíduos de PIN
- [x] T007 [US2][US3][US4] Atualizar `internal/core/authorizer/ports/inbound.go` e `internal/core/authorizer/ports/outbound.go`: `AuthorizeInput` com envelope Pismo + `XCID`/`XTenant`; `AuthorizeResult` essencial (`IsApproved`, `ResponseCode`, `MerchantDenialCode`); remover `PinAuthenticator` e `CardAccountLookup`; `FraudEvaluator` recebe o envelope completo; `BalanceBlockRequest` com `AccountID` string, `ProcessingCode`, `OrgID`, `Amount`; manter `AuthorizationRepository`, `Transaction`, `EventPublisher` e `HealthChecker`
- [x] T008 [US2][US6] Atualizar `internal/adapters/outbound/mysql/authorization_repository.go` para inserir `authorization_id` (id Pismo), `entity`, colunas explícitas dos 65 campos, colunas JSON, decisão (`is_approved`, `response_code`, `merchant_denial_code`) e `created_at`; manter `ExistsByAuthorizationID`, `RunInTransaction` com rollback e mapeamento `1062 -> domain.ErrDuplicate`
- [x] T009 [US6] Atualizar `internal/adapters/outbound/mysql/authorization_repository_test.go` cobrindo insert completo, JSONs/`card_metadata`, `network_response_code`, `merchant_denial_code` nulo na aprovação, `1062`, commit e rollback
- [x] T010 [US6] Substituir a tabela `authorizations` em `scripts/sql/init.sql` pelo schema Pismo completo: `id` PK, `authorization_id VARCHAR(255) NOT NULL` com `UNIQUE KEY uq_authorizations_authorization_id`, `entity`, colunas explícitas dos 65 campos (com `network_response_code` e `DECIMAL(18,2)`), colunas JSON, `is_approved BOOLEAN NOT NULL`, `response_code CHAR(2) NOT NULL`, `merchant_denial_code CHAR(2) NULL`, `created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3)`, sem colunas legadas
- [x] T011 [US2][US3] Atualizar `internal/adapters/outbound/http/antifraud/client.go` para enviar `POST /v1/fraud-evaluations` com o envelope Pismo completo `{id, entity, fields, card_metadata}` e headers `x-cid`/`x-tenant`, aceitando somente HTTP `200` `{approved: bool}`; atualizar `internal/adapters/outbound/http/antifraud/client_test.go`
- [x] T012 [US2][US3] Atualizar `internal/adapters/outbound/http/balancesapi/client.go` e `client_test.go` para o contrato Pismo: `correlation_id` UUID, `processing_code` do payload, `account_id` inteiro Pismo convertido para string, `org_id=x-tenant`, impactos `available` DEBIT (`consider_available_balance`) e `blocked` CREDIT de `amount_settlement` em decimal com 2 casas, `400 ERR0003`/`insuficient balance -> ErrInsufficientBalance`
- [x] T013 [US2][US3][US4][US5] Reescrever `internal/core/authorizer/application/authorize.go`: validar; checar duplicidade por `id` Pismo; chamar antifraude com envelope completo; persistir recusa `05/03` sem SNS; chamar `balances-api`; persistir recusa `51/02` sem SNS; na aprovação inserir `true/00` e publicar `authorization.approved` na mesma transação com commit após o SNS; mapear `1062 -> 94/03`; aplicar deadline de 2s e classificação de falhas técnicas sem persistir/publicar
- [x] T014 [US2][US3][US4][US5] Reescrever `internal/core/authorizer/application/authorize_test.go` cobrindo US1–US5/SC-001–SC-006: ordem antifraude → `balances-api`, ausência de PIN/`card-api`, aprovação persistida + SNS, recusas persistidas sem SNS, duplicidade prévia/`1062`, rollback em falha SNS, validação/falhas técnicas sem persistência/SNS e deadline
- [x] T015 [US2][US3][US4] Atualizar `internal/adapters/outbound/sns/publisher.go` para `event_type="authorization.approved"` com `event_data` contendo o envelope Pismo completo, `is_approved`, `response_code`, `merchant_denial_code` omitido quando vazio (DC44), `created_at`, `x_cid` e `x_tenant`, sem logar payload; atualizar `internal/adapters/outbound/sns/publisher_test.go`
- [x] T016 [US1][US2][US3][US4][US5] Atualizar `internal/adapters/inbound/http/server/authorization.go`: bind do envelope Pismo com limite de 1 MiB e `DisallowUnknownFields` no envelope/`fields` (`card_metadata` livre), deadline total de 2s, resolução/geração de `x-cid` com devolução no header em todas as respostas, resposta HTTP `200` apenas com `is_approved`/`response_code`/`merchant_denial_code` (omitido na aprovação), erros `400`/`504`/`503`/`502`/`500` com `{"error":"..."}` e rejeição do payload legado
- [x] T017 [US1][US2][US3][US4][US5] Reescrever `internal/adapters/inbound/http/server/authorization_test.go` cobrindo sample/variações, campos `Y` ausentes, desconhecidos, `card_metadata` condicional, payload legado `400`, respostas `200` de aprovação/recusas/duplicidade, erros `400/5xx`, `x-cid` recebido/gerado em sucesso e erro e ausência de `mti`/`authorization_id`/`authorization_id_response`
- [x] T018 [US2][US5] Atualizar `internal/adapters/inbound/http/server/server.go` (comentários de logger sem body/dados sensíveis, mantendo middlewares, `auth`, `/health/live`, `/health/ready` e `POST /v1/authorizations`) e ajustar `server_test.go` se necessário
- [x] T019 [US2][US5] Revisar `internal/adapters/outbound/http/httpx/httpx.go` e testes dos clientes para garantir propagação de `x-cid`/`x-tenant`, timeouts subordinados ao deadline, classificação `timeout`/`indisponível`/`resposta inválida` e ausência de log de body
- [x] T020 [US2][US6] Atualizar `config/config.go` e `config/config_test.go` removendo `AuthServiceURL`/`AuthServiceTimeout`/`CardAPIURL`/`CardAPITimeout` e opções/accessors correspondentes; manter `ANTIFRAUD_*`, `BALANCES_API_*`, MySQL, AWS/SNS e defaults `500ms`
- [x] T021 [US2][US5] Atualizar `cmd/main.go` removendo imports/wiring de `pinauth` e `cardapi`, ajustando `application.NewAuthorizeUseCase(repo, fraud, balance, publisher)`, mantendo MySQL, SNS, `healthCheckers` e graceful shutdown; remover os diretórios `internal/adapters/outbound/http/pinauth/` e `internal/adapters/outbound/http/cardapi/` (incluindo testes)

**Checkpoint**: `gofmt -l .`, `go test ./...`, `go build ./...`, `go vet ./...` e `make arch-check` verdes; busca em `cmd/`, `config/` e `internal/` sem referências funcionais a `AUTH_SERVICE`, `CARD_API`, `pinauth`, `cardapi`, `/v1/pin-authentication`, `/v1/cards/lookup`, `UUIDv5`, `ResponseMTI` ou `authorization_id_response`.

---

## Fase 2: Contrato, infraestrutura e documentação

- [x] T022 [US6] Reescrever `api/openapi.yaml` para o contrato Pismo Zero Balance: envelope `{id, entity, fields, card_metadata}`, os 65 campos de `fields`, regras `Y`/`N`/`C` e variações, respostas `200` essenciais (`00`, `05/03`, `51/02`, `94/03`), erros `400`/`5xx`, header `x-cid`, remoção do contrato legado/PIN/`card-api`
- [x] T023 [P][US6] Atualizar `scripts/docker/mockserver/expectations.json`: remover expectativas `/v1/pin-authentication` e `/v1/cards/lookup`; ajustar `/v1/fraud-evaluations` para aceitar o envelope Pismo e responder `{approved: bool}`; ajustar `/v1/balances/accounts/entries` ao contrato Pismo (`account_id` string, `amount_settlement` decimal)
- [x] T024 [P][US6] Atualizar `.env.example` e `docker-compose.yaml` removendo `AUTH_SERVICE_URL`/`AUTH_SERVICE_TIMEOUT` e `CARD_API_URL`/`CARD_API_TIMEOUT`, mantendo `ANTIFRAUD_*`, `BALANCES_API_*`, timeouts e demais variáveis
- [x] T025 [P][US6] Atualizar `scripts/k8s/configmap.yaml` removendo `AUTH_SERVICE_URL`/`AUTH_SERVICE_TIMEOUT` e `CARD_API_URL`/`CARD_API_TIMEOUT`; conferir manifests de `scripts/k8s/` sem referências a PIN/`card-api` (não há ConfigMap de schema)
- [x] T026 [P][US6] Atualizar `README.md` com o novo contrato Pismo, fluxo antifraude → `balances-api` → MySQL → SNS, schema, resposta essencial, `x-cid`, evento, remoção de PIN/`card-api`, dependência externa do `balances-api`, breaking change e necessidade de recriar volume MySQL local
- [x] T027 [P][US6] Atualizar `AGENTS.md` com wiring sem `pinauth`/`cardapi`, schema Pismo, evento SNS, integrações antifraude/`balances-api`, regras de validação/decisão e remoção de PIN/`card-api`
- [x] T028 [P][US6] Atualizar `docs/specs/platform.md` com stack/configuração sem `AUTH_SERVICE_*`/`CARD_API_*`, schema Pismo completo, integrações, evento SNS, resposta HTTP/`x-cid` e verificação (recriar o arquivo se estiver ausente no worktree)

**Checkpoint**: `go test ./...`, `go build ./...`, `go vet ./...`, `make arch-check` e `docker compose config >/dev/null` verdes; OpenAPI, MockServer, Compose, K8s e documentação refletem o contrato Pismo e a remoção de PIN/`card-api`.

---

## Fase 3: Fechamento

- [x] T029 Rodar `go mod tidy` somente se necessário e revisar `git diff go.mod go.sum` para confirmar que nenhuma dependência nova foi adicionada
- [x] T030 Rodar `gofmt -l .`, `go test ./...`, `go build ./...`, `go vet ./...`, `make arch-check` e `docker compose config >/dev/null` na raiz do repo
- [x] T031 Revisar `SC-001`–`SC-012` da spec e confirmar comportamentos existentes fora do escopo inalterados (health, auth, observabilidade, graceful shutdown)
- [x] T032 [P] Buscar referências residuais em `cmd/`, `config/`, `internal/`, `scripts/`, `api/`, `README.md`, `AGENTS.md` e `docs/specs/platform.md` por `AUTH_SERVICE`, `CARD_API`, `pin-authentication`, `cards/lookup`, `pinauth`, `cardapi`, `UUIDv5`, `ResponseMTI`, `authorization_id_response`, `DuplicateKey`, `uq_authorizations_duplicate` e descrições legadas, corrigindo o que for funcional
- [x] T033 [US6] Atualizar `docs/specs/README.md` com o status da `001-autorizacao-de-transacao` para implementada/verificada e a data, somente após T030 verde
- [x] T034 Revisar `git diff --name-only` e confirmar que as alterações se restringem ao escopo previsto neste plano/spec e que nenhum arquivo fora do escopo foi modificado

**Checkpoint**: todos os comandos de verificação verdes, `SC-001`–`SC-012` revisados, documentação/status atualizados e diff revisado.

---

## Dependências e Ordem de Execução

- Fase 0 bloqueia as demais.
- Na Fase 1, T003–T007 (domínio/portas) orientam T008–T021; T010 (`init.sql`) deve ficar alinhado a T008/T009; T011–T015 dependem das portas de T007; T016–T017 dependem do resultado de T007/T013; T020–T021 fecham a compilação removendo PIN/`card-api` e ajustando `cmd/main.go`.
- O checkpoint de compilação completa da Fase 1 só é possível após T021; a Fase 2 depende da Fase 1 concluída para refletir o contrato implementado.
- T030 bloqueia T033; T032 e T034 são de revisão final.

## Rastreabilidade

| Requisito | Tarefas |
|---|---|
| FR-001 | T003, T004, T016, T017, T022 |
| FR-002 | T003, T004, T005, T016, T017, T022 |
| FR-003 | T003, T004, T005, T016, T017 |
| FR-004 | T003, T007, T008, T013, T014, T016, T017 |
| FR-005 | T008, T009, T013, T014 |
| FR-006 | T007, T011, T013, T014 |
| FR-007 | T007, T013, T014, T015 |
| FR-008 | T007, T012, T013, T014 |
| FR-009 | T008, T013, T014, T015 |
| FR-010 | T003, T008, T010, T013, T014 |
| FR-011 | T013, T014, T015 |
| FR-012 | T007, T016, T017 |
| FR-013 | T013, T014, T016, T017 |
| FR-014 | T013, T014, T016, T019, T020 |
| FR-015 | T006, T007, T013, T020, T021, T023, T024, T025, T026, T027, T028, T032 |
| FR-016 | T008, T009, T010 |
| FR-017 | T016, T017, T022, T023, T024, T025, T026, T027, T028, T033 |
| FR-018 | T018, T021, T034 |
| FR-019 | T013, T014, T016, T017 |
| FR-020 | T013, T015, T016, T018, T019 |
| FR-021 | T003, T004, T008, T010 |
| FR-022 | T003, T008, T010, T015 |
| FR-023 | T003, T012, T013 |
| FR-024 | T007, T012, T013, T026, T028 |
| SC-001 | T003, T004, T005, T013, T016, T017 |
| SC-002 | T007, T008, T011, T012, T013, T014, T015, T016, T017 |
| SC-003 | T013, T014, T015, T016, T017 |
| SC-004 | T008, T009, T013, T014, T016, T017 |
| SC-005 | T013, T014, T016, T017 |
| SC-006 | T013, T014, T016, T017 |
| SC-007 | T008, T009, T010 |
| SC-008 | T013, T015 |
| SC-009 | T016, T017, T022, T023, T026, T027, T028 |
| SC-010 | T020, T024, T025 |
| SC-011 | T015, T016, T018, T019 |
| SC-012 | T030 |
