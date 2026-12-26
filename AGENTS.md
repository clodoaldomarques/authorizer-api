# AGENTS.md

## Verify

- `go test ./...` é a suíte completa (unitária, sem Docker/LocalStack/serviços externos).
- `make arch-check` (`scripts/check-architecture.sh`) falha se `internal/core` importar adapters, SDK de nuvem, Echo, `config` ou transporte do `core-sdk`.
- Comandos não interativos: `go build ./...`, `go vet ./...`, `go test ./...`, `make arch-check`, `gofmt -l .`.
- `make test` roda `go test ./...`; `make cover` grava `cover.out` e abre o HTML no navegador (não usar em automação).
- `make run` exporta `.env` e executa `go run cmd/main.go`; `go run` direto não carrega `.env`.
- CI (`.github/workflows/ci.yml`) roda build, vet, testes e `arch-check` e publica a imagem no Docker Hub (secrets `DOCKERHUB_USERNAME`/`DOCKERHUB_TOKEN`; sem eles apenas builda).

## Wiring

- `cmd/main.go` é a única raiz de composição: cria config, adapters (quando existirem) e injeta portas; encerra servidor e `otel.Shutdown` no shutdown de 25s.
- `internal/adapters/inbound/http/server` registra middlewares (`tracer`, `logger`, `otelecho`, `auth` com `SkipPaths` de health) e expõe `/health/live` e `/health/ready`; readiness chama `ports.HealthChecker` com timeout de 500ms.
- Banco configurado: `mysql` (`authorizer`); o adapter concreto e o health checker entram pela primeira spec.
- Tópico SNS configurado via `SNS_TOPIC_ARN`; publisher concreto entra pela primeira spec.
- `internal/core/**` não pode importar adapters, SDK de nuvem, Echo, `config` ou transporte; `make arch-check` aplica a regra.

## Config and Make

- `config.New()` é singleton (`sync.Once`): as opções `With...` mutam a instância compartilhada e vazam entre testes no mesmo processo; evite ou isole essa mutação.
- `.env` é gitignored; copie `.env.example` para `.env`. `make run` exporta o `.env`.
- Targets do Makefile: `run`, `test`, `cover`, `fmt`, `vet`, `arch-check`, `up`/`down`/`docker-up`/`docker-down`/`logs`, `apply`/`destroy`/`reload`.

## Local infra and deploy

- Imagem: `scripts/docker/api/Dockerfile`, imagem `clodoaldomarques/authorizer-api:<tag>` publicada pelo GitHub Actions (`latest` em `main`, versão exata em tags `v*`).
- Docker standalone: `make up`/`make docker-up` = `docker compose up -d --build`; infra local no `docker-compose.yaml` (OTel Collector, Zipkin, Prometheus, MockServer, LocalStack e Stackport, MySQL).
- Recursos AWS locais criados por `scripts/docker/localstack/init.sh`: tópico `authorizer-api-sns-topic`.
- MySQL local sobe pelo compose com o schema em `scripts/sql/init.sql` (tabelas entram pelas specs; mantenha `scripts/k8s/` alinhado se houver schema em ConfigMap).
- Kubernetes: `make apply` aplica `scripts/k8s/`; o Deployment `authorizer-api` lê o ConfigMap `authorizer-api-env` e o secret `aws-credentials` e as credenciais MySQL do secret `mysql-credentials`. Recursos AWS do lab são provisionados pelo `infra-local`.
- `scripts/terraform/` é referência para AWS real e não faz parte do fluxo local/lab (endpoints fixos em `192.168.67.2:30002`).

## SDD

- `docs/specs/` guarda `constitution.md`, `platform.md` e as specs `NNN-slug/{spec.md,plan.md,tasks.md}` no formato Spec Kit.
- O refinamento (`sdd-refine`) fica em `docs/plan/NNN-slug/refinement.md`; o `sdd-plan` gera as specs em `docs/specs/NNN-slug/`, e o `sdd-implement` só exclui o plano em `docs/plan/` ao final, mediante solicitação/confirmação do usuário.
- O fluxo é `sdd-refine` → `sdd-plan` → `sdd-implement`; toda funcionalidade nova deve passar por ele.
- Mudanças de comportamento ou infraestrutura atualizam a spec afetada e `docs/specs/platform.md` na mesma alteração.
- Em `tasks.md`, marque `[x]` somente após implementar e verificar de verdade; comandos de verificação completos: `go test ./...`, `go build ./...`, `go vet ./...`, `make arch-check`.
- Commits seguem Conventional Commits (`<tipo>(<escopo>): <descrição>`).
