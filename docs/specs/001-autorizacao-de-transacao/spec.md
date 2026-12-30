# Especificação da Funcionalidade: Autorização de Transação — `github.com/clodoaldomarques/authorizer-api`

**Branch da funcionalidade**: `001-autorizacao-de-transacao`

**Criado**: 2026-12-27

**Repo**: `github.com/clodoaldomarques/authorizer-api`

**Status**: Implementada — inclui revisão MTI (`0100`/`0400`, merchant return `0100`/`200000`) de 2026-12-29

**Entrada**: `docs/plan/001-autorizacao-de-transacao/refinement.md`; `docs/specs/constitution.md`; `docs/specs/platform.md`; `docs/stories/001-autorizacao-de-transacao.md`; `docs/specs/README.md`; `go.mod`; `config/config.go`; `cmd/main.go`; `internal/adapters/inbound/http/server/server.go`; `scripts/sql/init.sql`; contrato externo `/home/clodoaldo/Projects/balances-api/api/openapi.yaml` (referenciado nas decisões complementares).

> **Escopo**: esta spec cobre o recebimento, validação, orquestração das integrações, persistência e publicação do evento de uma autorização de transação, incluindo reversão por MTI `0400` e merchant return por MTI `0100` com `processing_code` `200000`, além da resposta à bandeira dentro do limite total de 2 segundos. Não cobre clearing, captura, cancelamento, consulta de autorizações, cadastro de cartões/lojistas/terminais nem interface visual. O plano está em [`plan.md`](plan.md) e as tarefas em [`tasks.md`](tasks.md).

## Contexto e Escopo

### Finalidade

A bandeira envia uma requisição completa de autorização em JSON para o `authorizer-api`, identificando o tipo de mensagem pelo `mti`. Para autorizações (`mti` `0100`, inclusive merchant return com `processing_code` `200000`), o serviço valida os 20 campos, verifica duplicidade por `mti` + `rrn` + `stan` + `terminal_id` + `merchant_id`, autentica o PIN, avalia risco antifraude, obtém o `account_id` do cartão no `card-api`, bloqueia o valor no `balances-api`, grava a autorização aprovada, publica o evento no tópico SNS configurado e responde `201` com `authorization_id_response` e `response_code` `00`. Para reversão (`mti` `0400`), o serviço valida os campos e duplicidade, localiza a autorização original (`mti` `0100` com o mesmo `rrn`, `stan`, `terminal_id` e `merchant_id`), obtém o `account_id` no `card-api`, estorna o valor no `balances-api` (`available` CREDIT e `blocked` DEBIT), grava a reversão e publica o evento, sem chamar PIN nem antifraude.

Resultado esperado: uma autorização aprovada ou reversão aceita é gravada na base, gera exatamente um evento no tópico SNS e retorna HTTP `201` com `authorization_id_response` de 6 caracteres e `response_code` `00`, tudo concluído em até 2 segundos. Recusas de negócio retornam HTTP `201` com o `response_code` correspondente e sem efeitos colaterais (reversão sem original existente → `05`); falhas de validação retornam `400`; falhas técnicas e timeout retornam `5xx`, também sem gravar autorização nem publicar evento.

### Fronteiras do sistema

```mermaid
flowchart LR
    B[Bandeira] -->|POST /v1/authorizations| A[authorizer-api]
    A -->|"PIN Block"| AU[Serviço de autenticação]
    A -->|"requisição da transação"| AF[Serviço de antifraude]
    A -->|"PAN"| C[card-api]
    A -->|"lançamento de bloqueio"| BAL[balances-api]
    A -->|"autorização aprovada"| DB[(MySQL: authorizations)]
    A -->|"evento authorization.approved"| T[Tópico SNS]
```

### Responsabilidades

- Expor `POST /v1/authorizations` atrás do middleware de autenticação existente (`x-tenant` obrigatório).
- Validar presença, formatos e tamanhos dos 20 campos de entrada, incluindo `mti` (`[0-9]{4}`).
- Rejeitar requisições duplicadas pela combinação `rrn` + `stan` + `terminal_id` + `merchant_id` + `mti`.
- Orquestrar sequencialmente as integrações: para `mti` diferente de `0400`, `autenticação do PIN` → `antifraude` → `card-api` → `balances-api` (bloqueio); para reversão `0400`, localizar autorização original `0100` → `card-api` → `balances-api` (estorno), sem PIN nem antifraude.
- Gerar o `authorization_id_response` na aprovação e na reversão aceita.
- Persistir a autorização aprovada ou reversão em transação MySQL e publicar o evento SNS antes do commit.
- Responder à bandeira dentro do deadline total de 2 segundos.
- Propagar `x-cid` e `x-tenant`, registrar spans/logs sem dados sensíveis e expor readiness de MySQL e SNS.

### Fora do escopo

- Processamento do clearing (a movimentação definitiva do valor bloqueado ocorre no clearing).
- Captura, cancelamento e consulta de autorizações; estorno financeiro além da reversão de bloqueio via MTI `0400`.
- Idempotência com reaproveitamento de autorização existente (duplicatas por `rrn` + `stan` + `terminal_id` + `merchant_id` + `mti` são rejeitadas com `response_code` `94`).
- Interface visual/UI e cadastro de lojistas, terminais ou cartões.
- Integração real com emissor; o `authorization_id_response` é gerado pelo próprio `authorizer-api`.

### Atores e sistemas participantes

| Nome | Tipo | Papel |
|---|---|---|
| Bandeira | Ator externo | Envia a requisição de autorização em JSON e recebe a resposta HTTP. |
| authorizer-api | Serviço (este repositório) | Valida os campos, verifica duplicidade, orquestra integrações, gera o ID de aprovação, persiste a autorização, publica o evento e responde à bandeira. |
| Serviço de autenticação | Sistema externo | Valida o PIN Block enviado pelo `authorizer-api`. |
| Serviço de antifraude | Sistema externo | Avalia o risco da transação. |
| card-api | Sistema externo | Recupera o `account_id` a partir do PAN. |
| balances-api | Sistema externo | Aplica o lançamento de bloqueio (transferência `available` → `blocked`) na conta. |
| MySQL | Banco de dados | Armazena as autorizações aprovadas na tabela `authorizations`. |
| Tópico SNS de autorização | Mensageria | Recebe o evento `authorization.approved` publicado pelo `authorizer-api`. |
| Gateway/autenticação | Infraestrutura | Injeta `x-tenant`; o middleware do `core-sdk` exige o header nas rotas não isentas. |

### Glossário

| Termo | Significado neste projeto |
|---|---|
| Autorização | Requisição de aprovação de transação enviada pela bandeira. |
| MTI | Message Type Indicator com 4 dígitos (`[0-9]{4}`); `0400` identifica reversão e `0100` identifica requisição de autorização (incluindo merchant return com `processing_code` `200000`). |
| Reversão (`0400`) | Fluxo que localiza a autorização original `0100` e estorna o bloqueio no `balances-api` (`available` CREDIT e `blocked` DEBIT), sem PIN nem antifraude. |
| Merchant return (`0100`/`200000`) | Devolução comercial identificada por `mti=0100` e `processing_code=200000`; segue o mesmo fluxo completo de autorização. |
| PAN | Primary Account Number; número do cartão ou token de rede. |
| PIN Block (`pin_data`) | Bloco criptografado da senha digitada no terminal. |
| Track 2 (`track_2_data`) | Dados equivalentes à trilha magnética 2. |
| ICC/EMV (`icc_emv_system_related_data`) | Dados TLV do chip/contactless, incluindo ARQC, ATC e TVR. |
| RRN | Retrieval Reference Number; código alfanumérico de 12 posições para conciliação. |
| STAN | System Trace Audit Number; número sequencial da transação. |
| MCC | Merchant Category Code; ramo de atividade do lojista. |
| Processing Code | Código de 6 dígitos que identifica o tipo da transação. |
| POS Entry Mode | Modo de captura dos dados do cartão. |
| Card Sequence Number | Número de sequência do aplicativo no chip EMV. |
| POS Condition Code | Código do ambiente da venda. |
| `authorization_id_response` | Código de aprovação de 6 caracteres gerado pelo `authorizer-api`. |
| `response_code` | Código de 2 dígitos do resultado: `00`, `05`, `51`, `55`, `94`. |
| `correlation_id` | UUID idempotente enviado ao `balances-api` no lançamento. |
| Deadline total | Limite de 2 segundos contados do recebimento da requisição até a resposta ao cliente. |
| Duplicidade | Existência prévia de autorização aprovada ou reversão com a mesma combinação `rrn` + `stan` + `terminal_id` + `merchant_id` + `mti`. |

