# Refinamento: Autorização de Transação

**ID**: 001

**Slug**: 001-autorizacao-de-transacao

**Data**: 2026-12-26

**Repo**: `github.com/clodoaldomarques/authorizer-api` (`https://github.com/clodoaldomarques/authorizer-api`)

**Status**: Implementado — revisão MTI (`0100`/`0400`, merchant return `0100`/`200000`) aplicada em 2026-12-29

**Entrada**: `docs/stories/001-autorizacao-de-transacao.md` — "Como bandeira, quero enviar uma requisição completa de autorização de transação em JSON para que o sistema valide os campos, autentique o PIN, avalie o risco antifraude, bloqueie o valor no saldo e registre e responda a autorização."

## História de Usuário

Como bandeira, quero enviar uma requisição completa de autorização de transação em JSON para que o sistema valide os campos, autentique o PIN, avalie o risco antifraude, bloqueie o valor no saldo e registre e responda a autorização.

## Objetivo e Valor

Receber a requisição de autorização da bandeira, validar os dados, autenticar o PIN, avaliar o risco antifraude, bloquear o valor no `balances-api`, persistir a autorização aprovada, publicar o evento de autorização e responder `201` à bandeira.

Resultado esperado: uma autorização aprovada é gravada na base, gera um evento no tópico SNS configurado e retorna `201` com `authorization_id_response` e `response_code` `00`. Não foi definida métrica quantitativa de sucesso nesta história.

## Contexto Atual

- **Specs relacionadas**: Nenhuma
- **Documentos de referência**: `docs/specs/constitution.md`, `docs/specs/platform.md`, `AGENTS.md`, `README.md`, `docs/stories/001-autorizacao-de-transacao.md`
- **Estado atual relevante**: o projeto possui apenas as rotas de health `/health/live` e `/health/ready`; `internal/core/authorizer/{domain,application}` contém apenas `doc.go` e `ports` contém `HealthChecker`. O `config` já lê MySQL (`MYSQL_*`), SNS (`SNS_TOPIC_ARN`) e AWS (`AWS_*`). O MySQL local e o tópico SNS `authorizer-api-sns-topic` já estão na infraestrutura local.

## Escopo

### Incluído

- Endpoint `POST /v1/authorizations` para receber a requisição JSON da bandeira com os campos de autorização.
- Validação de presença e formatos/tamanhos dos campos conforme a história.
- Verificação de duplicidade por `rrn` + `stan` + `terminal_id` + `merchant_id`.
- Chamada sequencial aos serviços externos: autenticação do PIN, antifraude e `balances-api`.
- Mapeamento de recusas de negócio (`55`, `05`, `51`, `94`) e de falhas técnicas (`502`, `503`, `504`, falha interna `5xx`).
- Persistência da autorização aprovada em MySQL na tabela `authorizations`.
- Publicação de evento de autorização no tópico SNS configurado.
- Resposta `201` à bandeira com `authorization_id_response` e `response_code`.
- Propagação de `x-cid` e `x-tenant`, timeouts configuráveis subordinados ao deadline total de 2 segundos, resposta `504` em caso de timeout e mascaramento de PAN em logs.

### Fora do escopo

- Processamento do clearing (a movimentação definitiva do valor bloqueado ocorre no clearing, fora desta história).
- Captura, estorno, cancelamento e consulta de autorizações.
- Idempotência com reaproveitamento da autorização existente (duplicatas são rejeitadas com `response_code` `94`).
- Interface visual/UI e cadastro de lojistas, terminais ou cartões.
- Integração real com o emissor; o `authorization_id_response` é recebido/definido no contrato dos serviços externos conforme a spec.

## Atores e Sistemas

| Nome | Tipo | Papel |
|---|---|---|
| Bandeira | Ator externo | Envia a requisição de autorização em JSON e recebe a resposta HTTP. |
| authorizer-api | Serviço (este repositório) | Valida os campos, verifica duplicidade, orquestra as integrações, persiste a autorização, publica o evento e responde à bandeira. |
| Serviço de autenticação | Sistema externo | Valida o PIN Block enviado pelo `authorizer-api`. |
| Serviço de antifraude | Sistema externo | Avalia o risco da transação. |
| balances-api | Sistema externo | Bloqueia o valor da autorização; a movimentação definitiva ocorre no clearing. |
| MySQL | Banco de dados | Armazena as autorizações aprovadas na tabela `authorizations`. |
| Tópico SNS de autorização | Mensageria | Recebe o evento de autorização publicado pelo `authorizer-api`. |

## Fluxos e Comportamentos

### Fluxo principal

1. A bandeira envia `POST /v1/authorizations` com o JSON em `snake_case` contendo os 19 campos de entrada; a requisição tem o limite total de 2 segundos para ser concluída.
2. O sistema valida presença, formatos e tamanhos dos campos; se inválido, responde `400` sem chamar serviços, sem gravar e sem publicar evento.
3. O sistema verifica se já existe autorização com a mesma combinação `rrn` + `stan` + `terminal_id` + `merchant_id`; se duplicada, responde `201` com `response_code` `94`, sem `authorization_id_response`, sem chamar os serviços, sem gravar e sem publicar evento.
4. O sistema envia o PIN Block ao serviço de autenticação; se o PIN for recusado, responde `201` com `response_code` `55`, sem `authorization_id_response`, sem gravar e sem publicar evento.
5. O sistema envia a requisição ao serviço de antifraude; se o risco for recusado, responde `201` com `response_code` `05`, sem `authorization_id_response`, sem gravar e sem publicar evento.
6. O sistema solicita ao `balances-api` o bloqueio do valor da autorização; se o saldo for insuficiente, responde `201` com `response_code` `51`, sem `authorization_id_response`, sem gravar e sem publicar evento. O valor bloqueado só é movimentado em definitivo quando o clearing for processado (fora do escopo).
7. Após todas as validações aprovadas, o sistema grava a autorização na tabela `authorizations`, publica o evento de autorização no tópico SNS configurado e responde `201` à bandeira com `authorization_id_response` e `response_code` `00`, tudo dentro do limite total de 2 segundos.

### Fluxos alternativos

