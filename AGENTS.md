# AGENTS.md

## Verify

- `go test ./...` é a suíte completa (unitária, sem Docker/LocalStack/serviços externos).
- `make arch-check` (`scripts/check-architecture.sh`) falha se `internal/core` importar adapters, SDK de nuvem, Echo, `config` ou transporte do `core-sdk`.
- Comandos não interativos: `go build ./...`, `go vet ./...`, `go test ./...`, `make arch-check`, `gofmt -l .`.
- `make test` roda `go test ./...`; `make cover` grava `cover.out` e abre o HTML no navegador (não usar em automação).
- `make run` exporta `.env` e executa `go run cmd/main.go`; `go run` direto não carrega `.env`.
- CI (`.github/workflows/ci.yml`) roda build, vet, testes e `arch-check` e publica a imagem no Docker Hub (secrets `DOCKERHUB_USERNAME`/`DOCKERHUB_TOKEN`; sem eles apenas builda).

## Wiring

- `cmd/main.go` é a única raiz de composição: cria config, abre MySQL, monta `mysql.AuthorizationRepository`, clients `antifraud`/`balancesapi`, `sns.Publisher` (publisher + health checker), caso de uso `application.NewAuthorizeUseCase(repo, fraud, balance, publisher)`, `healthCheckers{mysql.HealthChecker, sns.Publisher}` e injeta no `server.New(health, useCase)`; encerra servidor, fecha o DB e chama `otel.Shutdown` no shutdown de 25s. `pinauth` e `cardapi` foram removidos.
- `internal/adapters/inbound/http/server` registra middlewares (`tracer`, `logger.InterceptorWithConfig` com `LogRequestBody=false`, `otelecho`, `auth` com `SkipPaths` de health), expõe `/health/live`, `/health/ready` e `POST /v1/authorizations`; readiness chama `ports.HealthChecker` (MySQL + SNS) com timeout de 500ms. O handler faz bind do envelope Pismo com limite de 1 MiB e `DisallowUnknownFields` no envelope/`fields` (`card_metadata` livre), resolve/gera `x-cid` e devolve no header em todas as respostas, aplica deadline total de 2s e responde `200` apenas com `is_approved`/`response_code`/`merchant_denial_code` (omitido na aprovação) ou `400`/`504`/`503`/`502`/`500` com `{"error":"..."}`.
- Banco: `mysql` (`authorizer`), DDL em `scripts/sql/init.sql` (`authorizations` com `id BIGINT AUTO_INCREMENT PRIMARY KEY`, `authorization_id VARCHAR(255) NOT NULL` e `UNIQUE KEY uq_authorizations_authorization_id (authorization_id)` armazenando o `id` Pismo, `entity`, colunas explícitas dos 65 campos Pismo com `network_response_code` para `fields.response_code` e valores monetários `DECIMAL(18,2)`, colunas JSON `card_metadata`/`original_network_data`/`validation_results`/`account_owner_data`/`additional_service_result_data`/`additional_service_request_data`, decisão `is_approved`/`response_code`/`merchant_denial_code` nulo na aprovação e `created_at DATETIME(3)` UTC), conexão com `loc=UTC`; health via `PingContext`. Todas as decisões de negócio são persistidas; duplicidade/validação/erros técnicos não persistem. Não há ferramenta de migração: um volume MySQL local antigo precisa ser recriado (`docker compose down -v`) para receber o schema Pismo.
- SNS: tópico `SNS_TOPIC_ARN`; `internal/adapters/outbound/sns.Publisher` publica somente aprovações (`authorization.approved`) com `Event` do `core-sdk` sem logar payload (não usar `sns.Publisher.Emit`, que loga o evento completo); `event_data` contém o envelope Pismo completo (`id`, `entity`, `fields`, `card_metadata`), `is_approved`, `response_code`, `merchant_denial_code` omitido quando vazio, `created_at` RFC3339 UTC, `x_cid` e `x_tenant`; health via `GetTopicAttributes`. A aprovação é inserida e o SNS é publicado na mesma transação, com commit somente após sucesso do SNS (falha/timeout faz rollback e retorna `503`/`504`).
- Integrações HTTP: helper `internal/adapters/outbound/http/httpx` usa `core-sdk/pkg/otel/httpclient`, propaga `x-cid`/`x-tenant`, aplica timeout por chamada (`500ms` default, subordinado ao deadline total de 2s) e classifica timeout/indisponível/resposta inválida sem logar bodies; clients em `antifraud` e `balancesapi`. O antifraude recebe `POST /v1/fraud-evaluations` com o envelope Pismo completo e espera `200 {"approved": bool}`. O `balances-api` recebe `POST /v1/balances/accounts/entries` com `correlation_id` UUID, `processing_code` do payload, `account_id` inteiro Pismo stringificado, `org_id=x-tenant`, impactos `available` DEBIT (`consider_available_balance`) e `blocked` CREDIT de `amount_settlement` com 2 casas; `400 ERR0003` com `insuficient balance` vira decisão `51/02`, demais falhas são técnicas. O `balances-api` precisa aceitar `account_id` string (dependência externa em outro repositório).
- Regras Pismo e decisões: envelope `{id, entity, fields, card_metadata}` com 65 campos em `fields` e regras `Y`/`N`/`C`; `entity="transaction"`; `original_network_data` objeto obrigatório (pode ser `{}`); `processing_code` aceita `"00"` ou 6 dígitos; `entry_mode` é opcional; `transaction_timestamp` aceita `yyyy-MM-ddThh:mm:ss` ou `yyyy-MM-dd hh:mm:ss` sem TZ; `cardholder_postal_code`, `cardholder_street_number` e `network_score` aceitam string ou número; blocos condicionais conhecidos de `card_metadata` são validados quando `account_name_request` é `Y`/`I`; campos desconhecidos no envelope/`fields` são rejeitados com `400` e chaves arbitrárias em `card_metadata` são aceitas. O `id` Pismo é a chave única de duplicidade (`ExistsByAuthorizationID` antes das integrações e conflito `1062` no insert → `200/94/03` sem novo registro/SNS). Decisões: aprovação `true/00` (sem `merchant_denial_code`, SNS); antifraude `false/05/03` (persistido, sem SNS); saldo insuficiente `false/51/02` (persistido, sem SNS); duplicidade `false/94/03` (sem persistência/SNS). O contrato legado de 20 campos, PIN e `card-api` são rejeitados/removidos.
- `internal/core/**` não pode importar adapters, SDK de nuvem, Echo, `config` ou transporte; `make arch-check` aplica a regra. Valores monetários no domínio usam `shopspring/decimal` (nunca `float64`).