## Cenários de Usuário e Testes *(obrigatório)*

### US1 — Autorização aprovada (Prioridade: P1)

Como bandeira, quero enviar uma autorização válida, para que o sistema aprove, registre e publique o evento.

**Por que esta prioridade**: é o fluxo principal da funcionalidade.

**Teste independente**: `POST /v1/authorizations` com payload válido e fakes/mocks retornando aprovação em PIN, antifraude, `card-api` e `balances-api`, verificando persistência e evento.

**Cenários de aceitação**:

1. **Dado** uma requisição válida e não duplicada, **Quando** o PIN é válido, o antifraude aprova, o `card-api` retorna `account_id` e o `balances-api` confirma o bloqueio, **Então** o sistema grava a autorização em `authorizations`, publica o evento `authorization.approved` no tópico SNS e responde HTTP `201` com `response_code` `00` e `authorization_id_response` de 6 caracteres.
2. **Dado** uma requisição válida, **Quando** o fluxo é executado, **Então** as integrações são chamadas na ordem autenticação do PIN → antifraude → `card-api` → `balances-api`.
3. **Dado** uma aprovação, **Quando** o `authorization_id_response` é gerado, **Então** ele atende `[A-Z0-9]{6}`.
4. **Dado** uma aprovação, **Quando** o lançamento é enviado ao `balances-api`, **Então** o body contém `correlation_id` UUID, `processing_code` da transação, `account_id` UUID string obtido no `card-api`, `org_id` igual ao `x-tenant`, impactos `available` DEBIT com `consider_available_balance` e `blocked` CREDIT, e valor decimal em reais convertido de `transaction_amount` (ex.: `1234` → `"12.34"`).

### US2 — Recusas de negócio (Prioridade: P1)

Como bandeira, quero receber o `response_code` correspondente quando a autorização for recusada, para tratar a recusa no cliente.

**Por que esta prioridade**: cobre as recusas do contrato da bandeira.

**Teste independente**: payloads válidos com fakes/mocks retornando recusa em cada etapa separadamente.

**Cenários de aceitação**:

1. **Dado** um PIN inválido, **Quando** a autorização é processada, **Então** a resposta é HTTP `201` com `response_code` `55`, sem `authorization_id_response`, sem gravar autorização e sem publicar evento.
2. **Dado** uma recusa do antifraude, **Quando** a autorização é processada, **Então** a resposta é HTTP `201` com `response_code` `05`, sem `authorization_id_response`, sem gravar autorização e sem publicar evento.
3. **Dado** `card-api` respondendo HTTP `404` (cartão não encontrado), **Quando** a autorização é processada, **Então** a resposta é HTTP `201` com `response_code` `05`, sem `authorization_id_response`, sem gravar autorização e sem publicar evento.
4. **Dado** saldo insuficiente no `balances-api` (HTTP `400`, `code=ERR0003`, `error` contendo `insuficient balance`), **Quando** a autorização é processada, **Então** a resposta é HTTP `201` com `response_code` `51`, sem `authorization_id_response`, sem gravar autorização e sem publicar evento.

### US3 — Validação de campos (Prioridade: P1)

Como bandeira, quero que requisições inválidas sejam rejeitadas antes das integrações, para evitar efeitos colaterais com dados inválidos.

**Por que esta prioridade**: evita chamadas e persistência com dados inválidos.

**Teste independente**: payloads com JSON inválido, campo ausente e campo com formato/tamanho inválido.

**Cenários de aceitação**:

1. **Dado** um payload com JSON inválido, **Quando** a requisição chega ao endpoint, **Então** o sistema responde HTTP `400` com `{"error":"invalid payload"}`.
2. **Dado** um payload com campo obrigatório ausente ou formato/tamanho inválido, **Quando** a requisição chega ao endpoint, **Então** o sistema responde HTTP `400` com `{"error":"validation failed: <field>"}`, não chama autenticação, antifraude, `card-api` nem `balances-api`, não grava autorização e não publica evento.

### US4 — Rejeição de duplicata (Prioridade: P2)

Como bandeira, quero que uma requisição repetida seja rejeitada sem repetir efeitos, para evitar autorizações e eventos duplicados.

**Por que esta prioridade**: evita duplicidade de autorizações, bloqueios e eventos para a mesma transação.

**Teste independente**: enviar requisição com combinação `rrn` + `stan` + `terminal_id` + `merchant_id` + `mti` já existente e simular corrida no índice único.

**Cenários de aceitação**:

1. **Dado** que já existe autorização aprovada com a mesma combinação `rrn` + `stan` + `terminal_id` + `merchant_id` + `mti`, **Quando** uma nova requisição chega, **Então** o sistema responde HTTP `201` com `response_code` `94`, sem `authorization_id_response`, sem chamar os serviços externos, sem gravar nova autorização e sem publicar evento.
2. **Dado** que duas requisições com a mesma chave passam pela verificação prévia simultaneamente, **Quando** a segunda inserção viola o índice único no banco, **Então** a resposta é HTTP `201` com `response_code` `94`, sem chamar novamente os serviços e sem publicar evento.
3. **Dado** que uma tentativa anterior foi recusada (não persistida), **Quando** uma nova requisição com a mesma chave chega, **Então** ela não é considerada duplicata e é processada normalmente.
4. **Dado** uma autorização original `0100` existente, **Quando** chega uma reversão `0400` com o mesmo `rrn` + `stan` + `terminal_id` + `merchant_id`, **Então** ela não é considerada duplicata da original, podendo ser processada; uma segunda reversão `0400` com a mesma chave é rejeitada com `94`.

### US5 — Falhas técnicas em serviços externos (Prioridade: P1)

Como operador do serviço, quero que falhas técnicas externas não deixem efeitos parciais, para manter consistência entre resposta, persistência e evento.

**Por que esta prioridade**: garante consistência entre resposta, persistência e evento.

**Teste independente**: fakes/mocks simulando timeout, indisponibilidade, resposta inválida e falha do SNS em cada dependência.

**Cenários de aceitação**:

1. **Dado** um timeout ou expiração de deadline em serviço externo, **Quando** a autorização é processada, **Então** o sistema responde HTTP `504` com `{"error":"dependency timeout"}`, sem gravar autorização e sem publicar evento.
2. **Dado** um serviço externo indisponível (erro de conexão ou HTTP `5xx`), **Quando** a autorização é processada, **Então** o sistema responde HTTP `503` com `{"error":"dependency unavailable"}`, sem gravar autorização e sem publicar evento.
3. **Dado** uma resposta inválida de serviço externo (HTTP `4xx` inesperado ou corpo `2xx` inválido/inesperado), **Quando** a autorização é processada, **Então** o sistema responde HTTP `502` com `{"error":"invalid dependency response"}`, sem gravar autorização e sem publicar evento.
4. **Dado** que a publicação no SNS falha após a inserção em transação, **Quando** o erro é tratado, **Então** a transação é revertida, nenhuma autorização fica gravada, nenhum evento é publicado e a resposta é HTTP `503` com `{"error":"dependency unavailable"}`.
5. **Dado** uma falha interna não mapeada (ex.: erro no banco ou no gerador de ID), **Quando** a autorização é processada, **Então** a resposta é HTTP `500` com `{"error":"internal server error"}`, sem gravar autorização e sem publicar evento.

