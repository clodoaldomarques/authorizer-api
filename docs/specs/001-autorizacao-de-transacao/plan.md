# Plano de Implementação: Autorização de Transação — Webhook Zero Balance Pismo — `github.com/clodoaldomarques/authorizer-api`

**Branch**: `001-autorizacao-de-transacao` | **Data**: 2026-12-30 | **Repo**: `github.com/clodoaldomarques/authorizer-api`

**Entrada**: [spec.md](spec.md), `docs/plan/001-autorizacao-de-transacao/refinement.md`, `docs/specs/constitution.md`, `docs/specs/platform.md`, `docs/stories/001-autorizacao-de-transacao.md`, `api/openapi.yaml`, `scripts/sql/init.sql`, `scripts/docker/mockserver/expectations.json`, `config/config.go`, `cmd/main.go`, `/home/clodoaldo/Projects/balances-api/api/openapi.yaml`.

**Status**: Planejado em 2026-12-30 — pronto para implementação; todas as tarefas de `tasks.md` nascem `[ ]`.

**Nota**: este plano descreve o trabalho a executar. `[x]` em `tasks.md` só é marcado após a implementação real e a verificação correspondente.

## Resumo

Substituir o contrato legado de `POST /v1/authorizations` pelo webhook Zero Balance da Pismo, recebendo o envelope `{id, entity, fields, card_metadata}` com os 65 campos documentados, validando regras `Y`/`N`/`C` e variações equivalentes do sample, usando o `id` Pismo como `authorization_id` único e persistindo todas as decisões de negócio na tabela `authorizations` (aprovações, recusas de antifraude e de saldo). O fluxo interno passa a ser antifraude (envelope completo) → `balances-api` (`account_id` stringificado, `processing_code` do payload, bloqueio de `amount_settlement` em `decimal` com 2 casas) → MySQL → SNS somente nas aprovações (`authorization.approved`), removendo PIN e `card-api`. A resposta de negócio passa a HTTP `200` com apenas `is_approved`, `response_code` e `merchant_denial_code` (omitido na aprovação), com `x-cid` resolvido/gerado e devolvido no header, erros `400`/`5xx` mantendo `{"error":"..."}`, deadline total de 2 segundos, schema/OpenAPI/mocks/configuração/documentação atualizados na mesma alteração. A adaptação do `balances-api` para aceitar `account_id` inteiro da Pismo como string é dependência externa em outro repositório.

## Contexto Técnico

