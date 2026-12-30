# Especificação da Funcionalidade: Autorização de Transação — `github.com/clodoaldomarques/authorizer-api`

**Branch da funcionalidade**: `001-autorizacao-de-transacao`

**Criado**: 2026-12-27

**Última revisão**: 2026-12-29

**Repo**: `github.com/clodoaldomarques/authorizer-api`

**Status**: Implementada e verificada — revisão UUIDv5/MTI de 2026-12-29 (`go test ./...`, `go build ./...`, `go vet ./...`, `make arch-check` e `gofmt -l .` verdes)

**Entrada**: `docs/plan/001-autorizacao-de-transacao/refinement.md`; `docs/specs/constitution.md`; `docs/specs/platform.md`; `docs/stories/001-autorizacao-de-transacao.md`; `docs/specs/README.md`; `go.mod`; `config/config.go`; `cmd/main.go`; `internal/adapters/inbound/http/server/server.go`; `scripts/sql/init.sql`; contrato externo `/home/clodoaldo/Projects/balances-api/api/openapi.yaml` (referenciado nas decisões complementares).

> **Escopo**: esta spec cobre o recebimento, validação, cálculo do `authorization_id` UUIDv5 determinístico, verificação de duplicidade, orquestração das integrações, persistência e publicação do evento de uma autorização de transação, incluindo a resposta à bandeira com o `mti` de resposta derivado, dentro do limite total de 2 segundos. Todo MTI aceito (`^0[0-9]{3}$`), incluindo `0400` e o merchant return `0100`/`200000`, segue o fluxo padrão único de autorização. A reversão `0400` não é tratada pelo `authorizer-api`; fica fora do escopo desta API. Não cobre clearing, captura, cancelamento, consulta de autorizações, cadastro de cartões/lojistas/terminais nem interface visual. O plano está em [`plan.md`](plan.md) e as tarefas em [`tasks.md`](tasks.md).

## Contexto e Escopo

### Finalidade

A bandeira envia uma requisição completa de autorização em JSON para o `authorizer-api`. O serviço valida os 20 campos obrigatórios (incluindo `mti` no formato `^0[0-9]{3}$`), calcula o `authorization_id` UUIDv5 determinístico a partir dos 9 campos canônicos (`mti`, `processing_code`, `transaction_amount`, `transmission_date_time`, `stan`, `card_sequence_number`, `terminal_id`, `merchant_id` e `rrn`), verifica se já existe autorização com esse `authorization_id`, autentica o PIN, avalia o risco antifraude, obtém o `account_id` no `card-api`, bloqueia o valor no `balances-api`, grava a autorização aprovada na tabela `authorizations`, publica o evento no tópico SNS configurado e responde HTTP `201` com o `mti` de resposta derivado, `authorization_id_response` (apenas na aprovação) e `response_code`. Todo MTI aceito, incluindo `0400` e o merchant return `0100`/`200000`, é tratado de forma independente pelo mesmo fluxo padrão; não há busca de autorização original nem estorno de reversão no `authorizer-api`.

Resultado esperado: uma autorização aprovada é gravada na base com `authorization_id` UUIDv5, gera exatamente um evento no tópico SNS contendo `authorization_id` e `mti` do request em `event_data`, e retorna HTTP `201` com `mti` de resposta (ex.: `0100` → `0110`), `authorization_id_response` de 6 caracteres e `response_code` `00`, tudo concluído em até 2 segundos. Recusas de negócio retornam HTTP `201` com o `mti` de resposta derivado e o `response_code` correspondente, sem `authorization_id_response` e sem efeitos colaterais. Falhas de validação retornam `400`; falhas técnicas e timeout retornam `5xx`, também sem gravar autorização nem publicar evento e sem `mti` no corpo de erro.

### Fronteiras do sistema

```mermaid
flowchart LR
    B[Bandeira] -->|POST /v1/authorizations| A[authorizer-api]
    A -->|"PIN Block + mti"| AU[Serviço de autenticação]
    A -->|"requisição da transação + mti"| AF[Serviço de antifraude]
    A -->|"PAN"| C[card-api]
    A -->|"lançamento de bloqueio"| BAL[balances-api]
    A -->|"autorização aprovada (authorization_id UUIDv5)"| DB[(MySQL: authorizations)]
    A -->|"evento authorization.approved"| T[Tópico SNS]
```

### Responsabilidades

- Expor `POST /v1/authorizations` atrás do middleware de autenticação existente (`x-tenant` obrigatório).
- Validar presença, formatos e tamanhos dos 20 campos de entrada, incluindo `mti` (`^0[0-9]{3}$`).
- Calcular o `authorization_id` UUIDv5 determinístico (namespace fixo + JSON canônico compacto de 9 campos) e rejeitar requisições duplicadas pelo `authorization_id` já existente, inclusive em conflito de índice `UNIQUE` no insert (MySQL `1062`).
- Orquestrar sequencialmente as integrações para todo MTI aceito: `autenticação do PIN` → `antifraude` → `card-api` → `balances-api` (bloqueio `available` DEBIT/`blocked` CREDIT).
- Gerar o `authorization_id_response` (`[A-Z0-9]{6}`, `crypto/rand`) somente na aprovação e derivar o `mti` de resposta (`1` + 3 últimos dígitos do request) em todo HTTP `201`.
- Persistir a autorização aprovada em transação MySQL (incluindo `authorization_id`) e publicar o evento SNS antes do commit.
- Responder à bandeira dentro do deadline total de 2 segundos, sem expor o `authorization_id` no JSON de resposta HTTP.
- Propagar `x-cid` e `x-tenant`, registrar spans/logs sem dados sensíveis e expor readiness de MySQL e SNS.
- Não tratar reversão `0400`: remover busca de autorização original, estorno no `balances-api` e artefatos correlatos do `authorizer-api`.

### Fora do escopo

- Processamento do clearing (a movimentação definitiva do valor bloqueado ocorre no clearing).
- Reversão `0400` (localização da autorização original, estorno no `balances-api` e conciliação): será tratada futuramente por um worker consumidor do evento de autorização, fora do escopo desta API.
- Tratamento diferenciado de merchant return (`0100`/`200000`): segue o fluxo padrão único de autorização.
- Captura, estorno, cancelamento e consulta de autorizações.
- Idempotência com reaproveitamento da autorização existente (duplicatas pelo `authorization_id` UUIDv5 são rejeitadas com `response_code` `94`).
- Interface visual/UI e cadastro de lojistas, terminais ou cartões.
- Integração real com emissor; o `authorization_id_response` é gerado pelo próprio `authorizer-api` (`[A-Z0-9]{6}`, `crypto/rand`) e difere do `authorization_id` UUIDv5 técnico.

### Atores e sistemas participantes

| Nome | Tipo | Papel |
|---|---|---|
| Bandeira | Ator externo | Envia a requisição de autorização em JSON e recebe a resposta HTTP. |
| authorizer-api | Serviço (este repositório) | Valida os campos, calcula o `authorization_id` UUIDv5, verifica duplicidade, orquestra integrações, gera o ID de aprovação, persiste a autorização, publica o evento e responde à bandeira. |
| Serviço de autenticação | Sistema externo | Valida o PIN Block enviado pelo `authorizer-api` (payload inclui `mti`). |
| Serviço de antifraude | Sistema externo | Avalia o risco da transação (payload inclui `mti`). |
| card-api | Sistema externo | Recupera o `account_id` a partir do PAN. |
| balances-api | Sistema externo | Aplica o lançamento de bloqueio (transferência `available` → `blocked`) na conta. |
| MySQL | Banco de dados | Armazena as autorizações aprovadas na tabela `authorizations`, com `authorization_id` único. |
| Tópico SNS de autorização | Mensageria | Recebe o evento `authorization.approved` publicado pelo `authorizer-api`. |
| Gateway/autenticação | Infraestrutura | Injeta `x-tenant`; o middleware do `core-sdk` exige o header nas rotas não isentas. |

### Glossário