### US6 — Limite total de 2 segundos (Prioridade: P1)

Como bandeira, quero que a autorização seja concluída em até 2 segundos e, se isso não ocorrer, receber timeout para responder ao cliente por conta própria.

**Por que esta prioridade**: o tempo de resposta é requisito não funcional obrigatório do fluxo de autorização.

**Teste independente**: fakes/mocks com atraso controlado abaixo e acima de 2 segundos, medindo o tempo total da requisição.

**Cenários de aceitação**:

1. **Dado** um processamento que conclui todas as etapas em até 2 segundos, **Quando** a autorização é processada, **Então** a resposta é enviada dentro do limite de 2 segundos.
2. **Dado** um processamento que excede o limite total de 2 segundos (ex.: chamada externa lenta), **Quando** o limite é atingido, **Então** o `authorizer-api` responde HTTP `504` com `{"error":"dependency timeout"}`, interrompe/cancela o processamento, reverte a transação se houver e não grava autorização nem publica evento; a bandeira responde ao cliente por conta própria.

### US7 — Reversão do bloqueio (MTI 0400) (Prioridade: P1)

Como bandeira, quero enviar uma reversão `0400` para desfazer o bloqueio de uma autorização original sem repetir validações de PIN e antifraude.

**Por que esta prioridade**: o MTI define o comportamento da mensagem e a reversão precisa estornar o saldo bloqueado.

**Teste independente**: payload válido com `mti=0400` e autorização original `0100` simulada; verificar ausência de chamadas de PIN/antifraude, estorno no `balances-api`, persistência e evento.

**Cenários de aceitação**:

1. **Dado** payload válido com `mti=0400`, não duplicado, e autorização original `0100` existente com o mesmo `rrn`/`stan`/`terminal_id`/`merchant_id`, **Quando** a requisição é processada, **Então** o sistema valida campos e duplicidade, consulta o `card-api`, envia ao `balances-api` os impactos `available` CREDIT e `blocked` DEBIT com `consider_blocked_balance` no DEBIT, não chama PIN nem antifraude, persiste a reversão com `mti` `0400`, publica o evento SNS contendo `mti` e responde HTTP `201` com `authorization_id_response` e `response_code` `00`.
2. **Dado** payload válido com `mti=0400` sem autorização original `0100` correspondente, **Quando** a requisição é processada, **Então** o sistema responde HTTP `201` com `response_code` `05`, sem chamar `card-api`/`balances-api`, sem persistir e sem publicar evento.
3. **Dado** `card-api` retornando `404` ou `balances-api` retornando saldo bloqueado insuficiente (`ERR0003`), **Quando** a reversão é processada, **Então** a resposta é HTTP `201` com `response_code` `05` ou `51`, respectivamente, sem persistir e sem publicar evento.
4. **Dado** uma falha técnica, timeout ou falha do SNS durante a reversão, **Quando** o fluxo é interrompido, **Então** a resposta é `504`/`503`/`502`/`500` conforme o mapeamento padrão, sem persistir nem publicar evento.

### US8 — Merchant return (MTI 0100 com processing_code 200000) (Prioridade: P1)

Como bandeira, quero que o merchant return `0100`/`200000` siga o fluxo completo de autorização, para aplicar o bloqueio e registrar o evento como qualquer autorização `0100`.

**Por que esta prioridade**: o merchant return compartilha a regra de autorização e não pode ser confundido com reversão.

**Teste independente**: payload válido com `mti=0100` e `processing_code=200000`, verificando chamadas PIN → antifraude → `card-api` → `balances-api` (bloqueio), persistência e evento.

**Cenários de aceitação**:

1. **Dado** payload válido com `mti=0100` e `processing_code=200000` não duplicado, **Quando** o PIN e o antifraude aprovam e o `balances-api` bloqueia o valor, **Então** o sistema persiste a autorização com `mti` `0100` e `processing_code` `200000`, publica o evento SNS com `mti` e responde HTTP `201` com `response_code` `00` e `authorization_id_response`.
2. **Dado** um merchant return `0100`/`200000`, **Quando** o fluxo é executado, **Então** as integrações são chamadas na mesma ordem do fluxo de autorização (PIN → antifraude → `card-api` → `balances-api` com `available` DEBIT e `blocked` CREDIT).

---

### Casos Limite

- `transaction_amount` igual a zero, negativo ou não inteiro (float/string): validação retorna HTTP `400`.
- `mti` ausente, vazio ou fora de `[0-9]{4}`: HTTP `400` com `validation failed: mti`.
- Reversão `0400` sem autorização original `0100` com o mesmo `rrn`/`stan`/`terminal_id`/`merchant_id`: `201`/`05` sem chamadas subsequentes nem efeitos.
- Campo obrigatório ausente, vazio ou com tamanho/formato fora da regra: HTTP `400` com `validation failed: <field>`.
- `balances-api` retorna HTTP `400` com `ERR0003` e `error` contendo `insuficient balance`: `201`/`51`; qualquer outro HTTP `400` ou `4xx` inesperado: `502`.
- `card-api` retorna HTTP `404`: `201`/`05`; outros `4xx`: `502`.
- Requisição duplicada detectada antes das integrações ou por violação do índice único no insert: `201`/`94`, sem novo evento.
- Falha do SNS após o insert: rollback da transação, `503`, sem autorização persistida.
- Expiração do deadline de 2s antes de qualquer etapa externa: `504`, sem chamada subsequente e sem efeitos colaterais.
- Requisição sem `x-tenant`: middleware de autenticação existente responde `401` antes do handler.
- Respostas `400`/`5xx` nunca incluem `pin_data`, `track_2_data`, `icc_emv_system_related_data`, PAN completo nem detalhes internos.

## Requisitos *(obrigatório)*

### Requisitos Funcionais

