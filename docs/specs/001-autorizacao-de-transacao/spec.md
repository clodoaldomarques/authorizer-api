# Especificação da Funcionalidade: Autorização de Transação — Webhook Zero Balance Pismo — `github.com/clodoaldomarques/authorizer-api`

**Branch da funcionalidade**: `001-autorizacao-de-transacao`

**Criado**: 2026-12-26 | **Revisão**: 2027-01-01 (domínio `Authorization` única e autenticação do portador via porta/no-op; contrato Pismo Zero Balance preservado)

**Repo**: `github.com/clodoaldomarques/authorizer-api`

**Status**: Implementada e verificada em 2027-01-01

**Entrada**: `docs/plan/001-autorizacao-de-transacao/refinement.md` (revisão 2027-01-01); `docs/specs/constitution.md`; `docs/specs/platform.md`; `docs/stories/001-autorizacao-de-transacao.md`; documentação Pismo `https://developers.pismo.io/pismo-docs/docs/client-webhooks-for-card-transaction-authorization` (seção **Zero balance validations webhook**); `api/openapi.yaml`; `scripts/sql/init.sql`; `scripts/docker/mockserver/expectations.json`; `../balances-api/api/openapi.yaml`; código atual em `internal/` e `cmd/main.go`.

> **Escopo**: manter o contrato do webhook Zero Balance da Pismo (`POST /v1/authorizations`, envelope `{id, entity, fields, card_metadata}`, 65 campos, respostas `200/400/5xx`, headers, schema e SNS) e refatorar internamente o domínio para a entidade única `Authorization` (sem `domain.Transaction` e sem identificadores de domínio com "Transaction"), com ordem duplicidade → autenticação do portador (porta `Authenticator` + adapter no-op fixo em `cmd/main.go`, sem chamada externa/credencial/variável de ambiente) → antifraude → `balances-api` → persistência → SNS. A recusa de autenticação `55/03` fica definida na spec/domínio/testes (não aparece em OpenAPI/README/platform; o no-op nunca recusa). PIN e `card-api` continuam fora do fluxo; a adaptação do `balances-api` para aceitar o `account_id` Pismo é dependência externa. O plano está em [`plan.md`](plan.md) e as tarefas em [`tasks.md`](tasks.md).

## Contexto e Escopo

### Finalidade

Substituir o contrato legado de 20 campos pelo contrato do webhook **Zero balance validations webhook** da Pismo, aceitando o envelope `{id, entity, fields, card_metadata}` com todos os campos de request documentados, validando conforme `Y`/`N`/`C`, usando o `id` Pismo como chave única de duplicidade, persistindo todas as decisões de negócio (aprovadas e recusas de antifraude/saldo) na tabela `authorizations` e publicando no SNS somente as aprovações (`authorization.approved`) com todos os dados de request, os três campos essenciais de resposta (com `merchant_denial_code` omitido na aprovação), `created_at`, `x_cid` e `x_tenant`. A resposta HTTP de negócio é `200`: aprovação `{is_approved:true, response_code:"00"}`; antifraude `{false,"05","03"}`; saldo insuficiente `{false,"51","02"}`; duplicidade `{false,"94","03"}`. Erros de validação retornam `400` e falhas técnicas `5xx` com `{"error":"..."}`, sem persistência nem evento.

**Revisão 2027-01-01**: refatorar internamente o modelo de domínio para a entidade única `Authorization` — com `ID` (o `id` Pismo), os dados da requisição, `Decision` (value object) e `CreatedAt` —, removendo `domain.Transaction` e todos os identificadores de domínio que carregam o termo "Transaction" (os nomes wire Pismo e as colunas SQL permanecem inalterados, e `ports.Transaction` continua sendo a transação de banco). Reintroduzir no caso de uso a etapa de autenticação do portador via porta `Authenticator`, com adapter no-op fixo em `cmd/main.go` (sempre aprova, sem chamada externa, credencial, flag ou variável de ambiente), posicionada após a checagem de duplicidade e antes do antifraude e do `balances-api`. Com um autenticador real, a recusa de autenticação (`200/false/55/03`, persistida sem SNS e sem antifraude/`balances-api`) e as falhas técnicas (`504/503/502/500`, sem persistência/SNS) ficam definidas no domínio/caso de uso/testes; o contrato externo Pismo em OpenAPI/README/platform continua apenas com `00/05/51/94`, e schema/SNS/deadline/65 campos são preservados.

### Fronteiras do sistema

```mermaid
flowchart LR
    Pismo[Pismo Zero Balance] -->|POST /v1/authorizations| API[authorizer-api]
    API -->|duplicidade → autenticação do portador (porta Authenticator, no-op)| Auth[Autenticação do portador]
    API -->|envelope completo| Fraud[Antifraude fictício]
    API -->|account_id string, processing_code, amount_settlement| Bal[balances-api]
    API -->|decisões de negócio| DB[(MySQL authorizations)]
    API -->|somente aprovações| SNS[[SNS authorization.approved]]
    API -->|HTTP 200/400/5xx + x-cid| Pismo
```

### Responsabilidades

- `authorizer-api`: validar o envelope e os 65 campos de `fields` conforme a documentação Pismo; validar os blocos condicionais conhecidos de `card_metadata`; gerar/propagar `x-cid`; verificar duplicidade pelo `id` Pismo antes de qualquer outra etapa; executar a autenticação do portador via porta `Authenticator` (no-op fixo em `cmd/main.go` nesta história); chamar antifraude com o envelope completo; chamar `balances-api` após aprovação do antifraude; persistir todas as decisões de negócio (incluindo recusa de autenticação `55/03` quando houver autenticador real); publicar SNS somente para aprovações; responder no contrato essencial; manter health checks e autenticação da plataforma.
- Pismo: enviar o webhook Zero Balance com o payload Pismo e consumir a resposta HTTP.
- Autenticação do portador (porta + adapter no-op): etapa interna entre duplicidade e antifraude; o no-op fixo em `cmd/main.go` aprova sempre, sem chamada externa, credencial, flag ou variável de ambiente; um autenticador real fica fora desta história.
- Antifraude (fictício): receber o envelope completo e responder `{approved: bool}`.
- `balances-api`: bloquear `amount_settlement` na conta; precisa aceitar `account_id` Pismo como string em mudança separada em outro repositório.
- MySQL: armazenar todas as decisões de negócio na tabela `authorizations`.
- SNS: receber o evento `authorization.approved` apenas das aprovações.
- Gateway/Kong e `core-sdk` auth: manter autenticação da plataforma e injeção de `x-tenant`; a rota permanece atrás do middleware de auth.

### Fora do escopo

- Implementação de um autenticador real do portador, validação de PIN/senha/credenciais e serviço externo de autenticação; nesta revisão existe apenas a porta com adapter no-op sempre aprovador. O `card-api` permanece fora do escopo.
- Alterar o contrato externo Pismo Zero Balance, os 65 campos, o schema SQL, os nomes de colunas, o evento SNS ou o OpenAPI/README para incluir `55/03`; o código de recusa `55/03` fica apenas na spec/refinamento/domínio/testes.
- Reintrodução de variáveis `AUTH_SERVICE_*` ou de qualquer flag/configuração para o autenticador no-op.
- Renomear `ports.Transaction` (interface de transação de banco) ou os nomes externos Pismo/SQL que contêm "transaction".
- Implementação/ajuste real do `balances-api` neste repositório (adaptação externa do `account_id`).
- Serviço real de antifraude (fictício; contrato mockado nos testes).
- Processamento de clearing, captura, estorno, reversão, cancelamento e consulta de autorizações.
- Idempotência com reaproveitamento da decisão anterior: qualquer `id` já processado é duplicidade `94/03`, sem retornar a decisão anterior nem reprocessar.
- Campos de resposta não essenciais da documentação Pismo (`limit_amount`, `available_credit_limit`, `account_owner_data`, `address`, `additional_service_result_data`, `match_address`, `match_postal_code`, `no_address_data`, `partial_approval_info`): não são produzidos nesta revisão.
- Interface visual/UI, cadastro de lojistas, terminais ou cartões.
- Migração de dados legados: a revisão Pismo de 2026-12-30 é breaking change e o schema de `authorizations` foi substituído em `scripts/sql/init.sql`; a revisão de 2027-01-01 não altera schema nem exige recriação adicional de volume.
- Publicação de evento para recusas de negócio (persistidas, sem SNS).

### Atores e sistemas participantes

| Nome | Tipo | Papel |
|---|---|---|
| Pismo | Ator/sistema externo | Envia o webhook Zero Balance em `POST /v1/authorizations` com o envelope de request e recebe a resposta HTTP. |
| authorizer-api | Serviço (este repositório) | Valida o payload Pismo, verifica duplicidade, executa a etapa de autenticação (porta com adapter no-op), orquestra antifraude e `balances-api`, persiste decisões, publica aprovações no SNS e responde ao webhook. |
| Autenticação do portador (porta + adapter no-op) | Componente interno | Etapa do domínio/caso de uso entre duplicidade e antifraude; o adapter no-op fixo em `cmd/main.go` aprova sempre, sem chamada externa, credencial ou variável de ambiente. Um autenticador real fica fora desta história. |
| Serviço de antifraude | Sistema externo (fictício) | Recebe todos os dados da request Pismo e responde `{approved: bool}`; será mockado nos testes. |
| balances-api | Sistema externo | Bloqueia o valor de liquidação no saldo da conta; precisa ser adaptado em outro repositório para aceitar o `account_id` da Pismo. |
| MySQL | Banco de dados | Armazena todas as decisões de negócio na tabela `authorizations`. |
| Tópico SNS de autorização | Mensageria | Recebe o evento `authorization.approved` apenas das aprovações. |
| Gateway/Kong e `core-sdk` auth | Infraestrutura | Mantém autenticação da plataforma e injeção de `x-tenant`; a rota continua atrás do middleware de auth. |

### Glossário