- **Linguagem/Versão**: Go 1.27.1 (`go.mod`).
- **Dependências principais**: `github.com/clodoaldomarques/core-sdk` v0.9.0 (auth, env, otel, httpclient, zap/logger, aws/sns); `github.com/labstack/echo/v4` v4.16.0; `github.com/stretchr/testify` v1.12.1; `github.com/go-sql-driver/mysql` v1.10.1; `github.com/shopspring/decimal` v1.5.0; `github.com/google/uuid` v1.6.0; `github.com/aws/aws-sdk-go-v2/service/sns` v1.42.6. Nenhuma dependência nova é necessária.
- **Armazenamento**: MySQL `authorizer`, tabela `authorizations` (DDL em `scripts/sql/init.sql`) com `id BIGINT AUTO_INCREMENT PRIMARY KEY`, `authorization_id VARCHAR(255) NOT NULL` único (armazena o `id` Pismo), `entity`, colunas explícitas para os 65 campos de `fields` (escalares com nulabilidade conforme `Y`/`N`/`C`; `fields.response_code` como `network_response_code`; `amount_transaction`/`amount_local`/`amount_settlement` como `DECIMAL(18,2)`), colunas JSON para `card_metadata`, `original_network_data`, `validation_results`, `account_owner_data`, `additional_service_result_data` e `additional_service_request_data`, três campos de decisão (`is_approved`, `response_code`, `merchant_denial_code`) e `created_at DATETIME(3)` UTC. Conexão mantém `parseTime=True&loc=UTC`. Não há ferramenta de migração; volume local antigo precisa ser recriado.
- **Autenticação/isolamento**: middleware existente `auth.InterceptorWithConfig` (rota não isenta; `x-tenant` obrigatório; health isento). `x-cid` é opcional na requisição; quando ausente, o handler gera UUID, usa como correlação e devolve no header da resposta em todas as respostas (inclusive erros). `x-tenant` é propagado às integrações e ao evento.
- **Mensageria/integrações**: SNS configurado por `SNS_TOPIC_ARN` (`authorizer-api-sns-topic` no local); publisher próprio em `internal/adapters/outbound/sns` usando `core-sdk/pkg/aws/sns.Event` sem logar payload. Chamadas HTTP/JSON para antifraude (`POST {ANTIFRAUD_URL}/v1/fraud-evaluations`, envelope Pismo completo, resposta `200 {approved: bool}`) e `balances-api` (`POST {BALANCES_API_URL}/v1/balances/accounts/entries`, `account_id` string, `processing_code`, `org_id=x-tenant`, impactos `available` DEBIT com `consider_available_balance` e `blocked` CREDIT de `amount_settlement` decimal 2 casas). Remover `pinauth` e `cardapi` do código, configuração, mocks e documentação.
- **Testes**: `testify` + `httptest` + fakes em memória para portas; clientes HTTP testados com `httptest.Server`; adapter MySQL testado com driver fake em memória via `database/sql/driver`; publisher SNS testado com stub/fake; sem Docker, LocalStack ou serviços externos.
- **Mocks**: não se aplica geração por `mockgen`; fakes manuais nos testes, sem mocks gerados.
- **Plataforma alvo**: API HTTP Echo na porta `5001`; Docker (`scripts/docker/api/Dockerfile`), Compose local (`docker-compose.yaml`) e Kubernetes (`scripts/k8s/`).
- **Restrições**: constituição completa (`internal/core` sem adapters/SDK de nuvem/Echo/config/driver/gobreaker; domínio calcula, interface transporta; config singleton; observabilidade obrigatória; efeitos explícitos/ordenados; testes determinísticos; infraestrutura como código; diagramas de comportamento apenas no `spec.md`). `make arch-check` obrigatório; valores monetários no domínio com `shopspring/decimal` (nunca `float64`); logs sem body (`LogRequestBody=false`) e sem dados sensíveis (`cvv_data`, `chip_cryptogram_information_data`, `card_metadata`, dados do portador/documento); token `Authorization` nunca persistido nem logado.
- **Escopo neste repo**: revisão de 1 endpoint existente; substituição da tabela `authorizations` (sem migração); reescrita de domínio, portas, caso de uso, handler, repositório MySQL, clientes antifraude/`balances-api`, publisher SNS; remoção de `pinauth` e `cardapi`; ajuste de `config`, `cmd/main.go`, DDL, OpenAPI, MockServer, Compose, K8s, `.env.example`, README, AGENTS, `docs/specs/platform.md` e testes. A adaptação do `balances-api` fica fora deste repositório.

## Verificação da Constituição

*GATE: aplicado antes da implementação e reavaliado no fechamento.*