- **FR-001**: O sistema DEVE expor `POST /v1/authorizations` atrás do middleware de autenticação existente (rota não isenta), aceitando `Content-Type: application/json` com JSON em `snake_case` contendo os 20 campos obrigatórios, incluindo `mti`.
- **FR-002**: O sistema DEVE validar presença, tipo e formato/tamanho de todos os campos de entrada conforme a tabela de validação (incluindo `mti` com exatamente 4 dígitos); JSON inválido ou campo inválido DEVE retornar HTTP `400` com o corpo padronizado, sem chamar serviços externos, sem gravar autorização e sem publicar evento.
- **FR-003**: O sistema DEVE verificar a existência de autorização aprovada com a mesma combinação `rrn` + `stan` + `terminal_id` + `merchant_id` + `mti` antes de chamar os serviços externos; se existir, DEVE responder HTTP `201` com `response_code` `94`, sem `authorization_id_response` e sem efeitos colaterais.
- **FR-004**: O sistema DEVE executar o fluxo sequencialmente, parando na primeira falha ou recusa: validação → verificação de duplicidade → para `mti=0400`: localização da autorização original `0100` → `card-api` → `balances-api` (estorno); para os demais MTIs (incluindo `0100` com `processing_code=200000`): autenticação do PIN → antifraude → `card-api` → `balances-api` (bloqueio) → persistência → publicação do evento → resposta.
- **FR-005**: O sistema DEVE chamar o serviço de autenticação conforme o contrato DC2; PIN recusado (`approved: false`) DEVE resultar em HTTP `201` com `response_code` `55`, sem `authorization_id_response` e sem efeitos colaterais.
- **FR-006**: O sistema DEVE chamar o serviço de antifraude conforme o contrato DC3; risco recusado (`approved: false`) DEVE resultar em HTTP `201` com `response_code` `05`, sem `authorization_id_response` e sem efeitos colaterais.
- **FR-007**: O sistema DEVE chamar o `card-api` conforme o contrato DC4 para obter o `account_id` a partir do PAN; HTTP `404` (cartão não encontrado) DEVE resultar em HTTP `201` com `response_code` `05`, sem `authorization_id_response` e sem efeitos colaterais.
- **FR-008**: O sistema DEVE chamar o `balances-api` no endpoint `/v1/balances/accounts/entries` conforme o contrato DC7/DC8, com `account_id` UUID string obtido no `card-api`, `org_id` igual ao `x-tenant`, `processing_code` da transação, `correlation_id` UUID e valor em reais. Para autorizações, os impactos são `available` DEBIT com `consider_available_balance` e `blocked` CREDIT; para reversão `0400`, `available` CREDIT e `blocked` DEBIT com `consider_blocked_balance`. Saldo insuficiente DEVE resultar em HTTP `201` com `response_code` `51`, sem `authorization_id_response` e sem efeitos colaterais.
- **FR-009**: Na aprovação de todas as etapas (incluindo reversão aceita), o sistema DEVE gerar `authorization_id_response` com exatamente 6 caracteres `[A-Z0-9]` via `crypto/rand`, definir `response_code` `00`, criar `created_at` em UTC e persistir a autorização/reversão na tabela `authorizations` com os 20 campos de entrada (incluindo `mti`), `authorization_id_response`, `response_code` e `created_at`.
- **FR-010**: O sistema DEVE publicar um evento no tópico SNS configurado em `SNS_TOPIC_ARN` com o envelope `{event_id, event_type: "authorization.approved", event_data, event_date}` e `event_data` contendo os 20 campos (incluindo `mti`), `authorization_id_response`, `response_code`, `created_at`, `x_cid` e `x_tenant`; a publicação DEVE ocorrer dentro da transação e o commit DEVE ocorrer somente após sucesso do SNS; falha do SNS DEVE reverter a transação e resultar em HTTP `503`.
- **FR-011**: O sistema DEVE responder HTTP `201` em aprovações/reversões aceitas e recusas de negócio: na aprovação/reversão aceita com `authorization_id_response` e `response_code` `00`; nas recusas apenas com `response_code` (sem o campo `authorization_id_response`).
- **FR-012**: O sistema DEVE mapear as recusas de negócio para: PIN inválido `55`; recusa antifraude `05`; cartão não encontrado `05`; autorização original não encontrada em reversão `05`; saldo insuficiente (incluindo bloqueado insuficiente na reversão) `51`; duplicidade `94`; todas com HTTP `201`.
- **FR-013**: O sistema DEVE mapear falhas técnicas: timeout/deadline `504` com `dependency timeout`; conexão indisponível ou HTTP `5xx` `503` com `dependency unavailable`; HTTP `4xx` inesperado ou resposta `2xx` inválida/inesperada `502` com `invalid dependency response`; falha interna não mapeada `500` com `internal server error`; nenhuma dessas situações grava autorização nem publica evento.
- **FR-014**: O sistema DEVE impor deadline total fixo de 2 segundos para a requisição (validação + chamadas externas + persistência + publicação + resposta); ao expirar, DEVE cancelar o processamento em andamento via `context`, reverter transação aberta se existir, não gravar autorização nem publicar evento e responder HTTP `504` com `dependency timeout`.
- **FR-015**: O sistema DEVE propagar `x-cid` e `x-tenant` para todas as chamadas HTTP externas (headers) e para o evento (`x_cid`, `x_tenant` em `event_data`); o `mti` DEVE ser propagado aos payloads de PIN e antifraude, persistido em `authorizations.mti` e incluído em `event_data.mti`.
- **FR-016**: O sistema DEVE garantir unicidade por `UNIQUE KEY` em `(rrn, stan, terminal_id, merchant_id, mti)`; conflito de chave (MySQL erro `1062`) DEVE ser tratado como duplicidade (`201`/`94`); recusas não persistidas não bloqueiam nova tentativa; a inclusão de `mti` permite que uma reversão `0400` compartilhe `rrn`/`stan`/`terminal_id`/`merchant_id` com a autorização original `0100`.
- **FR-020**: O sistema DEVE validar `mti` como string obrigatória de exatamente 4 dígitos (`[0-9]{4}`).
- **FR-021**: Quando `mti=0400`, o sistema DEVE tratar a requisição como reversão do bloqueio: após validação e verificação de duplicidade, localizar a autorização original `0100` pelo mesmo `rrn`/`stan`/`terminal_id`/`merchant_id` (ausente → `201`/`05`, sem efeitos); consultar `card-api`; chamar `balances-api` com `available` CREDIT e `blocked` DEBIT (`consider_blocked_balance`); não chamar PIN nem antifraude; persistir e publicar evento com `mti=0400`, respondendo `201`/`00` com `authorization_id_response`.
- **FR-022**: Quando `mti=0100` e `processing_code=200000` (merchant return), o sistema DEVE executar o mesmo fluxo completo de autorização (PIN → antifraude → `card-api` → `balances-api` com bloqueio → persistência → evento → resposta), sem tratamento especial de reversão.
- **FR-023**: Para MTIs diferentes de `0400`, o sistema DEVE executar o fluxo padrão de autorização descrito neste documento.
- **FR-017**: O sistema DEVE retornar erros HTTP com corpo JSON `{"error": "..."}` usando as mensagens padronizadas: `invalid payload`, `validation failed: <field>`, `dependency timeout`, `dependency unavailable`, `invalid dependency response`, `internal server error`, sem expor detalhes internos ou valores sensíveis.
- **FR-018**: O endpoint `/health/ready` DEVE verificar MySQL e SNS por meio de `ports.HealthChecker`, respondendo `503` se qualquer dependência falhar e `200` quando todas responderem; `/health/live` permanece inalterado.
- **FR-019**: A configuração DEVE ler de variáveis de ambiente as URLs base e os timeouts por chamada das integrações, com timeout default de `500ms`; o deadline total de 2 segundos DEVE ser constante fixa no código.

### Entidades e Contratos

#### Requisição — `POST /v1/authorizations`

Headers de entrada: `Content-Type: application/json`, `x-tenant` (obrigatório pelo middleware de auth), `x-cid` (correlação, propagado quando recebido).

Corpo JSON em `snake_case`, com os 20 campos obrigatórios:

| Campo | Tipo | Obrigatório | Regra de validação |
|---|---|---|---|
| `mti` | string | sim | exatamente 4 dígitos (`[0-9]{4}`); `0400` = reversão, `0100` = autorização/merchant return |
| `pan` | string | sim | 1 a 255 caracteres, não vazio |
| `processing_code` | string | sim | exatamente 6 dígitos (`[0-9]{6}`) |
| `transaction_amount` | inteiro | sim | inteiro > 0, em centavos; não aceitar float ou string |
| `transmission_date_time` | string | sim | 10 dígitos `MMDDhhmmss` (mês 01–12, dia 01–31, hora 00–23, minuto/segundo 00–59) |
| `stan` | string | sim | exatamente 6 dígitos (`[0-9]{6}`) |
| `local_time_date` | string | sim | 10 dígitos `hhmmssMMDD` (hora 00–23, minuto/segundo 00–59, mês 01–12, dia 01–31) |
| `expiration_date` | string | sim | 4 dígitos `AAMM` (mês 01–12) |
| `mcc` | string | sim | exatamente 4 dígitos (`[0-9]{4}`) |
| `pos_entry_mode` | string | sim | exatamente 3 dígitos (`[0-9]{3}`) |
| `card_sequence_number` | string | sim | exatamente 3 dígitos (`[0-9]{3}`) |
| `pos_condition_code` | string | sim | exatamente 2 dígitos (`[0-9]{2}`) |
| `track_2_data` | string | sim | 1 a 255 caracteres, não vazio |
| `rrn` | string | sim | exatamente 12 caracteres alfanuméricos (`[A-Za-z0-9]{12}`) |
| `terminal_id` | string | sim | exatamente 8 caracteres |
| `merchant_id` | string | sim | exatamente 15 caracteres |
| `card_acceptor_name_location` | string | sim | 1 a 40 caracteres |
| `currency_code` | string | sim | exatamente 3 dígitos (`[0-9]{3}`, ISO 4217) |
| `pin_data` | string | sim | 1 a 255 caracteres, não vazio |
| `icc_emv_system_related_data` | string | sim | 1 a 4096 caracteres, não vazio |

Exemplo de requisição:

```json
{
  "mti": "0100",
  "pan": "4111111111111111",
  "processing_code": "003000",
  "transaction_amount": 1234,
  "transmission_date_time": "1227120000",
  "stan": "000123",
  "local_time_date": "1200001227",
  "expiration_date": "1230",
  "mcc": "5411",
  "pos_entry_mode": "051",
  "card_sequence_number": "001",
  "pos_condition_code": "00",
  "track_2_data": "4111111111111111=30121010000000000000",
  "rrn": "123456789012",
  "terminal_id": "TERM0001",
  "merchant_id": "MERCHANT0000001",
  "card_acceptor_name_location": "LOJA EXEMPLO SAO PAULO BR",
  "currency_code": "986",
  "pin_data": "ABCDEF0123456789",
  "icc_emv_system_related_data": "9F2608A1B2C3D4E5F607"
}
```

#### Resposta HTTP

| Situação | Status HTTP | Corpo |
|---|---|---|
| Aprovada ou reversão aceita | `201` | `{"authorization_id_response":"ABC123","response_code":"00"}` |
| Recusa de negócio (`55`, `05`, `51`, `94`) | `201` | `{"response_code":"55"}` (sem `authorization_id_response`; `05` também para original não encontrada em reversão) |
| JSON inválido | `400` | `{"error":"invalid payload"}` |
| Campo ausente/inválido | `400` | `{"error":"validation failed: <field>"}` |
| Resposta inválida de serviço externo | `502` | `{"error":"invalid dependency response"}` |
| Serviço externo indisponível / falha no SNS | `503` | `{"error":"dependency unavailable"}` |
| Timeout / deadline total excedido | `504` | `{"error":"dependency timeout"}` |
| Falha interna | `500` | `{"error":"internal server error"}` |

O campo `authorization_id_response` DEVE ser omitido nas recusas de negócio. Respostas `400` e `5xx` não incluem dados sensíveis nem detalhes internos.

#### Contrato do serviço de autenticação (DC2)

- Método/path: `POST {AUTH_SERVICE_URL}/v1/pin-authentication`.
- Headers: `Content-Type: application/json`, `x-cid`, `x-tenant`.
- Request:

```json
{
  "mti": "0100",
  "pan": "4111111111111111",
  "pin_data": "ABCDEF0123456789",
  "card_sequence_number": "001",
  "track_2_data": "4111111111111111=30121010000000000000",
  "icc_emv_system_related_data": "9F2608A1B2C3D4E5F607"
}
```

- Resposta de negócio: HTTP `200` com `{"approved": true}` (PIN válido) ou `{"approved": false}` (PIN inválido → `55`).
- Falhas técnicas: timeout → `504`; conexão indisponível ou HTTP `5xx` → `503`; HTTP `4xx` inesperado ou corpo `2xx` inválido/inesperado → `502`.

#### Contrato do serviço de antifraude (DC3)

- Método/path: `POST {ANTIFRAUD_URL}/v1/fraud-evaluations`.
- Headers: `Content-Type: application/json`, `x-cid`, `x-tenant`.
- Request:

```json
{
  "mti": "0100",
  "pan": "4111111111111111",
  "processing_code": "003000",
  "transaction_amount": 1234,
  "currency_code": "986",
  "mcc": "5411",
  "merchant_id": "MERCHANT0000001",
  "terminal_id": "TERM0001",
  "card_acceptor_name_location": "LOJA EXEMPLO SAO PAULO BR",
  "rrn": "123456789012",
  "stan": "000123",
  "transmission_date_time": "1227120000",
  "local_time_date": "1200001227",
  "pos_entry_mode": "051",
  "pos_condition_code": "00",
  "card_sequence_number": "001"
}
```

- Resposta de negócio: HTTP `200` com `{"approved": true}` (aprovado) ou `{"approved": false}` (recusa antifraude → `05`).
- Falhas técnicas: timeout → `504`; conexão indisponível ou HTTP `5xx` → `503`; HTTP `4xx` inesperado ou corpo `2xx` inválido/inesperado → `502`.

#### Contrato do card-api (DC4)

- Método/path: `POST {CARD_API_URL}/v1/cards/lookup`.
- Headers: `Content-Type: application/json`, `x-cid`, `x-tenant`.
- Request: `{"pan": "4111111111111111"}`.
- Resposta de negócio: HTTP `200` com `{"account_id": "00000000-0000-4000-8000-000000000001"}` (`account_id` string UUID canônico, minúsculo; UUID nulo/inválido é corpo `2xx` inesperado → `502`).
- Cartão não encontrado: HTTP `404` → recusa `201`/`05`, sem chamar o `balances-api`.
- Falhas técnicas: timeout → `504`; conexão indisponível ou HTTP `5xx` → `503`; HTTP `4xx` diferente de `404` ou corpo `2xx` inválido/inesperado → `502`.

#### Contrato do balances-api (DC5, DC6, DC7)

Referência: contrato real em `/home/clodoaldo/Projects/balances-api/api/openapi.yaml`, operação `processEntry` (`POST /v1/balances/accounts/entries`).

- Método/path: `POST {BALANCES_API_URL}/v1/balances/accounts/entries`.
- Headers: `Content-Type: application/json`, `x-cid`, `x-tenant`.
- Request:

```json
{
  "correlation_id": "0f4d2b1a-6c3e-4d5f-8a9b-0c1d2e3f4a5b",
  "processing_code": "003000",
  "account_id": "00000000-0000-4000-8000-000000000001",
  "org_id": "TN-12345678",
  "impacts": [
    {
      "balance": "available",
      "operation": "DEBIT",
      "amount": "12.34",
      "rules": ["consider_available_balance"]
    },
    {
      "balance": "blocked",
      "operation": "CREDIT",
      "amount": "12.34",
      "rules": []
    }
  ]
}
```

- `correlation_id`: UUID novo por requisição gerado com `github.com/google/uuid`.
- `processing_code`: o mesmo `processing_code` da transação (6 dígitos), sem mapeamento.
- `account_id`: string UUID canônico obtido no `card-api` (ex.: `00000000-0000-4000-8000-000000000001`).
- `org_id`: valor do header `x-tenant`.
- `amount`: valor em reais como string decimal com 2 casas (`transaction_amount` em centavos dividido por 100; ex.: `1234` → `"12.34"`).
- Reversão (`mti=0400`): mesmos campos, com `impacts` trocados para `available` CREDIT (sem regras) e `blocked` DEBIT com regra `consider_blocked_balance`.
- Resposta de sucesso: HTTP `200` (bloqueio/estorno confirmado; corpo não é usado para decidir aprovação).
- Saldo insuficiente: HTTP `400` com `code=ERR0003` e `error` contendo `insuficient balance` → `201`/`51`.
- Outras falhas: HTTP `400` com outro erro ou outro `4xx` → `502`; HTTP `5xx` ou conexão indisponível → `503`; timeout → `504`; corpo `2xx` inválido/inesperado → `502`.