- Quando o PIN for inválido, a resposta é `201` com `response_code` `55` e o fluxo para sem persistência nem evento.
- Quando o antifraude recusar, a resposta é `201` com `response_code` `05` e o fluxo para sem persistência nem evento.
- Quando o `balances-api` indicar saldo insuficiente, a resposta é `201` com `response_code` `51` e o fluxo para sem persistência nem evento.
- Quando já existir autorização com a mesma chave de duplicidade, a resposta é `201` com `response_code` `94` e o fluxo para sem persistência nem evento.
- Quando um serviço externo falhar tecnicamente, o fluxo para sem persistência nem evento e responde `504` (timeout), `503` (indisponível) ou `502` (resposta inválida).
- Quando o limite total de 2 segundos da requisição for excedido, o processamento é interrompido/cancelado sem gravar autorização nem publicar evento, o `authorizer-api` responde HTTP `504` à bandeira e a bandeira responde ao cliente por conta própria.

### Erros e exceções

| Situação | Comportamento esperado | Status/código (se houver) |
|---|---|---|
| Campo ausente ou formato/tamanho inválido | Não chamar serviços, não gravar, não publicar evento | HTTP `400` |
| PIN inválido | Não gravar, não publicar evento | HTTP `201`, `response_code` `55` |
| Recusa do antifraude | Não gravar, não publicar evento | HTTP `201`, `response_code` `05` |
| Saldo insuficiente no `balances-api` | Não gravar, não publicar evento | HTTP `201`, `response_code` `51` |
| Requisição duplicada (`rrn` + `stan` + `terminal_id` + `merchant_id`) | Não chamar serviços, não gravar, não publicar evento | HTTP `201`, `response_code` `94` |
| Timeout em serviço externo | Não gravar, não publicar evento | HTTP `504` |
| Limite total de 2 segundos da requisição excedido | Interromper/cancelar o processamento; não gravar, não publicar evento; a bandeira responde ao cliente por conta própria | HTTP `504` |
| Serviço externo indisponível | Não gravar, não publicar evento | HTTP `503` |
| Resposta inválida de serviço externo | Não gravar, não publicar evento | HTTP `502` |
| Falha interna não mapeada | Não gravar, não publicar evento | HTTP `5xx` (código exato a confirmar pelo `sdd-plan`) |

## Regras de Negócio e Casos Limite

| ID | Regra ou caso limite | Origem |
|---|---|---|
| RN-01 | O ator que envia a requisição é a bandeira. | Confirmado pelo usuário (Rodada 1) |
| RN-02 | O escopo cobre somente a autorização; clearing, captura, estorno e consulta ficam fora. | Confirmado pelo usuário (Rodada 1) |
| RN-03 | Os campos de entrada são validados quanto à presença e aos formatos/tamanhos descritos na história. | Confirmado pelo usuário (Rodada 2) + `docs/stories/001-autorizacao-de-transacao.md` |
| RN-04 | As integrações são chamadas sequencialmente: autenticação do PIN → antifraude → `balances-api`. | Confirmado pelo usuário (Rodada 2) |
| RN-05 | Falha ou recusa em qualquer validação interrompe o fluxo sem gravar autorização e sem publicar evento. | Confirmado pelo usuário (Rodada 2) |
| RN-06 | A resposta de negócio é `201` para aprovada (`00`) e para recusas (`55`, `05`, `51`, `94`); validação inválida é `400`; falha técnica externa é `502`/`503`/`504`. | Confirmado pelo usuário (Rodadas 2 e 5) |
| RN-07 | Requisição duplicada é identificada por `rrn` + `stan` + `terminal_id` + `merchant_id` e rejeitada com `response_code` `94`. | Confirmado pelo usuário (Rodadas 2 e 5) |
| RN-08 | PIN inválido → `response_code` `55`; recusa do antifraude → `05`; saldo insuficiente → `51`. | Confirmado pelo usuário (Rodada 5) |
| RN-09 | Timeout → `504`; serviço indisponível → `503`; resposta inválida → `502`. | Confirmado pelo usuário (Rodada 5) |
| RN-10 | O valor bloqueado no `balances-api` é movimentado em definitivo apenas no processamento do clearing (fora do escopo). | História original (`docs/stories/001-autorizacao-de-transacao.md`) |
| RN-11 | Apenas autorizações aprovadas são gravadas em `authorizations` e publicadas no tópico. | Confirmado pelo usuário (Rodadas 2 e 4) |
| RN-12 | O evento SNS contém a autorização gravada (dados da transação + `authorization_id_response`, `response_code`, `created_at`). | Confirmado pelo usuário (Rodada 4) |
| RN-13 | A autorização deve ser concluída em até 2 segundos, considerando o tempo total da requisição (validação + chamadas externas + persistência + publicação + resposta). | Confirmado pelo usuário (Rodada 6) |
| RN-14 | Se o limite total de 2 segundos for excedido, o processamento é interrompido/cancelado sem gravar autorização nem publicar evento, o `authorizer-api` responde HTTP `504` à bandeira e a bandeira responde ao cliente por conta própria. | Confirmado pelo usuário (Rodada 6) |
| RN-15 | Cada chamada externa tem timeout configurável, e o conjunto fica limitado pelo deadline total de 2 segundos da requisição. | Confirmado pelo usuário (Rodada 6) |

## Contratos e Dados

### Entrada / requisição (ou comando)

`POST /v1/authorizations`, `Content-Type: application/json`, corpo JSON em `snake_case`. Todos os campos de entrada são obrigatórios.

