# Specs — authorizer-api

Este diretório contém as especificações no formato do GitHub Spec Kit (`spec.md`, `plan.md`, `tasks.md`), além da constituição e do contexto de plataforma do projeto.

> Projeto iniciado em 2026-12-26. Primeira funcionalidade especificada em 2026-12-27 e implementada em 2026-12-29 (revisão UUIDv5/MTI) pelo fluxo `sdd-refine` → `sdd-plan` → `sdd-implement`, com verificação verde.

## Estrutura

| Arquivo | Conteúdo |
|---|---|
| [`constitution.md`](constitution.md) | Princípios e restrições que julgam mudanças futuras |
| [`platform.md`](platform.md) | Stack, configuração, ambiente local, deploy e verificação |
| `NNN-slug/` | Uma funcionalidade: `spec.md`, `plan.md` e `tasks.md` (o refinamento fica em `docs/plan/NNN-slug/refinement.md`) |

## Convenção das specs

- `refinement.md`: história refinada e decisões confirmadas com o engenheiro/usuário (entrada do `sdd-plan`), gravada pelo `sdd-refine` em `docs/plan/NNN-slug/refinement.md` e mantida até a conclusão do `sdd-implement`.
- `spec.md`: comportamento observável — histórias `USx`, cenários `Dado/Quando/Então`, requisitos funcionais (`FR-xxx`), não funcionais (`NFR-xxx`), contratos e critérios de sucesso (`SC-xxx`).
- `plan.md`: arquitetura e decisões técnicas, gate da constituição, estrutura de arquivos, riscos, fases e verificação.
- `tasks.md`: sequência de implementação em fases com checkpoints. `[ ]` = a fazer; `[x]` = implementado **e verificado**.

## Índice

| ID | Capacidade | Status |
|---|---|---|
| [`001-autorizacao-de-transacao`](001-autorizacao-de-transacao/spec.md) | Autorização de transação (`POST /v1/authorizations`) com `authorization_id` UUIDv5 determinístico, `mti` de resposta e fluxo padrão único para todo MTI aceito (incluindo `0400` e merchant return `0100`/`200000`, sem tratamento de reversão nesta API) | Implementada e verificada em 2026-12-29 (revisão UUIDv5/MTI; `go test ./...`, `go build ./...`, `go vet ./...` e `make arch-check` verdes) — tarefas `[x]` em `tasks.md` |

## Princípios que atravessam as capacidades

Ver [`constitution.md`](constitution.md). A topologia de plataforma está em [`platform.md`](platform.md).