#### Evento SNS (DC17, DC18)

- Tópico: valor de `SNS_TOPIC_ARN` (no ambiente local: `authorizer-api-sns-topic`).
- Envelope publicado (estrutura `core-sdk/pkg/aws/sns.Event`):

```json
{
  "event_id": "550e8400-e29b-41d4-a716-446655440000",
  "event_type": "authorization.approved",
  "event_data": {
    "mti": "0100",
    "pan": "4111111111111111",
    "processing_code": "003000",
    "transaction_amount": 1234,
    "transmission_date_time": "1227120000",
    "stan": "000123",
    "local_time_date": "1200001227",
    "expiration_date": "1230",
    "mcc": "5411",
    "pos_entry_mode": "051",
    "card_sequence_number": "001",
    "pos_condition_code": "00",
    "track_2_data": "4111111111111111=30121010000000000000",
    "rrn": "123456789012",
    "terminal_id": "TERM0001",
    "merchant_id": "MERCHANT0000001",
    "card_acceptor_name_location": "LOJA EXEMPLO SAO PAULO BR",
    "currency_code": "986",
    "pin_data": "ABCDEF0123456789",
    "icc_emv_system_related_data": "9F2608A1B2C3D4E5F607",
    "authorization_id_response": "ABC123",
    "response_code": "00",
    "created_at": "2026-12-27T12:00:00Z",
    "x_cid": "0f4d2b1a-6c3e-4d5f-8a9b-0c1d2e3f4a5b",
    "x_tenant": "TN-12345678"
  },
  "event_date": "2026-12-27T12:00:00Z"
}
```

- `created_at` e `event_date` em RFC3339 UTC; `event_id` é UUID gerado no momento da publicação.
- O evento contém os dados da autorização/reversão gravada (incluindo `mti`) e é publicado somente para autorizações aprovadas e reversões aceitas; o `event_type` permanece `authorization.approved` também para reversão `0400`.
- O publisher NÃO DEVE logar o payload do evento (o `sns.Publisher.Emit` do `core-sdk` loga o evento completo; ver plano).

#### Persistência — tabela `authorizations` (DC14, DC15)

DDL em `scripts/sql/init.sql` (o projeto não usa ferramenta de migração):

```sql
CREATE TABLE IF NOT EXISTS authorizations (
  id BIGINT NOT NULL AUTO_INCREMENT,
  mti CHAR(4) NOT NULL,
  pan VARCHAR(255) NOT NULL,
  processing_code CHAR(6) NOT NULL,
  transaction_amount BIGINT NOT NULL,
  transmission_date_time CHAR(10) NOT NULL,
  stan CHAR(6) NOT NULL,
  local_time_date CHAR(10) NOT NULL,
  expiration_date CHAR(4) NOT NULL,
  mcc CHAR(4) NOT NULL,
  pos_entry_mode CHAR(3) NOT NULL,
  card_sequence_number CHAR(3) NOT NULL,
  pos_condition_code CHAR(2) NOT NULL,
  track_2_data VARCHAR(255) NOT NULL,
  rrn CHAR(12) NOT NULL,
  terminal_id CHAR(8) NOT NULL,
  merchant_id CHAR(15) NOT NULL,
  card_acceptor_name_location VARCHAR(40) NOT NULL,
  currency_code CHAR(3) NOT NULL,
  pin_data VARCHAR(255) NOT NULL,
  icc_emv_system_related_data TEXT NOT NULL,
  authorization_id_response CHAR(6) NOT NULL,
  response_code CHAR(2) NOT NULL,
  created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (id),
  UNIQUE KEY uq_authorizations_duplicate (rrn, stan, terminal_id, merchant_id, mti)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
```

- Apenas autorizações aprovadas e reversões aceitas são gravadas.
- `created_at` é gravado em UTC (`DATETIME(3)`); a conexão MySQL DEVE usar `loc=UTC`.
- A chave de duplicidade é `(rrn, stan, terminal_id, merchant_id, mti)`.

#### Portas e entidades de domínio

- Entidade de domínio `Authorization` com os 20 campos de entrada (incluindo `mti`), `authorization_id_response`, `response_code`, `created_at` e valor monetário tratado com `shopspring/decimal` (sem `float64`); `DuplicateKey` inclui `mti`; helpers `IsReversal` e `OriginalKey` (MTI `0100`) apoiam o fluxo de reversão.
- Portas de entrada: `AuthorizeUseCase` (`Authorize(ctx, input) (result, error)`).
- Portas de saída: `PinAuthenticator`, `FraudEvaluator`, `CardAccountLookup`, `BalanceBlocker` (com indicação de reversão no request), `AuthorizationRepository` (verificação de duplicidade por chave incluindo `mti`, transação com insert e commit/rollback), `EventPublisher` e `HealthChecker` (existente).

#### Erros

| Situação | Status | Corpo |
|---|---|---|
| JSON inválido | `400` | `{"error":"invalid payload"}` |
| Campo obrigatório ausente ou formato/tamanho inválido | `400` | `{"error":"validation failed: <field>"}` |
| Falha interna não mapeada | `500` | `{"error":"internal server error"}` |
| Resposta inválida de serviço externo | `502` | `{"error":"invalid dependency response"}` |
| Serviço externo indisponível ou falha no SNS | `503` | `{"error":"dependency unavailable"}` |
| Timeout de serviço externo ou deadline total excedido | `504` | `{"error":"dependency timeout"}` |

Recusas de negócio não usam corpo de erro: retornam HTTP `201` com `response_code` (`55`, `05`, `51` ou `94`), sem `authorization_id_response`; em reversão `0400`, a ausência da autorização original `0100` resulta em `05`.

### Requisitos Não Funcionais