| Princípio | Situação planejada | Evidência alvo neste repo |
|---|---|---|
| I. Regra de dependência via portas (não negociável) | Passa | Tipos/validação/regras Pismo em `internal/core/authorizer/domain`; orquestração em `internal/core/authorizer/application`; portas em `internal/core/authorizer/ports`; adapters em `internal/adapters/inbound/http` e `internal/adapters/outbound/{http,mysql,sns}`; composição em `cmd/main.go`; `make arch-check` verde. Remoção de `pinauth`/`cardapi` não cria dependência nova no core. |
| II. O domínio calcula, a interface transporta | Passa | Validação dos 65 campos, regras condicionais de `card_metadata`, decisões (`00/05/51/94`), `merchant_denial_code`, `decimal` de `amount_settlement` e regras de negócio ficam em `domain`/`application`; o handler apenas faz bind/serialização/status/`x-cid`; adapters apenas convertem payloads. |
| III. Configuração por ambiente, singleton explícito | Passa | `config.New()` mantém `sync.Once`; remove `AUTH_SERVICE_*`/`CARD_API_*` e mantém `MYSQL_*`, `AWS_*`, `SNS_TOPIC_ARN`, `ANTIFRAUD_URL`/`ANTIFRAUD_TIMEOUT`, `BALANCES_API_URL`/`BALANCES_API_TIMEOUT`; nenhuma variável nova obrigatória; nenhum segredo versionado. |
| IV. Observabilidade é parte da operação | Passa | Middlewares `tracer`/`logger`/`otelecho`/`auth` preservados; `logger.InterceptorWithConfig` com `LogRequestBody=false`; `x-cid` resolvido/gerado/propagado/devolvido; spans com atributos de negócio não sensíveis (`authorization_id`/`id` Pismo, `response_code`); `x-tenant` propagado; health checks preservados. |
| V. Efeitos colaterais explícitos e ordenados | Passa com ressalva aprovada (DC19) | Decisões de negócio são persistidas em transação; nas aprovações o insert e a publicação SNS ocorrem na mesma transação com commit somente após sucesso do SNS (falha → rollback e `503`); recusas são persistidas sem SNS; duplicidade/erros não persistem nem publicam. A decisão explícita do usuário prevalece sobre a leitura estrita de "persistência concluída antes do efeito externo". |
| VI. Testes unitários determinísticos | Passa | `go test ./...` com `httptest`, fakes das portas, driver fake MySQL e stubs SNS; sem Docker/LocalStack/serviços externos; casos US1–US6 e `SC-001`–`SC-012` cobertos. |
| VII. Infraestrutura e distribuição como código | Passa | Atualizar `scripts/sql/init.sql`, `scripts/k8s/configmap.yaml`, `scripts/docker/mockserver/expectations.json`, `.env.example`, `docker-compose.yaml`, `api/openapi.yaml`, `README.md`, `AGENTS.md` e `docs/specs/platform.md` na mesma alteração; sem ConfigMap de schema (apenas env vars); volume MySQL local antigo precisa ser recriado. |
| VIII. Diagramas são projeções, não fontes | Passa | Diagrama de comportamento atualizado no `spec.md`; não há diagrama estrutural em `docs/model/` a alterar. |
| Restrições e Convenções | Passa | Go 1.27.1; Echo v4 + `core-sdk`; `internal/core` sem imports proibidos; `shopspring/decimal` no domínio; erros externos mapeados para `400`/`5xx` sem detalhes internos; `x-cid` e `x-tenant` preservados; Conventional Commits. |

## Estrutura do Projeto

### Documentação (esta funcionalidade, neste repo)

```text
docs/plan/001-autorizacao-de-transacao/
└── refinement.md                    # permanece em docs/plan até o fim do sdd-implement; status atualizado

docs/specs/001-autorizacao-de-transacao/
├── spec.md                          # comportamento, contratos, NFRs, critérios e diagramas
├── plan.md                          # este arquivo
└── tasks.md                         # tarefas [ ] com fases e checkpoints

docs/specs/README.md                 # índice atualizado no formato existente do repo
```

### Código-fonte alvo