| Termo | Significado neste projeto |
|---|---|
| Autorização | Requisição de aprovação de transação enviada pela bandeira. |
| MTI | Message Type Indicator com 4 dígitos começando por `0` (`^0[0-9]{3}$`), ex.: `0100`, `0200`, `0400`; não há tratamento especial por valor nesta API. |
| MTI de resposta | MTI derivado do request como `"1"` + os 3 últimos dígitos (`0100` → `0110`, `0200` → `0210`, `0400` → `0410`), presente em todo HTTP `201`. |
| `authorization_id` | Chave técnica UUIDv5 determinística calculada a partir dos 9 campos canônicos; persistida com índice `UNIQUE` e incluída em `event_data.authorization_id`; não aparece na resposta HTTP. |
| `authorization_id_response` | Código de aprovação de 6 caracteres `[A-Z0-9]` gerado com `crypto/rand`; aparece na resposta de aprovação e em `event_data`, omitido nas recusas de negócio. |
| Reversão (`0400`) | Fora do escopo do `authorizer-api`; uma requisição com MTI `0400` segue o fluxo padrão de autorização e a reversão futura será tratada por um worker consumidor do evento. |
| Merchant return (`0100`/`200000`) | Devolução comercial identificada por `mti=0100` e `processing_code=200000`; segue o mesmo fluxo completo de autorização, sem branch específico. |
| PAN | Primary Account Number; número do cartão ou token de rede. |
| PIN Block (`pin_data`) | Bloco criptografado da senha digitada no terminal. |
| Track 2 (`track_2_data`) | Dados equivalentes à trilha magnética 2. |
| ICC/EMV (`icc_emv_system_related_data`) | Dados TLV do chip/contactless, incluindo ARQC, ATC e TVR. |
| RRN | Retrieval Reference Number; código alfanumérico de 12 posições para conciliação; obrigatório e participa do UUIDv5. |
| STAN | System Trace Audit Number; número sequencial da transação; participa do UUIDv5. |
| MCC | Merchant Category Code; ramo de atividade do lojista. |
| Processing Code | Código de 6 dígitos que identifica o tipo da transação. |
| POS Entry Mode | Modo de captura dos dados do cartão. |
| Card Sequence Number | Número de sequência do aplicativo no chip EMV; participa do UUIDv5. |
| POS Condition Code | Código do ambiente da venda. |
| `response_code` | Código de 2 dígitos do resultado: `00`, `05`, `51`, `55`, `94`. |
| `correlation_id` | UUID enviado ao `balances-api` no lançamento. |
| Deadline total | Limite de 2 segundos contados do recebimento da requisição até a resposta ao cliente. |
| Duplicidade | Existência prévia de autorização aprovada com o mesmo `authorization_id` UUIDv5. |

## Cenários de Usuário e Testes *(obrigatório)*

### US1 — Autorização aprovada (Prioridade: P1)

Como bandeira, quero enviar uma autorização válida, para que o sistema aprove, registre e publique o evento.

**Por que esta prioridade**: é o fluxo principal da funcionalidade.

**Teste independente**: `POST /v1/authorizations` com payload válido e fakes/mocks retornando aprovação em PIN, antifraude, `card-api` e `balances-api`, verificando persistência com `authorization_id` UUIDv5, evento e resposta com `mti` derivado.

**Cenários de aceitação**:

1. **Dado** uma requisição válida e não duplicada, **Quando** o PIN é válido, o antifraude aprova, o `card-api` retorna `account_id` e o `balances-api` confirma o bloqueio, **Então** o sistema grava a autorização em `authorizations` incluindo o `authorization_id` UUIDv5, publica o evento `authorization.approved` no tópico SNS com `authorization_id` e `mti` do request em `event_data`, e responde HTTP `201` com `mti` de resposta derivado, `response_code` `00` e `authorization_id_response` de 6 caracteres, tudo em até 2 segundos.
2. **Dado** uma requisição válida, **Quando** o fluxo é executado, **Então** as integrações são chamadas na ordem autenticação do PIN → antifraude → `card-api` → `balances-api`.
3. **Dado** uma requisição com `mti=0100`, **Quando** aprovada, **Então** a resposta HTTP contém `mti="0110"`, `authorization_id_response` e `response_code="00"`, o evento contém `event_data.mti="0100"` e `event_data.authorization_id` igual ao UUIDv5 persistido, e o campo `authorization_id` não aparece no corpo da resposta HTTP.
4. **Dado** uma aprovação, **Quando** o `authorization_id_response` é gerado, **Então** ele atende `[A-Z0-9]{6}`.
5. **Dado** uma aprovação, **Quando** o lançamento é enviado ao `balances-api`, **Então** o body contém `correlation_id` UUID, `processing_code` da transação, `account_id` UUID string obtido no `card-api`, `org_id` igual ao `x-tenant`, impactos `available` DEBIT com `consider_available_balance` e `blocked` CREDIT, e valor decimal em reais convertido de `transaction_amount` (ex.: `1234` → `"12.34"`).

### US2 — Recusas de negócio (Prioridade: P1)

Como bandeira, quero receber o `response_code` correspondente quando a autorização for recusada, para tratar a recusa no cliente.

**Por que esta prioridade**: cobre as recusas do contrato da bandeira.

**Teste independente**: payloads válidos com fakes/mocks retornando recusa em cada etapa separadamente, verificando o `mti` de resposta presente em todo HTTP `201`.

**Cenários de aceitação**:

1. **Dado** um PIN inválido, **Quando** a autorização é processada, **Então** a resposta é HTTP `201` com `mti` de resposta derivado, `response_code` `55`, sem `authorization_id_response`, sem gravar autorização e sem publicar evento.
2. **Dado** uma recusa do antifraude, **Quando** a autorização é processada, **Então** a resposta é HTTP `201` com `mti` de resposta derivado, `response_code` `05`, sem `authorization_id_response`, sem gravar autorização e sem publicar evento.
3. **Dado** `card-api` respondendo HTTP `404` (cartão não encontrado), **Quando** a autorização é processada, **Então** a resposta é HTTP `201` com `mti` de resposta derivado, `response_code` `05`, sem `authorization_id_response`, sem gravar autorização e sem publicar evento.
4. **Dado** saldo insuficiente no `balances-api` (HTTP `400`, `code=ERR0003`, `error` contendo `insuficient balance`), **Quando** a autorização é processada, **Então** a resposta é HTTP `201` com `mti` de resposta derivado, `response_code` `51`, sem `authorization_id_response`, sem gravar autorização e sem publicar evento.

### US3 — Validação de campos (Prioridade: P1)

Como bandeira, quero que requisições inválidas sejam rejeitadas antes das integrações, para evitar efeitos colaterais com dados inválidos.

**Por que esta prioridade**: evita chamadas e persistência com dados inválidos.

**Teste independente**: payloads com JSON inválido, campo ausente e campo com formato/tamanho inválido, incluindo `mti` fora de `^0[0-9]{3}$`.

**Cenários de aceitação**:

1. **Dado** um payload com JSON inválido, **Quando** a requisição chega ao endpoint, **Então** o sistema responde HTTP `400` com `{"error":"invalid payload"}`, sem chamar serviços, sem gravar autorização e sem publicar evento.
2. **Dado** um payload com campo obrigatório ausente ou formato/tamanho inválido entre os 20 campos, **Quando** a requisição chega ao endpoint, **Então** o sistema responde HTTP `400` com `{"error":"validation failed: <field>"}`, não chama autenticação, antifraude, `card-api` nem `balances-api`, não grava autorização e não publica evento.
3. **Dado** `mti` ausente, vazio, com menos/mais de 4 dígitos, com caractere não numérico ou não começando por `0` (ex.: `1100`), **Quando** a requisição chega, **Então** o sistema responde HTTP `400` com `{"error":"validation failed: mti"}` e não executa o fluxo.

### US4 — Rejeição de duplicata (Prioridade: P2)

Como bandeira, quero que uma requisição repetida seja rejeitada sem repetir efeitos, para evitar autorizações e eventos duplicados.

**Por que esta prioridade**: evita duplicidade de autorizações, bloqueios e eventos para a mesma transação.

**Teste independente**: enviar requisição cujo `authorization_id` UUIDv5 já exista e simular corrida no índice único da coluna `authorization_id`.

**Cenários de aceitação**:

1. **Dado** que já existe autorização aprovada com o mesmo `authorization_id` UUIDv5 (mesmos `mti`, `processing_code`, `transaction_amount`, `transmission_date_time`, `stan`, `card_sequence_number`, `terminal_id`, `merchant_id` e `rrn`), **Quando** uma nova requisição chega, **Então** o sistema responde HTTP `201` com `mti` de resposta derivado, `response_code` `94` e sem `authorization_id_response`, sem chamar os serviços externos, sem gravar nova autorização e sem publicar evento.
2. **Dado** que a checagem prévia não encontrou o `authorization_id`, mas o insert falha por conflito do índice único (MySQL `1062`), **Quando** a transação é revertida, **Então** a resposta é HTTP `201` com `mti` de resposta derivado, `response_code` `94` e sem `authorization_id_response`, sem evento publicado.
3. **Dado** que uma tentativa anterior foi recusada (não persistida), **Quando** uma nova requisição com o mesmo `authorization_id` chega, **Então** ela não é considerada duplicata e é processada normalmente.
4. **Dado** que apenas `pan` ou outros campos fora dos 9 campos canônicos mudam, mas os 9 campos do UUIDv5 são iguais, **Quando** a requisição é processada, **Então** o `authorization_id` é o mesmo e a requisição é tratada como duplicata (`201`/`94`).