- **NFR-001**: A rota de autorização DEVE permanecer atrás do middleware `auth.InterceptorWithConfig` existente, com `x-tenant` obrigatório (health isento); requisições sem `x-tenant` recebem `401` do middleware. `x-cid` e `x-tenant` DEVEM ser propagados às integrações e ao evento.
- **NFR-002**: Dados sensíveis: os campos `pin_data`, `track_2_data` e `icc_emv_system_related_data` NUNCA DEVEM ser logados; o `pan` DEVE ser mascarado nos logs (6 primeiros + 4 últimos) quando registrado em log de negócio. O logger da rota DEVE ser configurado com `logger.InterceptorWithConfig` e `LogRequestBody=false` (o interceptor padrão do `core-sdk` loga o body cru e `redactSensitive` é no-op). O publisher SNS NÃO DEVE logar o payload do evento. Logs de negócio devem conter apenas metadados seguros (`x-cid`, `x-tenant`, `mti`, `rrn`, `stan`, `response_code`). Segredos e credenciais nunca são versionados.
- **NFR-003**: Observabilidade: o fluxo DEVE registrar spans para o caso de uso e para cada etapa (autenticação, antifraude, `card-api`, `balances-api`, persistência, evento), com atributos de negócio `mti`, `rrn`, `stan`, `terminal_id`, `merchant_id` e `response_code`; spans não podem conter PAN, PIN Block, Track 2 ou EMV/ICC. Propagação de `x-cid` e `x-tenant` nos headers das chamadas HTTP e no evento; usar o transporte instrumentado do `core-sdk` (`pkg/otel/httpclient`) para contexto de trace.
- **NFR-004**: Performance e limites: deadline total fixo de **2 segundos** por requisição, contado do recebimento até a resposta (validação + chamadas externas + persistência + publicação + resposta). Cada chamada externa tem timeout configurável, com default `500ms`, subordinado ao deadline total. Ao expirar, o processamento é cancelado via `context`, a transação é revertida, não grava autorização nem publica evento e a resposta é `504`. Não há paginação neste endpoint.
- **NFR-005**: Configuração/ambiente: reutilizar `MYSQL_*`, `SNS_TOPIC_ARN` e `AWS_*` existentes; adicionar `AUTH_SERVICE_URL`, `ANTIFRAUD_URL`, `CARD_API_URL`, `BALANCES_API_URL` (default `""`), `AUTH_SERVICE_TIMEOUT`, `ANTIFRAUD_TIMEOUT`, `CARD_API_TIMEOUT`, `BALANCES_API_TIMEOUT` (formato de duração Go, ex.: `500ms`, default `500ms`). O deadline total de 2s é constante no código. `config.New()` continua singleton `sync.Once`, com opções `With...`.
- **NFR-006**: Valores monetários no domínio DEVEM usar `shopspring/decimal` (nunca `float64` no caminho JSON→domínio). A persistência transacional usa o driver `github.com/go-sql-driver/mysql` e deve concluir a escrita antes do efeito externo conforme decisão DC19 (commit após o SNS, com rollback em falha).
- **NFR-007**: Documentação/infra: criar `api/openapi.yaml` com o contrato HTTP; atualizar `README.md`, `AGENTS.md`, `docs/specs/platform.md`, `.env.example`, `docker-compose.yaml`, `scripts/k8s/configmap.yaml`, `scripts/docker/mockserver/expectations.json` e `scripts/sql/init.sql` na mesma alteração. Diagramas de comportamento ficam neste `spec.md`; não há diagramas estruturais novos em `docs/model/`.

## Critérios de Sucesso

- **SC-001**: Para requisição válida aprovada, o sistema retorna HTTP `201` com `response_code` `00` e `authorization_id_response` `[A-Z0-9]{6}`, grava exatamente uma linha em `authorizations` e publica exatamente um evento `authorization.approved` no SNS.
- **SC-002**: Para cada recusa de negócio, o sistema retorna HTTP `201` com o `response_code` correto (`55`, `05`, `51` ou `94`), sem `authorization_id_response`, sem gravar autorização e sem publicar evento.
- **SC-003**: Todo payload inválido ou campo fora das regras de validação retorna HTTP `400` com o corpo padronizado, sem qualquer chamada externa, gravação ou evento.
- **SC-004**: Duplicidade pré-existente ou detectada por conflito de índice único retorna HTTP `201`/`94` sem novas chamadas externas, sem nova gravação e sem novo evento.
- **SC-005**: Falhas técnicas externas e falha do SNS são mapeadas para `504`/`503`/`502`/`500` conforme a tabela, sem persistência parcial nem evento.
- **SC-006**: O tempo total da requisição é limitado a 2 segundos; ao exceder, a resposta é `504` e nenhuma autorização permanece gravada nem evento é publicado.
- **SC-007**: Logs, spans, respostas de erro e payloads de log nunca expõem `pin_data`, `track_2_data`, `icc_emv_system_related_data` ou PAN completo; PAN em log de negócio aparece como 6 primeiros + 4 últimos; `x-cid` e `x-tenant` são propagados.
- **SC-008**: `gofmt -l .` sem saída, `go test ./...`, `go build ./...`, `go vet ./...` e `make arch-check` passam sem serviços externos/Docker.
- **SC-009**: `api/openapi.yaml`, documentação e arquivos de infraestrutura local listados em NFR-007 refletem o código e o schema implementados.
- **SC-010**: `mti` ausente ou fora de `[0-9]{4}` retorna HTTP `400` com `validation failed: mti`; `mti` é persistido em `authorizations`, incluído em `event_data` e enviado nos payloads de PIN e antifraude.
- **SC-011**: Reversão `0400` com autorização original `0100` existente não chama PIN nem antifraude, estorna `available` CREDIT / `blocked` DEBIT no `balances-api`, persiste e publica evento com `mti=0400` e responde `201`/`00` com `authorization_id_response`; sem original responde `201`/`05` sem efeitos; uma chave `(rrn, stan, terminal_id, merchant_id)` pode coexistir entre original `0100` e reversão `0400`.
- **SC-012**: Merchant return `mti=0100` com `processing_code=200000` executa o fluxo completo de autorização (PIN → antifraude → `card-api` → `balances-api` bloqueio), persiste e publica evento com `mti=0100` e `processing_code=200000`.

## Diagramas

### Fluxo principal e tratamento de falhas — FR-004, FR-005, FR-006, FR-007, FR-008, FR-009, FR-010, FR-011, FR-014, FR-015

```mermaid
sequenceDiagram
    autonumber
    participant B as Bandeira
    participant H as Handler HTTP
    participant U as Caso de uso
    participant AU as Autenticação
    participant AF as Antifraude
    participant C as card-api
    participant BAL as balances-api
    participant DB as MySQL
    participant S as Tópico SNS

    B->>H: POST /v1/authorizations (JSON, x-tenant, x-cid)
    H->>H: Deadline total 2s + bind + validação
    alt JSON/campo inválido
        H-->>B: 400 {"error":"..."}
    else payload válido
        H->>U: Authorize(ctx, input, headers)
        U->>DB: Existe duplicidade? (rrn+stan+terminal_id+merchant_id+mti)
        alt duplicada
            U-->>H: Recusa 94
            H-->>B: 201 {"response_code":"94"}
        else não duplicada
            alt mti = 0400 (reversão)
                U->>DB: Existe original 0100 com mesmo rrn+stan+terminal_id+merchant_id?
                alt original ausente
                    U-->>H: Recusa 05
                    H-->>B: 201 {"response_code":"05"}
                else original encontrada
                    U->>C: POST /v1/cards/lookup {pan}
                    U->>BAL: POST /v1/balances/accounts/entries (available CREDIT / blocked DEBIT)
                    Note over U,AF: PIN e antifraude não são chamados na reversão
                end
            else mti diferente de 0400 (inclui 0100/200000)
                U->>AU: POST /v1/pin-authentication
                alt PIN recusado
                    AU-->>U: approved=false
                    U-->>H: Recusa 55
                    H-->>B: 201 {"response_code":"55"}
                else PIN aprovado
                    U->>AF: POST /v1/fraud-evaluations
                    alt antifraude recusa
                        AF-->>U: approved=false
                        U-->>H: Recusa 05
                        H-->>B: 201 {"response_code":"05"}
                    else antifraude aprova
                        U->>C: POST /v1/cards/lookup {pan}
                        alt cartão não encontrado
                            C-->>U: 404
                            U-->>H: Recusa 05
                            H-->>B: 201 {"response_code":"05"}
                        else account_id obtido
                            U->>BAL: POST /v1/balances/accounts/entries (available DEBIT / blocked CREDIT)
                            alt saldo insuficiente
                                BAL-->>U: 400 ERR0003 insuficient balance
                                U-->>H: Recusa 51
                                H-->>B: 201 {"response_code":"51"}
                            else bloqueio confirmado
                                BAL-->>U: 200
                            end
                        end
                    end
                end
            end
            alt fluxo aprovado (autorização ou reversão)
                U->>U: Gerar authorization_id_response e response_code 00
                U->>DB: BEGIN; INSERT authorizations (com mti)
                U->>S: Publish event authorization.approved (mti, x_cid, x_tenant)
                alt SNS falha ou deadline expira
                    U->>DB: ROLLBACK
                    U-->>H: Erro 503/504
                    H-->>B: 503/504 {"error":"..."}
                else SNS confirma
                    U->>DB: COMMIT
                    U-->>H: Aprovada com ID e 00
                    H-->>B: 201 {"authorization_id_response":"...","response_code":"00"}
                end
            end
        end
    end
```

