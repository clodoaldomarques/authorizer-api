# Constituição — authorizer-api

> Versão 1.0 — 2026-12-26. Princípios que servem para julgar mudanças futuras e manter as specs coerentes. A topologia atual está em [`platform.md`](platform.md).

## Princípios Fundamentais

### I. Regra de dependência via portas (NÃO NEGOCIÁVEL)

`internal/core/authorizer/**` não conhece adapters, SDK de nuvem, Echo, `config` de ambiente, driver de banco nem gobreaker. As portas ficam em `internal/core/authorizer/ports`; as implementações concretas em `internal/adapters/inbound/**` e `internal/adapters/outbound/**`. A dependência aponta sempre do adapter para o core.

`cmd/main.go` é a única raiz de composição: constrói cada adapter uma vez, injeta as portas e encerra os recursos no shutdown. `make arch-check` (`scripts/check-architecture.sh`) falha se um import proibido aparecer no core.

### II. O domínio calcula, a interface transporta

Entidades, validações e regras de negócio vivem em `internal/core/authorizer/domain` e `application`. Handlers/CLI/consumidores apenas convertem dados externos em entidades e serializam respostas; não carregam regra de negócio.

### III. Configuração por ambiente, com singleton explícito

`config.New()` usa `sync.Once`: as variáveis de ambiente são capturadas na primeira chamada e as opções `With...` mutam a instância compartilhada. O binário não lê `.env` sozinho; `make run` exporta o arquivo antes de executar. Segredos nunca são versionados.

### IV. Observabilidade é parte da operação

Toda requisição passa pelos interceptores de tracer/logger/telemetria do `core-sdk`; `x-cid` identifica a correlação e `x-tenant` identifica a organização (exigido pelo interceptor de auth nas rotas não isentas). Spans e logs estruturados fazem parte do request; health checks são isentos de auth e observabilidade de negócio.

### V. Efeitos colaterais explícitos e ordenados

Efeitos colaterais são explícitos e ordenados: persistência em `mysql` deve ser transacional e concluída antes de efeitos externos (ex.: publicação de eventos); publicação/consumo de mensagens deve ser explícito, com idempotência e DLQ quando aplicável, definidos na spec.

### VI. Testes unitários determinísticos

A suíte padrão é `go test ./...`, sem Docker, LocalStack ou serviços externos: use `httptest`, fakes e mocks (ex.: `go.uber.org/mock`/`mockgen` gerado por `go generate`; nunca edite mocks gerados à mão). `make test` roda a suíte; `make cover` grava `cover.out` e abre o relatório HTML no navegador.

### VII. Infraestrutura e distribuição como código

Infraestrutura declarada como código: `scripts/docker/api/Dockerfile` e CI no GitHub Actions; `docker-compose.yaml` + `scripts/docker/*` para o ambiente local; `scripts/k8s/` para Kubernetes; `scripts/terraform/` como referência AWS. Mudanças em Compose, Dockerfile, K8s, schema ou variáveis de ambiente atualizam `docs/specs/platform.md` e a spec afetada na mesma alteração.

### VIII. Diagramas são projeções, não fontes

Diagramas não são documentação paralela. Diagramas de comportamento (sequência, estados, fluxo) vivem em bloco `mermaid` no `spec.md` do requisito que os origina. Diagramas estruturais (C4, domínio, DER) vivem em `docs/model/`, com `owner`, `source` e commit/data de revisão no cabeçalho, referenciados pela spec dona. Diagrama sem dono ou sem referência é removido, não arquivado.

## Restrições e Convenções

- Go 1.27.1 conforme `go.mod`.
- HTTP com Echo v4 e `core-sdk`; handlers/tradução de erros ficam nos adapters de entrada.
- `internal/core` não importa `github.com/aws/`, Echo, `config`, driver MySQL, gobreaker nem transporte do `core-sdk`.
- Mocks, quando usados, são gerados via `go generate` (nunca editados à mão).
- Valores monetários, quando existirem no domínio, usam `shopspring/decimal` (nunca `float64` no caminho JSON→domínio).

- **Conventional Commits**: `<tipo>(<escopo>): <descrição>` no imperativo (ver `AGENTS.md` da raiz do workspace).
- `make arch-check` faz parte da verificação obrigatória antes do merge.
- Erros externos devem mapear para status/corpo definidos na spec, sem vazar detalhes internos.

## Fluxo de Desenvolvimento

1. Refinar a história com `sdd-refine` (`docs/plan/NNN-slug/refinement.md`).
2. Gerar `spec.md`, `plan.md` e `tasks.md` em `docs/specs/NNN-slug/` com `sdd-plan`.
3. Implementar e verificar com `sdd-implement`; o plano em `docs/plan/NNN-slug/` só é excluído após a implementação, mediante solicitação/confirmação do usuário.
4. Alterações de comportamento ou infraestrutura atualizam a spec afetada e `platform.md` na mesma mudança; mudanças de arquitetura/princípios exigem revisão explícita desta constituição.

## Governança

Alterações nos princípios I–VII exigem revisão explícita deste documento antes do código. Novas mudanças estruturais exigem especificação própria.
