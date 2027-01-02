# Plano de Implementação: Autorização de Transação — Webhook Zero Balance Pismo — `github.com/clodoaldomarques/authorizer-api`

**Branch**: `001-autorizacao-de-transacao` | **Data**: 2027-01-01 | **Repo**: `github.com/clodoaldomarques/authorizer-api`

**Entrada**: [spec.md](spec.md), `docs/plan/001-autorizacao-de-transacao/refinement.md` (revisão 2027-01-01), `docs/specs/constitution.md`, `docs/specs/platform.md`, `docs/stories/001-autorizacao-de-transacao.md`, `api/openapi.yaml`, `scripts/sql/init.sql`, `scripts/docker/mockserver/expectations.json`, `config/config.go`, `cmd/main.go`, `internal/` e `/home/clodoaldo/Projects/balances-api/api/openapi.yaml`.

**Status**: Planejado em 2027-01-01 — pronto para implementação; todas as tarefas de `tasks.md` nascem `[ ]`.

**Nota**: este plano descreve o trabalho a executar na revisão de 2027-01-01 sobre o código atual (que já implementa o contrato Pismo Zero Balance de 2026-12-30). `[x]` em `tasks.md` só é marcado após a implementação real e a verificação correspondente. O contrato externo Pismo, o schema SQL, o evento SNS, o OpenAPI, os mocks e a configuração de ambiente permanecem inalterados; a mudança é interna (domínio, portas, caso de uso, `pismowire`, adapters, composição e testes) mais a atualização da documentação de arquitetura.

## Resumo

Refatorar o núcleo do `authorizer-api` para que o domínio tenha uma única entidade `Authorization` — com `ID` (o `id` Pismo), os dados da requisição (incluindo `Entity` e `CardMetadata`), `Decision` (value object) e `CreatedAt` —, removendo `domain.Transaction` e todos os identificadores de domínio que carregam "Transaction" (`AmountTransaction`→`Amount`, `TransactionTimestamp`→`Timestamp`, `TransactionType`→`Type`, `ChipTransactionDate`→`ChipDate`, `ChipTransactionType`→`ChipType`, `ChipTransactionCurrencyCode`→`ChipCurrencyCode`, `ChipApplicationTransactionCounter`→`ChipApplicationCounter`, além da constante `EntityTransaction`; DC47), com o literal/validação `entity="transaction"` movido para `pismowire` e sem alterar nomes wire Pismo, colunas SQL ou `ports.Transaction` (transação de banco). Reintroduzir a autenticação do portador como porta de saída `Authenticator` (recebe `domain.Authorization` + `RequestMetadata`, retorna `(bool, error)`), executada na ordem duplicidade → autenticação → antifraude → `balances-api` → persistência/SNS; nesta história o adapter é um no-op fixo, não exportado em `cmd/main.go` (DC48), que sempre aprova sem chamada externa, credencial, flag ou variável de ambiente. A recusa de autenticação `55/03` (persistida sem SNS e sem antifraude/`balances-api`) e as falhas técnicas `504/503/502/500` (sem persistência/SNS) ficam definidas no domínio/caso de uso/testes para um autenticador real, enquanto o contrato externo Pismo e o OpenAPI/README/platform continuam apenas com `00/05/51/94`. Portas, caso de uso, `pismowire`, handler, adapters de antifraude/MySQL/SNS, `cmd/main.go` e testes passam a trafegar `domain.Authorization`; `README.md`, `AGENTS.md` e `docs/specs/platform.md` refletem a nova arquitetura sem alterar contrato/schema/infra; `gofmt -l .`, `go test ./...`, `go build ./...`, `go vet ./...` e `make arch-check` devem passar.

## Contexto Técnico