```text
cmd/
└── main.go                          # ATUALIZAR: remover imports/wiring de pinauth e cardapi; ajustar
                                     # application.NewAuthorizeUseCase(repo, fraud, balance, publisher);
                                     # manter MySQL, SNS, healthCheckers e graceful shutdown

config/
├── config.go                        # ATUALIZAR: remover AuthServiceURL/AuthServiceTimeout/CardAPIURL/CardAPITimeout
│                                    # e opções/accessors; manter antifraude e balances-api
└── config_test.go                   # ATUALIZAR: defaults/opções sem PIN/card-api

internal/core/authorizer/
├── domain/
│   ├── authorization.go             # REESCREVER: envelope Pismo {id, entity, fields, card_metadata};
│   │                                # PismoFields com os 65 campos; validação Y/N/C, tipos/formatos,
│   │                                # variações do sample e blocos condicionais de card_metadata;
│   │                                # decisões 00/05/51/94 e merchant_denial_code; decimal de amount_settlement;
│   │                                # remover UUIDv5, ResponseMTI, AuthorizationIDResponse, PIN/MaskPAN
│   ├── errors.go                    # ATUALIZAR: manter sentinelas usados (validação/duplicidade/saldo/
│   │                                # dependência/interno); remover ErrCardNotFound e resíduos de PIN
│   └── authorization_test.go        # REESCREVER: 65 campos, Y/N/C, sample Pismo, card_metadata condicional,
│                                    # campos desconhecidos, decisões, decimal, ausência de regras legadas
├── application/
│   ├── authorize.go                 # REESCREVER: duplicidade por id Pismo; antifraude com envelope completo;
│   │                                # balances-api com account_id string/processing_code/amount_settlement;
│   │                                # persistir aprovação e recusas de antifraude/saldo; SNS somente aprovação
│   │                                # em transação; 1062 -> 94/03; deadline 2s e classificação de erros
│   └── authorize_test.go            # REESCREVER: US1–US6/SC-001–SC-006, ordem antifraude -> balances,
│                                    # recusas persistidas sem SNS, duplicidade prévia/1062, rollback SNS, deadline
└── ports/
    ├── inbound.go                   # ATUALIZAR: AuthorizeInput com envelope Pismo + XCID/XTenant;
    │                                # AuthorizeResult essencial (IsApproved/ResponseCode/MerchantDenialCode)
    └── outbound.go                  # ATUALIZAR: remover PinAuthenticator/CardAccountLookup; FraudEvaluator recebe
                                     # envelope completo; BalanceBlockRequest com account_id string/processing_code/
                                     # org_id/amount; manter Repository/Transaction/EventPublisher/HealthChecker

internal/adapters/inbound/http/server/
├── authorization.go                 # REESCREVER: bind 1 MiB com DisallowUnknownFields (envelope/fields;
│                                    # card_metadata raw), resolver/gerar x-cid e devolver no header em todas as
│                                    # respostas, deadline 2s, resposta 200 essencial (omitir merchant_denial_code
│                                    # na aprovação), erros 400/5xx com {error}
├── authorization_test.go            # REESCREVER: contrato Pismo, sample/variações, payload legado 400, x-cid
│                                    # recebido/gerado em sucesso e erro, respostas 200/400/5xx, sem campos legados
└── server.go                        # ATUALIZAR: comentários de logs sem body/dados sensíveis; manter middlewares,
                                     # health/live, health/ready e rota autenticada

internal/adapters/outbound/http/
├── antifraud/
│   ├── client.go                    # ATUALIZAR: POST /v1/fraud-evaluations com envelope completo Pismo e
│   │                                # headers x-cid/x-tenant; esperar 200 {approved: bool}
│   └── client_test.go               # ATUALIZAR: payload completo, headers, respostas 200/erros/timeout
├── balancesapi/
│   ├── client.go                    # ATUALIZAR/REVISAR: account_id string, processing_code do payload,
│   │                                # org_id=x-tenant, amount_settlement decimal 2 casas, impactos de bloqueio,
│   │                                # 400 ERR0003 -> ErrInsufficientBalance; sem PIN/card-api
│   └── client_test.go               # ATUALIZAR: contrato do entry e mapeamento de erros
├── httpx/
│   └── httpx.go                     # REVISAR: headers/timeouts/classificação de falhas; nunca logar body
├── pinauth/                         # REMOVER diretório (client.go e client_test.go)
└── cardapi/                         # REMOVER diretório (client.go e client_test.go)

internal/adapters/outbound/mysql/
├── authorization_repository.go      # ATUALIZAR: INSERT com authorization_id (id Pismo), entity, colunas dos
│                                    # 65 campos, JSONs, decisão e created_at; ExistsByAuthorizationID;
│                                    # 1062 -> domain.ErrDuplicate; RunInTransaction/rollback
└── authorization_repository_test.go # ATUALIZAR: insert completo, JSONs, decisão, 1062, commit/rollback

internal/adapters/outbound/sns/
├── publisher.go                     # ATUALIZAR: event_type authorization.approved; event_data com envelope
│                                    # Pismo completo + is_approved/response_code/merchant_denial_code (omitido
│                                    # vazio) + created_at + x_cid + x_tenant; não logar payload
└── publisher_test.go                # ATUALIZAR: evento de aprovação, omissão de merchant_denial_code, campos e
                                     # ausência de log de payload

scripts/
├── sql/init.sql                     # ATUALIZAR: substituir a tabela authorizations pelo schema Pismo completo
│                                    # (sem colunas legadas; authorization_id VARCHAR(255) UNIQUE; JSONs;
│                                    # DECIMAL(18,2); decisão; created_at)
├── docker/mockserver/expectations.json # ATUALIZAR: remover /v1/pin-authentication e /v1/cards/lookup;
│                                    # ajustar /v1/fraud-evaluations e /v1/balances/accounts/entries ao contrato Pismo
└── k8s/configmap.yaml               # ATUALIZAR: remover AUTH_SERVICE_* e CARD_API_* (não há ConfigMap de schema)

api/
└── openapi.yaml                     # REESCREVER: contrato Pismo (envelope, 65 fields, card_metadata,
                                     # respostas 200/400/5xx, x-cid, remoção do contrato legado/PIN/card-api)

.env.example                         # ATUALIZAR: remover AUTH_SERVICE_* e CARD_API_*
docker-compose.yaml                  # ATUALIZAR: remover AUTH_SERVICE_* e CARD_API_*
README.md                            # ATUALIZAR: contrato Pismo, fluxo, schema, remoção PIN/card-api, x-cid,
                                     # evento, dependência balances-api, breaking change/volume local
AGENTS.md                            # ATUALIZAR: wiring, schema, SNS, integrações, regras Pismo, remoção PIN/card-api
docs/specs/platform.md               # ATUALIZAR: stack/config/schema/integrações/verificação (recriar se ausente no worktree)
docs/specs/README.md                 # ATUALIZAR no fechamento: status 001 para implementada/verificada
```

