# AGENTS.md

## Verify

- `go test ./...` é a suíte completa (unitária, sem Docker/LocalStack/serviços externos).
- `make arch-check` (`scripts/check-architecture.sh`) falha se `internal/core` importar adapters, SDK de nuvem, Echo, `config` ou transporte do `core-sdk`.
- Comandos não interativos: `go build ./...`, `go vet ./...`, `go test ./...`, `make arch-check`, `gofmt -l .`.
- `make test` roda `go test ./...`; `make cover` grava `cover.out` e abre o HTML no navegador (não usar em automação).
- `make run` exporta `.env` e executa `go run cmd/main.go`; `go run` direto não carrega `.env`.
- CI (`.github/workflows/ci.yml`) roda build, vet, testes e `arch-check` e publica a imagem no Docker Hub (secrets `DOCKERHUB_USERNAME`/`DOCKERHUB_TOKEN`; sem eles apenas builda).

## Wiring

- `cmd/main.go` é a única raiz de composição: cria config, abre MySQL, monta `mysql.AuthorizationRepository`, clients `pinauth`/`antifraud`/`cardapi`/`balancesapi`, `sns.Publisher` (publisher + health checker), caso de uso `application.NewAuthorizeUseCase`, `healthCheckers{mysql.HealthChecker, sns.Publisher}` e injeta no `server.New(health, useCase)`; encerra servidor, fecha o DB e chama `otel.Shutdown` no shutdown de 25s.
- `internal/adapters/inbound/http/server` registra middlewares (`tracer`, `logger.InterceptorWithConfig` com `LogRequestBody=false`, `otelecho`, `auth` com `SkipPaths` de health), expõe `/health/live`, `/health/ready` e `POST /v1/authorizations`; readiness chama `ports.HealthChecker` (MySQL + SNS) com timeout de 500ms.
- Banco: `mysql` (`authorizer`), DDL em `scripts/sql/init.sql` (`authorizations` com `authorization_id CHAR(36) NOT NULL` e `UNIQUE KEY uq_authorizations_authorization_id (authorization_id)`; sem unique composta), conexão com `loc=UTC`; health via `PingContext`. Não há ferramenta de migração: um volume MySQL local antigo precisa ser recriado para receber o schema atualizado.
- SNS: tópico `SNS_TOPIC_ARN`; `internal/adapters/outbound/sns.Publisher` publica `authorization.approved` com `Event` do `core-sdk` sem logar payload (não usar `sns.Publisher.Emit`, que loga o evento completo); `event_data` tem 26 campos, incluindo `mti` do request e `authorization_id` UUIDv5; health via `GetTopicAttributes`.
- Integrações HTTP: helper `internal/adapters/outbound/http/httpx` usa `core-sdk/pkg/otel/httpclient`, propaga `x-cid`/`x-tenant`, aplica timeout por chamada (`500ms` default) e classifica timeout/indisponível/resposta inválida sem logar bodies; clients em `pinauth`, `antifraud`, `cardapi` e `balancesapi`. `pinauth` e `antifraud` recebem o `mti` do request; `cardapi` busca o `account_id`; `balancesapi` sempre bloqueia com `available` DEBIT (`consider_available_balance`) e `blocked` CREDIT.
- Regras de MTI e unicidade: `mti` é obrigatório no formato `^0[0-9]{3}$`; todo MTI aceito (incluindo `0400` e `0100` com `processing_code=200000`) segue o fluxo padrão único de autorização (PIN → antifraude → `card-api` → bloqueio no `balances-api`), sem branch por valor de MTI. O `authorization_id` é um UUIDv5 determinístico calculado no domínio com namespace `fb28686a-3a0a-54e7-99e6-4ae20c3bce32` e JSON compacto dos 9 campos `mti`, `processing_code`, `transaction_amount` (int64 em centavos), `transmission_date_time`, `stan`, `card_sequence_number`, `terminal_id`, `merchant_id` e `rrn`; é persistido com índice único, verificado antes das integrações (conflito `1062` → `201`/`94`) e enviado em `event_data.authorization_id`, mas não aparece na resposta HTTP. Toda resposta `201` (aprovação, recusas de negócio e duplicidade) inclui o `mti` de resposta derivado do request (`0100` → `0110`, `0200` → `0210`, `0400` → `0410`); erros `400`/`5xx` mantêm apenas `{"error":"..."}` sem `mti`.
- `internal/core/**` não pode importar adapters, SDK de nuvem, Echo, `config` ou transporte; `make arch-check` aplica a regra.

## Config and Make

- `config.New()` é singleton (`sync.Once`): as opções `With...` mutam a instância compartilhada e vazam entre testes no mesmo processo; evite ou isole essa mutação.
- `.env` é gitignored; copie `.env.example` para `.env`. `make run` exporta o `.env`.
- Targets do Makefile: `run`, `test`, `cover`, `fmt`, `vet`, `arch-check`, `up`/`down`/`docker-up`/`docker-down`/`logs`, `apply`/`destroy`/`reload`.

## Local infra and deploy

- Imagem: `scripts/docker/api/Dockerfile`, imagem `clodoaldomarques/authorizer-api:<tag>` publicada pelo GitHub Actions (`latest` em `main`, versão exata em tags `v*`).
- Docker standalone: `make up`/`make docker-up` = `docker compose up -d --build`; infra local no `docker-compose.yaml` (OTel Collector, Zipkin, Prometheus, MockServer, LocalStack e Stackport, MySQL).
- Recursos AWS locais criados por `scripts/docker/localstack/init.sh`: tópico `authorizer-api-sns-topic`.
- MySQL local sobe pelo compose com o schema em `scripts/sql/init.sql` (tabela `authorizations` da spec 001; mantenha `scripts/k8s/` alinhado se houver schema em ConfigMap).
- MockServer local (`scripts/docker/mockserver/expectations.json`) responde `/v1/pin-authentication`, `/v1/fraud-evaluations`, `/v1/cards/lookup` e `/v1/balances/accounts/entries`; o compose aponta as URLs para `http://mockserver:1080` e `.env.example` para `http://localhost:1080`, com timeouts de `500ms`.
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