- **Linguagem/Versão**: Go 1.27.1 (`go.mod`).
- **Dependências principais**: `github.com/clodoaldomarques/core-sdk` v0.9.0 (auth, env, otel, httpclient, zap/logger, aws/sns); `github.com/labstack/echo/v4` v4.16.0; `github.com/stretchr/testify` v1.12.1; `github.com/go-sql-driver/mysql` v1.10.1; `github.com/shopspring/decimal` v1.5.0; `github.com/google/uuid` v1.6.0; `github.com/aws/aws-sdk-go-v2/service/sns` v1.42.6. Nenhuma dependência nova é necessária.
- **Estado atual do código (base desta revisão)**: `internal/core/authorizer/domain` contém `Transaction` e `Authorization{Transaction, Decision, CreatedAt}`; `ports.AuthorizeInput` carrega `domain.Transaction`; `FraudEvaluator` recebe `domain.Transaction`; `application.AuthorizeUseCase` não tem etapa de autenticação e sua composição em `cmd/main.go` é `application.NewAuthorizeUseCase(repo, fraudClient, balancesClient, publisher)`; `pismowire.DecodeAndValidate`/`FromDomain` mapeiam Pismo ↔ `domain.Transaction`; handler, repositório MySQL, antifraude, SNS e testes usam `domain.Transaction`. `pinauth`/`cardapi` e `AUTH_SERVICE_*`/`CARD_API_*` já foram removidos.
- **Armazenamento**: MySQL `authorizer`, tabela `authorizations` com DDL em `scripts/sql/init.sql` (schema Pismo já implementado: `id BIGINT AUTO_INCREMENT PRIMARY KEY`, `authorization_id VARCHAR(255) NOT NULL` único com o `id` Pismo, `entity`, colunas explícitas dos 65 campos Pismo com `network_response_code` para `fields.response_code` e valores monetários `DECIMAL(18,2)`, colunas JSON `card_metadata`/`original_network_data`/`validation_results`/blocos condicionais, `is_approved`/`response_code`/`merchant_denial_code` e `created_at DATETIME(3)` UTC; conexão `parseTime=True&loc=UTC`). A revisão 2027-01-01 **não altera schema, colunas nem índice**: apenas renomeia referências de domínio no adapter, mantendo o mapeamento 1:1 para as colunas atuais (inclusive `amount_transaction`, `transaction_timestamp`, `transaction_type`, `chip_transaction_*`, `chip_application_transaction_counter`).
- **Autenticação/isolamento**: middleware existente `auth.InterceptorWithConfig` (rota não isenta; `x-tenant` obrigatório; health isento) permanece. `x-cid` é opcional na requisição; quando ausente, o handler gera UUID, usa como correlação e devolve no header da resposta em todas as respostas (inclusive erros). `x-tenant` é propagado às integrações e ao evento. A nova autenticação do portador é uma porta de domínio (`Authenticator`) sem integração externa nesta história; o no-op fixo em `cmd/main.go` não lê credencial nem variável de ambiente.
- **Mensageria/integrações**: SNS configurado por `SNS_TOPIC_ARN` (`authorizer-api-sns-topic` no local); publisher próprio em `internal/adapters/outbound/sns` usando `core-sdk/pkg/aws/sns.Event` sem logar payload. Chamadas HTTP/JSON para antifraude (`POST {ANTIFRAUD_URL}/v1/fraud-evaluations`, envelope Pismo completo, resposta `200 {approved: bool}`) e `balances-api` (`POST {BALANCES_API_URL}/v1/balances/accounts/entries`, `account_id` string, `processing_code`, `org_id=x-tenant`, impactos `available` DEBIT com `consider_available_balance` e `blocked` CREDIT de `amount_settlement` decimal 2 casas). Ordem do fluxo após a revisão: duplicidade → autenticação (no-op) → antifraude → `balances-api` → persistência/SNS; duplicidade não chama autenticação nem integrações.
- **Testes**: `testify` + `httptest` + fakes em memória para portas (incluindo fake `Authenticator`); clientes HTTP testados com `httptest.Server`; adapter MySQL testado com driver fake em memória via `database/sql/driver`; publisher SNS testado com stub/fake; sem Docker, LocalStack ou serviços externos. O no-op de `cmd/main.go` pode ser coberto por teste no pacote `main` (`cmd/main_test.go`).
- **Mocks**: não se aplica geração por `mockgen`; fakes manuais nos testes, sem mocks gerados.
- **Plataforma alvo**: API HTTP Echo na porta `5001`; Docker (`scripts/docker/api/Dockerfile`), Compose local (`docker-compose.yaml`) e Kubernetes (`scripts/k8s/`).
- **Restrições**: constituição completa (`internal/core` sem adapters/SDK de nuvem/Echo/config/driver/gobreaker, sem JSON/tags de transporte, `pismowire` ou validação de payload; domínio calcula, interface transporta; config singleton; observabilidade obrigatória; efeitos explícitos/ordenados; testes determinísticos; infraestrutura como código; diagramas de comportamento apenas no `spec.md`). `make arch-check` obrigatório; valores monetários no domínio com `shopspring/decimal` (nunca `float64`); logs sem body (`LogRequestBody=false`) e sem dados sensíveis (`cvv_data`, `chip_cryptogram_information_data`, `card_metadata`, dados do portador/documento); token `Authorization` nunca persistido nem logado. `55/03` fica apenas em spec/refinamento/domínio/caso de uso/testes; OpenAPI/README/platform externos continuam com `00/05/51/94`.
- **Escopo neste repo**: refatoração interna de `internal/core/authorizer/{domain,ports,application}`, `internal/adapters/pismowire`, handler HTTP, adapters de antifraude/MySQL/SNS (com pequenos ajustes de tipo/mapeamento), `cmd/main.go`, testes correspondentes e documentação de arquitetura (`README.md`, `AGENTS.md`, `docs/specs/platform.md`). Sem alteração de `api/openapi.yaml`, `scripts/sql/init.sql`, `scripts/docker/mockserver/expectations.json`, `.env.example`, `docker-compose.yaml`, `scripts/k8s/configmap.yaml`, schema ou dependências.