| Termo | Significado neste projeto |
|---|---|
| Webhook Zero Balance | Chamada HTTP da Pismo para o cliente/emissor validar antifraude e autorizar a transação, enviando `{id, entity, fields, card_metadata}`. |
| `id` Pismo | Identificador da transação no envelope Pismo; persistido em `authorizations.authorization_id` e usado como chave única de duplicidade. |
| `fields` | Objeto com os 65 campos escalares/estruturais da transação Pismo. |
| `card_metadata` | Objeto JSON livre do cartão, com possíveis blocos condicionais conhecidos (`account_owner_data`, `additional_service_result_data`, `additional_service_request_data`). |
| `network_response_code` | Coluna que persiste o campo de request `fields.response_code` da Pismo (distinta da decisão `response_code`). |
| `Authorization` | Entidade única do domínio (revisão 2027-01-01) com `ID` (id Pismo), dados de request, `Decision` e `CreatedAt`; substitui `domain.Transaction`. |
| `Decision` / `Scalar` | Value objects internos do domínio; `Decision` carrega `IsApproved`, `ResponseCode` e `MerchantDenialCode`, e `Scalar` preserva valores textuais/números flexíveis. |
| `Authenticator` | Porta de saída do domínio/caso de uso para autenticação do portador, recebendo `domain.Authorization` e `RequestMetadata` e retornando `(approved bool, err error)`; nesta revisão usada com adapter no-op fixo em `cmd/main.go`. |
| Decisão de negócio | Aprovação (`true/00`) ou recusa persistida (`false/05/03` antifraude; `false/51/02` saldo; `false/55/03` autenticação somente com autenticador real); duplicidade (`false/94/03`) não é persistida. |
| `x-cid` | Correlation id recebido ou gerado como UUID; propagado às integrações/evento e devolvido no header da resposta. |
| `x-tenant` | Tenant obtido da autenticação da plataforma; propagado às integrações/evento. |

## Cenários de Usuário e Testes *(obrigatório)*

### US1 — Contrato Pismo e validação do envelope/fields (Prioridade: P1)

Como cliente Pismo, quero que o `authorizer-api` aceite o envelope e todos os campos do webhook Zero Balance conforme a documentação e rejeite payloads inválidos.

**Por que esta prioridade**: é a porta de entrada do novo contrato e evita efeitos colaterais com dados inválidos.

**Teste independente**: enviar o sample Pismo e variações de campos `Y`/`N`/`C`, campos desconhecidos e o payload legado de 20 campos.

**Cenários de aceitação**:

1. **Dado** um payload Pismo válido com envelope `{id, entity:"transaction", fields, card_metadata}`, **Quando** a requisição chega ao endpoint, **Então** o sistema aceita os 65 campos de `fields`, aceita `card_metadata` no nível raiz com chaves arbitrárias e segue para verificação de duplicidade, autenticação (no-op) e antifraude; a validação de `entity="transaction"` pertence ao `pismowire`.
2. **Dado** um payload sem campo `Y` (ex.: `mti`, `card_id`, `account_id`, `amount_local`, `amount_settlement`, `transaction_timestamp`, `processing_code`, `currency`, `authorization_code`, `response_code`, `original_network_data`, `cardholder_postal_code`, `cardholder_street_number` ou `cardholder_street_address`), **Quando** validado, **Então** responde HTTP `400` com `{"error":"validation failed: <campo>"}` sem chamar integrações, sem persistir e sem publicar evento.
3. **Dado** um payload com campo desconhecido no envelope/`fields`, `entity` diferente de `transaction` ou JSON malformado, **Quando** validado, **Então** responde HTTP `400` com `{"error":"invalid payload"}` ou `{"error":"validation failed: <campo>"}` sem efeitos.
4. **Dado** o sample Pismo com as divergências conhecidas (`processing_code:"00"`, `cardholder_postal_code` numérico, `network_score:"0"`, `entry_mode` ausente, `transaction_timestamp` com espaço), **Quando** validado, **Então** é aceito conforme a regra de variações equivalentes.
5. **Dado** `card_metadata` com `additional_service_request_data.account_name_request="Y"`, **Quando** faltar `account_owner_data` ou `additional_service_result_data`/decisões de match exigidas, **Então** responde HTTP `400` com `{"error":"validation failed: <campo>"}` sem efeitos; com `account_name_request="I"`, `account_name_request_result` é exigido.

---

### US2 — Fluxo aprovado antifraude → balances-api → MySQL → SNS → HTTP 200 (Prioridade: P1)

Como cliente Pismo, quero que uma autorização aprovada seja bloqueada no saldo, persistida e publicada no SNS, recebendo HTTP `200` com os campos essenciais.

**Por que esta prioridade**: é o fluxo principal da funcionalidade.

**Teste independente**: payload Pismo válido com fakes/mocks de antifraude aprovando e `balances-api` bloqueando o valor `amount_settlement`; verificar chamadas, banco, SNS e resposta.

**Cenários de aceitação**:

1. **Dado** um payload Pismo válido e `id` não duplicado, **Quando** o antifraude aprova e o `balances-api` confirma o bloqueio, **Então** o sistema grava a decisão aprovada em `authorizations` (com todos os campos Pismo e resposta `00`), publica `authorization.approved` no SNS com todos os campos de request + três campos de resposta + metadados e responde HTTP `200` com `{"is_approved":true,"response_code":"00"}` sem `merchant_denial_code`.
2. **Dado** o fluxo aprovado, **Quando** as integrações são chamadas, **Então** a ordem é duplicidade → autenticação do portador (no-op) → antifraude → `balances-api`, sem chamadas de PIN nem `card-api`; o antifraude recebe o envelope completo da request Pismo; o `balances-api` recebe `account_id` stringificado, `processing_code` do payload, `org_id`=`x-tenant` e o valor `amount_settlement` em decimal com 2 casas.
3. **Dado** `x-cid` ausente na requisição, **Quando** a resposta é enviada, **Então** o `authorizer-api` gera um UUID, usa-o como correlação e o devolve no header `x-cid` da resposta; com `x-cid` presente, o valor é ecoado no header e propagado às integrações/evento.

---

### US3 — Recusas de negócio persistidas sem SNS e HTTP 200 (Prioridade: P1)

Como cliente Pismo, quero receber a recusa de negócio no contrato essencial e ter a decisão auditada no banco, sem evento de aprovação.

**Por que esta prioridade**: cobre as recusas de antifraude e saldo e a auditoria exigida.

**Teste independente**: payloads válidos com mocks de recusa do antifraude e de saldo insuficiente no `balances-api`, verificando HTTP, banco e ausência de SNS.

**Cenários de aceitação**:

1. **Dado** um payload válido e antifraude recusando, **Quando** processado, **Então** a resposta é HTTP `200` com `{"is_approved":false,"response_code":"05","merchant_denial_code":"03"}`, a decisão é persistida em `authorizations` e nenhum evento SNS é publicado.
2. **Dado** um payload válido, antifraude aprovando e `balances-api` retornando `400` `ERR0003` com `insuficient balance`, **Quando** processado, **Então** a resposta é HTTP `200` com `{"is_approved":false,"response_code":"51","merchant_denial_code":"02"}`, a decisão é persistida e nenhum evento SNS é publicado.

---

### US4 — Duplicidade por `id` Pismo (Prioridade: P1)

Como operador do serviço, quero que qualquer `id` Pismo já processado seja rejeitado como duplicidade sem repetir efeitos.

**Por que esta prioridade**: evita bloqueios, registros e eventos duplicados.

**Teste independente**: enviar o mesmo `id` de uma aprovação e de uma recusa já persistidas e verificar que não há integrações, novo registro ou evento.

**Cenários de aceitação**:

1. **Dado** que já existe decisão aprovada ou recusada (autenticação/antifraude/saldo) com o mesmo `id` Pismo, **Quando** uma nova requisição chega, **Então** o sistema responde HTTP `200` com `{"is_approved":false,"response_code":"94","merchant_denial_code":"03"}`, sem chamar autenticação, antifraude ou `balances-api`, sem inserir novo registro e sem publicar SNS.
2. **Dado** que a checagem prévia não encontrou o `id`, mas o insert falha por conflito do índice único (MySQL `1062`), **Quando** a transação é revertida, **Então** a resposta é HTTP `200` com `94/03` e sem evento publicado.

---

### US5 — Validação 400 e falhas técnicas 5xx sem persistência/SNS (Prioridade: P1)

Como operador do serviço, quero que payloads inválidos e falhas técnicas não deixem decisões persistidas nem eventos publicados.

**Por que esta prioridade**: garante consistência entre resposta, banco e SNS.

**Teste independente**: fakes/mocks simulando payload inválido, timeout, indisponibilidade, resposta inválida e falha interna; verificar status, corpo, banco e SNS.

**Cenários de aceitação**:

1. **Dado** um payload inválido, **Quando** a requisição chega, **Então** responde HTTP `400` com `{"error":"invalid payload"}` ou `{"error":"validation failed: <campo>"}`, sem persistência, sem integrações e sem evento.
2. **Dado** timeout/limite total de 2 segundos, serviço externo indisponível, resposta inválida de serviço externo ou falha interna, **Quando** o processamento falha, **Então** responde respectivamente HTTP `504`/`503`/`502`/`500` com `{"error":"..."}`, sem persistir decisão e sem publicar evento.

---

### US6 — Schema completo, evento com todos os campos e breaking change documentado (Prioridade: P2)

Como operador do serviço, quero que a persistência, o evento e a documentação reflitam todos os campos Pismo e a substituição do contrato legado.

**Por que esta prioridade**: garante rastreabilidade completa e evita clientes usando o contrato antigo.

**Teste independente**: inspecionar `scripts/sql/init.sql`, `api/openapi.yaml`, evento SNS e documentação; enviar requisição legada e verificar rejeição `400`.

**Cenários de aceitação**:

1. **Dado** o schema de `authorizations`, **Quando** consultado, **Então** contém colunas explícitas para os campos escalares Pismo, colunas JSON para objetos/listas, os três campos essenciais de resposta, `authorization_id` único, `created_at` e nenhuma das 20 colunas legadas.
2. **Dado** uma aprovação, **Quando** o evento SNS é inspecionado, **Então** `event_type` é `authorization.approved` e `event_data` contém todos os campos de request Pismo, os três campos de resposta, `created_at`, `x_cid` e `x_tenant`.
3. **Dado** um payload do contrato legado de 20 campos, **Quando** enviado ao endpoint, **Então** é rejeitado com HTTP `400`; OpenAPI, mocks, README, platform/AGENTS e demais documentos descrevem o novo contrato Pismo e a remoção de PIN/`card-api`.

---

### US7 — Domínio com uma única entidade `Authorization` (Prioridade: P1)