### US5 — Falhas técnicas em serviços externos (Prioridade: P1)

Como operador do serviço, quero que falhas técnicas externas não deixem efeitos parciais, para manter consistência entre resposta, persistência e evento.

**Por que esta prioridade**: garante consistência entre resposta, persistência e evento.

**Teste independente**: fakes/mocks simulando timeout, indisponibilidade, resposta inválida e falha do SNS em cada dependência.

**Cenários de aceitação**:

1. **Dado** um timeout ou expiração de deadline em serviço externo, **Quando** a autorização é processada, **Então** o sistema responde HTTP `504` com `{"error":"dependency timeout"}`, sem `mti`, sem gravar autorização e sem publicar evento.
2. **Dado** um serviço externo indisponível (erro de conexão ou HTTP `5xx`), **Quando** a autorização é processada, **Então** o sistema responde HTTP `503` com `{"error":"dependency unavailable"}`, sem `mti`, sem gravar autorização e sem publicar evento.
3. **Dado** uma resposta inválida de serviço externo (HTTP `4xx` inesperado ou corpo `2xx` inválido/inesperado), **Quando** a autorização é processada, **Então** o sistema responde HTTP `502` com `{"error":"invalid dependency response"}`, sem `mti`, sem gravar autorização e sem publicar evento.
4. **Dado** que a publicação no SNS falha após a inserção em transação, **Quando** o erro é tratado, **Então** a transação é revertida, nenhuma autorização fica gravada, nenhum evento é publicado e a resposta é HTTP `503` com `{"error":"dependency unavailable"}`.
5. **Dado** uma falha interna não mapeada (ex.: erro no banco ou no gerador de ID), **Quando** a autorização é processada, **Então** a resposta é HTTP `500` com `{"error":"internal server error"}`, sem `mti`, sem gravar autorização e sem publicar evento.

### US6 — Limite total de 2 segundos (Prioridade: P1)

Como bandeira, quero que a autorização seja concluída em até 2 segundos e, se isso não ocorrer, receber timeout para responder ao cliente por conta própria.

**Por que esta prioridade**: o tempo de resposta é requisito não funcional obrigatório do fluxo de autorização.

**Teste independente**: fakes/mocks com atraso controlado abaixo e acima de 2 segundos, medindo o tempo total da requisição.

**Cenários de aceitação**:

1. **Dado** um processamento que conclui todas as etapas em até 2 segundos, **Quando** a autorização é processada, **Então** a resposta é enviada dentro do limite de 2 segundos.
2. **Dado** um processamento que excede o limite total de 2 segundos (ex.: chamada externa lenta), **Quando** o limite é atingido, **Então** o `authorizer-api` responde HTTP `504` com `{"error":"dependency timeout"}`, sem `mti`, interrompe/cancela o processamento, reverte a transação se houver e não grava autorização nem publica evento; a bandeira responde ao cliente por conta própria.

### US7 — `authorization_id` UUIDv5 determinístico (Prioridade: P1)

Como operador do serviço, quero que a unicidade da autorização seja representada por um UUIDv5 determinístico calculado a partir dos dados da transação, substituindo a struct `DuplicateKey` e a chave composta.

**Por que esta prioridade**: elimina a chave composta e torna a detecção de duplicidade determinística e única por `authorization_id`.

**Teste independente**: calcular o UUIDv5 com o namespace fixo e o JSON canônico de 9 campos, enviar a mesma combinação duas vezes e verificar persistência, evento e resposta `201`/`94`.

**Cenários de aceitação**:

1. **Dado** um payload válido, **Quando** o `authorization_id` UUIDv5 é calculado, **Então** ele usa o namespace `fb28686a-3a0a-54e7-99e6-4ae20c3bce32` e o JSON canônico compacto dos 9 campos na ordem definida, é persistido em `authorizations.authorization_id` com índice `UNIQUE` e enviado em `event_data.authorization_id`; a resposta HTTP não contém `authorization_id`.
2. **Dado** duas requisições com os mesmos 9 campos canônicos, **Quando** o UUIDv5 é recalculado, **Então** o `authorization_id` é idêntico; alterar qualquer um dos 9 campos gera outro UUID.
3. **Dado** que apenas `pan` ou outros campos fora dos 9 canônicos mudam, **Quando** o UUIDv5 é recalculado, **Então** o `authorization_id` permanece o mesmo.

### US8 — MTI de resposta e fluxo único de autorização (Prioridade: P1)

Como bandeira, quero receber o MTI de resposta derivado do meu MTI de requisição e que todo MTI aceito siga o mesmo fluxo de autorização, sem tratamento de reversão nesta API.

**Por que esta prioridade**: alinha a resposta ao padrão ISO 8583 e remove do `authorizer-api` a responsabilidade de reversão.

**Teste independente**: payloads válidos com `mti` `0100`, `0200`, `0400` e `0100`/`200000`, verificando `mti` de resposta e ordem das integrações; payload com `mti` fora de `^0[0-9]{3}$`.

**Cenários de aceitação**:

1. **Dado** um `mti` de requisição começando por `0` (`0100`, `0200`, `0400`), **Quando** a resposta HTTP é `201` (aprovação, recusa ou duplicidade), **Então** o campo `mti` da resposta é `1` + os 3 últimos dígitos (`0110`, `0210`, `0410`); respostas de erro `400`/`502`/`503`/`504`/`500` não incluem `mti`.
2. **Dado** um payload válido com `mti=0400`, **Quando** processado, **Então** ele segue o fluxo padrão de autorização (PIN → antifraude → `card-api` → `balances-api` com bloqueio), sem busca de autorização original, sem estorno e sem branch de reversão; se aprovado, persiste com `mti=0400`, publica evento com `event_data.mti=0400` e responde `201`/`00` com `mti="0410"`.
3. **Dado** um payload válido com `mti=0100` e `processing_code=200000` (merchant return), **Quando** processado, **Então** ele segue o mesmo fluxo padrão, sem tratamento especial, e responde com `mti="0110"`.
4. **Dado** `mti` fora de `^0[0-9]{3}$` (ex.: `1100`), **Quando** a requisição chega, **Então** o sistema responde HTTP `400` com `{"error":"validation failed: mti"}`.

---

### Casos Limite

- `transaction_amount` igual a zero, negativo ou não inteiro (float/string): validação retorna HTTP `400` com `validation failed: transaction_amount`.
- `mti` ausente, vazio ou fora de `^0[0-9]{3}$` (incluindo `1100`): HTTP `400` com `validation failed: mti`.
- `authorization_id` UUIDv5 idêntico para os mesmos 9 campos canônicos; alterar `pan` ou outro campo fora dos 9 não altera o UUID; alterar qualquer um dos 9 altera o UUID.
- Requisição com `mti=0400` sem autorização original: segue o fluxo padrão de autorização normalmente, como qualquer outro MTI aceito; não há consulta à original nem estorno.
- Requisição com `mti=0100` e `processing_code=200000` (merchant return): segue o fluxo padrão único, sem branch específico.
- Campo obrigatório ausente, vazio ou com tamanho/formato fora da regra: HTTP `400` com `validation failed: <field>`.
- `balances-api` retorna HTTP `400` com `ERR0003` e `error` contendo `insuficient balance`: `201`/`51` com `mti` de resposta; qualquer outro HTTP `400` ou `4xx` inesperado: `502`.
- `card-api` retorna HTTP `404`: `201`/`05` com `mti` de resposta; outros `4xx`: `502`.
- Requisição duplicada detectada antes das integrações ou por violação do índice único de `authorization_id` no insert: `201`/`94` com `mti` de resposta, sem novo evento.
- Falha do SNS após o insert: rollback da transação, `503`, sem autorização persistida.
- Expiração do deadline de 2s antes de qualquer etapa externa: `504`, sem chamada subsequente e sem efeitos colaterais.
- Requisição sem `x-tenant`: middleware de autenticação existente responde `401` antes do handler.
- Respostas `400`/`5xx` nunca incluem `pin_data`, `track_2_data`, `icc_emv_system_related_data`, PAN completo nem detalhes internos; respostas `201` de recusa incluem apenas `mti` e `response_code`.

## Requisitos *(obrigatório)*

### Requisitos Funcionais