| Campo/parâmetro | Tipo | Obrigatório | Regra |
|---|---|---|---|
| `pan` | string | sim | Número do cartão do portador ou token de rede; pode conter dígitos/token conforme a história. |
| `processing_code` | string | sim | 6 dígitos que identificam o tipo da transação (ex.: `003000` crédito à vista, `002000` débito). |
| `transaction_amount` | inteiro | sim | Valor total em centavos; não usar `float`. |
| `transmission_date_time` | string | sim | Data/hora de transmissão no formato `MMDDhhmmss`. |
| `stan` | string | sim | Número sequencial do terminal/adquirente para rastrear a transação. |
| `local_time_date` | string | sim | Hora (`hhmmss`) e data (`MMDD`) locais da maquininha. |
| `expiration_date` | string | sim | Data de validade do cartão no formato `AAMM`. |
| `mcc` | string | sim | 4 dígitos do ramo de atividade do lojista. |
| `pos_entry_mode` | string | sim | Modo de captura (ex.: `051`, `071`, `801`, `901`). |
| `card_sequence_number` | string | sim | Número de sequência do aplicativo no chip EMV. |
| `pos_condition_code` | string | sim | Código do ambiente da venda (ex.: `00`). |
| `track_2_data` | string | sim | Dados equivalentes à trilha magnética 2. |
| `rrn` | string | sim | Código alfanumérico de 12 posições para conciliação. |
| `terminal_id` | string | sim | Identificação do terminal POS (8 posições). |
| `merchant_id` | string | sim | Identificação do estabelecimento na adquirente (15 posições). |
| `card_acceptor_name_location` | string | sim | Nome fantasia, cidade e país do estabelecimento (40 posições). |
| `currency_code` | string | sim | Código numérico ISO 4217 da moeda (`986` para Real Brasileiro). |
| `pin_data` | string | sim | Bloco criptografado da senha (PIN Block). |
| `icc_emv_system_related_data` | string | sim | Dados do chip/contactless em TLV, incluindo ARQC, ATC e TVR. |

> **Nota**: `terminal_id` e `merchant_id` correspondem ao item "Terminal ID / Merchant ID" da história (8 e 15 posições). Os nomes em `snake_case` derivam dos nomes dos campos da história.

### Saída / resposta

JSON em `snake_case`:

| Campo | Tipo | Regra |
|---|---|---|
| `authorization_id_response` | string | Código de aprovação de 6 caracteres; presente na aprovação; omitido nas recusas de negócio (`05`, `51`, `55`, `94`). |
| `response_code` | string | 2 dígitos: `00` aprovada, `05` não autorizada, `51` saldo insuficiente, `55` senha incorreta, `94` duplicata. |

Status HTTP: `201` para aprovada e recusas de negócio; `400` para validação; `502`/`503`/`504` para falhas técnicas externas; `5xx` para falha interna. Corpo das respostas `400`/`5xx` a ser definido pelo `sdd-plan` com o usuário.

### Eventos, integrações e headers

- **Headers**: propagar `x-cid` e `x-tenant` às integrações e ao evento de autorização.
- **Serviço de autenticação**: chamada HTTP/JSON para validar o PIN Block; aprovação ou recusa (`55`); contrato REST/JSON mínimo a ser definido na spec (`sdd-plan`).
- **Serviço de antifraude**: chamada HTTP/JSON para avaliar o risco; aprovação ou recusa (`05`); contrato REST/JSON mínimo a ser definido na spec (`sdd-plan`).
- **balances-api**: chamada HTTP/JSON para bloquear o valor da autorização; confirmação de bloqueio ou saldo insuficiente (`51`); contrato REST/JSON mínimo a ser definido na spec (`sdd-plan`).
- **Tópico SNS**: publicar evento no tópico configurado em `SNS_TOPIC_ARN` (`authorizer-api-sns-topic` no ambiente local) com a autorização gravada (dados da transação + `authorization_id_response`, `response_code`, `created_at`).
- **Timeout**: cada chamada externa deve ter timeout configurável.

### Persistência / schema

Tabela MySQL `authorizations`, gravando apenas autorizações aprovadas:

- os 19 campos de entrada da requisição;
- `authorization_id_response`;
- `response_code`;
- `created_at`.

A combinação `rrn` + `stan` + `terminal_id` + `merchant_id` identifica a duplicidade.

### Erros e status

| Situação | Status/código | Corpo/mensagem |
|---|---|---|
| Validação de campos | HTTP `400` | Corpo de erro a definir pelo `sdd-plan` |
| PIN inválido | HTTP `201`, `response_code` `55` | JSON de resposta sem `authorization_id_response` |
| Recusa do antifraude | HTTP `201`, `response_code` `05` | JSON de resposta sem `authorization_id_response` |
| Saldo insuficiente | HTTP `201`, `response_code` `51` | JSON de resposta sem `authorization_id_response` |
| Duplicata | HTTP `201`, `response_code` `94` | JSON de resposta sem `authorization_id_response` |
| Timeout externo | HTTP `504` | Corpo de erro a definir pelo `sdd-plan` |
| Serviço externo indisponível | HTTP `503` | Corpo de erro a definir pelo `sdd-plan` |
| Resposta inválida de serviço externo | HTTP `502` | Corpo de erro a definir pelo `sdd-plan` |
| Falha interna | HTTP `5xx` | Corpo de erro e código exato a definir pelo `sdd-plan` |

## Requisitos Não Funcionais

- **Segurança/isolamento**: a rota de negócio fica atrás do middleware de auth do `core-sdk` (gateway com `x-tenant`/`x-caller`); propagar `x-tenant`. Mascarar `pan` nos logs (ex.: 6 primeiros + 4 últimos); nunca logar `pin_data`, `track_2_data` nem `icc_emv_system_related_data`. Persistir os campos recebidos conforme decisão, protegendo segredos e credenciais.
- **Observabilidade**: toda requisição passa por tracer/logger/telemetria do `core-sdk`; propagar `x-cid` e `x-tenant` às chamadas externas e ao evento; usar spans e logs estruturados sem expor dados sensíveis.
- **Performance/limites**: a autorização deve ser concluída em até **2 segundos**, considerando o tempo total da requisição (validação + chamadas externas + persistência + publicação + resposta). Se o limite for excedido, o processamento é interrompido/cancelado, o `authorizer-api` responde HTTP `504` à bandeira e a bandeira responde ao cliente por conta própria; não deve gravar autorização nem publicar evento. Cada chamada externa tem timeout configurável, subordinado ao deadline total de 2 segundos. Não há paginação neste endpoint de criação.
- **Configuração/ambiente**: reutilizar `MYSQL_*`, `SNS_TOPIC_ARN` e `AWS_*` existentes; adicionar configuração para URLs/endpoints e timeouts por chamada dos serviços externos, subordinados ao deadline total de 2 segundos (nomes das variáveis e valores default por chamada a definir pelo `sdd-plan`).
- **Compatibilidade/retrocompatibilidade**: novo endpoint e nova tabela; não há contrato existente de autorização a preservar. Atualizar `api/openapi.yaml` (se criado), `docs/specs/platform.md` e docs afetados na spec.
- **Outros**: valores monetários no domínio com `shopspring/decimal` (nunca `float64`), conforme a constituição; persistência concluída antes da publicação do evento.