## Decisões de Implementação

| Decisão | Justificativa |
|---|---|
| O handler decodifica o envelope Pismo com `json.Decoder`/`DisallowUnknownFields` em `internal/adapters/inbound/http/server/authorization.go`, limitando o corpo a 1 MiB; `card_metadata` é decodificado como `json.RawMessage` para aceitar chaves arbitrárias | Atende FR-001/FR-003/FR-022 e RN-04/RN-05; rejeita campos desconhecidos no envelope/`fields` sem rejeitar chaves livres em `card_metadata`. |
| O domínio define `PismoRequest`/`PismoFields` com os 65 campos (strings, inteiros, booleanos, `shopspring/decimal` para os três valores monetários e `json.RawMessage` para objetos/listas) e tipos flexíveis para `cardholder_postal_code`, `cardholder_street_number` e `network_score` (aceitam string ou número) | Atende FR-002/FR-021/FR-023 e DC38/DC46; mantém regras no domínio (princípio II) e evita `float64` no caminho monetário. |
| A validação no domínio segue `Req` `Y`/`N`/`C`; `original_network_data` é objeto obrigatório (pode ser `{}`), `processing_code` aceita `"00"` ou 6 dígitos, `entry_mode` é opcional, `transaction_timestamp` aceita `yyyy-MM-ddThh:mm:ss` ou `yyyy-MM-dd hh:mm:ss` sem TZ, e os blocos condicionais conhecidos de `card_metadata` são validados quando `account_name_request` é `Y`/`I` | Atende FR-002/FR-003, US1 e DC38/DC43; cobre as divergências documentadas entre tabela, descrição e sample. |
| `id` do envelope Pismo é persistido em `authorizations.authorization_id` (`VARCHAR(255) NOT NULL`, `UNIQUE KEY uq_authorizations_authorization_id`); a checagem prévia usa `ExistsByAuthorizationID` e o conflito `1062` do insert é mapeado para `domain.ErrDuplicate` | Atende FR-004/FR-005/FR-016, US4 e DC35/DC37; cobre também corrida concorrente. |
| `scripts/sql/init.sql` substitui as 20 colunas legadas por `authorization_id`, `entity`, colunas explícitas dos 65 campos Pismo, colunas JSON (`card_metadata`, `original_network_data`, `validation_results`, `account_owner_data`, `additional_service_result_data`, `additional_service_request_data`), decisão (`is_approved`, `response_code`, `merchant_denial_code`) e `created_at`; `fields.response_code` é `network_response_code`; valores monetários são `DECIMAL(18,2)` | Atende FR-010/FR-016/FR-021/FR-022 e DC37/DC45/DC46; schema explícito e sem migração (breaking change). |
| O caso de uso persiste todas as decisões de negócio: antifraude recusado grava `false/05/03` sem SNS; saldo insuficiente grava `false/51/02` sem SNS; aprovação grava `true/00` (merchant_denial_code nulo) e publica `authorization.approved` na mesma transação com commit após o SNS; duplicidade/validação/falhas técnicas não persistem nem publicam | Atende FR-007/FR-009/FR-010/FR-011, US2/US3/US4/US5 e DC19/DC35/DC40. |
| O antifraude recebe o envelope Pismo completo `{id, entity, fields, card_metadata}` em `POST {ANTIFRAUD_URL}/v1/fraud-evaluations` com `x-cid`/`x-tenant` e resposta `200 {approved: bool}`; qualquer outro status/timeout/resposta inválida é falha técnica | Atende FR-006/FR-013/FR-014 e DC34; serviço fictício mockado nos testes. |
| O `balances-api` recebe `correlation_id` UUID, `processing_code` do payload, `account_id` = inteiro Pismo convertido para string, `org_id` = `x-tenant`, impactos `available` DEBIT com `consider_available_balance` e `blocked` CREDIT de `amount_settlement.StringFixed(2)`; `400 ERR0003` com `insuficient balance` → decisão `51/02`; demais falhas técnicas | Atende FR-008/FR-023/FR-024 e DC34; documenta a dependência externa de adaptação do `balances-api` para aceitar o `account_id` Pismo. |
| O handler resolve `x-cid` no início: usa o header recebido ou gera UUID, define o header `x-cid` na resposta antes de qualquer retorno (inclusive erros) e propaga o valor em `ports.RequestMetadata` para integrações e evento | Atende FR-019/SC-006 e DC39. |
| A resposta HTTP de negócio é `200` com `{is_approved, response_code, merchant_denial_code}` (omitido quando vazio) e sem `mti`/`authorization_id`/`authorization_id_response`; erros `400`/`5xx` mantêm `{"error":"..."}` | Atende FR-012/FR-013/FR-017 e DC33/DC36/DC41. |
| `internal/adapters/outbound/http/pinauth` e `cardapi` são removidos; `config/config.go`, `cmd/main.go`, `.env.example`, `docker-compose.yaml`, `scripts/k8s/configmap.yaml` e MockServer deixam de referenciar `AUTH_SERVICE_*`, `CARD_API_*`, `/v1/pin-authentication` e `/v1/cards/lookup` | Atende FR-015/FR-018/FR-024 e DC41; reduz superfície e evita configuração morta. |
| O publisher SNS mantém o envelope `core-sdk` `{event_id, event_type, event_data, event_date}` com `event_type="authorization.approved"`; `event_data` contém `id`, `entity`, `fields`, `card_metadata` (quando presente), `is_approved`, `response_code`, `merchant_denial_code` omitido quando vazio, `created_at` RFC3339 UTC, `x_cid` e `x_tenant`; não loga o payload | Atende FR-011/FR-020 e DC40/DC44. |
| Logs e spans preservam `LogRequestBody=false` e usam apenas atributos de negócio não sensíveis (`id`/`authorization_id` Pismo, `response_code`, `x_cid`, `x_tenant`); nunca logam `cvv_data`, `chip_cryptogram_information_data`, `card_metadata`, dados do portador/documento ou token `Authorization` | Atende FR-020/NFR-001/NFR-002 e DC39. |
| OpenAPI, MockServer, README, AGENTS, `docs/specs/platform.md`, `docs/specs/README.md`, Compose, K8s e `.env.example` são atualizados na mesma alteração; `docs/specs/README.md` só recebe status de implementada após a verificação final | Atende FR-017/NFR-005/NFR-008, SC-009/SC-012 e DC41. |
| Testes de domínio, caso de uso, handler, repositório MySQL (driver fake), clientes HTTP (`httptest`) e publisher SNS cobrem `US1`–`US6` e `SC-001`–`SC-012` sem serviços externos | Atende constituição VI e permite verificação determinística. |