- **FR-001**: O sistema DEVE expor `POST /v1/authorizations` atrás do middleware de autenticação existente (rota não isenta), aceitando `Content-Type: application/json` com JSON em `snake_case` contendo os 20 campos obrigatórios, incluindo `mti`.
- **FR-002**: O sistema DEVE validar presença, tipo e formato/tamanho de todos os campos de entrada conforme a tabela de validação, incluindo `mti` com exatamente 4 dígitos começando por `0` (`^0[0-9]{3}$`); JSON inválido ou campo inválido DEVE retornar HTTP `400` com o corpo padronizado, sem chamar serviços externos, sem gravar autorização e sem publicar evento.
- **FR-003**: O sistema DEVE calcular o `authorization_id` UUIDv5 determinístico com `github.com/google/uuid` (`uuid.NewSHA1`), namespace fixo `fb28686a-3a0a-54e7-99e6-4ae20c3bce32` e JSON canônico compacto em UTF-8 com os 9 campos na ordem `mti`, `processing_code`, `transaction_amount`, `transmission_date_time`, `stan`, `card_sequence_number`, `terminal_id`, `merchant_id`, `rrn` (`transaction_amount` inteiro em centavos; os demais como string).
- **FR-004**: O sistema DEVE verificar a existência de autorização aprovada com o mesmo `authorization_id` UUIDv5 antes de chamar os serviços externos; se existir, DEVE responder HTTP `201` com `mti` de resposta derivado, `response_code` `94`, sem `authorization_id_response` e sem efeitos colaterais.
- **FR-005**: O sistema DEVE executar o fluxo padrão único e sequencialmente, parando na primeira falha ou recusa: validação → cálculo do `authorization_id` → verificação de duplicidade → autenticação do PIN → antifraude → `card-api` → `balances-api` (bloqueio) → persistência → publicação do evento → resposta. Todo MTI aceito (incluindo `0400` e `0100`/`200000`) segue esse fluxo, de forma independente, sem localizar autorização original nem estornar bloqueio.
- **FR-006**: O sistema DEVE chamar o serviço de autenticação conforme o contrato DC2 (payload inclui `mti`); PIN recusado (`approved: false`) DEVE resultar em HTTP `201` com `mti` de resposta derivado, `response_code` `55`, sem `authorization_id_response` e sem efeitos colaterais.
- **FR-007**: O sistema DEVE chamar o serviço de antifraude conforme o contrato DC3 (payload inclui `mti`); risco recusado (`approved: false`) DEVE resultar em HTTP `201` com `mti` de resposta derivado, `response_code` `05`, sem `authorization_id_response` e sem efeitos colaterais.
- **FR-008**: O sistema DEVE chamar o `card-api` conforme o contrato DC4 para obter o `account_id` a partir do PAN; HTTP `404` (cartão não encontrado) DEVE resultar em HTTP `201` com `mti` de resposta derivado, `response_code` `05`, sem `authorization_id_response` e sem efeitos colaterais.
- **FR-009**: O sistema DEVE chamar o `balances-api` no endpoint `/v1/balances/accounts/entries` conforme o contrato DC7/DC8, com `account_id` UUID string obtido no `card-api`, `org_id` igual ao `x-tenant`, `processing_code` da transação, `correlation_id` UUID e valor em reais; os impactos são sempre `available` DEBIT com `consider_available_balance` e `blocked` CREDIT, sem impactos de estorno/reversão. Saldo insuficiente DEVE resultar em HTTP `201` com `mti` de resposta derivado, `response_code` `51`, sem `authorization_id_response` e sem efeitos colaterais.
- **FR-010**: Na aprovação de todas as etapas, o sistema DEVE gerar `authorization_id_response` com exatamente 6 caracteres `[A-Z0-9]` via `crypto/rand`, definir `response_code` `00`, criar `created_at` em UTC e persistir a autorização na tabela `authorizations` com os 20 campos de entrada (incluindo `mti`), `authorization_id` UUIDv5, `authorization_id_response`, `response_code` e `created_at`.
- **FR-011**: O sistema DEVE publicar um evento no tópico SNS configurado em `SNS_TOPIC_ARN` com o envelope `{event_id, event_type: "authorization.approved", event_data, event_date}` e `event_data` contendo os 20 campos (incluindo `mti` do request), `authorization_id` UUIDv5, `authorization_id_response`, `response_code`, `created_at`, `x_cid` e `x_tenant`; a publicação DEVE ocorrer dentro da transação e o commit DEVE ocorrer somente após sucesso do SNS; falha do SNS DEVE reverter a transação e resultar em HTTP `503`.
- **FR-012**: O sistema DEVE responder HTTP `201` em aprovações e recusas de negócio, sempre incluindo `mti` de resposta derivado como `"1"` + os 3 últimos dígitos do `mti` da requisição (ex.: `0100` → `0110`, `0200` → `0210`, `0400` → `0410`); na aprovação, incluir `authorization_id_response` e `response_code` `00`; nas recusas de negócio, incluir apenas `mti` e `response_code` (omitindo `authorization_id_response`). O `authorization_id` UUIDv5 NUNCA DEVE aparecer no JSON de resposta HTTP; respostas de erro `400`/`500`/`502`/`503`/`504` DEVEM manter apenas `{"error":"..."}` sem `mti`.
- **FR-013**: O sistema DEVE mapear as recusas de negócio para: PIN inválido `55`; recusa antifraude `05`; cartão não encontrado `05`; saldo insuficiente `51`; duplicidade `94`; todas com HTTP `201` e `mti` de resposta derivado.
- **FR-014**: O sistema DEVE mapear falhas técnicas: timeout/deadline `504` com `dependency timeout`; conexão indisponível, HTTP `5xx` ou falha do SNS `503` com `dependency unavailable`; HTTP `4xx` inesperado ou resposta `2xx` inválida/inesperada `502` com `invalid dependency response`; falha interna não mapeada `500` com `internal server error`; nenhuma dessas situações grava autorização nem publica evento.
- **FR-015**: O sistema DEVE impor deadline total fixo de 2 segundos para a requisição (validação + cálculo do UUIDv5 + chamadas externas + persistência + publicação + resposta); ao expirar, DEVE cancelar o processamento em andamento via `context`, reverter transação aberta se existir, não gravar autorização nem publicar evento e responder HTTP `504` com `dependency timeout`.
- **FR-016**: O sistema DEVE propagar `x-cid` e `x-tenant` para todas as chamadas HTTP externas (headers) e para o evento (`x_cid`, `x_tenant` em `event_data`); o `mti` DEVE ser propagado aos payloads de PIN e antifraude, persistido em `authorizations.mti` e incluído em `event_data.mti` como o MTI do request (não o MTI de resposta).
- **FR-017**: O sistema DEVE garantir unicidade por `UNIQUE KEY` na coluna `authorizations.authorization_id`; conflito de índice único (MySQL erro `1062`) DEVE ser tratado como duplicidade (`201`/`94` com `mti` de resposta, sem `authorization_id_response` e sem evento); recusas não persistidas não bloqueiam nova tentativa.
- **FR-018**: O endpoint `/health/ready` DEVE verificar MySQL e SNS por meio de `ports.HealthChecker`, respondendo `503` se qualquer dependência falhar e `200` quando todas responderem; `/health/live` permanece inalterado.
- **FR-019**: A configuração DEVE ler de variáveis de ambiente as URLs base e os timeouts por chamada das integrações, com timeout default de `500ms`; o deadline total de 2 segundos DEVE ser constante fixa no código; o namespace do UUIDv5 DEVE ser constante no domínio, sem nova variável de ambiente.
- **FR-020**: O sistema DEVE retornar erros HTTP com corpo JSON `{"error": "..."}` usando as mensagens padronizadas: `invalid payload`, `validation failed: <field>`, `dependency timeout`, `dependency unavailable`, `invalid dependency response`, `internal server error`, sem expor detalhes internos ou valores sensíveis e sem `mti`.
- **FR-021**: O `authorizer-api` NÃO DEVE tratar reversão `0400`: DEVEM ser removidos `DuplicateKey`, `IsReversal`, `OriginalKey`, a busca de autorização original `0100`, `BalanceBlockRequest.Reversal` e os impactos de estorno no cliente `balances-api` e artefatos correlatos; a reversão futura fica fora do escopo desta API, para um worker consumidor do evento.
- **FR-022**: Quando `mti=0100` e `processing_code=200000` (merchant return), o sistema DEVE executar o mesmo fluxo completo de autorização (PIN → antifraude → `card-api` → `balances-api` com bloqueio → persistência → evento → resposta), sem tratamento especial.

### Entidades e Contratos

#### Requisição — `POST /v1/authorizations`

Headers de entrada: `Content-Type: application/json`, `x-tenant` (obrigatório pelo middleware de auth), `x-cid` (correlação, propagado quando recebido).

Corpo JSON em `snake_case`, com os 20 campos obrigatórios:

