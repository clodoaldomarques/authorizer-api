# Modelo — diagramas estruturais — authorizer-api

Este diretório guarda os diagramas **estruturais** do projeto: C4 (contexto, container, componente), modelo de domínio e DER.

Diagramas aqui são **projeções**, não fontes. Cada arquivo declara no cabeçalho quem é o dono (`owner`), de onde vem a informação (`source`) e em que commit foi revisado (`revisado`). A regra está na [constituição](../specs/constitution.md), princípio VIII.

Diagramas de **comportamento** (sequência, estados, fluxo de um requisito) não ficam aqui: vivem em bloco `mermaid` dentro do `spec.md`, ao lado do requisito que ilustram.

## Convenção de cabeçalho

```text
%% owner: spec NNN-slug (FR-xxx)
%% source: caminho/dos/arquivos
%% revisado: <commit> (YYYY-MM-DD)
```

## Índice

| Arquivo | Nível | Dono | Fonte da verdade | Atualizar quando |
|---|---|---|---|---|
| — | — | — | — | Nenhum diagrama ainda; serão adicionados pela primeira spec que os possuir |

## Regras

1. Alterou o código/DDL? Atualize o `.mmd` correspondente na mesma alteração.
2. Atualizou o `.mmd`? Atualize `revisado` e, se o dono mudou, `owner`.
3. O diagrama é novo? Adicione a linha no índice e a referência na seção **Diagramas** da spec dona.
4. O diagrama ficou sem uso? Remova o arquivo, a linha do índice e a referência na spec. Placeholder versionado é pior que ausência.

O GitHub e o GitLab renderizam Mermaid nativamente; se quiser uma saída SVG para slides/PDF, adicione um alvo `make diagrams` com `@mermaid-js/mermaid-cli` quando os primeiros diagramas forem criados.