## Riscos e Mitigações

| Risco | Mitigação |
|---|---|
| Divergência na interpretação dos 65 campos Pismo (`Y`/`N`/`C`, variações do sample, `card_metadata` condicional) | Tabela de campos em `spec.md` com coluna SQL e regra; testes de domínio com sample oficial e variações; validação de campos desconhecidos no handler e chaves livres em `card_metadata`; revisão de `api/openapi.yaml` e MockServer. |
| Dados sensíveis (`cvv_data`, `chip_cryptogram_information_data`, `card_metadata`, portador/documento) vazarem em logs ou evento | `LogRequestBody=false`; clientes HTTP e publisher sem log de body; spans apenas com atributos de negócio não sensíveis; testes/revisão de logs. |
| Valores monetários em `float64` ou formatação incorreta no `balances-api` | `shopspring/decimal` no domínio; `amount_settlement.StringFixed(2)`; testes com `10` → `"10.00"` e `99.99`; schema `DECIMAL(18,2)`. |
| Transação MySQL aberta durante publicação SNS e rollback em falha/timeout | Deadline total de 2s propagado; `RunInTransaction` com rollback deferido; commit apenas após sucesso do SNS; testes com publisher lento/falho e contexto expirado. |
| Concorrência entre duas requisições com o mesmo `id` Pismo | Índice `UNIQUE` em `authorization_id`, checagem prévia e mapeamento de `1062` para `200/94/03` sem evento nem novo registro. |
| Volume MySQL local antigo continuar com o schema legado | Alteração em `scripts/sql/init.sql`; README/AGENTS/platform orientam recriar o volume (`docker compose down -v`) por ser breaking change sem migração. |
| Dependência externa do `balances-api` ainda exigir `account_id` UUID | Contrato documentado em `spec.md`/`plan.md`/README/platform; `authorizer-api` envia `account_id` stringificado; adaptação registrada como mudança separada em outro repositório, sem bloquear esta spec. |
| Remoção de PIN/`card-api` deixar referências residuais em código, config, mocks ou docs | Checklist de fechamento com busca por `AUTH_SERVICE`, `CARD_API`, `pin-authentication`, `cards/lookup`, `pinauth`, `cardapi`, `UUIDv5`, `ResponseMTI`, `authorization_id_response`, `DuplicateKey` e descrições legadas; `git diff --name-only` revisado. |
| Contrato legado de 20 campos ainda aceito por engano | `DisallowUnknownFields` no bind; teste explícito de payload legado retornando `400`; OpenAPI/MockServer/README atualizados; breaking change documentado. |
| Config singleton vazar opções entre testes | Seguir orientação do `AGENTS.md`; testes isolados e sem mutações concorrentes de `config.New()`; remover opções de PIN/card-api. |
| Divergência entre documentação, OpenAPI, DDL e código | Fase 2 dedicada a contrato/infra/docs e checkpoint de fechamento com `go test ./...`, `go build ./...`, `go vet ./...`, `make arch-check` e `docker compose config >/dev/null`; revisão de `SC-001`–`SC-012`. |