## Verificação da Constituição

*GATE: aplicado antes da implementação e reavaliado no fechamento.*

| Princípio | Situação planejada | Evidência alvo neste repo |
|---|---|---|
| I. Regra de dependência via portas (não negociável) | Passa | Domínio único `Authorization` em `internal/core/authorizer/domain`; orquestração em `internal/core/authorizer/application`; portas em `internal/core/authorizer/ports` (incluindo a nova `Authenticator`); adapters em `internal/adapters/{pismowire,inbound/http,outbound/http,outbound/mysql,outbound/sns}`; composição em `cmd/main.go`; `make arch-check` verde. |
| II. O domínio calcula, a interface transporta | Passa | `Authorization`, `Decision`, `Scalar`, decisões (`00`, `05/03`, `51/02`, `55/03`, `94/03`) e `decimal` ficam em `domain`/`application`; `pismowire` continua sendo a única camada com DTOs/tags JSON/validação Pismo e o literal `entity="transaction"`; handler apenas faz bind via `pismowire`, status, `x-cid` e serialização; adapters só convertem. |
| III. Configuração por ambiente, singleton explícito | Passa (inalterado) | `config.New()` mantém `sync.Once`; `AUTH_SERVICE_*`/`CARD_API_*` continuam removidas; o no-op de autenticação é fixo em `cmd/main.go`, sem nova variável/flag; nenhum segredo versionado; `config/` não muda. |
| IV. Observabilidade é parte da operação | Passa | Middlewares `tracer`/`logger`/`otelecho`/`auth` preservados; `logger.InterceptorWithConfig` com `LogRequestBody=false`; `x-cid` resolvido/gerado/propagado/devolvido; spans com atributos de negócio não sensíveis (`authorization_id`/`id` Pismo, `response_code`), incluindo span próprio para a etapa de autenticação; `x-tenant` propagado; health checks preservados. |
| V. Efeitos colaterais explícitos e ordenados | Passa com ressalva aprovada (DC19) | Ordem duplicidade → autenticação (no-op, sem efeito externo) → antifraude → `balances-api` → persistência/SNS; aprovação persiste e publica SNS na mesma transação com commit após o SNS (falha → rollback e `503`); recusas de antifraude/saldo e (com autenticador real) `55/03` são persistidas sem SNS; duplicidade/erros técnicos não persistem nem publicam. |
| VI. Testes unitários determinísticos | Passa | `go test ./...` com `httptest`, fakes das portas (novo fake `Authenticator`), driver fake MySQL e stubs SNS; sem Docker/LocalStack/serviços externos; casos US1–US11 e `SC-001`–`SC-017` cobertos; nenhum teste depende de credencial/autenticador real. |
| VII. Infraestrutura e distribuição como código | Passa (sem mudança de infra) | Nesta revisão `scripts/sql/init.sql`, `scripts/k8s/configmap.yaml`, `scripts/docker/mockserver/expectations.json`, `.env.example`, `docker-compose.yaml` e `api/openapi.yaml` permanecem inalterados (contrato/schema preservados); atualizar apenas `README.md`, `AGENTS.md`, `docs/specs/platform.md` e os docs da spec; `docker compose config >/dev/null` continua válido. |
| VIII. Diagramas são projeções, não fontes | Passa | Diagrama de comportamento atualizado no `spec.md` (autenticação entre duplicidade e antifraude); não há diagrama estrutural em `docs/model/` a alterar. |
| Restrições e Convenções | Passa | Go 1.27.1; Echo v4 + `core-sdk`; `internal/core` sem imports proibidos/JSON/Pismo; `shopspring/decimal` no domínio; `ports.Transaction` mantido como transação de banco; erros externos mapeados para `400`/`5xx` sem detalhes internos; `x-cid`/`x-tenant` preservados; Conventional Commits. |