| Campo | Tipo | Obrigatório | Regra de validação |
|---|---|---|---|
| `mti` | string | sim | exatamente 4 dígitos começando por `0` (`^0[0-9]{3}$`), ex.: `0100`, `0200`, `0400`; não há tratamento especial por valor; compõe o UUIDv5, é persistido, enviado a PIN/antifraude e mantido como `event_data.mti` |
| `pan` | string | sim | 1 a 255 caracteres, não vazio; não participa do UUIDv5 |
| `processing_code` | string | sim | exatamente 6 dígitos (`[0-9]{6}`); participa do UUIDv5 |
| `transaction_amount` | inteiro | sim | inteiro > 0, em centavos; não aceitar float ou string; participa do UUIDv5 como inteiro |
| `transmission_date_time` | string | sim | 10 dígitos `MMDDhhmmss` (mês 01–12, dia 01–31, hora 00–23, minuto/segundo 00–59); participa do UUIDv5 |
| `stan` | string | sim | exatamente 6 dígitos (`[0-9]{6}`); participa do UUIDv5 |
| `local_time_date` | string | sim | 10 dígitos `hhmmssMMDD` (hora 00–23, minuto/segundo 00–59, mês 01–12, dia 01–31) |
| `expiration_date` | string | sim | 4 dígitos `AAMM` (mês 01–12) |
| `mcc` | string | sim | exatamente 4 dígitos (`[0-9]{4}`) |
| `pos_entry_mode` | string | sim | exatamente 3 dígitos (`[0-9]{3}`) |
| `card_sequence_number` | string | sim | exatamente 3 dígitos (`[0-9]{3}`); participa do UUIDv5 |
| `pos_condition_code` | string | sim | exatamente 2 dígitos (`[0-9]{2}`) |
| `track_2_data` | string | sim | 1 a 255 caracteres, não vazio |
| `rrn` | string | sim | exatamente 12 caracteres alfanuméricos (`[A-Za-z0-9]{12}`); participa do UUIDv5 |
| `terminal_id` | string | sim | exatamente 8 caracteres; participa do UUIDv5 |
| `merchant_id` | string | sim | exatamente 15 caracteres; participa do UUIDv5 |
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

#### Definição canônica do `authorization_id` (UUIDv5)

- **Versão**: UUIDv5 (SHA-1) calculado com `github.com/google/uuid` (`uuid.NewSHA1`).
- **Namespace fixo**: `fb28686a-3a0a-54e7-99e6-4ae20c3bce32`, constante literal no domínio (valor derivado de `UUIDv5(NAMESPACE_URL, "https://github.com/clodoaldomarques/authorizer-api/authorization")`).
- **Payload**: JSON compacto (sem espaços), codificado em UTF-8, com os 9 campos nesta ordem exata: `mti`, `processing_code`, `transaction_amount`, `transmission_date_time`, `stan`, `card_sequence_number`, `terminal_id`, `merchant_id`, `rrn`.
- **Tipos no JSON**: `transaction_amount` como número inteiro em centavos; todos os outros 8 campos como string. Para o exemplo de requisição acima, o payload canônico é:

```json
{"mti":"0100","processing_code":"003000","transaction_amount":1234,"transmission_date_time":"1227120000","stan":"000123","card_sequence_number":"001","terminal_id":"TERM0001","merchant_id":"MERCHANT0000001","rrn":"123456789012"}
```

  E o `authorization_id` UUIDv5 resultante é `7f3583d1-5f41-513b-83f6-6d5a2922162c`.

- **Propriedade**: os mesmos 9 campos produzem sempre o mesmo `authorization_id`; qualquer alteração em um dos 9 campos produz outro UUID; alterações em campos fora dos 9 não alteram o UUID.
- **Exposição**: o `authorization_id` UUIDv5 é persistido e incluído em `event_data.authorization_id`; não aparece no JSON de resposta HTTP (que contém `authorization_id_response`).

#### Resposta HTTP

JSON em `snake_case` para todas as respostas HTTP `201` (aprovação, recusas de negócio e duplicidade):

| Campo | Tipo | Regra |
|---|---|---|
| `mti` | string | MTI de resposta derivado do request pela posição de função (`0` request → `1` response): `"1"` + os 3 últimos dígitos do `mti` recebido (ex.: `0100` → `0110`, `0200` → `0210`, `0400` → `0410`). Presente em todos os HTTP `201`; ausente nos corpos de erro `{"error":"..."}`. |
| `authorization_id_response` | string | Código de aprovação de 6 caracteres `[A-Z0-9]` gerado com `crypto/rand`; presente na aprovação; omitido nas recusas de negócio (`05`, `51`, `55`, `94`). |
| `response_code` | string | 2 dígitos: `00` aprovada, `05` não autorizada, `51` saldo insuficiente, `55` senha incorreta, `94` duplicata. |

| Situação | Status HTTP | Corpo |
|---|---|---|
| Aprovada | `201` | `{"mti":"0110","authorization_id_response":"ABC123","response_code":"00"}` |
| Recusa de negócio (`55`, `05`, `51`, `94`) | `201` | `{"mti":"0110","response_code":"55"}` (sem `authorization_id_response`) |
| JSON inválido | `400` | `{"error":"invalid payload"}` |
| Campo ausente/inválido | `400` | `{"error":"validation failed: <field>"}` |
| Resposta inválida de serviço externo | `502` | `{"error":"invalid dependency response"}` |
| Serviço externo indisponível / falha no SNS | `503` | `{"error":"dependency unavailable"}` |
| Timeout / deadline total excedido | `504` | `{"error":"dependency timeout"}` |
| Falha interna | `500` | `{"error":"internal server error"}` |

O campo `authorization_id_response` DEVE ser omitido nas recusas de negócio; o campo `authorization_id` UUIDv5 nunca aparece em qualquer resposta HTTP. Respostas `400` e `5xx` não incluem `mti`, dados sensíveis nem detalhes internos. Os exemplos acima usam `mti` de resposta `0110` para uma requisição com `mti=0100`.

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

- O `mti` enviado é o MTI do request (ex.: `0100`, `0400`).
- Resposta de negócio: HTTP `200` com `{"approved": true}` (PIN válido) ou `{"approved": false}` (PIN inválido → `201`/`55` com `mti` de resposta derivado).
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

- O `mti` enviado é o MTI do request (ex.: `0100`, `0400`).
- Resposta de negócio: HTTP `200` com `{"approved": true}` (aprovado) ou `{"approved": false}` (recusa antifraude → `201`/`05` com `mti` de resposta derivado).
- Falhas técnicas: timeout → `504`; conexão indisponível ou HTTP `5xx` → `503`; HTTP `4xx` inesperado ou corpo `2xx` inválido/inesperado → `502`.

#### Contrato do card-api (DC4)

- Método/path: `POST {CARD_API_URL}/v1/cards/lookup`.
- Headers: `Content-Type: application/json`, `x-cid`, `x-tenant`.
- Request: `{"pan": "4111111111111111"}`.
- Resposta de negócio: HTTP `200` com `{"account_id": "00000000-0000-4000-8000-000000000001"}` (`account_id` string UUID canônico, minúsculo; UUID nulo/inválido é corpo `2xx` inesperado → `502`).
- Cartão não encontrado: HTTP `404` → recusa `201`/`05` com `mti` de resposta derivado, sem chamar o `balances-api`.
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
- Os impactos são sempre os de bloqueio (`available` DEBIT com `consider_available_balance` e `blocked` CREDIT); não há impactos de estorno/reversão para nenhum MTI, inclusive `0400`.
- Resposta de sucesso: HTTP `200` (bloqueio confirmado; corpo não é usado para decidir aprovação).
- Saldo insuficiente: HTTP `400` com `code=ERR0003` e `error` contendo `insuficient balance` → `201`/`51` com `mti` de resposta derivado.
- Outras falhas: HTTP `400` com outro erro ou outro `4xx` → `502`; HTTP `5xx` ou conexão indisponível → `503`; timeout → `504`; corpo `2xx` inválido/inesperado → `502`.