### Mapa de decisões e respostas — FR-012, FR-013, FR-016, FR-017

```mermaid
flowchart TD
    A[Requisição POST /v1/authorizations] --> V{Payload válido?}
    V -- não --> E400[HTTP 400 error]
    V -- sim --> D{Duplicidade?}
    D -- sim --> R94[HTTP 201 response_code 94]
    D -- não --> M{MTI?}
    M -- '0400' --> R[Reversão: original 0100 + card-api + balances-api estorno; sem PIN/antifraude]
    M -- outros (inclui '0100'/200000) --> F[Fluxo PIN / antifraude / card-api / balances-api bloqueio]
    R -- original ausente/cartão 404 --> R201[HTTP 201 response_code 05]
    R -- recusa de negócio --> R201
    R -- falha técnica --> E5xx[HTTP 502/503/504/500 error]
    F -- recusa de negócio --> R201[HTTP 201 response_code 55/05/51]
    F -- falha técnica --> E5xx[HTTP 502/503/504/500 error]
    R -- sucesso --> P[Persistir + publicar SNS + commit]
    F -- aprovado --> P[Persistir + publicar SNS + commit]
    P -- SNS falha --> E503[HTTP 503 error]
    P -- sucesso --> R00[HTTP 201 response_code 00 + authorization_id_response]
    V -- deadline 2s excedido --> E504[HTTP 504 error]
    R -- deadline 2s excedido --> E504
    F -- deadline 2s excedido --> E504
    P -- deadline 2s excedido --> E504
```

## Decisões Complementares da Revisão MTI (DC21–DC25)

| # | Decisão |
|---|---|
| DC21 | `mti` é obrigatório e validado por `^[0-9]{4}$`; `0400` identifica reversão do bloqueio e qualquer outro MTI (incluindo `0100` e merchant return `0100` com `processing_code` `200000`) segue o fluxo padrão de autorização. |
| DC22 | `mti` é persistido em `authorizations.mti`, incluído em `event_data.mti` e faz parte da chave única `(rrn, stan, terminal_id, merchant_id, mti)`, permitindo que a reversão `0400` compartilhe `rrn`/`stan`/`terminal_id`/`merchant_id` com a autorização original `0100`; o `event_type` permanece `authorization.approved`. |
| DC23 | Reversão `0400`: após a checagem de duplicidade, o sistema localiza a autorização original `0100` pelo mesmo `rrn`/`stan`/`terminal_id`/`merchant_id` (ausente → `201`/`05`, sem efeitos); consulta o `card-api` com o PAN da requisição; estorna no `balances-api` com `available` CREDIT (sem regras) e `blocked` DEBIT com `consider_blocked_balance`; não chama PIN nem antifraude; persiste a reversão, publica o evento com `mti=0400` e responde `201`/`00` com novo `authorization_id_response`. |
| DC24 | Merchant return (`mti=0100` com `processing_code=200000`) executa exatamente o mesmo fluxo completo de autorização: PIN → antifraude → `card-api` → `balances-api` (bloqueio `available` DEBIT/`blocked` CREDIT) → persistência → evento → resposta. |
| DC25 | O `mti` é enviado nos payloads de PIN e antifraude; `card-api` permanece inalterado; `balances-api` recebe os impactos de estorno na reversão; OpenAPI, MockServer, documentação e DDL são atualizados na mesma alteração. |

## Decisões Adotadas na Revisão

1. **Ator e escopo**: bandeira envia a requisição; escopo cobre autorização e reversão de bloqueio por MTI `0400`, com clearing, captura, cancelamento e consulta fora (D1, D2; revisão MTI 2026-12-29).
2. **Sucesso**: aprovação ou reversão aceita gravada, evento publicado e HTTP `201`/`00`; sem métrica quantitativa adicional (D3).
3. **Validação**: presença + formatos/tamanhos definidos na tabela de validação, incluindo `mti` obrigatório `[0-9]{4}` (D5, DC12).
4. **Ordem das integrações**: para `mti` diferente de `0400` (incluindo merchant return `0100`/`200000`): PIN → antifraude → `card-api` → `balances-api` (bloqueio); para `0400`: original `0100` → `card-api` → `balances-api` (estorno), sem PIN/antifraude (D6, DC5, DC21).
5. **Sem efeitos parciais**: falha ou recusa em qualquer etapa para o fluxo sem gravar autorização nem publicar evento (D7).
6. **Respostas de negócio e erro**: `201` para aprovada/recusa de negócio com `response_code`, `400` para validação e `5xx` para falha técnica/interna (D8, D17, DC9, DC10).
7. **Duplicidade**: chave `rrn` + `stan` + `terminal_id` + `merchant_id` + `mti`, índice único, `201`/`94` sem `authorization_id_response` (D9, D17, DC11, DC22).
8. **Contrato HTTP**: `POST /v1/authorizations`, JSON `snake_case`, `transaction_amount` inteiro em centavos e `authorization_id_response`/`response_code` apenas na resposta (D10, D11, D12, D13).
9. **Serviços externos**: contratos REST/JSON mínimos definidos para autenticação, antifraude, `card-api` e `balances-api` (D14, DC2, DC3, DC4, DC7, DC8).
10. **Persistência e evento**: tabela `authorizations` com 20 campos (incluindo `mti`) + `authorization_id_response` + `response_code` + `created_at`, somente aprovadas/reversões aceitas; evento SNS completo no tópico configurado, com `mti` em `event_data` (D15, D16, DC14, DC17, DC18, DC22).
11. **Dados sensíveis e observabilidade**: persistir campos recebidos, nunca logar `pin_data`/`track_2_data`/`icc_emv_system_related_data`, mascarar PAN em logs (6+4), spans por etapa com atributos seguros e propagação de `x-cid`/`x-tenant` (D18, D19, DC16, DC17).
12. **Timeout**: deadline total fixo de 2s (validação + chamadas + persistência + publicação + resposta), timeouts por chamada configuráveis com default `500ms`; estouro → `504`, cancelamento e rollback sem persistir/publicar (D25–D28, DC13).
13. **`authorization_id_response`**: gerado pelo `authorizer-api` como `[A-Z0-9]{6}` com `crypto/rand` (DC1).
14. **Transação e SNS**: insert em transação MySQL, publicação no SNS e commit somente após sucesso do SNS; falha do SNS faz rollback e responde `503` (DC19, resolução explícita do conflito com o princípio V da constituição).
15. **Configuração e infraestrutura**: URLs base + timeouts em duração Go com defaults definidos; DDL em `scripts/sql/init.sql`; readiness com MySQL e SNS; atualização da infra local, MockServer, OpenAPI e documentação (DC13–DC15, DC20).
16. **MTI e reversão (revisão 2026-12-29)**: `mti` obrigatório (`[0-9]{4}`) e incluído na chave de duplicidade; `0400` é reversão do bloqueio (localiza original `0100`, estorna `available` CREDIT / `blocked` DEBIT, não chama PIN/antifraude, original ausente → `05`); `0100` com `processing_code=200000` (merchant return) segue o fluxo padrão de autorização; `mti` é persistido, propagado a PIN/antifraude e incluído no `event_data` do SNS, mantendo `event_type: authorization.approved` (DC21–DC25).