## Estrutura do Projeto

### Documentação (esta funcionalidade, neste repo)

```text
docs/plan/001-autorizacao-de-transacao/
└── refinement.md                    # permanece em docs/plan até o fim do sdd-implement; status atualizado no sdd-plan

docs/specs/001-autorizacao-de-transacao/
├── spec.md                          # comportamento, contratos, NFRs, critérios e diagramas (revisão 2027-01-01)
├── plan.md                          # este arquivo
└── tasks.md                         # tarefas [ ] com fases e checkpoints (revisão 2027-01-01)

docs/specs/README.md                 # índice atualizado; recebe status de implementada somente ao final do sdd-implement
```

### Código-fonte alvo

```text
cmd/
├── main.go                          # ATUALIZAR: definir tipo não exportado no-op implementando ports.Authenticator
│                                    # (sempre true, nil; sem chamada externa/credencial/flag/env) e injetar em
│                                    # application.NewAuthorizeUseCase(repo, authenticator, fraud, balance, publisher);
│                                    # manter MySQL, SNS, healthCheckers e graceful shutdown
└── main_test.go                     # NOVO: teste unitário do no-op (sempre aprova, sem erro)

config/                              # INALTERADO (sem AUTH_SERVICE_*/CARD_API_*, sem flag de autenticador)

internal/core/authorizer/
├── domain/
│   ├── authorization.go             # REESCREVER: entidade única Authorization (ID, Entity, dados de request com
│   │                                # nomes enxutos DC47, Decision, CreatedAt), manter Decision/Scalar, remover
│   │                                # Transaction e EntityTransaction, AuthorizationID() retorna ID, incluir
│   │                                # constante/helper de domínio para a decisão 55/03
│   ├── errors.go                    # REVISAR: manter sentinelas usados (duplicidade/saldo/dependência/interno);
│   │                                # sem novos erros necessários para autenticação (reuso da classificação)
│   └── authorization_test.go        # REESCREVER: Authorization única, AuthorizationID, decisões (00/05/51/55/94),
│   │                                # Decimal/Scalar, ausência de Transaction/identificadores com "Transaction"
├── application/
│   ├── authorize.go                 # ATUALIZAR: AuthorizeInput.Authorization; ordem duplicidade → autenticação →
│   │                                # antifraude → balances-api; span de autenticação; decisão 55/03 persistida sem
│   │                                # SNS e sem antifraude/balances; falhas técnicas da autenticação classificadas
│   │                                # 504/503/502/500 sem persistir/publicar; manter 1062/rollback SNS/deadline;
│   │                                # NewAuthorizeUseCase(repo, authenticator, fraud, balance, publisher)
│   └── authorize_test.go            # ATUALIZAR/AMPLIAR: fakes com Authenticator; ordem, duplicidade sem auth;
│   │                                # US1–US11/SC-001–SC-006/SC-013–SC-016; 55/03 persistido sem SNS/integrações;
│   │                                # falha técnica da autenticação 504/503/502/500; aprovação+recusas preservadas
└── ports/
    ├── inbound.go                   # ATUALIZAR: AuthorizeInput{Authorization domain.Authorization, XCID, XTenant};
    │                                # AuthorizeResult inalterado (IsApproved/ResponseCode/MerchantDenialCode)
    └── outbound.go                  # ATUALIZAR: FraudEvaluator/Repository/Transaction.Insert/EventPublisher recebem
                                     # domain.Authorization; nova porta Authenticator(ctx, domain.Authorization,
                                     # RequestMetadata) (bool, error); manter BalanceBlocker/RequestMetadata/
                                     # HealthChecker e ports.Transaction (transação de banco)

internal/adapters/
├── pismowire/
│   ├── request.go                   # ATUALIZAR: DTOs/tags JSON/decode/validação Pismo inalterados; literal/validação
│   │                                # entity="transaction" movido para cá; DecodeAndValidate/ToDomain retornam/montam
│   │                                # domain.Authorization e FromDomain recebe domain.Authorization com mapeamento
│   │                                # 1:1 dos nomes enxutos DC47 para os campos wire
│   └── request_test.go              # ATUALIZAR: mapeamento Pismo ↔ Authorization, sample/variações, entity="transaction"
│                                    # em pismowire, nomes wire preservados
├── inbound/http/server/
│   ├── authorization.go             # ATUALIZAR: bindAuthorization retorna domain.Authorization via pismowire;
│   │                                # contrato/respostas/x-cid/erros inalterados
│   ├── authorization_test.go        # ATUALIZAR: usar domain.Authorization; manter cobertura de contrato Pismo
│   └── server.go / server_test.go   # REVISAR: sem mudança de rota/middleware/health; ajustar apenas se compilar/tests
├── outbound/http/
│   ├── antifraud/
│   │   ├── client.go                # ATUALIZAR: EvaluateFraud recebe domain.Authorization e envia envelope via
│   │   │                            # pismowire.FromDomain; contrato HTTP/headers/timeout inalterados
│   │   └── client_test.go           # ATUALIZAR: domain.Authorization e envelope completo preservado
│   ├── balancesapi/
│   │   ├── client.go                # REVISAR: contrato inalterado (account_id string, processing_code,
│   │   │                            # amount_settlement 2 casas, org_id=x-tenant)
│   │   └── client_test.go           # REVISAR: garantir testes verdes sem mudança de contrato
│   └── httpx/                       # INALTERADO
├── outbound/mysql/
│   ├── authorization_repository.go  # ATUALIZAR: auth.ID e campos renomeados (DC47) mapeados para as MESMAS colunas
│   │                                # SQL (amount_transaction, transaction_timestamp, transaction_type,
│   │                                # chip_transaction_*, chip_application_transaction_counter); schema/SQL iguais
│   └── authorization_repository_test.go # ATUALIZAR: insert completo, JSONs, decisão 55/03, 1062, commit/rollback
└── outbound/sns/
    ├── publisher.go                 # ATUALIZAR: usar Authorization e pismowire.FromDomain; event_data/contrato iguais
    └── publisher_test.go            # ATUALIZAR: usar Authorization; evento de aprovação preservado

README.md                            # ATUALIZAR (implementação): arquitetura Authorization única, porta/no-op e ordem
AGENTS.md                            # ATUALIZAR (implementação): wiring com authenticator no-op, domínio Authorization,
                                     # pismowire com entity="transaction", contrato/schema inalterados
docs/specs/platform.md               # ATUALIZAR (implementação): arquitetura/domínio e autenticação no-op; sem 55/03
                                     # nas tabelas externas; sem mudança de schema/config/stack

api/openapi.yaml                     # INALTERADO (contrato Pismo e respostas 00/05/51/94 preservados)
scripts/sql/init.sql                 # INALTERADO (schema Pismo preservado)
scripts/docker/mockserver/expectations.json # INALTERADO
.env.example                         # INALTERADO
docker-compose.yaml                  # INALTERADO
scripts/k8s/configmap.yaml           # INALTERADO
```