## Critérios de Aceite Preliminares

### US1 — Autorização aprovada (Prioridade: P1)

Como bandeira, quero enviar uma autorização válida e receber a aprovação.

**Por que esta prioridade**: é o fluxo principal da funcionalidade.

**Teste independente**: `POST /v1/authorizations` com payload válido e fakes/mocks retornando aprovação em PIN, antifraude e bloqueio.

**Cenários de aceitação**:

1. **Dado** uma requisição válida e não duplicada, **Quando** o PIN é válido, o antifraude aprova e o `balances-api` bloqueia o valor, **Então** o sistema grava a autorização em `authorizations`, publica o evento no tópico SNS e responde HTTP `201` com `response_code` `00` e `authorization_id_response`.
2. **Dado** uma requisição válida, **Quando** o fluxo é executado, **Então** as integrações são chamadas na ordem autenticação do PIN → antifraude → `balances-api`.

### US2 — Recusas de negócio (Prioridade: P1)

Como bandeira, quero receber o `response_code` correspondente quando a autorização for recusada.

**Por que esta prioridade**: cobre as recusas previstas no contrato da bandeira.

**Teste independente**: payloads válidos com fakes/mocks retornando recusa em cada etapa separadamente.

**Cenários de aceitação**:

1. **Dado** um PIN inválido, **Quando** a autorização é processada, **Então** a resposta é HTTP `201` com `response_code` `55` e sem `authorization_id_response`, sem gravar autorização e sem publicar evento.
2. **Dado** uma recusa do antifraude, **Quando** a autorização é processada, **Então** a resposta é HTTP `201` com `response_code` `05` e sem `authorization_id_response`, sem gravar autorização e sem publicar evento.
3. **Dado** saldo insuficiente no `balances-api`, **Quando** a autorização é processada, **Então** a resposta é HTTP `201` com `response_code` `51` e sem `authorization_id_response`, sem gravar autorização e sem publicar evento.

### US3 — Validação de campos (Prioridade: P1)

Como bandeira, quero que requisições inválidas sejam rejeitadas antes das integrações.

**Por que esta prioridade**: evita chamadas e efeitos colaterais com dados inválidos.

**Teste independente**: payloads com campo ausente e com formato/tamanho inválido.

**Cenários de aceitação**:

1. **Dado** um payload com campo obrigatório ausente ou formato/tamanho inválido, **Quando** a requisição chega ao endpoint, **Então** o sistema responde HTTP `400`, não chama autenticação, antifraude nem `balances-api`, não grava autorização e não publica evento.

### US4 — Rejeição de duplicata (Prioridade: P2)

Como bandeira, quero que uma requisição repetida seja rejeitada sem repetir efeitos.

**Por que esta prioridade**: evita duplicidade de autorizações e eventos para a mesma transação.

**Teste independente**: enviar duas vezes a mesma combinação `rrn` + `stan` + `terminal_id` + `merchant_id`.

**Cenários de aceitação**:

1. **Dado** que já existe autorização com a mesma combinação `rrn` + `stan` + `terminal_id` + `merchant_id`, **Quando** uma nova requisição chega, **Então** o sistema responde HTTP `201` com `response_code` `94` e sem `authorization_id_response`, sem chamar os serviços externos, sem gravar nova autorização e sem publicar evento.

### US5 — Falhas técnicas em serviços externos (Prioridade: P1)

Como operador do serviço, quero que falhas técnicas externas não deixem efeitos parciais.

**Por que esta prioridade**: garante consistência entre resposta, persistência e evento.

**Teste independente**: fakes/mocks simulando timeout, indisponibilidade e resposta inválida em cada serviço externo.

**Cenários de aceitação**:

1. **Dado** um timeout em serviço externo, **Quando** a autorização é processada, **Então** o sistema responde HTTP `504`, sem gravar autorização e sem publicar evento.
2. **Dado** um serviço externo indisponível, **Quando** a autorização é processada, **Então** o sistema responde HTTP `503`, sem gravar autorização e sem publicar evento.
3. **Dado** uma resposta inválida de serviço externo, **Quando** a autorização é processada, **Então** o sistema responde HTTP `502`, sem gravar autorização e sem publicar evento.

### US6 — Limite total de 2 segundos (Prioridade: P1)

Como bandeira, quero que a autorização seja concluída em até 2 segundos e, se isso não ocorrer, receber timeout para responder ao cliente por conta própria.

**Por que esta prioridade**: o tempo de resposta é requisito não funcional obrigatório do fluxo de autorização.

**Teste independente**: fakes/mocks com atraso controlado abaixo e acima de 2 segundos, medindo o tempo total da requisição.

**Cenários de aceitação**:

1. **Dado** um processamento que conclui todas as etapas em até 2 segundos, **Quando** a autorização é processada, **Então** a resposta é enviada dentro do limite de 2 segundos.
2. **Dado** um processamento que excede o limite total de 2 segundos (ex.: chamada externa lenta), **Quando** o limite é atingido, **Então** o `authorizer-api` responde HTTP `504` à bandeira, interrompe/cancela o processamento sem gravar autorização nem publicar evento, e a bandeira responde ao cliente por conta própria.

## Decisões Complementares (sdd-plan)