## Fases de Execução

1. **Fase 0 — Baseline**: rodar `gofmt -l .`, `go test ./...`, `go build ./...`, `go vet ./...` e `make arch-check`; conferir `refinement.md`, `spec.md`, `plan.md`, contratos e arquivos de infraestrutura listados.
2. **Fase 1 — Implementação do contrato Pismo (código e testes)**: reescrever domínio/validação/portas, repositório MySQL e `scripts/sql/init.sql`, clientes antifraude/`balances-api`/`httpx`, publisher SNS, caso de uso, handler com `x-cid`, `config`, `cmd/main.go`; remover `pinauth`/`cardapi`; atualizar testes. O checkpoint de compilação verde ocorre ao final desta fase, pois a troca de portas/contrato é breaking no código.
3. **Fase 2 — Contrato, infraestrutura e documentação**: atualizar `api/openapi.yaml`, MockServer, `.env.example`, `docker-compose.yaml`, `scripts/k8s/configmap.yaml`, `README.md`, `AGENTS.md`, `docs/specs/platform.md` e conferir `docs/specs/README.md`; validar `docker compose config >/dev/null`.
4. **Fase 3 — Fechamento**: `go mod tidy` se necessário, comandos completos de verificação, revisão de `SC-001`–`SC-012`, busca por referências residuais, atualização do status em `docs/specs/README.md` somente após os testes verdes e revisão do diff.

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