## Decisões de Implementação

| Decisão | Justificativa |
|---|---|
| O domínio passa a ter apenas `Authorization` com `ID`, `Entity`, os campos de request renomeados (DC47: `Amount`, `Timestamp`, `Type`, `ChipDate`, `ChipType`, `ChipCurrencyCode`, `ChipApplicationCounter`), `Decision` e `CreatedAt`; `Decision`/`Scalar` permanecem value objects, `AuthorizationID()` retorna `ID`, e `domain.Transaction`/`EntityTransaction` são removidos | Atende FR-025/FR-026, US7 e D57/D58/DC47; elimina o termo "Transaction" do domínio e mantém o modelo focado em autorização. |
| O literal/validação `entity="transaction"` fica somente em `pismowire`; os nomes wire Pismo/JSON e as colunas SQL (`amount_transaction`, `transaction_timestamp`, `transaction_type`, `chip_transaction_*`, `chip_application_transaction_counter`, `entity`) permanecem inalterados; `ports.Transaction` continua como transação de banco | Atende FR-026/FR-031, D58/D64/DC47 e RN-24/RN-30; evita breaking change externo ou de schema. |
| `ports.Authenticator` é uma nova porta de saída (`Authenticator(ctx, domain.Authorization, RequestMetadata) (bool, error)`); `AuthorizeInput` carrega `Authorization domain.Authorization` + `XCID`/`XTenant`; `FraudEvaluator`, `AuthorizationRepository`/`Transaction.Insert` e `EventPublisher` recebem `domain.Authorization`; `pismowire` mapeia Pismo ↔ `domain.Authorization` 1:1 | Atende FR-027/FR-028, US7/US8 e D59/D67/RN-31; mantém portas no core e `internal/core` puro. |
| O caso de uso executa duplicidade → autenticação → antifraude → `balances-api` → persistência/SNS; duplicidade responde `94/03` e retorna antes de chamar autenticação ou integrações; a etapa de autenticação tem span próprio e usa a classificação de falhas existente (`504/503/502/500`) | Atende FR-028/FR-030, US8/US9/US10 e D60/D61/RN-25–RN-28; preserva ordem e evita efeitos em duplicidade/falha. |
| Em `cmd/main.go`, um tipo não exportado implementa `ports.Authenticator` retornando `(true, nil)` e é injetado em `application.NewAuthorizeUseCase(repo, authenticator, fraud, balance, publisher)`, sem chamada externa, credencial, flag ou variável de ambiente; `cmd/main_test.go` cobre o no-op | Atende FR-029, US9/US11 e D59/DC48; mantém composição explícita e sem configuração nova. |
| Com fake `Authenticator` recusando, o caso de uso persiste a decisão `false/55/03` (sem SNS, sem antifraude/`balances-api`) e retorna `200`; falhas técnicas da autenticação não persistem nem publicam; o domínio define a constante/helper de decisão `55/03`, mas o no-op nunca recusa nem falha | Atende FR-030/FR-031, US9/US10 e D61/D62/RN-27–RN-29; prepara autenticador real sem alterar o contrato externo atual. |
| `55/03` é documentado/testado apenas em spec/refinamento/domínio/caso de uso/testes; `api/openapi.yaml`, `README.md` e `docs/specs/platform.md` (tabelas externas) permanecem apenas com `00/05/51/94`; nenhum schema/wire/OpenAPI/variável de ambiente muda | Atende FR-031, US11 e D62/D63/D64/RN-29/RN-30; preserva clientes Pismo e evita divergência documental. |
| Handler HTTP continua usando `pismowire.DecodeAndValidate` (agora retornando `domain.Authorization`) e o mesmo contrato de resposta/erros/`x-cid`; antifraude e SNS usam `pismowire.FromDomain` com `domain.Authorization`; MySQL mapeia os campos renomeados para as colunas SQL atuais | Atende FR-027/FR-032, US8/US11 e D67/RN-31; mudança restrita ao mapeamento interno. |
| Testes de domínio/caso de uso/`pismowire`/handler/antifraude/MySQL/SNS são atualizados para `domain.Authorization` e incluem fake `Authenticator` (aprovação, recusa `55/03`, falhas técnicas), verificação de ordem/duplicidade sem autenticação e ausência de `Transaction` no domínio | Atende constituição VI, FR-032 e US7–US11; garante regressão determinística sem serviços externos. |
| `README.md`, `AGENTS.md` e `docs/specs/platform.md` são atualizados na implementação apenas para refletir `Authorization` única, a porta/no-op e a ordem do fluxo; OpenAPI, DDL, mocks, Compose, K8s e `.env.example` permanecem inalterados; `docs/specs/README.md` só recebe status de implementada após a verificação final | Atende FR-031/FR-032, US11, NFR-005/NFR-008 e D64/D67; mantém contrato e infraestrutura estáveis. |