#### Evento SNS (DC17, DC18, DC27–DC31)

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
    "authorization_id": "7f3583d1-5f41-513b-83f6-6d5a2922162c",
    "authorization_id_response": "ABC123",
    "response_code": "00",
    "created_at": "2026-12-27T12:00:00Z",
    "x_cid": "0f4d2b1a-6c3e-4d5f-8a9b-0c1d2e3f4a5b",
    "x_tenant": "TN-12345678"
  },
  "event_date": "2026-12-27T12:00:00Z"
}
```

- `event_data` contém 26 campos: os 20 campos da requisição (incluindo `mti` do request), `authorization_id` UUIDv5, `authorization_id_response`, `response_code`, `created_at`, `x_cid` e `x_tenant`.
- `event_data.mti` é sempre o MTI recebido no request (ex.: `0100`, `0400`), não o MTI de resposta.
- `event_data.authorization_id` é o UUIDv5 persistido (mesmo valor usado na verificação de duplicidade).
- `created_at` e `event_date` em RFC3339 UTC; `event_id` é UUID gerado no momento da publicação.
- O evento contém os dados da autorização aprovada e é publicado somente para autorizações aprovadas; o `event_type` permanece `authorization.approved` para todos os MTIs aceitos.
- O publisher NÃO DEVE logar o payload do evento (o `sns.Publisher.Emit` do `core-sdk` loga o evento completo; ver plano).

#### Persistência — tabela `authorizations` (DC14, DC15, DC28)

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
  authorization_id CHAR(36) NOT NULL,
  authorization_id_response CHAR(6) NOT NULL,
  response_code CHAR(2) NOT NULL,
  created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (id),
  UNIQUE KEY uq_authorizations_authorization_id (authorization_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
```

- Apenas autorizações aprovadas são gravadas.
- `created_at` é gravado em UTC (`DATETIME(3)`); a conexão MySQL DEVE usar `loc=UTC`.
- A única restrição de unicidade é o índice `UNIQUE KEY uq_authorizations_authorization_id (authorization_id)`; a antiga `UNIQUE KEY uq_authorizations_duplicate (rrn, stan, terminal_id, merchant_id, mti)` é removida e a chave primária `id BIGINT AUTO_INCREMENT` é mantida.
- A coluna `authorization_id CHAR(36) NOT NULL` armazena o UUIDv5 canônico em minúsculas.
- A duplicidade é identificada exclusivamente pelo `authorization_id` UUIDv5; conflito de insert (MySQL `1062`) resulta em `201`/`94`.

#### Portas e entidades de domínio

- Entidade de domínio `Authorization` com os 20 campos de entrada (incluindo `mti`), `authorization_id` UUIDv5, `authorization_id_response`, `response_code`, `created_at` e valor monetário tratado com `shopspring/decimal` (sem `float64`).
- O domínio calcula o `authorization_id` UUIDv5 determinístico (namespace fixo + JSON canônico de 9 campos) e o `mti` de resposta (`1` + 3 últimos dígitos do request). A struct `DuplicateKey`, os helpers `IsReversal`/`OriginalKey` e as constantes de reversão são removidos.
- Portas de entrada: `AuthorizeUseCase` (`Authorize(ctx, input) (result, error)`); o resultado inclui o `mti` de resposta, o `authorization_id_response` (somente na aprovação) e o `response_code`.
- Portas de saída: `PinAuthenticator`, `FraudEvaluator`, `CardAccountLookup`, `BalanceBlocker` (sem campo de reversão), `AuthorizationRepository` (verificação de existência por `authorization_id`, transação com insert e commit/rollback), `EventPublisher` e `HealthChecker` (existente).

#### Erros

| Situação | Status | Corpo |
|---|---|---|
| JSON inválido | `400` | `{"error":"invalid payload"}` |
| Campo obrigatório ausente ou formato/tamanho inválido (incluindo `mti` fora de `^0[0-9]{3}$`) | `400` | `{"error":"validation failed: <field>"}` |
| Falha interna não mapeada | `500` | `{"error":"internal server error"}` |
| Resposta inválida de serviço externo | `502` | `{"error":"invalid dependency response"}` |
| Serviço externo indisponível ou falha no SNS | `503` | `{"error":"dependency unavailable"}` |
| Timeout de serviço externo ou deadline total excedido | `504` | `{"error":"dependency timeout"}` |

Recusas de negócio não usam corpo de erro: retornam HTTP `201` com `mti` de resposta derivado e `response_code` (`55`, `05`, `51` ou `94`), sem `authorization_id_response`. Todos os corpos de erro `400`/`5xx` contêm apenas `{"error":"..."}`, sem `mti`.

### Requisitos Não Funcionais

- **NFR-001**: A rota de autorização DEVE permanecer atrás do middleware `auth.InterceptorWithConfig` existente, com `x-tenant` obrigatório (health isento); requisições sem `x-tenant` recebem `401` do middleware. `x-cid` e `x-tenant` DEVEM ser propagados às integrações e ao evento.
- **NFR-002**: Dados sensíveis: os campos `pin_data`, `track_2_data` e `icc_emv_system_related_data` NUNCA DEVEM ser logados; o `pan` DEVE ser mascarado nos logs (6 primeiros + 4 últimos) quando registrado em log de negócio. O logger da rota DEVE ser configurado com `logger.InterceptorWithConfig` e `LogRequestBody=false` (o interceptor padrão do `core-sdk` loga o body cru e `redactSensitive` é no-op). O publisher SNS NÃO DEVE logar o payload do evento. Logs de negócio devem conter apenas metadados seguros (`x-cid`, `x-tenant`, `mti`, `rrn`, `stan`, `response_code`). Segredos e credenciais nunca são versionados. O `authorization_id` UUIDv5 é chave técnica persistida e presente no evento, mas não é exposto na resposta HTTP.
- **NFR-003**: Observabilidade: o fluxo DEVE registrar spans para o caso de uso e para cada etapa (autenticação, antifraude, `card-api`, `balances-api`, persistência, evento), com atributos de negócio `mti`, `rrn`, `stan`, `terminal_id`, `merchant_id` e `response_code`; spans não podem conter PAN, PIN Block, Track 2 ou EMV/ICC. Propagação de `x-cid` e `x-tenant` nos headers das chamadas HTTP e no evento; usar o transporte instrumentado do `core-sdk` (`pkg/otel/httpclient`) para contexto de trace.
- **NFR-004**: Performance e limites: deadline total fixo de **2 segundos** por requisição, contado do recebimento até a resposta (validação + cálculo do UUIDv5 + chamadas externas + persistência + publicação + resposta). Cada chamada externa tem timeout configurável, com default `500ms`, subordinado ao deadline total. Ao expirar, o processamento é cancelado via `context`, a transação é revertida, não grava autorização nem publica evento e a resposta é `504`. Não há paginação neste endpoint. A verificação de duplicidade usa o índice `UNIQUE` da coluna `authorization_id`.
- **NFR-005**: Configuração/ambiente: reutilizar `MYSQL_*`, `SNS_TOPIC_ARN` e `AWS_*` existentes; adicionar `AUTH_SERVICE_URL`, `ANTIFRAUD_URL`, `CARD_API_URL`, `BALANCES_API_URL` (default `""`), `AUTH_SERVICE_TIMEOUT`, `ANTIFRAUD_TIMEOUT`, `CARD_API_TIMEOUT`, `BALANCES_API_TIMEOUT` (formato de duração Go, ex.: `500ms`, default `500ms`). O deadline total de 2s é constante no código (`domain.TotalAuthorizationTimeout`). O namespace do UUIDv5 é constante no domínio, sem nova variável de ambiente. `config.New()` continua singleton `sync.Once`, com opções `With...`.
- **NFR-006**: Valores monetários no domínio DEVEM usar `shopspring/decimal` (nunca `float64` no caminho JSON→domínio). O `authorization_id` UUIDv5 é calculado no domínio com `github.com/google/uuid` (dependência direta já existente), sem `float64`. A persistência transacional usa o driver `github.com/go-sql-driver/mysql` e deve concluir a escrita antes do efeito externo conforme decisão DC19 (commit após o SNS, com rollback em falha).
- **NFR-007**: Documentação/infra: manter `api/openapi.yaml` com o contrato HTTP atualizado (campo `mti` na resposta, `authorization_id` UUIDv5, remoção da reversão); atualizar `README.md`, `AGENTS.md`, `docs/specs/platform.md`, `scripts/docker/mockserver/expectations.json` e `scripts/sql/init.sql` na mesma alteração; atualizar `docs/specs/README.md` conforme o fluxo SDD. Diagramas de comportamento ficam neste `spec.md`; não há diagramas estruturais novos em `docs/model/`.
- **NFR-008**: Compatibilidade/retrocompatibilidade: esta revisão altera o contrato da resposta HTTP (passa a incluir `mti` de resposta), adiciona `authorization_id` ao `event_data`, remove a unique key composta, substitui `DuplicateKey` por `authorization_id` UUIDv5 e remove o fluxo de reversão `0400`; não há contrato legado de autorização a preservar.

## Critérios de Sucesso