| # | Decisão | Origem |
|---|---|---|
| DC1 | `authorization_id_response` é gerado pelo próprio `authorizer-api` como código alfanumérico maiúsculo `[A-Z0-9]{6}` usando `crypto/rand`. | Confirmado pelo usuário (sdd-plan Rodada 5) |
| DC2 | Contrato de autenticação: `POST {AUTH_SERVICE_URL}/v1/pin-authentication` com `{pan, pin_data, card_sequence_number, track_2_data, icc_emv_system_related_data}`; resposta HTTP `200` com `{approved: bool}`; qualquer outro status, timeout ou resposta inválida é falha técnica. | Confirmado pelo usuário (sdd-plan Rodada 1) |
| DC3 | Contrato de antifraude: `POST {ANTIFRAUD_URL}/v1/fraud-evaluations` com `{pan, processing_code, transaction_amount, currency_code, mcc, merchant_id, terminal_id, card_acceptor_name_location, rrn, stan, transmission_date_time, local_time_date, pos_entry_mode, pos_condition_code, card_sequence_number}`; resposta HTTP `200` com `{approved: bool}`. | Confirmado pelo usuário (sdd-plan Rodada 1) |
| DC4 | Contrato do `card-api`: `POST {CARD_API_URL}/v1/cards/lookup` com `{"pan":"..."}`; resposta HTTP `200` com `{"account_id":"00000000-0000-4000-8000-000000000001"}` (`account_id` string UUID canônico, minúsculo); HTTP `404` (cartão não encontrado) resulta em HTTP `201` com `response_code` `05`. Headers `x-cid` e `x-tenant` nas chamadas. | Confirmado pelo usuário (sdd-plan Rodada 3); atualizado para UUID em 2026-12-27 (balances-api spec 006) |
| DC5 | O `account_id` é obtido no `card-api` a partir do PAN; o `card-api` é chamado após o antifraude e antes do `balances-api`. | Confirmado pelo usuário (sdd-plan Rodadas 2 e 3) |
| DC6 | No `balances-api`, `org_id` é o valor do header `x-tenant`. | Confirmado pelo usuário (sdd-plan Rodada 2) |
| DC7 | O bloqueio no `balances-api` é uma transferência `available` DEBIT com regra `consider_available_balance` e `blocked` CREDIT, convertendo `transaction_amount` de centavos para decimal em reais (ex.: `1234` → `"12.34"`). | Confirmado pelo usuário (sdd-plan Rodada 2) |
| DC8 | Contrato do `balances-api`: `POST {BALANCES_API_URL}/v1/balances/accounts/entries` (contrato real de `/home/clodoaldo/Projects/balances-api/api/openapi.yaml`, operação `processEntry`), com `correlation_id` UUID (dependência direta `github.com/google/uuid`), `processing_code` = `processing_code` da transação, `account_id` UUID string recebido do `card-api` (ex.: `00000000-0000-4000-8000-000000000001`), `org_id`, `impacts`; HTTP `200` confirma o bloqueio; HTTP `400` `ERR0003` com `error` contendo `insuficient balance` → `response_code` `51`; outros `400`/`4xx`/`5xx` são falha técnica. | Confirmado pelo usuário (sdd-plan Rodada 2) |
| DC9 | Falhas técnicas: timeout/deadline → HTTP `504`; conexão recusada/erro de rede ou HTTP `5xx` → HTTP `503`; HTTP `4xx` inesperado ou corpo `2xx` inválido → HTTP `502`; falha interna não mapeada → HTTP `500`. Nenhuma grava autorização nem publica evento. | Confirmado pelo usuário (sdd-plan Rodada 3) |
| DC10 | Corpo de erro HTTP `400`/`4xx`/`5xx` = `{"error":"mensagem curta sem detalhes internos"}`; mensagens padronizadas: `invalid payload`, `validation failed: <field>`, `dependency unavailable`, `dependency timeout`, `invalid dependency response`, `internal server error`. | Confirmado pelo usuário (sdd-plan Rodada 5) |
| DC11 | Duplicidade garantida por índice único em `(rrn, stan, terminal_id, merchant_id)`; corrida no insert (MySQL `1062`) → HTTP `201` com `response_code` `94`; recusas não gravadas podem ser reenviadas. | Confirmado pelo usuário (sdd-plan Rodada 3) |
| DC12 | Validação dos 19 campos: todos obrigatórios; `processing_code` 6 dígitos; `transaction_amount` inteiro > 0; `transmission_date_time` `MMDDhhmmss`; `local_time_date` `hhmmssMMDD`; `stan` 6 dígitos; `expiration_date` `AAMM`; `mcc` 4 dígitos; `pos_entry_mode` 3 dígitos; `card_sequence_number` 3 dígitos; `pos_condition_code` 2 dígitos; `rrn` 12 alfanuméricos; `terminal_id` 8; `merchant_id` 15; `card_acceptor_name_location` 1–40; `currency_code` 3 dígitos; `pan`, `track_2_data`, `pin_data` 1–255; `icc_emv_system_related_data` 1–4096. | Confirmado pelo usuário (sdd-plan Rodada 4) |
| DC13 | Configuração: URLs base `AUTH_SERVICE_URL`, `ANTIFRAUD_URL`, `CARD_API_URL`, `BALANCES_API_URL` (paths fixos no código); timeouts em duração Go `AUTH_SERVICE_TIMEOUT`, `ANTIFRAUD_TIMEOUT`, `CARD_API_TIMEOUT`, `BALANCES_API_TIMEOUT` com default `500ms`; deadline total fixo de 2s no handler. | Confirmado pelo usuário (sdd-plan Rodadas 4 e 6) |
| DC14 | Schema `authorizations`: `id BIGINT AUTO_INCREMENT PRIMARY KEY`; `transaction_amount BIGINT`; strings com tamanhos da história (demais `VARCHAR(255)`); `icc_emv_system_related_data TEXT`; `authorization_id_response CHAR(6)`; `response_code CHAR(2)`; `created_at DATETIME(3) DEFAULT CURRENT_TIMESTAMP(3)`; `UNIQUE KEY uq_authorizations_duplicate (rrn, stan, terminal_id, merchant_id)`. | Confirmado pelo usuário (sdd-plan Rodada 4) |
| DC15 | DDL em `scripts/sql/init.sql` (sem ferramenta de migração); `/health/ready` verifica MySQL e SNS; atualizar `.env.example`, `docker-compose.yaml`, `scripts/k8s/configmap.yaml` e `scripts/docker/mockserver/expectations.json`; criar `api/openapi.yaml`. | Confirmado pelo usuário (sdd-plan Rodada 4) |
| DC16 | Logs sem body (`logger.InterceptorWithConfig` com `LogRequestBody=false`; o interceptor padrão do `core-sdk` loga o body cru e `redactSensitive` é no-op); nunca logar `pin_data`, `track_2_data`, `icc_emv_system_related_data`; PAN em logs de negócio sempre mascarado (6 primeiros + 4 últimos); publisher SNS não loga o payload do evento. | Confirmado pelo usuário (sdd-plan Rodada 5) |
| DC17 | Spans para o caso de uso e para cada etapa (autenticação, antifraude, `card-api`, `balances-api`, persistência, evento) com atributos de negócio `rrn`, `stan`, `terminal_id`, `merchant_id`, `response_code`; propagar `x-cid` e `x-tenant` nos headers das chamadas HTTP e no evento; nunca atributos com PAN/PIN/Track2/EMV. | Confirmado pelo usuário (sdd-plan Rodada 5) |
| DC18 | Evento SNS no envelope `core-sdk/pkg/aws/sns.Event`: `{event_id, event_type: "authorization.approved", event_data: {19 campos + authorization_id_response, response_code, created_at, x_cid, x_tenant}, event_date}`. | Confirmado pelo usuário (sdd-plan Rodada 5) |
| DC19 | A autorização é gravada em transação MySQL, o evento é publicado no SNS e o commit só ocorre após sucesso do SNS; se o SNS falhar, a transação é revertida e a resposta é HTTP `503` (`dependency unavailable`), sem autorização persistida. | Confirmado pelo usuário (sdd-plan Rodada 2) |
| DC20 | Default das 4 URLs no código é `""`; `.env.example`, compose e MockServer usam `http://localhost:1080`/`http://mockserver:1080`; `scripts/k8s/configmap.yaml` aponta para `http://mockserver:1080`; `created_at` e `event_date` do evento SNS em RFC3339 UTC (a resposta HTTP segue D13, apenas com `authorization_id_response` e `response_code`); banco grava `DATETIME(3)` em UTC (`loc=UTC`). | Confirmado pelo usuário (sdd-plan Rodada 6) |
| DC21 | `mti` é obrigatório e validado por `^[0-9]{4}$`; `0400` identifica reversão do bloqueio e qualquer outro MTI (incluindo `0100` e merchant return `0100`/`200000`) segue o fluxo padrão de autorização. Substitui a contagem de 19 campos de DC12 acrescentando `mti`. | Confirmado pelo usuário (revisão MTI 2026-12-29) |
| DC22 | `mti` é persistido em `authorizations.mti`, incluído em `event_data.mti` e faz parte da chave única `(rrn, stan, terminal_id, merchant_id, mti)` (atualiza DC11, DC14 e DC18); o `event_type` permanece `authorization.approved`. | Confirmado pelo usuário (revisão MTI 2026-12-29) |
| DC23 | Reversão `0400`: após checar duplicidade, localiza a autorização original `0100` pelo mesmo `rrn`/`stan`/`terminal_id`/`merchant_id` (ausente → `201`/`05`, sem efeitos); consulta o `card-api` pelo PAN da requisição; estorna no `balances-api` com `available` CREDIT (sem regras) e `blocked` DEBIT com `consider_blocked_balance`; não chama PIN nem antifraude; persiste, publica evento `mti=0400` e responde `201`/`00` com novo `authorization_id_response`. | Confirmado pelo usuário (revisão MTI 2026-12-29) |
| DC24 | Merchant return (`mti=0100` com `processing_code=200000`) executa o mesmo fluxo completo de autorização: PIN → antifraude → `card-api` → `balances-api` (bloqueio `available` DEBIT/`blocked` CREDIT) → persistência → evento → resposta. | Confirmado pelo usuário (revisão MTI 2026-12-29) |
| DC25 | O `mti` é enviado nos payloads de PIN e antifraude (atualiza DC2 e DC3); `card-api` permanece inalterado; `balances-api` recebe os impactos de estorno na reversão; OpenAPI, MockServer, documentação e DDL são atualizados na mesma alteração. | Confirmado pelo usuário (revisão MTI 2026-12-29) |