## Riscos e Mitigações

| Risco | Mitigação |
|---|---|
| Sobrarem referências a `domain.Transaction` ou a identificadores com "Transaction" no domínio/core após a renomeação | Renomeação mapeada em DC47, testes de domínio e busca residual final por `domain.Transaction`, `EntityTransaction`, `AmountTransaction`, `TransactionTimestamp`, `TransactionType`, `ChipTransaction*`, `ChipApplicationTransactionCounter` em `internal/core`, `cmd` e adapters; exceções legítimas apenas em nomes wire/SQL e `ports.Transaction`. |
| Divergência entre nomes enxutos de domínio e nomes wire/SQL durante o mapeamento em `pismowire`/MySQL | Testes de `pismowire` (sample/variações/`entity="transaction"` no wire) e do repositório MySQL (insert com colunas atuais, `amount_transaction`, `transaction_timestamp`, `transaction_type`, `chip_transaction_*`); schema/DDL inalterados e `git diff` sem `scripts/sql/init.sql`. |
| Duplicidade passar a chamar autenticação/integrações por posicionamento incorreto da nova etapa | Testes de caso de uso verificando que `id` existente retorna `94/03` sem chamar `Authenticator`, antifraude ou `balances-api`; ordem das etapas coberta com fakes espiões. |
| No-op de autenticação evoluir para chamada externa/configuração não prevista | Tipo não exportado em `cmd/main.go` retornando sempre `(true, nil)`, sem imports de HTTP/config/credenciais; teste `cmd/main_test.go`; busca residual por `AUTH_SERVICE_*`, flags e credenciais em `cmd/`, `config/`, `.env.example`, Compose e ConfigMap. |
| Vazamento de `55/03` para contrato externo/OpenAPI/README ou quebra de documentação | Checklist de fechamento: `api/openapi.yaml`, `README.md` e `docs/specs/platform.md` sem `55/03` nas respostas externas; spec/refinamento/domínio/testes registram `55/03`; testes de handler apenas com o contrato externo preservado. |
| Falha técnica da autenticação ser confundida com recusa de negócio ou persistir decisão indevida | Uso da mesma classificação de erros (`504/503/502/500`) do caso de uso; testes com fake `Authenticator` simulando cada falha e verificando ausência de persistência/SNS/integrações; recusa real persiste apenas `55/03` sem SNS. |
| Alteração acidental de schema, OpenAPI, mocks, Compose/K8s ou variáveis de ambiente | `git diff --name-only` restrito a código/docs previstos; `scripts/sql/init.sql`, `api/openapi.yaml`, `scripts/docker/mockserver/expectations.json`, `.env.example`, `docker-compose.yaml` e `scripts/k8s/configmap.yaml` verificados sem diff; `docker compose config >/dev/null` revalidado. |
| Regressão no contrato Pismo/65 campos/respostas durante a refatoração de tipos | Testes existentes de `pismowire`, handler e caso de uso atualizados (não removidos) para `domain.Authorization`; `go test ./...` cobre US1–US6/SC-001–SC-012 preservados e US7–US11/SC-013–SC-017 novos. |
| Config singleton vazar mutações entre testes | `config/` não muda; testes isolados e sem mutações concorrentes de `config.New()`; comando `go test ./...` sem paralelismo de pacotes afetados por config. |
| Deadline de 2s e rollback SNS serem afetados pela etapa de autenticação | No-op não adiciona chamada/timeout; testes de deadline/rollback preservados e ampliados para autenticação com fake lento/erro quando aplicável ao caso de uso; `context` propagado ao `Authenticator`. |