- **SC-001**: Para requisição válida aprovada, o sistema retorna HTTP `201` com `mti` de resposta derivado, `response_code` `00` e `authorization_id_response` `[A-Z0-9]{6}`, grava exatamente uma linha em `authorizations` com `authorization_id` UUIDv5 e publica exatamente um evento `authorization.approved` no SNS contendo `authorization_id` e `mti` do request.
- **SC-002**: Para cada recusa de negócio, o sistema retorna HTTP `201` com o `mti` de resposta derivado e o `response_code` correto (`55`, `05`, `51` ou `94`), sem `authorization_id_response`, sem gravar autorização e sem publicar evento.
- **SC-003**: Todo payload inválido ou campo fora das regras de validação (incluindo `mti` fora de `^0[0-9]{3}$`) retorna HTTP `400` com o corpo padronizado, sem `mti`, sem qualquer chamada externa, gravação ou evento.
- **SC-004**: Duplicidade pré-existente pelo `authorization_id` UUIDv5 ou detectada por conflito do índice único (`1062`) retorna HTTP `201`/`94` com `mti` de resposta derivado, sem novas chamadas externas, sem nova gravação e sem novo evento.
- **SC-005**: Falhas técnicas externas e falha do SNS são mapeadas para `504`/`503`/`502`/`500` conforme a tabela, sem `mti` e sem persistência parcial nem evento.
- **SC-006**: O tempo total da requisição é limitado a 2 segundos; ao exceder, a resposta é `504` sem `mti` e nenhuma autorização permanece gravada nem evento é publicado.
- **SC-007**: Logs, spans, respostas de erro e payloads de log nunca expõem `pin_data`, `track_2_data`, `icc_emv_system_related_data` ou PAN completo; PAN em log de negócio aparece como 6 primeiros + 4 últimos; `x-cid` e `x-tenant` são propagados.
- **SC-008**: `gofmt -l .` sem saída, `go test ./...`, `go build ./...`, `go vet ./...` e `make arch-check` passam sem serviços externos/Docker.
- **SC-009**: `api/openapi.yaml`, `docs/specs/platform.md`, `README.md`, `AGENTS.md` e `scripts/docker/mockserver/expectations.json` refletem o código, o contrato e o schema implementados (incluindo remoção da reversão e índice único de `authorization_id`).
- **SC-010**: `mti` ausente ou fora de `^0[0-9]{3}$` retorna HTTP `400` com `validation failed: mti`; `mti` válido é persistido em `authorizations`, incluído em `event_data.mti` (MTI do request) e enviado nos payloads de PIN e antifraude.
- **SC-011**: Todo MTI aceito (`0100`, `0200`, `0400`, `0100`/`200000`, etc.) segue o fluxo padrão único de autorização; em particular, `0400` não busca autorização original nem estorna bloqueio, e se aprovado persiste `mti=0400`, publica evento com `event_data.mti=0400` e responde `201`/`00` com `mti="0410"`; não restam artefatos de reversão no código, testes ou documentação da API.
- **SC-012**: Merchant return `mti=0100` com `processing_code=200000` executa o fluxo completo de autorização (PIN → antifraude → `card-api` → `balances-api` bloqueio), persiste e publica evento com `mti=0100` e `processing_code=200000`, respondendo com `mti="0110"`.
- **SC-013**: O `authorization_id` UUIDv5 é determinístico para os 9 campos canônicos (namespace `fb28686a-3a0a-54e7-99e6-4ae20c3bce32`, JSON compacto na ordem definida; exemplo do payload gera `7f3583d1-5f41-513b-83f6-6d5a2922162c`), alterações fora dos 9 campos não o alteram, alterações em um dos 9 geram outro UUID, e ele aparece na coluna `authorization_id` e em `event_data.authorization_id`, mas nunca na resposta HTTP.
- **SC-014**: Toda resposta HTTP `201` (aprovação, recusa de negócio e duplicidade) contém `mti` igual a `1` + os 3 últimos dígitos do `mti` da requisição; toda resposta de erro `400`/`500`/`502`/`503`/`504` contém apenas `{"error":"..."}` sem `mti`.

## Diagramas

### Fluxo principal e tratamento de falhas — FR-003 a FR-017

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
    alt JSON/campo inválido (inclui mti fora de ^0[0-9]{3}$)
        H-->>B: 400 {"error":"..."} (sem mti)
    else payload válido
        H->>U: Authorize(ctx, input, headers)
        U->>U: Calcular authorization_id UUIDv5 (9 campos canônicos)
        U->>DB: Existe authorization_id? (índice UNIQUE)
        alt authorization_id já existente
            U-->>H: Recusa 94 + mti de resposta
            H-->>B: 201 {"mti":"...","response_code":"94"} (sem authorization_id_response)
        else não existe
            U->>AU: POST /v1/pin-authentication (mti do request)
            alt PIN recusado
                AU-->>U: approved=false
                U-->>H: Recusa 55 + mti de resposta
                H-->>B: 201 {"mti":"...","response_code":"55"}
            else PIN aprovado
                U->>AF: POST /v1/fraud-evaluations (mti do request)
                alt antifraude recusa
                    AF-->>U: approved=false
                    U-->>H: Recusa 05 + mti de resposta
                    H-->>B: 201 {"mti":"...","response_code":"05"}
                else antifraude aprova
                    U->>C: POST /v1/cards/lookup {pan}
                    alt cartão não encontrado
                        C-->>U: 404
                        U-->>H: Recusa 05 + mti de resposta
                        H-->>B: 201 {"mti":"...","response_code":"05"}
                    else account_id obtido
                        U->>BAL: POST /v1/balances/accounts/entries (available DEBIT / blocked CREDIT)
                        alt saldo insuficiente
                            BAL-->>U: 400 ERR0003 insuficient balance
                            U-->>H: Recusa 51 + mti de resposta
                            H-->>B: 201 {"mti":"...","response_code":"51"}
                        else bloqueio confirmado
                            BAL-->>U: 200
                            U->>U: Gerar authorization_id_response e response_code 00
                            U->>DB: BEGIN; INSERT authorizations (com authorization_id, mti)
                            U->>S: Publish event authorization.approved (authorization_id, mti, x_cid, x_tenant)
                            alt insert conflita (1062) ou SNS falha ou deadline expira
                                U->>DB: ROLLBACK (1062 → 201/94; falha SNS → 503; deadline → 504)
                                U-->>H: Recusa 94 / erro 503 ou 504
                                H-->>B: 201 {"mti":"...","response_code":"94"} ou 5xx {"error":"..."}
                            else SNS confirma
                                U->>DB: COMMIT
                                U-->>H: Aprovada + mti de resposta + ID resposta + 00
                                H-->>B: 201 {"mti":"...","authorization_id_response":"...","response_code":"00"}
                            end
                        end
                    end
                end
            end
        end
    end
```

### Mapa de decisões e respostas — FR-004, FR-012, FR-013, FR-014, FR-017

```mermaid
flowchart TD
    A[Requisição POST /v1/authorizations] --> V{"Payload válido? (mti ^0[0-9]{3}$)"}
    V -- não --> E400[HTTP 400 error sem mti]
    V -- sim --> U[Calcular authorization_id UUIDv5]
    U --> D{authorization_id já existe?}
    D -- sim --> R94[HTTP 201 mti resposta + response_code 94]
    D -- não --> F[Fluxo padrão único: PIN / antifraude / card-api / balances-api bloqueio]
    F -- recusa de negócio --> R201[HTTP 201 mti resposta + response_code 55/05/51]
    F -- falha técnica --> E5xx[HTTP 502/503/504/500 error sem mti]
    F -- aprovado --> P[Persistir + publicar SNS + commit]
    P -- conflito 1062 --> R94
    P -- SNS falha --> E503[HTTP 503 error sem mti]
    P -- sucesso --> R00[HTTP 201 mti resposta + response_code 00 + authorization_id_response]
    V -- deadline 2s excedido --> E504[HTTP 504 error sem mti]
    F -- deadline 2s excedido --> E504
    P -- deadline 2s excedido --> E504