## Perguntas e Respostas do Planejamento (sdd-plan)

| Rodada | Pergunta | Resposta do usuário |
|---|---|---|
| 1 | Origem do `authorization_id_response`? | Gerado pelo próprio `authorizer-api` (6 caracteres alfanuméricos) |
| 1 | Contratos de autenticação e antifraude? | Contratos REST/JSON propostos confirmados (DC2, DC3) |
| 1 | Contrato do `balances-api`? | Usar o contrato real de `/home/clodoaldo/Projects/balances-api/api/openapi.yaml` (`POST /v1/balances/accounts/entries`) |
| 2 | Origem do `account_id` e `org_id`? | `account_id` via `card-api`; `org_id` = `x-tenant` |
| 2 | Semântica do bloqueio no `balances-api`? | Transferência `available` DEBIT com `consider_available_balance` + `blocked` CREDIT; centavos → decimal em reais |
| 2 | `processing_code`, `correlation_id` e respostas do `balances-api`? | Replicar `processing_code`; UUID com `github.com/google/uuid`; `200` confirmado; `400` `ERR0003` com `insuficient balance` → `51`; demais falha técnica |
| 2 | Quando commitar a transação? | Após o SNS: insert em transação, publica SNS, depois commit; falha do SNS → rollback + `503` |
| 3 | Contrato do `card-api` e ordem? | `POST /v1/cards/lookup` `{"pan"}` → `{"account_id":"00000000-0000-4000-8000-000000000001"}` (UUID string); após antifraude e antes do `balances-api`; `404` → `201`/`05` |
| 3 | Mapeamento de falhas técnicas e corpo de erro? | `504` timeout/deadline; `503` conexão/5xx; `502` 4xx inesperado/corpo inválido; `500` falha interna; corpo `{"error":"..."}` |
| 3 | Duplicidade e corrida? | Índice único `(rrn, stan, terminal_id, merchant_id)`; conflito no insert → `201`/`94`; recusas não gravadas podem ser reenviadas |
| 4 | Regras de validação dos 19 campos? | Todas as regras propostas confirmadas (DC12) |
| 4 | Nomes/formato das env vars? | URLs base + timeouts em duração Go (DC13) |
| 4 | Deadline total e timeouts default? | Deadline total fixo de 2s; timeout default `500ms` por chamada |
| 4 | Schema da tabela `authorizations`? | `id` auto incremento + índice único nos 4 campos (DC14) |
| 4 | DDL, readiness e infra local? | `scripts/sql/init.sql`; readiness MySQL e SNS; atualizar infra local e MockServer (DC15) |
| 5 | Logs e dados sensíveis? | Sem body nos logs (`LogRequestBody=false`), sem dados sensíveis, PAN mascarado (DC16) |
| 5 | Tracing/spans? | Spans por etapa + atributos de negócio (DC17) |
| 5 | Estrutura do evento SNS? | Envelope `core-sdk` (DC18) |
| 5 | Geração do `authorization_id_response`? | Alfanumérico maiúsculo `[A-Z0-9]{6}` |
| 5 | Mensagens de erro? | Mensagens padronizadas (DC10) |
| 6 | Defaults das URLs? | Default vazio no código; MockServer na infra local/compose/k8s (DC20) |
| 6 | Formato/timezone de `created_at`? | RFC3339 UTC no evento/resposta e `DATETIME(3)` UTC no banco |
| 7 | O que é o MTI `0400`? | Reversão do bloqueio (DC23) |
| 7 | Qual o fluxo do MTI `0100` com `processing_code` `200000`? | Mesmo fluxo da autorização (DC24) |
| 7 | Contrato do novo campo `mti`? | Persistir, propagar e incluir na chave de duplicidade (DC21, DC22, DC25) |