## Config and Make

- `config.New()` é singleton (`sync.Once`): as opções `With...` mutam a instância compartilhada e vazam entre testes no mesmo processo; evite ou isole essa mutação.
- Configuração ativa: `APP_PORT`, `MYSQL_*`, `AWS_*`, `SNS_TOPIC_ARN`, `ANTIFRAUD_URL`/`ANTIFRAUD_TIMEOUT`, `BALANCES_API_URL`/`BALANCES_API_TIMEOUT`, `OTEL_*`; `AUTH_SERVICE_*` e `CARD_API_*` foram removidas.
- `.env` é gitignored; copie `.env.example` para `.env`. `make run` exporta o `.env`.
- Targets do Makefile: `run`, `test`, `cover`, `fmt`, `vet`, `arch-check`, `up`/`down`/`docker-up`/`docker-down`/`logs`, `apply`/`destroy`/`reload`.

## Local infra and deploy

- Imagem: `scripts/docker/api/Dockerfile`, imagem `clodoaldomarques/authorizer-api:<tag>` publicada pelo GitHub Actions (`latest` em `main`, versão exata em tags `v*`).
- Docker standalone: `make up`/`make docker-up` = `docker compose up -d --build`; infra local no `docker-compose.yaml` (OTel Collector, Zipkin, Prometheus, MockServer, LocalStack e Stackport, MySQL).
- Recursos AWS locais criados por `scripts/docker/localstack/init.sh`: tópico `authorizer-api-sns-topic`.
- MySQL local sobe pelo compose com o schema em `scripts/sql/init.sql` (tabela `authorizations` da spec 001; mantenha `scripts/k8s/` alinhado se houver schema em ConfigMap; não há ConfigMap de schema).
- MockServer local (`scripts/docker/mockserver/expectations.json`) responde `/v1/fraud-evaluations` (envelope Pismo, `{"approved": bool}`) e `/v1/balances/accounts/entries` (`account_id` string, `amount` decimal); o compose aponta as URLs para `http://mockserver:1080` e `.env.example` para `http://localhost:1080`, com timeouts de `500ms`. PIN e `/v1/cards/lookup` foram removidos.
- O contrato HTTP fica em `api/openapi.yaml`; qualquer mudança de rota, payload ou erro atualiza spec, OpenAPI, README e `docs/specs/platform.md`.
- Kubernetes: `make apply` aplica `scripts/k8s/`; o Deployment `authorizer-api` lê o ConfigMap `authorizer-api-env` e o secret `aws-credentials` e as credenciais MySQL do secret `mysql-credentials`. Recursos AWS do lab são provisionados pelo `infra-local`.
- `scripts/terraform/` é referência para AWS real e não faz parte do fluxo local/lab (endpoints fixos em `192.168.67.2:30002`).

## SDD

- `docs/specs/` guarda `constitution.md`, `platform.md` e as specs `NNN-slug/{spec.md,plan.md,tasks.md}` no formato Spec Kit.
- O refinamento (`sdd-refine`) fica em `docs/plan/NNN-slug/refinement.md`; o `sdd-plan` gera as specs em `docs/specs/NNN-slug/`, e o `sdd-implement` só exclui o plano em `docs/plan/` ao final, mediante solicitação/confirmação do usuário.
- O fluxo é `sdd-refine` → `sdd-plan` → `sdd-implement`; toda funcionalidade nova deve passar por ele.
- Mudanças de comportamento ou infraestrutura atualizam a spec afetada e `docs/specs/platform.md` na mesma alteração.
- Em `tasks.md`, marque `[x]` somente após implementar e verificar de verdade; comandos de verificação completos: `go test ./...`, `go build ./...`, `go vet ./...`, `make arch-check`.
- Commits seguem Conventional Commits (`<tipo>(<escopo>): <descrição>`).