Como mantenedor do `authorizer-api`, quero que o domínio tenha apenas a entidade `Authorization`, sem `Transaction`, para representar a autorização sem acoplar o modelo à processadora.

**Por que esta prioridade**: elimina o termo/entidade incorreta no domínio e direciona a modelagem para o negócio de autorização.

**Teste independente**: inspecionar `internal/core/authorizer/domain` e compilar/testar o core e os adapters usando `domain.Authorization`.

**Cenários de aceitação**:

1. **Dado** o domínio `internal/core/authorizer/domain`, **Quando** inspecionado, **Então** existe apenas a entidade `Authorization` (com `ID`, dados de request, `Decision` e `CreatedAt`), `Decision`/`Scalar` permanecem value objects internos e não existe o tipo `Transaction`.
2. **Dado** o pacote `internal/core/**`, **Quando** inspecionado, **Então** não contém JSON/tags de transporte, `pismowire`, validação de payload nem identificadores de domínio com o termo "Transaction"; o literal/validação `entity="transaction"` e os nomes wire Pismo ficam em `pismowire`.
3. **Dado** portas, caso de uso, `pismowire`, handler, antifraude, MySQL, SNS e testes, **Quando** compilados, **Então** todos usam `domain.Authorization`; `ports.Transaction` permanece apenas como interface de transação de banco; `make arch-check`, `go test ./...`, `go build ./...`, `go vet ./...` e `gofmt -l .` passam.

---

### US8 — Fluxo principal preservado com autenticação no-op antes do antifraude (Prioridade: P1)

Como cliente Pismo, quero que o fluxo continue respondendo e persistindo como antes, agora com a etapa de autenticação modelada via porta/no-op antes do risco.

**Por que esta prioridade**: garante que a refatoração de domínio e a nova etapa não alterem o contrato externo nem a ordem de efeitos.

**Teste independente**: payload Pismo válido com fakes/mocks de autenticação no-op, antifraude aprovando e `balances-api` bloqueando; verificar ordem das chamadas, persistência, SNS e resposta.

**Cenários de aceitação**:

1. **Dado** um payload Pismo válido e `id` não duplicado, **Quando** processado, **Então** a ordem é duplicidade → autenticação (no-op aprova) → antifraude → `balances-api` → persistência → SNS, com a mesma resposta HTTP `200` e mesmos campos/headers do contrato Pismo atual.
2. **Dado** que o `id` Pismo já existe em qualquer decisão persistida, **Quando** processado, **Então** retorna `200` com `is_approved:false`, `response_code:"94"`, `merchant_denial_code:"03"`, sem chamar autenticação, antifraude ou `balances-api`, sem novo registro e sem SNS.
3. **Dado** o fluxo aprovado, **Quando** inspecionados banco, SNS e chamadas, **Então** a persistência e o evento permanecem com todos os dados Pismo e metadados atuais; o antifraude recebe o envelope completo e o `balances-api` recebe `account_id` stringificado, `processing_code` do payload, `org_id=x-tenant` e `amount_settlement` decimal com 2 casas.

---

### US9 — Recusa de autenticação `55/03` (Prioridade: P1)

Como operador do serviço, quero que uma recusa de autenticação (quando houver autenticador real) seja auditada e respondida de forma consistente, sem chamar antifraude/`balances-api` nem publicar SNS.

**Por que esta prioridade**: prepara a porta de autenticação sem alterar o contrato externo atual (o no-op nunca recusa).

**Teste independente**: teste de caso de uso com fake `Authenticator` retornando `approved=false`, verificando resposta, persistência, ausência de antifraude/`balances-api` e ausência de SNS.

**Cenários de aceitação**:

1. **Dado** um payload Pismo válido não duplicado e um authenticator falso recusando, **Quando** processado, **Então** a resposta é HTTP `200` com `{"is_approved":false,"response_code":"55","merchant_denial_code":"03"}`, a decisão é persistida em `authorizations` e nenhum evento SNS é publicado.
2. **Dado** o mesmo cenário de recusa de autenticação, **Quando** as integrações são observadas, **Então** antifraude e `balances-api` não são chamados; com `id` já existente, a duplicidade `94/03` prevalece sem chamar autenticação.
3. **Dado** o adapter no-op fixo em `cmd/main.go`, **Quando** o fluxo real é executado, **Então** ele sempre aprova, não faz chamada HTTP, não lê credencial e não há variável `AUTH_SERVICE_*`/flag de autenticador.

---

### US10 — Falha técnica da autenticação (Prioridade: P1)

Como operador do serviço, quero que falhas técnicas de um autenticador real sejam classificadas como as demais integrações, sem persistência nem evento.

**Por que esta prioridade**: evita mascarar indisponibilidade como recusa de negócio e mantém a consistência do fluxo.

**Teste independente**: testes de caso de uso com fake `Authenticator` simulando timeout, indisponibilidade, resposta inválida e falha interna.

**Cenários de aceitação**:

1. **Dado** um payload Pismo válido não duplicado e um authenticator falso falhando, **Quando** processado, **Então** timeout/deadline retorna HTTP `504`, indisponibilidade `503`, resposta inválida `502` e falha interna `500`, com corpo `{"error":"..."}`.
2. **Dado** qualquer uma dessas falhas técnicas de autenticação, **Quando** o processamento termina, **Então** nenhuma decisão é persistida, nenhum SNS é publicado e antifraude/`balances-api` não são chamados.

---

### US11 — Composição, contrato externo e documentação preservados (Prioridade: P2)

Como mantenedor do serviço, quero que a composição e a documentação reflitam o domínio único e a autenticação no-op sem alterar o contrato externo.

**Por que esta prioridade**: garante consistência entre código, configuração, documentação e testes, sem quebrar clientes Pismo.

**Teste independente**: inspecionar `cmd/main.go`, docs e OpenAPI; rodar as verificações completas do repo.

**Cenários de aceitação**:

1. **Dado** `cmd/main.go`, **Quando** inspecionado, **Então** o caso de uso recebe o adapter no-op de autenticação (além de repositório, antifraude, `balances-api` e publisher), sem nova variável de ambiente; `.env.example`, compose e ConfigMap permanecem sem `AUTH_SERVICE_*`/`CARD_API_*`.
2. **Dado** `api/openapi.yaml`, `README.md` e `docs/specs/platform.md`, **Quando** consultados, **Então** o contrato Pismo e as respostas externas continuam apenas com `00/05/51/94` (sem `55/03`), enquanto a spec/refinamento/domínio/testes registram `55/03`; a arquitetura documentada reflete `Authorization` única e a autenticação no-op.
3. **Dado** o repositório após a implementação, **Quando** executados `gofmt -l .`, `go test ./...`, `go build ./...`, `go vet ./...` e `make arch-check`, **Então** todos passam; nenhum schema/migração é alterado.

---

### Casos Limite

- `id` Pismo já persistido em decisão aprovada ou recusada (inclusive recusa de autenticação) → duplicidade `200/94/03`, sem chamar autenticação/integrações, novo registro ou evento.
- Corrida concorrente com o mesmo `id`: conflito `1062` no insert → rollback, `200/94/03`, sem evento.
- Recusa de antifraude, saldo insuficiente ou (com autenticador real) autenticação é persistida sem SNS; reenvio do mesmo `id` é duplicidade `94/03`.
- Com autenticador real, recusa de autenticação responde `200/false/55/03`, persiste a decisão e não chama antifraude/`balances-api` nem publica SNS; o no-op fixo em `cmd/main.go` nunca recusa nem falha.
- Com autenticador real, falha técnica da autenticação (`504`/`503`/`502`/`500`) não persiste decisão nem publica evento e não chama antifraude/`balances-api`; o no-op atual não adiciona chamada externa nem timeout.
- Payload inválido, JSON malformado, campo `Y` ausente, campo desconhecido no envelope/`fields`, `entity != "transaction"` ou tipo/condição inválida → `400`, sem efeitos; a validação de `entity` fica em `pismowire`.
- `card_metadata` é objeto JSON livre: chaves arbitrárias são aceitas; blocos condicionais conhecidos seguem as regras de `account_name_request`.
- Campos `N`/`C` ausentes ou presentes são persistidos quando enviados; `original_network_data` é objeto obrigatório (pode ser `{}`).
- `processing_code` aceita `"00"` e códigos de 6 dígitos; `entry_mode` é opcional; `cardholder_postal_code`, `cardholder_street_number` e `network_score` aceitam string ou número; `transaction_timestamp` aceita `yyyy-MM-ddThh:mm:ss` e `yyyy-MM-dd hh:mm:ss` sem TZ.
- `response_code` e `denial_code` recebidos em `fields` são dados do payload (persistidos/propagados), não a decisão retornada pelo `authorizer-api`; o request `response_code` é persistido em `network_response_code`.
- Deadline total de 2 segundos excedido (incluindo autenticação quando houver autenticador real) → cancelar processamento, `504`, sem persistir nem publicar.
- Falha do SNS na aprovação → rollback da transação, `503`, sem decisão persistida nem evento.
- O contrato legado de 20 campos é rejeitado como payload inválido (`400`).
- A renomeação dos identificadores de domínio com "Transaction" é interna; nomes wire Pismo, colunas SQL, schema e `ports.Transaction` permanecem inalterados; `55/03` não é documentado em OpenAPI/README/platform.

## Requisitos *(obrigatório)*

### Requisitos Funcionais