- `go test ./internal/core/authorizer/...` cobre validação dos 65 campos e `card_metadata`, variações do sample, decisões `00/05/51/94`, `decimal`, fluxo antifraude → `balances-api`, persistência de aprovações/recusas, duplicidade prévia/`1062`, rollback SNS, deadline de 2s e `x-cid`.
- `go test ./internal/adapters/...` cobre handler HTTP (envelope Pismo, `400` para payload legado/desconhecido, respostas `200` essenciais, `x-cid` em sucesso/erro, ausência de campos legados), clientes com `httptest` (antifraude com envelope completo, `balances-api` com `account_id` string/`processing_code`/`amount_settlement` 2 casas), repositório MySQL com driver fake (insert completo, JSONs, `1062`) e publisher SNS (`event_data` completo, omissão de `merchant_denial_code`, sem log de payload).
- `gofmt -l .` sem saída; `make arch-check` confirma que `internal/core` não importa adapters/infra.
- `docker compose config >/dev/null` valida o YAML do Compose sem `AUTH_SERVICE_*`/`CARD_API_*`.
- Busca residual por `AUTH_SERVICE`, `CARD_API`, `pin-authentication`, `cards/lookup`, `pinauth`, `cardapi`, `UUIDv5`, `ResponseMTI`, `authorization_id_response`, `DuplicateKey`, `uq_authorizations_duplicate` e descrições legadas em `cmd/`, `config/`, `internal/`, `scripts/`, `api/`, `README.md`, `AGENTS.md` e `docs/specs/platform.md` deve retornar apenas referências históricas permitidas em `docs/plan/` ou textos explícitos de remoção, sem uso funcional.
- Revisão manual de `git diff --name-only` confirmando que só foram alterados arquivos previstos neste plano/spec e que health, autenticação e observabilidade permanecem funcionais.