## Decisões Confirmadas

| # | Decisão | Origem |
|---|---|---|
| D1 | Ator principal é a bandeira. | Confirmado pelo usuário (Rodada 1) |
| D2 | Escopo somente de autorização; clearing, captura, estorno e consulta fora do escopo. | Confirmado pelo usuário (Rodada 1) |
| D3 | Sucesso = autorização aprovada gravada, evento publicado e HTTP `201` retornado; sem métrica quantitativa nesta história. | Confirmado pelo usuário (Rodada 1) |
| D4 | Serviços de autenticação, antifraude e `balances-api` já existem fora do repo; contratos a definir. | Confirmado pelo usuário (Rodada 1) |
| D5 | Validar presença e formatos/tamanhos dos campos. | Confirmado pelo usuário (Rodada 2) |
| D6 | Integrações chamadas sequencialmente: autenticação do PIN → antifraude → `balances-api`. | Confirmado pelo usuário (Rodada 2) |
| D7 | Falha ou recusa interrompe o fluxo sem gravar autorização nem publicar evento. | Confirmado pelo usuário (Rodada 2) |
| D8 | Aprovada/recusa de negócio: HTTP `201` com `response_code`; validação: `400`; falha interna/externa: `5xx`. | Confirmado pelo usuário (Rodada 2) |
| D9 | Duplicata identificada por `rrn` + `stan` + `terminal_id` + `merchant_id` e rejeitada. | Confirmado pelo usuário (Rodadas 2 e 5) |
| D10 | Endpoint `POST /v1/authorizations`. | Confirmado pelo usuário (Rodada 3) |
| D11 | Campos JSON em `snake_case`. | Confirmado pelo usuário (Rodada 3) |
| D12 | `transaction_amount` inteiro em centavos; demais campos string; sem `float`. | Confirmado pelo usuário (Rodada 3) |
| D13 | `authorization_id_response` e `response_code` aparecem somente na resposta. | Confirmado pelo usuário (Rodada 3) |
| D14 | Contratos REST/JSON mínimos dos serviços externos definidos nesta spec (`sdd-plan`). | Confirmado pelo usuário (Rodada 3) |
| D15 | Tabela MySQL `authorizations` com os 19 campos de entrada, `authorization_id_response`, `response_code` e `created_at`; gravar somente aprovadas. | Confirmado pelo usuário (Rodada 4) |
| D16 | Publicar no tópico SNS configurado (`SNS_TOPIC_ARN` / `authorizer-api-sns-topic`) a autorização completa gravada. | Confirmado pelo usuário (Rodada 4) |
| D17 | Duplicata responde HTTP `201` com `response_code` `94` e sem `authorization_id_response`. | Confirmado pelo usuário (Rodada 4) |
| D18 | Persistir os campos recebidos; nunca logar `pin_data`, `track_2_data`, `icc_emv_system_related_data`; mascarar `pan` nos logs (6 primeiros + 4 últimos). | Confirmado pelo usuário (Rodada 4) |
| D19 | Propagar `x-cid` e `x-tenant` às integrações e ao evento; timeouts configuráveis por chamada externa. | Confirmado pelo usuário (Rodada 4) |
| D20 | Recusas de negócio: PIN `55`, antifraude `05`, saldo `51`. | Confirmado pelo usuário (Rodada 5) |
| D21 | Falhas técnicas: timeout `504`, indisponível `503`, resposta inválida `502`. | Confirmado pelo usuário (Rodada 5) |
| D22 | Critérios de aceite US1–US6 com prioridades definidas (US1 P1, US2 P1, US3 P1, US4 P2, US5 P1, US6 P1). | Confirmado pelo usuário (Rodadas 5 e 6) |
| D23 | ID/slug `001-autorizacao-de-transacao`. | Confirmado pelo usuário (Rodada 5) |
| D24 | Arquitetura hexagonal, `x-cid`/`x-tenant`, persistência transacional antes de efeito externo e valores monetários com `shopspring/decimal`. | Derivado de `docs/specs/constitution.md` e `docs/specs/platform.md` |
| D25 | A autorização deve ser concluída em até 2 segundos, considerando o tempo total da requisição (validação + chamadas externas + persistência + publicação + resposta). | Confirmado pelo usuário (Rodada 6) |
| D26 | Se o limite total de 2 segundos for excedido, o `authorizer-api` responde HTTP `504` à bandeira, sem `response_code` de negócio. | Confirmado pelo usuário (Rodada 6) |
| D27 | Ao estourar o limite de 2 segundos, o processamento é interrompido/cancelado sem gravar autorização nem publicar evento; a bandeira responde ao cliente por conta própria. | Confirmado pelo usuário (Rodada 6) |
| D28 | Cada chamada externa tem timeout configurável e o conjunto fica limitado pelo deadline total de 2 segundos da requisição. | Confirmado pelo usuário (Rodada 6) |
| D29 | Campo `mti` obrigatório no payload (`[0-9]{4}`), persistido, propagado e incluído na chave de duplicidade. | Confirmado pelo usuário (revisão MTI 2026-12-29) |
| D30 | MTI `0400` = reversão do bloqueio, sem PIN nem antifraude, com localização da original `0100` e estorno no `balances-api`. | Confirmado pelo usuário (revisão MTI 2026-12-29) |
| D31 | MTI `0100` com `processing_code` `200000` (merchant return) segue o mesmo fluxo completo da autorização. | Confirmado pelo usuário (revisão MTI 2026-12-29) |
| D32 | Reversão sem autorização original `0100` correspondente responde `201`/`05`, sem efeitos colaterais. | Decisão de implementação (revisão MTI 2026-12-29) |
| D33 | Evento de reversão mantém `event_type` `authorization.approved`, com `mti=0400` em `event_data`. | Decisão de implementação (revisão MTI 2026-12-29) |