- **FR-001**: O sistema DEVE manter `POST /v1/authorizations` com `Content-Type: application/json`, limite de corpo de 1 MiB, aceitando o envelope Pismo `{id, entity, fields, card_metadata}`, exigindo `entity="transaction"` e rejeitando campos desconhecidos no envelope e em `fields`; `card_metadata` é objeto JSON livre opcional.
- **FR-002**: O sistema DEVE validar os 65 campos de `fields` conforme a coluna `Req` da Pismo (`Y` obrigatório, `N` opcional, `C` condicional), tipos e formatos, rejeitando campos desconhecidos e aceitando as variações equivalentes do sample (incluindo `processing_code` `"00"`/6 dígitos, `entry_mode` opcional, `cardholder_postal_code`/`cardholder_street_number`/`network_score` string ou número, `transaction_timestamp` com `T` ou espaço sem TZ), retornando `400` sem efeitos.
- **FR-003**: O sistema DEVE validar os blocos condicionais conhecidos de `card_metadata`: quando `additional_service_request_data.account_name_request="Y"`, exigir `account_owner_data` e `additional_service_result_data` com as decisões de match aplicáveis (`MATCH`, `PARTIAL_MATCH`, `NO_MATCH`, `UNVERIFIED`); quando `="I"`, exigir `account_name_request_result` (`NAME_MATCH_PERFORMED`, `NAME_MATCH_NOT_PERFORMED`, `NAME_MATCH_NOT_SUPPORTED`); chaves arbitrárias continuam aceitas.
- **FR-004**: O sistema DEVE usar o `id` do envelope Pismo como `authorization_id` único, verificar duplicidade antes da autenticação e das integrações e responder `200` com `is_approved:false`, `response_code:"94"`, `merchant_denial_code:"03"`, sem chamar autenticação/antifraude/`balances-api`, sem novo registro e sem evento para qualquer decisão previamente persistida com o mesmo `id`.
- **FR-005**: O sistema DEVE mapear conflito de índice único no insert (MySQL `1062`) para duplicidade `200/94/03` com rollback da transação, sem evento.
- **FR-006**: O sistema DEVE chamar o antifraude `POST {ANTIFRAUD_URL}/v1/fraud-evaluations` enviando o envelope completo da request Pismo (`id`, `entity`, `fields`, `card_metadata`) e headers `x-cid`/`x-tenant`, esperando HTTP `200` `{approved: bool}`; outros status, timeout ou resposta inválida são falhas técnicas `5xx` sem persistência nem evento.
- **FR-007**: O sistema DEVE, quando o antifraude recusar, persistir a decisão de negócio (`is_approved=false`, `response_code="05"`, `merchant_denial_code="03"`), não publicar SNS e responder HTTP `200` com esses três campos.
- **FR-008**: O sistema DEVE, após aprovação do antifraude, chamar `POST {BALANCES_API_URL}/v1/balances/accounts/entries` com `correlation_id` UUID, `processing_code` = `fields.processing_code`, `account_id` = `fields.account_id` inteiro convertido para string, `org_id` = `x-tenant`, impactos `available` DEBIT com regra `consider_available_balance` e `blocked` CREDIT de `amount_settlement` em decimal com 2 casas (`shopspring/decimal`); HTTP `400` `ERR0003` contendo `insuficient balance` resulta em decisão persistida `51/02` sem SNS e resposta HTTP `200`; demais falhas são técnicas `5xx` sem persistência nem evento.
- **FR-009**: O sistema DEVE, quando o `balances-api` confirmar o bloqueio, persistir a aprovação (`is_approved=true`, `response_code="00"`, `merchant_denial_code` nulo) e publicar `authorization.approved` no SNS dentro da mesma transação, com commit somente após o sucesso do SNS; falha do SNS faz rollback e responde `503` sem persistência; sucesso responde HTTP `200` `{is_approved:true, response_code:"00"}` sem `merchant_denial_code`.
- **FR-010**: O sistema DEVE persistir todas as decisões de negócio (aprovadas, recusas de antifraude, recusas de saldo e, quando houver autenticador real, recusa de autenticação) na tabela `authorizations` com colunas explícitas para todos os campos escalares Pismo, colunas JSON para objetos/listas, os três campos essenciais de resposta e `created_at`; duplicidade, validação e falhas técnicas não são persistidas.
- **FR-011**: O sistema DEVE publicar no SNS somente aprovações, no envelope `{event_id, event_type:"authorization.approved", event_data, event_date}`, com `event_data` contendo o envelope Pismo completo (`id`, `entity`, `fields`, `card_metadata`), os campos essenciais de resposta (`is_approved`, `response_code` e `merchant_denial_code` omitido quando vazio), `created_at`, `x_cid` e `x_tenant`, sem logar o payload do evento.
- **FR-012**: O sistema DEVE responder HTTP `200` para aprovação e recusas de negócio apenas com `is_approved`, `response_code` e `merchant_denial_code` (omitido na aprovação), sem `mti`, `authorization_id` nem `authorization_id_response`; a recusa de autenticação `false/55/03` é suportada no domínio/caso de uso/testes para autenticador real, enquanto o no-op nunca a emite e o OpenAPI/README externos continuam apenas com `00/05/51/94`.
- **FR-013**: O sistema DEVE responder erros de validação com HTTP `400` (`invalid payload` ou `validation failed: <campo>`) e falhas técnicas com HTTP `504` (timeout/deadline), `503` (indisponível/SNS), `502` (resposta inválida) ou `500` (falha interna), corpo `{"error":"mensagem curta"}`, sem persistência nem evento.
- **FR-014**: O sistema DEVE aplicar deadline total de 2 segundos cobrindo validação, autenticação do portador, chamadas externas, persistência, publicação e resposta, com timeouts configuráveis por chamada subordinados ao deadline; ao exceder, cancelar o processamento, responder `504` e não persistir nem publicar; o adapter no-op de autenticação não adiciona chamada externa nem timeout.
- **FR-015**: O sistema DEVE manter fora do fluxo, domínio, portas, adapters, configuração (`AUTH_SERVICE_*`, `CARD_API_*`), mocks e documentação o serviço externo de autenticação de PIN e o `card-api`, mantendo a autenticação do portador como porta do domínio com adapter no-op fixo em `cmd/main.go` (sem configuração) e mantendo antifraude e `balances-api` como únicas integrações externas do fluxo.
- **FR-016**: O sistema DEVE manter o schema Pismo da tabela `authorizations` já implementado na revisão de 2026-12-30: `id BIGINT AUTO_INCREMENT PRIMARY KEY`, `authorization_id VARCHAR(255) NOT NULL` com índice `UNIQUE`, `entity`, colunas explícitas para os 65 campos de `fields` (com `network_response_code` para `fields.response_code`, valores monetários em `DECIMAL(18,2)`), colunas JSON para `card_metadata`, `original_network_data`, `validation_results`, `account_owner_data`, `additional_service_result_data` e `additional_service_request_data`, `is_approved BOOLEAN NOT NULL`, `response_code CHAR(2) NOT NULL`, `merchant_denial_code CHAR(2) NULL` e `created_at DATETIME(3) NOT NULL`, sem colunas legadas e sem migração de dados; a revisão 2027-01-01 não altera `scripts/sql/init.sql` nem o ConfigMap de schema (se existir).
- **FR-017**: O sistema DEVE rejeitar como payload inválido (`400`) requisições do contrato legado de 20 campos; os artefatos externos atualizados na revisão Pismo de 2026-12-30 (`api/openapi.yaml`, `scripts/docker/mockserver/expectations.json`, `.env.example`, `docker-compose.yaml`, `scripts/k8s/configmap.yaml`) permanecem preservados na revisão 2027-01-01, enquanto `README.md`, `AGENTS.md`, `docs/specs/platform.md`, `docs/specs/README.md` e testes refletem `Authorization` única e a autenticação via porta/no-op.
- **FR-018**: O sistema DEVE preservar `/health/live`, `/health/ready` (MySQL e SNS com timeout de 500 ms), o middleware de autenticação com `x-tenant` obrigatório (health isento) e a composição em `cmd/main.go`, que passa a injetar o adapter no-op de autenticação no caso de uso.
- **FR-019**: O sistema DEVE resolver `x-cid` no início do handler: quando recebido, propagá-lo e devolvê-lo no header da resposta; quando ausente, gerar um UUID, usá-lo como correlação e devolvê-lo no header da resposta em todas as respostas (negócio e erro), propagando-o às integrações e ao evento.
- **FR-020**: O sistema DEVE manter logs sem body (`LogRequestBody=false`) e sem dados sensíveis (`cvv_data`, `chip_cryptogram_information_data`, `card_metadata`, dados do portador/documento), spans com atributos de negócio não sensíveis (ex.: `authorization_id`/`id` Pismo, `response_code`), incluindo span próprio para a etapa de autenticação, e nunca persistir/logar o token `Authorization`.
- **FR-021**: O sistema DEVE tratar `fields.response_code` e `fields.denial_code` como dados do payload (persistidos/propagados), não como decisão do `authorizer-api`, e persistir `fields.response_code` na coluna `network_response_code`.
- **FR-022**: O sistema DEVE persistir o envelope completo e os blocos conhecidos de `card_metadata` (quando presentes), preservando chaves arbitrárias de `card_metadata` no JSON bruto.
- **FR-023**: O sistema DEVE usar valores monetários no domínio com `shopspring/decimal` (nunca `float64`), formatando `amount_settlement` como decimal com 2 casas para o `balances-api` (ex.: `10` → `"10.00"`).
- **FR-024**: O sistema DEVE enviar o `account_id` Pismo como string ao `balances-api` e documentar a dependência externa de adaptação desse serviço em outro repositório para aceitar o identificador inteiro da Pismo.
- **FR-025**: O domínio `internal/core/authorizer/domain` DEVE ter uma única entidade `Authorization`, contendo `ID` (o `id` Pismo), os dados da requisição (incluindo `Entity` e `CardMetadata`), `Decision` e `CreatedAt`; `Decision` e `Scalar` permanecem value objects internos e o tipo `domain.Transaction` DEVE ser removido.
- **FR-026**: O domínio DEVE remover/renomear todos os identificadores com o termo "Transaction": `AmountTransaction`→`Amount`, `TransactionTimestamp`→`Timestamp`, `TransactionType`→`Type`, `ChipTransactionDate`→`ChipDate`, `ChipTransactionType`→`ChipType`, `ChipTransactionCurrencyCode`→`ChipCurrencyCode`, `ChipApplicationTransactionCounter`→`ChipApplicationCounter` e remover a constante `EntityTransaction`; o literal/validação `entity="transaction"` fica somente em `pismowire`, enquanto nomes wire Pismo, colunas SQL e `ports.Transaction` (transação de banco) permanecem inalterados.
- **FR-027**: As portas, o caso de uso, `pismowire`, o handler HTTP, os adapters de antifraude/MySQL/SNS, `cmd/main.go` e os testes DEVEM trafegar `domain.Authorization`; `AuthorizeInput` carrega `Authorization domain.Authorization` + `XCID`/`XTenant`; `FraudEvaluator`, repositório e publisher recebem `domain.Authorization`; `pismowire` continua sendo a única camada com DTOs, tags JSON, decode estrito, validação Pismo e mapeamento Pismo ↔ `domain.Authorization` 1:1; `internal/core` permanece sem JSON/tags de transporte, `pismowire`, validação de payload ou dependências de adapters/infra.
- **FR-028**: O caso de uso DEVE adicionar a porta de saída `Authenticator` (recebendo `domain.Authorization` e `RequestMetadata` e retornando `(approved bool, err error)`) e executar a ordem duplicidade → autenticação → antifraude → `balances-api` → persistência/SNS; duplicidade não chama autenticação nem integrações.
- **FR-029**: Na composição em `cmd/main.go` DEVE existir um adapter no-op fixo (tipo não exportado em `cmd/main.go`) implementando `ports.Authenticator` que sempre aprova, sem chamada externa, credencial, flag ou variável de ambiente; não deve haver variável `AUTH_SERVICE_*` nem configuração para ele.
- **FR-030**: Com um autenticador real, a recusa de autenticação DEVE resultar em HTTP `200` com `is_approved:false`, `response_code:"55"`, `merchant_denial_code:"03"`, decisão persistida em `authorizations` sem SNS e sem chamar antifraude/`balances-api`; falhas técnicas da autenticação DEVEM seguir `504/503/502/500` sem persistência nem SNS; o adapter no-op nunca recusa nem falha.
- **FR-031**: O comportamento `55/03` DEVE ficar documentado/testado apenas na spec, refinamento, domínio, caso de uso e testes; `api/openapi.yaml`, `README.md` e `docs/specs/platform.md` (tabelas externas de resposta) continuam apenas com `00/05/51/94`; a revisão não altera schema SQL, colunas, nomes wire Pismo, OpenAPI nem adiciona variável de ambiente, e a documentação de arquitetura reflete `Authorization` única e a autenticação no-op.
- **FR-032**: A implementação DEVE atualizar os testes de domínio, caso de uso, `pismowire`, handler, antifraude, MySQL e SNS para `domain.Authorization` e para a autenticação (no-op e fake), atualizar `README.md`, `AGENTS.md` e `docs/specs/platform.md` (sem alterar contrato externo) e passar em `gofmt -l .`, `go test ./...`, `go build ./...`, `go vet ./...` e `make arch-check`.