```

## Decisões Complementares da Revisão UUIDv5/MTI (DC26–DC32)

| # | Decisão |
|---|---|
| DC26 | Validação e derivação de `mti`: requisição aceita somente `^0[0-9]{3}$` (4 dígitos começando por `0`); o `mti` de resposta é `"1"` + os 3 últimos dígitos do `mti` da requisição (ex.: `0100` → `0110`, `0200` → `0210`, `0400` → `0410`), presente em todos os HTTP `201` (aprovação, recusas de negócio e duplicidade); respostas de erro `400`/`500`/`502`/`503`/`504` mantêm apenas `{"error":"..."}` sem `mti`; o `event_data.mti` permanece o MTI do request. |
| DC27 | O `authorization_id` é um UUIDv5 determinístico calculado no domínio com `github.com/google/uuid` (`uuid.NewSHA1`), namespace fixo `fb28686a-3a0a-54e7-99e6-4ae20c3bce32` (constante literal derivada de `UUIDv5(NAMESPACE_URL, "https://github.com/clodoaldomarques/authorizer-api/authorization")`) e JSON compacto em UTF-8 com os 9 campos nesta ordem: `mti`, `processing_code`, `transaction_amount` (inteiro em centavos), `transmission_date_time`, `stan`, `card_sequence_number`, `terminal_id`, `merchant_id`, `rrn`. Os mesmos 9 campos geram o mesmo UUID; `pan` e os demais campos não participam. O `rrn` continua obrigatório. |
| DC28 | Persistência e unicidade: adicionar `authorization_id CHAR(36) NOT NULL` com índice `UNIQUE` em `authorizations`, remover a unique key composta `(rrn, stan, terminal_id, merchant_id, mti)` e manter `id BIGINT AUTO_INCREMENT PRIMARY KEY`. A struct `DuplicateKey` é removida; a verificação prévia passa a consultar a existência do `authorization_id` UUIDv5 (substituindo `ExistsByDuplicateKey`). A alteração é feita somente em `scripts/sql/init.sql` (projeto sem ferramenta de migração). |
| DC29 | Exposição do `authorization_id` e resposta HTTP: `authorization_id` é persistido e incluído em `event_data.authorization_id`, mas não aparece no JSON de resposta HTTP. Em todo HTTP `201`, a resposta contém `mti` derivado (DC26) e `response_code`; na aprovação contém também `authorization_id_response` (`[A-Z0-9]{6}` aleatório via `crypto/rand`), omitido nas recusas de negócio (`05`, `51`, `55`, `94`). O evento mantém `event_type` `authorization.approved`. |
| DC30 | Remoção da reversão: todo MTI aceito (incluindo `0400` e `0100`/`200000`) é tratado de forma independente no fluxo padrão de autorização (PIN → antifraude → `card-api` → `balances-api` com bloqueio `available` DEBIT/`blocked` CREDIT → persistência → evento → resposta). São removidos do `authorizer-api` `IsReversal`, `OriginalKey`, a busca da autorização original `0100`, `BalanceBlockRequest.Reversal`, os impactos de estorno no cliente `balancesapi` e a documentação/testes de reversão; a reversão futura será tratada por um worker consumidor do evento. |
| DC31 | Duplicidade mantém o contrato `201`/`94`: se o `authorization_id` UUIDv5 já existir na checagem prévia ou se o insert falhar por conflito do índice único (MySQL `1062`), a resposta é HTTP `201` com `mti` de resposta derivado, `response_code` `94` e sem `authorization_id_response`, sem chamar integrações, sem persistir e sem publicar evento; recusas não persistidas podem ser reenviadas. |
| DC32 | Atualização de documentação e infraestrutura na mesma alteração: `docs/specs/001-autorizacao-de-transacao/{spec.md,plan.md,tasks.md}`, `docs/specs/README.md`, `docs/specs/platform.md`, `api/openapi.yaml`, `scripts/docker/mockserver/expectations.json`, `README.md`, `AGENTS.md`, DDL e testes; nenhuma nova variável de ambiente (namespace do UUIDv5 é constante no domínio). |

> As decisões complementares DC1–DC20 continuam válidas no que não conflitam com DC26–DC32. As decisões de reversão da revisão MTI anterior (DC23 e decisões correlatas de reversão) foram revogadas pela revisão UUIDv5/MTI de 2026-12-29, conforme registrado em `docs/plan/001-autorizacao-de-transacao/refinement.md` (D30, D32, D33 e DC23).

## Decisões Adotadas na Revisão

1. **Ator e escopo**: bandeira envia a requisição; escopo cobre autorização; clearing, captura, estorno, reversão `0400` (futura, via worker consumidor do evento) e consulta ficam fora (D1, D2, D38, DC30).
2. **Sucesso**: aprovação gravada com `authorization_id` UUIDv5, evento publicado com `authorization_id` e `mti` do request e HTTP `201`/`00` com `mti` de resposta e `authorization_id_response`; sem métrica quantitativa adicional (D3, D34–D36).
3. **Validação**: presença + formatos/tamanhos definidos na tabela de validação, incluindo `mti` obrigatório `^0[0-9]{3}$` (D5, DC12, DC26).
4. **Ordem das integrações**: fluxo padrão único e sequencial para todo MTI aceito (incluindo `0100`, `0200`, `0400` e merchant return `0100`/`200000`): PIN → antifraude → `card-api` → `balances-api` (bloqueio); sem branch de reversão (D6, DC5, DC26, DC30, D38).
5. **Sem efeitos parciais**: falha ou recusa em qualquer etapa para o fluxo sem gravar autorização nem publicar evento (D7).
6. **Respostas de negócio e erro**: `201` para aprovada/recusa de negócio com `mti` de resposta derivado e `response_code`, `400` para validação e `5xx` para falha técnica/interna sem `mti` nos erros (D8, D17, DC9, DC10, DC26, DC29).
7. **Duplicidade**: `authorization_id` UUIDv5 determinístico calculado dos 9 campos canônicos, coluna `authorization_id CHAR(36) NOT NULL` com índice `UNIQUE`, conflito `1062` → `201`/`94` com `mti` de resposta e sem `authorization_id_response`; `DuplicateKey`/unique key composta removidos (D9, D17, DC11, DC22, DC27, DC28, DC31, D34, D35, D37, D40).
8. **Contrato HTTP**: `POST /v1/authorizations`, JSON `snake_case`, `transaction_amount` inteiro em centavos; resposta `201` inclui `mti` de resposta, `authorization_id_response` (somente aprovação) e `response_code`; `authorization_id` UUIDv5 não aparece na resposta HTTP; `authorization_id_response`/`response_code` não aparecem na requisição (D10–D13, DC29).
9. **Serviços externos**: contratos REST/JSON mínimos definidos para autenticação, antifraude, `card-api` e `balances-api`; `mti` do request é enviado a PIN e antifraude; `balances-api` sempre aplica o bloqueio `available` DEBIT/`blocked` CREDIT, sem estorno (D14, DC2–DC8, DC25, DC30).
10. **Persistência e evento**: tabela `authorizations` com os 20 campos (incluindo `mti`) + `authorization_id` UUIDv5 + `authorization_id_response` + `response_code` + `created_at`, somente aprovadas; evento SNS no tópico configurado com `event_type` `authorization.approved` e `event_data` de 26 campos (20 campos com `mti` do request + `authorization_id` + `authorization_id_response` + `response_code` + `created_at` + `x_cid` + `x_tenant`) (D15, D16, DC14, DC17, DC18, DC22, DC28, DC29, DC31).
11. **Dados sensíveis e observabilidade**: persistir campos recebidos, nunca logar `pin_data`/`track_2_data`/`icc_emv_system_related_data`, mascarar PAN em logs (6+4), spans por etapa com atributos seguros e propagação de `x-cid`/`x-tenant` (D18, D19, DC16, DC17).
12. **Timeout**: deadline total fixo de 2s (validação + UUIDv5 + chamadas + persistência + publicação + resposta), timeouts por chamada configuráveis com default `500ms`; estouro → `504` sem `mti`, cancelamento e rollback sem persistir/publicar (D25–D28, DC13, DC26).
13. **`authorization_id_response`**: gerado pelo `authorizer-api` como `[A-Z0-9]{6}` com `crypto/rand` (DC1, DC29).
14. **Transação e SNS**: insert em transação MySQL, publicação no SNS e commit somente após sucesso do SNS; falha do SNS faz rollback e responde `503` (DC19, resolução explícita do conflito com o princípio V da constituição).
15. **Configuração e infraestrutura**: URLs base + timeouts em duração Go com defaults definidos; namespace do UUIDv5 é constante no domínio sem nova variável de ambiente; DDL em `scripts/sql/init.sql`; readiness com MySQL e SNS; atualização da infra local, MockServer, OpenAPI e documentação (DC13–DC15, DC20, DC32, D40).
16. **UUIDv5 e remoção da reversão (revisão 2026-12-29)**: `authorization_id` UUIDv5 determinístico (namespace `fb28686a-3a0a-54e7-99e6-4ae20c3bce32` + JSON compacto de 9 campos) substitui `DuplicateKey`/chave composta; `mti` da requisição validado como `^0[0-9]{3}$` e `mti` de resposta derivado em todo `201`; todo MTI aceito (incluindo `0400` e `0100`/`200000`) segue o fluxo padrão único de autorização; `0400` não localiza original nem estorna bloqueio; `authorization_id` é persistido/evento e não aparece na resposta HTTP (DC26–DC32, D34–D40).