## Perguntas e Respostas do Refinamento

| Rodada | Pergunta | Resposta do usuário |
|---|---|---|
| 1 | Quem é o ator principal? | Bandeira |
| 1 | Qual o escopo? | Somente autorização; clearing, captura, estorno e consulta fora |
| 1 | Como medir sucesso? | Fluxo completo com autorização gravada, evento publicado e resposta `201` |
| 1 | Qual a situação dos serviços externos? | Já existem fora do repo; contratos a definir |
| 2 | Quais validações aplicar? | Presença + formatos/tamanhos descritos na história |
| 2 | Qual a ordem das integrações? | Sequencial: autenticação PIN → antifraude → `balances-api` |
| 2 | O que fazer em falha/recusa? | Interromper sem gravar autorização nem publicar evento |
| 2 | Como responder à bandeira? | `201` para aprovada/recusa de negócio com `response_code`; `400` validação; `5xx` falha técnica |
| 2 | Requisições duplicadas? | Rejeitar duplicata com `response_code` de erro |
| 3 | Qual método/rota? | `POST /v1/authorizations` |
| 3 | Convenção de nomes JSON? | `snake_case` |
| 3 | Tipos JSON? | `transaction_amount` inteiro em centavos; demais strings |
| 3 | `authorization_id_response` e `response_code` no request? | Não; somente na resposta |
| 3 | Contratos dos serviços externos? | Definir nesta spec (REST/JSON mínimos) |
| 4 | O que persistir? | Tabela `authorizations` com os 19 campos + `authorization_id_response`, `response_code`, `created_at`; somente aprovadas |
| 4 | Como publicar o evento? | SNS configurado com a autorização completa |
| 4 | Como rejeitar duplicata? | HTTP `201` com `response_code` `94` e sem `authorization_id_response` |
| 4 | Tratamento de dados sensíveis? | Persistir campos; não logar `pin_data`, `track_2_data`, `icc_emv_system_related_data`; mascarar `pan` nos logs (6+4) |
| 4 | NFRs operacionais? | Propagar `x-cid` e `x-tenant`; timeouts configuráveis; falhas externas mapeadas para `5xx` |
| 5 | Chave de duplicidade? | `rrn` + `stan` + `terminal_id` + `merchant_id` |
| 5 | Mapeamento de recusas? | PIN `55`, antifraude `05`, saldo `51` |
| 5 | Falhas técnicas externas? | Timeout `504`, indisponível `503`, resposta inválida `502` |
| 5 | Critérios de aceite US1–US5? | Confirmados com prioridades P1/P1/P1/P2/P1 |
| 5 | ID/slug? | `001-autorizacao-de-transacao` |
| 6 | O limite de 2 segundos cobre o quê? | Tempo total da requisição (validação + chamadas externas + persistência + publicação + resposta) |
| 6 | Como o `authorizer-api` responde ao estourar 2s? | HTTP `504` para a bandeira, sem `response_code` de negócio |
| 6 | O que fazer com persistência e evento ao estourar 2s? | Interromper/cancelar sem gravar autorização nem publicar evento; a bandeira responde ao cliente por conta própria |
| 6 | Como relacionar timeouts por chamada com o limite de 2s? | Timeouts por chamada configuráveis, com o conjunto limitado pelo deadline total de 2s |
| 6 | Critérios de aceite US6 (limite total de 2s)? | Confirmado com prioridade P1 |

## Premissas e Dependências

- A história original está em `docs/stories/001-autorizacao-de-transacao.md`.
- Os serviços de autenticação, antifraude e `balances-api` já existem fora deste repositório e serão chamados por HTTP/JSON; os contratos mínimos serão definidos na spec gerada pelo `sdd-plan`.
- O MySQL, o SNS (`authorizer-api-sns-topic`) e o gateway de auth (`x-tenant`/`x-caller`) já fazem parte da plataforma do projeto (`docs/specs/platform.md`).
- O projeto segue os princípios de `docs/specs/constitution.md` (hexagonal, observabilidade, efeitos colaterais ordenados, `shopspring/decimal`).
- Duração default dos timeouts por chamada e nomes das variáveis de ambiente das integrações dependem da spec; o deadline total de 2 segundos da requisição é requisito confirmado.

## Pendências em Aberto

Todas as pendências do refinamento foram resolvidas nas rodadas do `sdd-plan` e registradas em **Decisões Complementares (sdd-plan)** (DC1–DC20), e a revisão MTI de 2026-12-29 está registrada em DC21–DC25 e D29–D33. Não há pendência bloqueante para a implementação.

## Próximo Passo

Executar a skill `sdd-implement` com a spec `docs/specs/001-autorizacao-de-transacao/`.

> Este arquivo permanece em `docs/plan/001-autorizacao-de-transacao/refinement.md` até a conclusão do `sdd-implement`; a exclusão só acontece após a implementação, mediante solicitação/confirmação do usuário.