### Entidades e Contratos

#### Modelo de domínio interno (revisão 2027-01-01)

O contrato externo Pismo não muda. No domínio, `domain.Transaction` é removido e todos os dados da requisição passam para uma única entidade:

- `Authorization`: `ID` (o `id` do envelope Pismo, usado como chave de duplicidade), todos os dados de request (incluindo `Entity` e `CardMetadata`), `Decision` (value object) e `CreatedAt`; `Authorization.AuthorizationID()` retorna `ID`.
- Value objects internos: `Decision` (`IsApproved`, `ResponseCode`, `MerchantDenialCode`) e `Scalar` (valores textuais/numéricos flexíveis); decisões `00`, `05/03`, `51/02`, `55/03` e `94/03` são definidas no domínio (com `55/03` reservado a autenticador real).
- Renomeação dos identificadores de domínio com "Transaction" (DC47): `AmountTransaction`→`Amount`, `TransactionTimestamp`→`Timestamp`, `TransactionType`→`Type`, `ChipTransactionDate`→`ChipDate`, `ChipTransactionType`→`ChipType`, `ChipTransactionCurrencyCode`→`ChipCurrencyCode`, `ChipApplicationTransactionCounter`→`ChipApplicationCounter`; a constante `EntityTransaction` deixa de existir no domínio e o literal/validação `entity="transaction"` passa a ficar somente em `pismowire`. Os nomes wire Pismo (`amount_transaction`, `transaction_timestamp`, `transaction_type`, `chip_transaction_*`, `chip_application_transaction_counter`, `entity:"transaction"`) e as colunas SQL permanecem inalterados.
- Portas: `AuthorizeInput` carrega `Authorization domain.Authorization`, `XCID` e `XTenant`; `FraudEvaluator`, `AuthorizationRepository`/`EventPublisher` e o adapter de SNS/MySQL recebem `domain.Authorization`; nova porta de saída `Authenticator` recebe `domain.Authorization` e `RequestMetadata` e retorna `(approved bool, err error)`. `ports.Transaction` permanece como interface de transação de banco.
- `internal/adapters/pismowire` continua sendo a única camada com DTOs, tags JSON, decode estrito e validação do contrato Pismo, mapeando Pismo ↔ `domain.Authorization` 1:1.
- `cmd/main.go` define um tipo não exportado no-op implementando `ports.Authenticator` (sempre `true, nil`) e o injeta em `application.NewAuthorizeUseCase(repo, authenticator, fraud, balance, publisher)`, sem chamada externa, credencial, flag ou variável de ambiente.

#### Requisição `POST /v1/authorizations`

#### Requisição `POST /v1/authorizations`

Envelope JSON (limite 1 MiB; campos desconhecidos no envelope/`fields` rejeitados):

| Campo/parâmetro | Tipo | Obrigatório | Regra |
|---|---|---|---|
| `id` | string | Y | Database transaction ID da Pismo; persistido em `authorizations.authorization_id` e usado como chave única/duplicidade. |
| `entity` | string | Y | Enum `transaction`. |
| `fields` | object | Y | Objeto com os 65 campos da tabela abaixo. |
| `card_metadata` | object | N | Objeto JSON livre com informações do cartão; pode conter `account_owner_data`, `additional_service_result_data` e `additional_service_request_data`. |

Campos de `fields` (todos os 65 campos documentados; coluna SQL de persistência indicada):

| Campo | Tipo | Obrigatório | Coluna SQL | Regra |
|---|---|---|---|---|
| `mti` | string | Y | `mti` | MTI de 4 dígitos (ex.: `0100`, `0110`, `0120`). |
| `card_id` | int | Y | `card_id` | ID do cartão na Pismo. |
| `account_id` | int | Y | `account_id` | ID da conta na Pismo; enviado stringificado ao `balances-api`. |
| `amount_transaction` | number | N | `amount_transaction` | Valor na moeda do portador; `DECIMAL(18,2)`. |
| `amount_local` | number | Y | `amount_local` | Valor na moeda do estabelecimento; `DECIMAL(18,2)`. |
| `amount_settlement` | number | Y | `amount_settlement` | Valor na moeda de liquidação; `DECIMAL(18,2)`; usado no bloqueio do `balances-api`. |
| `transaction_timestamp` | string | Y | `transaction_timestamp` | Data/hora local sem TZ: `yyyy-MM-ddThh:mm:ss` ou `yyyy-MM-dd hh:mm:ss` (DC43). |
| `processing_code` | string | Y | `processing_code` | Código de processamento Pismo: aceita `"00"` (sample) e códigos de 6 dígitos. |
| `currency` | string | Y | `currency` | Moeda ISO 4217 (ex.: `986`). |
| `payment_card_brand` | string | N | `payment_card_brand` | Bandeira (`Visa`/`Mastercard`) ou null. |
| `merchant_id_code` | string | N | `merchant_id_code` | Código do estabelecimento na rede. |
| `merchant_name` | string | N | `merchant_name` | Nome do estabelecimento. |
| `merchant_city` | string | N | `merchant_city` | Cidade do estabelecimento. |
| `merchant_state_or_country_code` | string | N | `merchant_state_or_country_code` | UF/país do estabelecimento. |
| `merchant_terminal_id` | string | N | `merchant_terminal_id` | ID do terminal no adquirente. |
| `atc_chip` | string | N | `atc_chip` | ATC vindo da rede ISO 8583. |
| `atc_database` | string | N | `atc_database` | ATC do banco da Pismo (array em string) ou null. |
| `cvv_data` | string | N | `cvv_data` | Dado de CVV; nunca logado. |
| `entry_mode` | string | N | `entry_mode` | Modo de entrada do PAN; opcional pela coluna `Req=N`. |
| `mcc` | string | N | `mcc` | MCC do estabelecimento. |
| `card_type` | string | N | `card_type` | `PLASTIC`, `VIRTUAL`, `TEMPORARY` ou `RECURRING`. |
| `country_code` | string | N | `country_code` | País ISO 3166-1 do emissor. |
| `chip_validation` | bool | N | `chip_validation` | Flag de validação do chip. |
| `postal_code` | string | N | `postal_code` | CEP do emissor. |
| `chip_cryptogram_information_data` | string | N | `chip_cryptogram_information_data` | Dados do criptograma do chip ou null; nunca logado. |
| `chip_transaction_date` | string | N | `chip_transaction_date` | Data do chip `yymmdd` ou null. |
| `chip_transaction_type` | string | N | `chip_transaction_type` | Tipo de transação do chip. |
| `chip_amount_authorized` | string | N | `chip_amount_authorized` | Valor autorizado no chip (string) ou null. |
| `chip_transaction_currency_code` | string | N | `chip_transaction_currency_code` | Moeda do chip ou null. |
| `chip_application_interchange_profile` | string | N | `chip_application_interchange_profile` | Perfil de intercâmbio do chip ou null. |
| `chip_terminal_country_code` | string | N | `chip_terminal_country_code` | País do terminal no chip ou null. |
| `chip_cardholder_verification_method` | string | N | `chip_cardholder_verification_method` | Método de verificação do portador no chip ou null. |
| `chip_terminal_capabilities` | string | N | `chip_terminal_capabilities` | Capacidades do terminal ou null. |
| `chip_amount_other` | string | N | `chip_amount_other` | Valor de cashback/9F03 ou null. |
| `chip_application_transaction_counter` | string | N | `chip_application_transaction_counter` | ATC do chip (DE120) ou null. |
| `cardholder_postal_code` | string | Y | `cardholder_postal_code` | CEP do portador para AVS; aceita string ou número no sample. |
| `transaction_type` | string | N | `transaction_type` | Tipo da transação (2 primeiros dígitos do processing code) ou null. |
| `nsu` | string | N | `nsu` | NSU da autorização. |
| `retrieval_reference_number` | string | N | `retrieval_reference_number` | RRN gerado no POS. |
| `authorization_code` | string | Y | `authorization_code` | Código de autorização alfanumérico de 6 caracteres. |
| `incoming_authorization_code` | string | C | `incoming_authorization_code` | Código original da rede; presente só quando a rede fornece. |
| `response_code` | string | Y | `network_response_code` | Código de resposta de rede de 2 dígitos (ex.: `00`, `51`, `57`, `96`); persistido em `network_response_code` (DC45), distinto da decisão. |
| `terminal_capability` | string | N | `terminal_capability` | Código de entrada do POS ou null. |
| `tvr` | string | N | `tvr` | Terminal Verification Results ou null. |
| `cvr` | string | N | `cvr` | Card Verification Results ou null. |
| `number_of_installments` | int | N | `number_of_installments` | Número de parcelas. |
| `network_score` | number | N | `network_score` | Score da rede; aceita número ou string (sample usa `"0"`). |
| `pos_postal_code` | string | N | `pos_postal_code` | CEP do terminal. |
| `acquirer_code` | string | N | `acquirer_code` | Código do adquirente. |
| `denial_code` | string | N | `denial_code` | Código de motivo de negação; dado do payload, não a decisão do `authorizer-api`. |
| `financial_network_code` | string | N | `financial_network_code` | Código financeiro da rede. |
| `banknet_reference_number` | string | N | `banknet_reference_number` | Referência BankNet. |
| `original_network_data` | object | Y | `original_network_data (JSON)` | Mensagem ISO-8583 bruta sem campos sensíveis; objeto obrigatório (pode ser `{}`). |
| `cvv_presence` | bool | N | `cvv_presence` | Flag de presença de CVV. |
| `password_present` | bool | N | `password_present` | Flag de uso de senha. |
| `account_type` | string | N | `account_type` | `00` não especificada, `10` poupança, `20` corrente, `30` crédito. |
| `validation_results` | array<object> | N | `validation_results (JSON)` | Lista de validações executadas (`name`, `status`, `reason`, `description`). |
| `program_id` | int | N | `program_id` | ID do programa. |
| `token_id` | int | N | `token_id` | ID do token do portador. |
| `wallet_id` | string | N | `wallet_id` | ID da carteira. |
| `cardholder_street_number` | string | Y | `cardholder_street_number` | Número do endereço do portador para AVS; aceita string ou número no sample. |
| `cardholder_street_address` | string | Y | `cardholder_street_address` | Endereço do portador para AVS. |
| `match_address` | bool | N | `match_address` | Flag de match de endereço. |
| `match_postal_code` | bool | N | `match_postal_code` | Flag de match de CEP. |
| `no_address_data` | bool | N | `no_address_data` | Flag de ausência de dados de endereço. |