## Fases de Execução

1. **Fase 0 — Baseline**: rodar `gofmt -l .`, `go test ./...`, `go build ./...`, `go vet ./...` e `make arch-check`; conferir o estado atual do domínio/portas/caso de uso/`pismowire`/adapters/composição/testes e confirmar que OpenAPI/DDL/mocks/env/Compose/K8s permanecem fora do diff.
2. **Fase 1 — Domínio, portas e caso de uso**: reescrever `internal/core/authorizer/domain/authorization.go` (entidade única `Authorization`, nomes enxutos DC47, `55/03`, remoção de `Transaction`/`EntityTransaction`), ajustar `errors.go`, atualizar `ports/inbound.go`/`ports/outbound.go` (`AuthorizeInput.Authorization`, `FraudEvaluator`/`Repository`/`EventPublisher` com `Authorization`, nova `Authenticator`), atualizar `application/authorize.go` (ordem duplicidade → autenticação → antifraude → `balances-api`, decisão `55/03`, classificação de falhas, injeção do authenticator) e os testes de domínio/caso de uso. Checkpoint: `go test ./internal/core/authorizer/...` e `make arch-check` verdes.
3. **Fase 2 — Adaptadores, `pismowire`, composição e testes**: atualizar `pismowire` (literal/validação `entity="transaction"`, mapeamento Pismo ↔ `domain.Authorization` 1:1), handler HTTP, clients antifraude/`balances-api` (revisão), repositório MySQL (mapeamento para as mesmas colunas SQL), publisher SNS, `cmd/main.go` (no-op fixo + injeção) e `cmd/main_test.go`; atualizar testes correspondentes. Checkpoint: `gofmt -l .`, `go test ./...`, `go build ./...`, `go vet ./...` e `make arch-check` verdes.
4. **Fase 3 — Documentação de arquitetura e contrato preservado**: atualizar `README.md`, `AGENTS.md` e `docs/specs/platform.md` para refletir `Authorization` única, a porta/no-op e a ordem do fluxo; confirmar que `api/openapi.yaml`, `scripts/sql/init.sql`, mocks, `.env.example`, Compose e ConfigMap K8s não mudaram e não listam `55/03`; validar `docker compose config >/dev/null`.
5. **Fase 4 — Fechamento**: `go mod tidy` somente se necessário; rodar `gofmt -l .`, `go test ./...`, `go build ./...`, `go vet ./...`, `make arch-check` e `docker compose config >/dev/null`; busca residual por identificadores "Transaction" no domínio/core/adapters e por `AUTH_SERVICE`/`CARD_API`; revisar `SC-001`–`SC-017` e comportamentos fora do escopo (health, auth de plataforma, observabilidade, graceful shutdown); revisar `git diff --name-only`; atualizar `docs/specs/README.md` para implementada/verificada somente após tudo verde.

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