Blocos condicionais conhecidos dentro de `card_metadata` (o restante do objeto é livre):

| Campo/parâmetro | Tipo | Obrigatório | Regra |
|---|---|---|---|
| `account_owner_data` | array<object> | C | Obrigatório quando `additional_service_request_data.account_name_request="Y"`; itens com `account_owner_type`, `account_owner_name_first`, `account_owner_name_middle`, `account_owner_name_last` e, quando enviado, `additional_service_result_data`. |
| `account_name_request_result` | string | C | `NAME_MATCH_PERFORMED`, `NAME_MATCH_NOT_PERFORMED` ou `NAME_MATCH_NOT_SUPPORTED`; exigido quando `account_name_request="I"`. |
| `full_name_account_match_decision` / `last_name_account_match_decision` / `middle_name_account_match_decision` / `first_name_account_match_decision` | string | C | `MATCH`, `PARTIAL_MATCH`, `NO_MATCH` ou `UNVERIFIED`; exigidos conforme condição de `account_name_request="Y"`. |
| `additional_service_result_data` | object | C | Resultado do account name request; exigido conforme condição de `account_name_request="Y"`. |
| `additional_service_request_data` | object | C | Contém `account_name_request` com valores possíveis `I` ou `Y`. |

> **Nota de validação**: o `id` fica no envelope, não dentro de `fields`. `original_network_data` é objeto obrigatório (pode ser `{}`). `cardholder_postal_code` aparece uma vez no sample após `chip_application_transaction_counter`, mas a tabela Pismo a marca como `Y` na regra de AVS; por isso é tratada como obrigatória e aceita string ou número. `processing_code` aceita `"00"` e códigos de 6 dígitos; `entry_mode` é opcional pela coluna `Req=N`, apesar do texto citar obrigatoriedade; `transaction_timestamp` aceita `yyyy-MM-ddThh:mm:ss` e `yyyy-MM-dd hh:mm:ss` (DC43); `network_score` aceita número ou string. Valores `N`/`C` são aceitos, persistidos e propagados quando presentes. Campos desconhecidos no envelope ou em `fields` são rejeitados; dentro de `card_metadata` chaves arbitrárias são aceitas.

#### Resposta HTTP de negócio

JSON em `snake_case` para HTTP `200`:

| Campo | Tipo | Regra |
|---|---|---|
| `is_approved` | bool | `true` na aprovação; `false` em recusas de autenticação, antifraude, saldo e duplicidade. |
| `response_code` | string | 2 dígitos: `00` aprovada; `05` recusa antifraude; `51` saldo insuficiente; `94` duplicidade; `55` recusa de autenticação somente com autenticador real (o no-op nunca emite e o OpenAPI/README não listam `55`). |
| `merchant_denial_code` | string | `03` (não tentar novamente) para recusa de autenticação, antifraude e duplicidade; `02` (não aprovar neste momento) para saldo insuficiente; omitido na aprovação. |

| Resultado | HTTP | Corpo |
|---|---|---|
| Aprovada | `200` | `{"is_approved":true,"response_code":"00"}` |
| Recusa antifraude | `200` | `{"is_approved":false,"response_code":"05","merchant_denial_code":"03"}` |
| Saldo insuficiente | `200` | `{"is_approved":false,"response_code":"51","merchant_denial_code":"02"}` |
| Duplicidade | `200` | `{"is_approved":false,"response_code":"94","merchant_denial_code":"03"}` |
| Recusa de autenticação (somente com autenticador real; no-op nunca emite) | `200` | `{"is_approved":false,"response_code":"55","merchant_denial_code":"03"}` |

A recusa de autenticação `55/03` é comportamento do domínio/caso de uso para um autenticador real e fica registrada apenas nesta spec/refinamento, no domínio e nos testes (D47, D61, D62; RN-27–RN-29); o OpenAPI e as tabelas externas de resposta de README/platform continuam apenas com `00/05/51/94`. Não são retornados `mti`, `authorization_id`, `authorization_id_response` nem campos não essenciais da documentação Pismo. O header `x-cid` é sempre devolvido na resposta (recebido ou UUID gerado).

#### Integrações e headers

- **Headers**: `x-cid` é opcional na requisição; se recebido, é propagado e devolvido no header da resposta; se ausente, o `authorizer-api` gera um UUID, usa como correlação e devolve no header em todas as respostas. `x-tenant` continua sendo obtido da autenticação da plataforma (gateway/Kong injeta e chamadas diretas exigem o header), e é propagado ao antifraude, `balances-api` e evento. `Authorization`/autenticação da plataforma continuam sob responsabilidade do gateway; o token não é persistido nem logado.
- **Autenticação do portador (porta/adaptador no-op)**: etapa interna entre duplicidade e antifraude. O adapter no-op definido em `cmd/main.go` implementa `ports.Authenticator`, aprova sempre (`true, nil`), sem chamada HTTP, sem credencial, sem flag e sem variável de ambiente; não há integração com serviço de PIN nesta revisão. Um autenticador real fica fora do escopo, mas a porta/caso de uso já definem: recusa → decisão `55/03` persistida sem SNS e sem antifraude/`balances-api`; falha técnica → `504/503/502/500` sem persistência/SNS.
- **Serviço de antifraude**: `POST {ANTIFRAUD_URL}/v1/fraud-evaluations` com o envelope completo da request Pismo (`{id, entity, fields, card_metadata}`), headers `x-cid` e `x-tenant`; resposta HTTP `200` `{approved: bool}`. O serviço é fictício/ainda não existe no portfólio; o contrato é mockado nos testes. Qualquer outro status, timeout ou resposta inválida é falha técnica (`502`/`503`/`504`/`500` conforme classificação).
- **balances-api**: `POST {BALANCES_API_URL}/v1/balances/accounts/entries` com `correlation_id` UUID, `processing_code` = `fields.processing_code`, `account_id` = `fields.account_id` inteiro convertido para string, `org_id` = `x-tenant`, `impacts` com `available` DEBIT de `amount_settlement` (decimal com 2 casas) com regra `consider_available_balance` e `blocked` CREDIT do mesmo valor; headers `x-cid`/`x-tenant`. HTTP `200` confirma o bloqueio; HTTP `400` `ERR0003` contendo `insuficient balance` resulta em `51/02`; demais falhas são técnicas. Dependência externa: o `balances-api` precisa aceitar `account_id` Pismo (string de inteiro) em mudança separada em outro repositório.
- **Tópico SNS**: publicar somente aprovações no tópico `SNS_TOPIC_ARN` (`authorizer-api-sns-topic` no ambiente local) com envelope `{event_id, event_type: "authorization.approved", event_data, event_date}`; `event_data` contém todos os campos de request Pismo (`id`, `entity`, `fields`, `card_metadata`), os campos essenciais de resposta (`is_approved`, `response_code` e `merchant_denial_code` omitido quando vazio), `created_at`, `x_cid` e `x_tenant`. O publisher não loga o payload do evento.
- **Timeout**: cada chamada externa tem timeout configurável, subordinado ao deadline total de 2 segundos da requisição.

#### Persistência / schema

Tabela MySQL `authorizations`, substituindo as colunas legadas na mesma tabela (breaking change, sem migração de dados):

- `id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY`;
- `authorization_id VARCHAR(255) NOT NULL` com `UNIQUE KEY uq_authorizations_authorization_id (authorization_id)` armazenando o `id` Pismo;
- `entity VARCHAR(32) NOT NULL`;
- colunas explícitas para os 65 campos de `fields`, com nulabilidade conforme `Req` (`Y` `NOT NULL`, `N`/`C` `NULL`), `response_code` do request persistido como `network_response_code` (DC45) e valores monetários `amount_transaction`/`amount_local`/`amount_settlement` em `DECIMAL(18,2)` (DC46);
- colunas JSON: `card_metadata`, `original_network_data`, `validation_results`, `account_owner_data`, `additional_service_result_data`, `additional_service_request_data`;
- três campos essenciais da resposta: `is_approved BOOLEAN NOT NULL`, `response_code CHAR(2) NOT NULL`, `merchant_denial_code CHAR(2) NULL` (nulo na aprovação);
- `created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3)` em UTC;
- todas as decisões de negócio (aprovadas e recusas de antifraude/saldo e, quando houver autenticador real, recusa de autenticação) são insertadas; duplicidade não insere novo registro; erros de validação/técnicos não são persistidos;
- aprovações são inseridas em transação junto com a publicação do SNS, com commit após o sucesso do SNS; recusas de negócio são inseridas sem SNS;
- a revisão 2027-01-01 não altera o schema, as colunas SQL nem o índice único: a recusa de autenticação usa os mesmos campos de decisão (`is_approved`, `response_code`, `merchant_denial_code`) e a renomeação de identificadores ocorre apenas no domínio, mantendo o mapeamento 1:1 para as colunas atuais no adapter MySQL.

A alteração Pismo de 2026-12-30 foi feita em `scripts/sql/init.sql` (projeto sem ferramenta de migração). Não existe ConfigMap de schema em `scripts/k8s/`; o `scripts/k8s/configmap.yaml` é de variáveis de ambiente e não contém `AUTH_SERVICE_*`/`CARD_API_*`. Um volume MySQL local anterior à revisão Pismo precisa ser recriado; a revisão 2027-01-01 não exige recriação adicional.

#### Erros

| Situação | Status | Corpo |
|---|---|---|
| JSON inválido, campo `Y` ausente, campo desconhecido no envelope/`fields`, `entity` inválido ou tipo/condição inválida | `400` | `{"error":"invalid payload"}` ou `{"error":"validation failed: <field>"}` |
| Recusa do antifraude | `200` | `{"is_approved":false,"response_code":"05","merchant_denial_code":"03"}` (persistida, sem SNS) |
| Saldo insuficiente no `balances-api` | `200` | `{"is_approved":false,"response_code":"51","merchant_denial_code":"02"}` (persistida, sem SNS) |
| Duplicidade (`id` Pismo já persistido ou conflito `1062`) | `200` | `{"is_approved":false,"response_code":"94","merchant_denial_code":"03"}` (sem novo registro/SNS) |
| Recusa de autenticação (somente com autenticador real; no-op nunca emite) | `200` | `{"is_approved":false,"response_code":"55","merchant_denial_code":"03"}` (persistida, sem SNS nem antifraude/`balances-api`) |
| Timeout externo ou limite total de 2s (inclusive autenticação com autenticador real) | `504` | `{"error":"dependency timeout"}` |
| Serviço externo indisponível (inclusive autenticação com autenticador real) | `503` | `{"error":"dependency unavailable"}` |
| Resposta inválida de serviço externo (inclusive autenticação com autenticador real) | `502` | `{"error":"invalid dependency response"}` |
| Falha interna (inclusive autenticação com autenticador real) | `500` | `{"error":"internal server error"}` |

### Requisitos Não Funcionais

- **NFR-001 (Segurança/isolamento)**: manter a rota atrás do middleware de auth do `core-sdk`/gateway com `x-tenant`; propagar `x-tenant`; logs não gravam body (`LogRequestBody=false`) nem dados sensíveis do payload Pismo (ex.: `cvv_data`, `chip_cryptogram_information_data`, `card_metadata`, dados do portador/documento); tokens de `Authorization` não são persistidos nem logados; a autenticação do portador desta revisão é um no-op sem credencial e, quando houver autenticador real, ele fica atrás da porta do domínio, sem persistir/logar credenciais e subordinado ao deadline.
- **NFR-002 (Observabilidade)**: toda requisição passa por tracer/logger/telemetria do `core-sdk`; `x-cid` é recebido ou gerado, propagado às chamadas externas e ao evento e devolvido no header da resposta; usar spans e logs estruturados sem body/dados sensíveis, com atributos de negócio não sensíveis (ex.: `authorization_id`/`id` Pismo, `response_code`); a etapa de autenticação tem span próprio, como as demais etapas do caso de uso.
- **NFR-003 (Performance/limites)**: a autorização deve ser concluída em até **2 segundos**, considerando validação + autenticação + chamadas externas + persistência + publicação + resposta; se exceder, o processamento é interrompido/cancelado, o `authorizer-api` responde HTTP `504` e não grava decisão nem publica evento. Cada chamada externa tem timeout configurável subordinado ao deadline total (default `500ms` preservado); o no-op não adiciona chamada nem timeout. Corpo máximo de 1 MiB; sem paginação; duplicidade usa índice `UNIQUE` em `authorization_id`.
- **NFR-004 (Configuração/ambiente)**: reutilizar `MYSQL_*`, `SNS_TOPIC_ARN`, `AWS_*`, `ANTIFRAUD_URL`/`ANTIFRAUD_TIMEOUT` e `BALANCES_API_URL`/`BALANCES_API_TIMEOUT`; `AUTH_SERVICE_*` e `CARD_API_*` continuam removidas e não há flag/variável nova para o autenticador no-op (fixo em `cmd/main.go`). Nenhuma nova variável obrigatória para `x-cid` (UUID gerado em runtime).
- **NFR-005 (Compatibilidade/retrocompatibilidade)**: o endpoint `POST /v1/authorizations` e o contrato Pismo Zero Balance (envelope, 65 campos, validação, respostas `00/05/51/94`, erros e headers) permanecem inalterados; o contrato legado de 20 campos continua rejeitado. A refatoração de domínio de 2027-01-01 é interna (troca `domain.Transaction` por `domain.Authorization`, renomeia identificadores internos e adiciona a porta de autenticação), sem mudança de wire/SQL/schema; `55/03` não entra no OpenAPI/README. Atualizar na implementação `README.md`, `AGENTS.md`, `docs/specs/platform.md` e testes; `api/openapi.yaml`, `scripts/sql/init.sql`, `scripts/docker/mockserver/expectations.json`, `.env.example`, `docker-compose.yaml` e `scripts/k8s/configmap.yaml` não precisam mudar. Sem ferramenta de migração.
- **NFR-006 (Arquitetura/domínio)**: valores monetários/decimal no domínio com `shopspring/decimal` (nunca `float64`), conforme a constituição; arquitetura hexagonal (`internal/core` sem adapters/transporte/config, sem JSON/tags Pismo/validação de payload); uma única entidade de domínio `Authorization`, com `Decision`/`Scalar` como value objects; `ports.Transaction` é apenas transação de banco; persistência transacional antes de efeito externo conforme fluxo (com a ressalva aprovada DC19 para aprovação+SNS na mesma transação); respostas de erro sem detalhes internos; `make arch-check` obrigatório.
- **NFR-007 (Dependência externa)**: o `authorizer-api` envia `account_id` Pismo stringificado; a adaptação do `balances-api` para aceitar esse identificador é dependência externa registrada, fora deste repositório.
- **NFR-008 (Documentação/infra)**: contrato externo, DDL, mocks, Compose, K8s e OpenAPI permanecem como na revisão Pismo; `README.md`, `AGENTS.md` e `docs/specs/platform.md` devem refletir `Authorization` única e a autenticação via porta/no-op na implementação, sem incluir `55/03` nas tabelas externas; não há diagrama estrutural em `docs/model/` a atualizar.

## Critérios de Sucesso

- **SC-001**: O sample Pismo e as variações conhecidas (`processing_code` `"00"`, `cardholder_postal_code` numérico, `network_score` `"0"`, `entry_mode` ausente, `transaction_timestamp` com espaço) são aceitos sem `400`, e payloads inválidos/campos `Y` ausentes/campos desconhecidos/contrato legado retornam `400` sem efeitos.
- **SC-002**: Uma aprovação válida executa duplicidade → autenticação (no-op) → antifraude → `balances-api` (sem PIN/`card-api`), persiste todos os campos Pismo e a resposta `00`, publica `authorization.approved` no SNS e responde HTTP `200` `{"is_approved":true,"response_code":"00"}` sem `merchant_denial_code`.
- **SC-003**: Recusa de antifraude responde `200` `false/05/03`, persiste a decisão e não publica SNS; saldo insuficiente responde `200` `false/51/02`, persiste e não publica SNS.
- **SC-004**: `id` Pismo já persistido em decisão aprovada ou recusada responde `200` `false/94/03` sem autenticação, integrações, novo registro ou evento; conflito `1062` no insert produz o mesmo resultado sem evento.
- **SC-005**: Payload inválido retorna `400`; timeout/deadline retorna `504`; indisponível `503`; resposta inválida `502`; falha interna `500`; todos com `{"error":"..."}` e sem persistência nem evento.
- **SC-006**: `x-cid` ausente é gerado como UUID e devolvido no header da resposta; `x-cid` recebido é ecoado no header e propagado às integrações e ao evento; o header é devolvido também em respostas de erro.
- **SC-007**: A tabela `authorizations` contém `id` PK, `authorization_id` `UNIQUE`, `entity`, colunas explícitas para os 65 campos Pismo (incluindo `network_response_code` e `DECIMAL(18,2)`), colunas JSON de `card_metadata`/`original_network_data`/`validation_results`/blocos condicionais, os três campos de resposta e `created_at`, sem nenhuma das 20 colunas legadas; `scripts/sql/init.sql` reflete o schema.
- **SC-008**: O evento SNS de aprovação tem `event_type="authorization.approved"` e `event_data` com `id`, `entity`, `fields`, `card_metadata`, `is_approved`, `response_code`, `created_at`, `x_cid`, `x_tenant` (e `merchant_denial_code` omitido na aprovação); recusas não publicam.
- **SC-009**: O payload legado de 20 campos é rejeitado com `400`; `api/openapi.yaml`, MockServer, README, AGENTS, `docs/specs/platform.md` e `docs/specs/README.md` descrevem o contrato Pismo e a remoção de PIN/`card-api`.
- **SC-010**: O deadline total de 2 segundos é aplicado e os timeouts por chamada são configuráveis; nenhuma variável `AUTH_SERVICE_*`/`CARD_API_*` permanece em `config`, `.env.example`, Compose ou ConfigMap K8s.
- **SC-011**: Logs não contêm body nem dados sensíveis; spans usam atributos de negócio não sensíveis; publisher SNS não loga payload; health checks e middleware de auth permanecem funcionais.
- **SC-012**: `go test ./...`, `go build ./...`, `go vet ./...`, `gofmt -l .` e `make arch-check` passam sem erros; `docker compose config >/dev/null` é válido.
- **SC-013**: O domínio tem apenas a entidade `Authorization` (com `ID`, dados de request, `Decision` e `CreatedAt`), mantém `Decision`/`Scalar` como value objects e não possui `domain.Transaction` nem identificadores de domínio com "Transaction"; o literal/validação `entity="transaction"` fica em `pismowire`, `ports.Transaction` permanece como transação de banco e `make arch-check` passa.
- **SC-014**: Portas, caso de uso, `pismowire`, handler, antifraude, MySQL, SNS, `cmd/main.go` e testes usam `domain.Authorization`; `internal/core` não contém JSON/tags de transporte, `pismowire`, validação de payload nem imports proibidos.
- **SC-015**: O fluxo executa duplicidade → autenticação → antifraude → `balances-api`; duplicidade retorna `200/94/03` sem chamar autenticação nem integrações e sem novo registro/SNS.
- **SC-016**: Com fake `Authenticator` recusando, a resposta é `200/false/55/03`, a decisão é persistida e antifraude/`balances-api` e SNS não são acionados; com falha técnica, retorna `504/503/502/500` sem persistência/SNS; o no-op em `cmd/main.go` sempre aprova sem chamada externa, credencial, flag ou variável `AUTH_SERVICE_*`.
- **SC-017**: `api/openapi.yaml`, `README.md` e `docs/specs/platform.md` mantêm o contrato Pismo e as tabelas externas apenas com `00/05/51/94` (sem `55/03`), enquanto spec/refinamento/domínio/testes documentam `55/03`; schema SQL, colunas, nomes wire, OpenAPI e variáveis de ambiente não mudam; `gofmt -l .`, `go test ./...`, `go build ./...`, `go vet ./...` e `make arch-check` passam.