- `go test ./internal/core/authorizer/...` cobre a entidade única `Authorization`, `AuthorizationID`, decisões `00/05/51/55/94`, `decimal`, ausência de `domain.Transaction`/identificadores "Transaction", ordem duplicidade → autenticação → antifraude → `balances-api`, duplicidade sem autenticação/integrações, aprovação+recusas persistidas, recusa de autenticação `55/03` persistida sem SNS/antifraude/`balances-api`, falhas técnicas da autenticação `504/503/502/500` sem persistência/SNS, rollback SNS e deadline de 2s.
- `go test ./internal/adapters/...` cobre `pismowire` (sample/variações/`entity="transaction"`/mapeamento 1:1 com nomes wire preservados), handler HTTP (contrato Pismo, `x-cid`, respostas/erros), antifraude (envelope completo a partir de `domain.Authorization`), `balances-api` (contrato inalterado), repositório MySQL com driver fake (insert nas mesmas colunas SQL, JSONs, decisão `55/03`, `1062`, commit/rollback) e publisher SNS (`event_data` preservado).
- `go test ./cmd/...` cobre o no-op de autenticação (sempre aprova, sem erro).
- `gofmt -l .` sem saída; `make arch-check` confirma que `internal/core` não importa adapters/infra/JSON/Pismo.
- `docker compose config >/dev/null` continua válido sem alteração de infraestrutura.
- Busca residual em `internal/core/`, `cmd/` e adapters por `domain.Transaction`, `EntityTransaction`, `AmountTransaction`, `TransactionTimestamp`, `TransactionType`, `ChipTransaction`, `ChipApplicationTransactionCounter`, `AUTH_SERVICE_`, `CARD_API_`, `pinauth`, `cardapi` deve retornar apenas exceções legítimas (nomes wire/SQL em `pismowire`/MySQL, `ports.Transaction` e testes que verificam o contrato Pismo) ou referências históricas permitidas em `docs/plan/`.
- Verificação de documentação/contrato: `api/openapi.yaml`, `README.md` e `docs/specs/platform.md` sem `55/03` nas respostas externas; spec/refinamento/domínio/testes registram `55/03`; `git diff --name-only` sem `api/openapi.yaml`, `scripts/sql/init.sql`, `scripts/docker/mockserver/expectations.json`, `.env.example`, `docker-compose.yaml` ou `scripts/k8s/configmap.yaml`.
- Revisão manual de `git diff` confirmando que health, autenticação da plataforma, observabilidade e graceful shutdown permanecem funcionais.