## Diagramas

### Fluxo aprovado e recusas — FR-004 a FR-014, FR-025 a FR-031, SC-002 a SC-006, SC-013 a SC-017

```mermaid
sequenceDiagram
    participant P as Pismo
    participant A as authorizer-api
    participant H as Autenticação (porta/no-op)
    participant F as Antifraude
    participant B as balances-api
    participant M as MySQL
    participant S as SNS
    P->>A: POST /v1/authorizations {id, entity, fields, card_metadata}
    A->>A: resolver/gerar x-cid; validar envelope/fields/card_metadata
    alt payload inválido
        A-->>P: 400 {error}
    else válido
        A->>M: existe authorization_id = id?
        alt duplicado
            A-->>P: 200 {is_approved:false, response_code:"94", merchant_denial_code:"03"}
        else não duplicado
            A->>H: autenticação do portador (no-op aprova; auth real pode recusar 55/03)
            alt autenticação recusa (somente autenticador real)
                A->>M: INSERT decisão 55/03
                A-->>P: 200 {false,"55","03"}
            else autenticação aprova
                A->>F: POST /v1/fraud-evaluations (envelope completo)
                alt antifraude recusa
                    A->>M: INSERT decisão 05/03
                    A-->>P: 200 {false,"05","03"}
                else antifraude aprova
                    A->>B: POST entries account_id string, processing_code, amount_settlement
                    alt saldo insuficiente
                        A->>M: INSERT decisão 51/02
                        A-->>P: 200 {false,"51","02"}
                    else bloqueio confirmado
                        A->>M: BEGIN; INSERT decisão 00
                        A->>S: Publish authorization.approved
                        alt SNS ok
                            A->>M: COMMIT
                            A-->>P: 200 {true,"00"} + x-cid
                        else SNS falha
                            A->>M: ROLLBACK
                            A-->>P: 503 {error}
                        end
                    end
                end
            end
        end
    end
```

## Decisões Adotadas na Revisão

1. **Contrato Pismo Zero Balance**: substituir o contrato legado de `POST /v1/authorizations` pelo envelope `{id, entity, fields, card_metadata}` com os 65 campos de `fields`, regras `Y`/`N`/`C`, rejeição de desconhecidos e aceite das variações do sample (D41, D42, D50, D51, DC33, DC38; RN-01–RN-05).
2. **Fluxo interno**: duplicidade → autenticação do portador (porta `Authenticator` com adapter no-op fixo em `cmd/main.go`) → antifraude (envelope completo) → `balances-api` (bloqueio de `amount_settlement` decimal 2 casas, `account_id` stringificado, `processing_code` repassado) → MySQL → SNS; remover PIN e `card-api` (D43, D44, D48, D49, D59, D60, DC34; RN-07, RN-10, RN-11, RN-25, RN-26; US8).
3. **Chave e duplicidade**: `id` Pismo como `authorization_id` único; qualquer decisão anterior é duplicidade `200/94/03` sem efeitos; conflito `1062` idem (D45, DC35; RN-06; US4).
4. **Persistência e publicação**: persistir todas as decisões de negócio (aprovadas, antifraude, saldo e, com autenticador real, autenticação) na tabela `authorizations`; publicar SNS somente para aprovações (`authorization.approved`) com todos os campos Pismo, resposta, `created_at`, `x_cid`, `x_tenant`; duplicidade/erros não persistem (D46, D54, D63, DC35, DC40; RN-08, RN-09, RN-16, RN-30).
5. **Resposta e erros**: HTTP `200` com `is_approved`/`response_code`/`merchant_denial_code` (omitido na aprovação), sem `mti`/`authorization_id_response`; erros `400`/`5xx` com `{"error":"..."}`; recusa de autenticação `false/55/03` suportada no domínio/caso de uso/testes para autenticador real, sem entrar em OpenAPI/README/platform (D47, D61, D62, DC36; RN-12, RN-13, RN-27–RN-29).
6. **Schema**: schema Pismo já implementado em 2026-12-30 e preservado em 2027-01-01 — substituição das 20 colunas legadas na mesma tabela por colunas explícitas dos 65 campos Pismo, JSON para objetos/listas, três campos de resposta e `created_at`, `authorization_id VARCHAR(255) UNIQUE`, sem migração; a revisão 2027-01-01 não altera `scripts/sql/init.sql` (D52, D64, DC37; RN-15, RN-30; US6, US11).
7. **`x-cid` e NFRs**: gerar UUID quando ausente, propagar e devolver no header da resposta; manter deadline de 2s, timeouts configuráveis, logs sem body/dados sensíveis e `shopspring/decimal` (D53, DC39; RN-14, RN-17–RN-19; NFR-001–NFR-003).
8. **Decisões complementares do planejamento**: `transaction_timestamp` aceita `T` e espaço (DC43); `merchant_denial_code` omitido no `event_data` de aprovação (DC44); request `response_code` persistido em `network_response_code` (DC45); valores monetários em `DECIMAL(18,2)` (DC46).
9. **Breaking change e documentação**: rejeitar o payload legado de 20 campos; a revisão Pismo de 2026-12-30 atualizou OpenAPI, MockServer, README, AGENTS, `docs/specs/platform.md`, `docs/specs/README.md`, Compose, K8s, `.env.example` e testes; a revisão 2027-01-01 mantém contrato/OpenAPI/schema/infra e atualiza README, AGENTS, `docs/specs/platform.md` e testes para refletir `Authorization` única e autenticação no-op (D42, D63, D64, DC41; RN-20, RN-30; NFR-005).
10. **Dependência externa**: `balances-api` precisa aceitar o `account_id` Pismo stringificado em mudança separada em outro repositório (D49; RN-11; NFR-007).
11. **Domínio `Authorization` única**: substituir `domain.Transaction` + `Authorization` por uma única entidade `Authorization` com `ID`, dados de request, `Decision` (value object) e `CreatedAt`, mantendo `Scalar` como value object interno (D57, DC47; RN-23; FR-025; US7).
12. **Remoção do termo "Transaction" no domínio**: renomear `AmountTransaction`→`Amount`, `TransactionTimestamp`→`Timestamp`, `TransactionType`→`Type`, `ChipTransactionDate`→`ChipDate`, `ChipTransactionType`→`ChipType`, `ChipTransactionCurrencyCode`→`ChipCurrencyCode` e `ChipApplicationTransactionCounter`→`ChipApplicationCounter` (DC47), remover `EntityTransaction` e mover o literal/validação `entity="transaction"` para `pismowire`; nomes wire Pismo, colunas SQL e `ports.Transaction` permanecem (D58, DC47; RN-24; FR-026; US7).
13. **Autenticação via porta + no-op fixo**: nova porta de saída `Authenticator` (recebe `domain.Authorization` e `RequestMetadata`, retorna `(bool, error)`), executada após duplicidade e antes do antifraude; adapter no-op não exportado em `cmd/main.go` sempre aprova sem chamada externa, credencial, flag ou variável de ambiente (D59, D60, DC48; RN-25, RN-26; FR-028, FR-029; US8, US9, US11).
14. **Recusa `55/03` e falhas técnicas da autenticação**: com autenticador real, recusa responde `200/false/55/03`, persiste decisão sem SNS e não chama antifraude/`balances-api`; falhas técnicas seguem `504/503/502/500` sem persistência/SNS; o no-op nunca recusa nem falha; `55/03` fica restrito à spec/refinamento/domínio/caso de uso/testes, sem OpenAPI/README/platform (D61, D62; RN-27–RN-29; FR-030, FR-031; US9, US10).
15. **Trafego de `domain.Authorization` e pureza do core**: portas, caso de uso, `pismowire`, handler, antifraude, MySQL, SNS, `cmd/main.go` e testes passam a usar `domain.Authorization`; `pismowire` continua sendo a única camada de wire/validação Pismo e `internal/core` permanece sem JSON/transporte/Pismo/adapters (D64, D67; RN-31; FR-027, FR-032; US7, US11).
16. **Preservação do contrato e do schema**: todas as decisões vigentes do 001 (65 campos, respostas `00/05/51/94`, headers, deadline 2s, persistência, schema, SNS, antifraude, `balances-api`, sem `card-api` e sem migração) são mantidas; a revisão 2027-01-01 não altera schema SQL, wire, OpenAPI nem variáveis de ambiente, usa os nomes enxutos de domínio definidos em DC47 e o no-op de `cmd/main.go` definido em DC48 (D63, D64, D65–D67; RN-30, RN-31; FR-031, FR-032; US11).
