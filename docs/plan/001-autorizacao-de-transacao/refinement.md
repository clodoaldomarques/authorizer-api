# Refinamento: Autorização de Transação

**ID**: 001

**Slug**: 001-autorizacao-de-transacao

**Data**: 2026-12-26

**Última revisão**: 2026-12-29

**Repo**: `github.com/clodoaldomarques/authorizer-api` (`https://github.com/clodoaldomarques/authorizer-api`)

**Status**: Implementação concluída em 2026-12-29 — revisão `authorization_id` UUIDv5, `mti` de resposta e remoção da reversão `0400` implementada e verificada; plano mantido em `docs/plan/` até confirmação do usuário

**Entrada**: `docs/stories/001-autorizacao-de-transacao.md` — "Como bandeira, quero enviar uma requisição completa de autorização de transação em JSON para que o sistema valide os campos, autentique o PIN, avalie o risco antifraude, bloqueie o valor no saldo e registre e responda a autorização."

## História de Usuário

Como bandeira, quero enviar uma requisição completa de autorização de transação em JSON para que o sistema valide os campos, autentique o PIN, avalie o risco antifraude, bloqueie o valor no saldo e registre e responda a autorização.

## Objetivo e Valor

Receber a requisição de autorização da bandeira, validar os dados (incluindo `mti` no formato `^0[0-9]{3}$`), calcular o `authorization_id` UUIDv5 determinístico a partir dos 9 campos definidos para detectar duplicidade, autenticar o PIN, avaliar o risco antifraude, bloquear o valor no `balances-api`, persistir a autorização aprovada, publicar o evento de autorização e responder `201` à bandeira com o `mti` de resposta derivado do request.

Resultado esperado: uma autorização aprovada é gravada na base com `authorization_id` UUIDv5, gera um evento no tópico SNS configurado contendo `authorization_id` e `mti` do request e retorna `201` com `mti` de resposta (ex.: `0100` → `0110`), `authorization_id_response` e `response_code` `00`. Recusas de negócio retornam `201` com `mti` de resposta e `response_code` sem `authorization_id_response`. Não foi definida métrica quantitativa de sucesso nesta história.

## Contexto Atual

- **Specs relacionadas**: Nenhuma
- **Documentos de referência**: `docs/specs/constitution.md`, `docs/specs/platform.md`, `AGENTS.md`, `README.md`, `docs/stories/001-autorizacao-de-transacao.md`
- **Estado atual relevante**: o endpoint `POST /v1/authorizations` está implementado na branch `001-autorizacao-de-transacao` (spec 001, incluindo a revisão MTI anterior). O domínio usa a struct `DuplicateKey` `{RRN, STAN, TerminalID, MerchantID, MTI}`; a tabela `authorizations` tem `UNIQUE KEY uq_authorizations_duplicate (rrn, stan, terminal_id, merchant_id, mti)`; o caso de uso tem branch de reversão `mti=0400` com busca da original `0100` e estorno no `balances-api`; a resposta HTTP retorna apenas `authorization_id_response` e `response_code`; o evento SNS contém 25 campos em `event_data`, incluindo `mti` do request. O `config` já lê MySQL (`MYSQL_*`), SNS (`SNS_TOPIC_ARN`) e AWS (`AWS_*`). Esta revisão substitui a chave de duplicidade por `authorization_id` UUIDv5, adiciona `mti` à resposta HTTP e remove a reversão do `authorizer-api`.

## Escopo

### Incluído

- Endpoint `POST /v1/authorizations` para receber a requisição JSON da bandeira com os 20 campos de autorização, incluindo `mti` validado como `^0[0-9]{3}$` (4 dígitos começando por `0`).
- Validação de presença e formatos/tamanhos dos 20 campos conforme a história e a revisão MTI/UUIDv5.
- Geração do `authorization_id` UUIDv5 determinístico (namespace fixo + JSON canônico de 9 campos: `mti`, `processing_code`, `transaction_amount`, `transmission_date_time`, `stan`, `card_sequence_number`, `terminal_id`, `merchant_id`, `rrn`), persistido em `authorizations.authorization_id` com índice `UNIQUE`.
- Verificação de duplicidade pela existência prévia do `authorization_id` UUIDv5 antes das integrações; conflito no insert (MySQL `1062`) também resulta em `201`/`94`.
- Chamada sequencial aos serviços externos: autenticação do PIN, antifraude, `card-api` e `balances-api` (bloqueio) para todo MTI aceito (incluindo `0100`, `0400` e merchant return `0100`/`200000`), tratado de forma independente e sem branch de reversão.
- Mapeamento de recusas de negócio (`55`, `05`, `51`, `94`) e de falhas técnicas (`502`, `503`, `504`, falha interna `500`).
- Persistência da autorização aprovada em MySQL na tabela `authorizations` (20 campos, `authorization_id`, `authorization_id_response`, `response_code`, `created_at`).
- Publicação de evento de autorização no tópico SNS configurado com `authorization_id` e `mti` do request em `event_data`.
- Resposta `201` à bandeira com `mti` de resposta derivado do request (`0` → `1` na posição de função; ex.: `0100` → `0110`), `authorization_id_response` (apenas na aprovação) e `response_code`, inclusive nas recusas de negócio e duplicidade.
- Remoção do `DuplicateKey`/unique key composta e de todo o fluxo de reversão `0400` do `authorizer-api` (busca de original, `IsReversal`/`OriginalKey`, `BalanceBlockRequest.Reversal`, impactos de estorno no `balances-api` e documentação/testes correspondentes).
- Propagação de `x-cid` e `x-tenant`, timeouts configuráveis subordinados ao deadline total de 2 segundos, resposta `504` em caso de timeout e mascaramento de PAN em logs.

### Fora do escopo

- Processamento do clearing (a movimentação definitiva do valor bloqueado ocorre no clearing, fora desta história).
- Reversão `0400` (localização da autorização original, estorno no `balances-api` e conciliação): não é mais tratada pelo `authorizer-api`; será tratada futuramente por um worker consumidor do evento de autorização (fora do escopo desta API).
- Tratamento diferenciado de merchant return (`0100`/`200000`): segue o fluxo padrão único de autorização.
- Captura, estorno, cancelamento e consulta de autorizações.
- Idempotência com reaproveitamento da autorização existente (duplicatas pelo `authorization_id` UUIDv5 são rejeitadas com `response_code` `94`).
- Interface visual/UI e cadastro de lojistas, terminais ou cartões.
- Integração real com o emissor; o `authorization_id_response` é gerado pelo próprio `authorizer-api` (`[A-Z0-9]{6}`, `crypto/rand`) e difere do `authorization_id` UUIDv5 técnico.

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

1. A bandeira envia `POST /v1/authorizations` com o JSON em `snake_case` contendo os 20 campos de entrada (incluindo `mti` no formato `^0[0-9]{3}$`); a requisição tem o limite total de 2 segundos para ser concluída.
2. O sistema valida presença, formatos e tamanhos dos campos; se inválido, responde `400` sem chamar serviços, sem gravar e sem publicar evento.
3. O sistema calcula o `authorization_id` UUIDv5 a partir dos 9 campos definidos (namespace fixo + JSON canônico) e verifica se já existe autorização com esse `authorization_id`; se duplicada, responde `201` com `mti` de resposta derivado, `response_code` `94` e sem `authorization_id_response`, sem chamar os serviços, sem gravar e sem publicar evento.
4. O sistema envia o PIN Block ao serviço de autenticação (com `mti` no payload); se o PIN for recusado, responde `201` com `mti` de resposta derivado, `response_code` `55` e sem `authorization_id_response`, sem gravar e sem publicar evento.
5. O sistema envia a requisição ao serviço de antifraude (com `mti` no payload); se o risco for recusado, responde `201` com `mti` de resposta derivado, `response_code` `05` e sem `authorization_id_response`, sem gravar e sem publicar evento.
6. O sistema consulta o `account_id` no `card-api`; se o cartão não for encontrado (`404`), responde `201` com `mti` de resposta derivado, `response_code` `05` e sem `authorization_id_response`, sem gravar e sem publicar evento.
7. O sistema solicita ao `balances-api` o bloqueio do valor da autorização (`available` DEBIT com `consider_available_balance` e `blocked` CREDIT); se o saldo for insuficiente, responde `201` com `mti` de resposta derivado, `response_code` `51` e sem `authorization_id_response`, sem gravar e sem publicar evento. O valor bloqueado só é movimentado em definitivo quando o clearing for processado (fora do escopo).
8. Após todas as validações aprovadas, o sistema gera `authorization_id_response` (`[A-Z0-9]{6}`), grava a autorização na tabela `authorizations` (incluindo `authorization_id`, os 20 campos, `response_code` `00` e `created_at` UTC), publica o evento no tópico SNS configurado (contendo `authorization_id` e `mti` do request em `event_data`, `event_type` `authorization.approved`) e responde `201` à bandeira com `mti` de resposta derivado, `authorization_id_response` e `response_code` `00`, tudo dentro do limite total de 2 segundos.

### Fluxos alternativos

- Quando o PIN for inválido, a resposta é `201` com `mti` de resposta derivado, `response_code` `55`, sem `authorization_id_response`, e o fluxo para sem persistência nem evento.
- Quando o antifraude recusar, a resposta é `201` com `mti` de resposta derivado, `response_code` `05`, sem `authorization_id_response`, e o fluxo para sem persistência nem evento.
- Quando o `card-api` retornar cartão não encontrado (`404`), a resposta é `201` com `mti` de resposta derivado, `response_code` `05`, sem `authorization_id_response`, e o fluxo para sem persistência nem evento.
- Quando o `balances-api` indicar saldo insuficiente, a resposta é `201` com `mti` de resposta derivado, `response_code` `51`, sem `authorization_id_response`, e o fluxo para sem persistência nem evento.
- Quando já existir autorização com o mesmo `authorization_id` UUIDv5 calculado, a resposta é `201` com `mti` de resposta derivado, `response_code` `94` e sem `authorization_id_response`, sem persistência nem evento e sem chamar integrações.
- Quando um serviço externo falhar tecnicamente, o fluxo para sem persistência nem evento e responde `504` (timeout), `503` (indisponível) ou `502` (resposta inválida), mantendo o corpo de erro padronizado sem `mti`.
- Quando o limite total de 2 segundos da requisição for excedido, o processamento é interrompido/cancelado sem gravar autorização nem publicar evento, o `authorizer-api` responde HTTP `504` à bandeira e a bandeira responde ao cliente por conta própria.
- Todo MTI aceito (`^0[0-9]{3}$`), incluindo `0100`, `0400` e merchant return `0100`/`200000`, segue o fluxo principal de autorização de forma independente; não há branch de reversão.

### Erros e exceções

| Situação | Comportamento esperado | Status/código (se houver) |
|---|---|---|
| Campo ausente ou formato/tamanho inválido (incluindo `mti` fora de `^0[0-9]{3}$`) | Não chamar serviços, não gravar, não publicar evento | HTTP `400` (`validation failed: <field>`) |
| PIN inválido | Não gravar, não publicar evento | HTTP `201`, `mti` de resposta derivado, `response_code` `55` |
| Recusa do antifraude | Não gravar, não publicar evento | HTTP `201`, `mti` de resposta derivado, `response_code` `05` |
| Cartão não encontrado no `card-api` | Não gravar, não publicar evento | HTTP `201`, `mti` de resposta derivado, `response_code` `05` |
| Saldo insuficiente no `balances-api` | Não gravar, não publicar evento | HTTP `201`, `mti` de resposta derivado, `response_code` `51` |
| Requisição duplicada (`authorization_id` UUIDv5 já existente) | Não chamar serviços, não gravar, não publicar evento | HTTP `201`, `mti` de resposta derivado, `response_code` `94` |
| Timeout em serviço externo | Não gravar, não publicar evento | HTTP `504` |
| Limite total de 2 segundos da requisição excedido | Interromper/cancelar o processamento; não gravar, não publicar evento; a bandeira responde ao cliente por conta própria | HTTP `504` |
| Serviço externo indisponível | Não gravar, não publicar evento | HTTP `503` |
| Resposta inválida de serviço externo | Não gravar, não publicar evento | HTTP `502` |
| Falha interna não mapeada | Não gravar, não publicar evento | HTTP `500` |

## Regras de Negócio e Casos Limite

| ID | Regra ou caso limite | Origem |
|---|---|---|
| RN-01 | O ator que envia a requisição é a bandeira. | Confirmado pelo usuário (Rodada 1) |
| RN-02 | O escopo cobre somente a autorização; clearing, captura, estorno, reversão e consulta ficam fora. | Confirmado pelo usuário (Rodada 1; revisão UUIDv5/MTI 2026-12-29, Rodada 2) |
| RN-03 | Os campos de entrada são validados quanto à presença e aos formatos/tamanhos descritos na história, acrescidos de `mti` (`^0[0-9]{3}$`). | Confirmado pelo usuário (Rodada 2; revisão UUIDv5/MTI 2026-12-29, Rodadas 1 e 3) + `docs/stories/001-autorizacao-de-transacao.md` |
| RN-04 | As integrações são chamadas sequencialmente: autenticação do PIN → antifraude → `card-api` → `balances-api` (bloqueio) para todo MTI aceito. | Confirmado pelo usuário (Rodada 2; revisão UUIDv5/MTI 2026-12-29, Rodada 2) |
| RN-05 | Falha ou recusa em qualquer validação interrompe o fluxo sem gravar autorização e sem publicar evento. | Confirmado pelo usuário (Rodada 2) |
| RN-06 | A resposta de negócio é `201` para aprovada (`00`) e para recusas (`55`, `05`, `51`, `94`); validação inválida é `400`; falha técnica externa é `502`/`503`/`504`; toda resposta `201` inclui o `mti` de resposta derivado do request. | Confirmado pelo usuário (Rodadas 2 e 5; revisão UUIDv5/MTI 2026-12-29, Rodadas 2 e 3) |
| RN-07 | Requisição duplicada é identificada pelo `authorization_id` UUIDv5 já existente (calculado dos 9 campos canônicos) e rejeitada com HTTP `201` e `response_code` `94`. | Confirmado pelo usuário (Rodadas 2 e 5; revisão UUIDv5/MTI 2026-12-29, Rodadas 1 e 2) |
| RN-08 | PIN inválido → `response_code` `55`; recusa do antifraude ou cartão não encontrado → `05`; saldo insuficiente → `51`. | Confirmado pelo usuário (Rodada 5) |
| RN-09 | Timeout → `504`; serviço indisponível → `503`; resposta inválida → `502`. | Confirmado pelo usuário (Rodada 5) |
| RN-10 | O valor bloqueado no `balances-api` é movimentado em definitivo apenas no processamento do clearing (fora do escopo). | História original (`docs/stories/001-autorizacao-de-transacao.md`) |
| RN-11 | Apenas autorizações aprovadas são gravadas em `authorizations` e publicadas no tópico. | Confirmado pelo usuário (Rodadas 2 e 4) |
| RN-12 | O evento SNS contém a autorização gravada (20 campos da transação incluindo `mti` do request, `authorization_id`, `authorization_id_response`, `response_code`, `created_at`, `x_cid` e `x_tenant`), com `event_type` `authorization.approved`. | Confirmado pelo usuário (Rodada 4; revisões MTI e UUIDv5/MTI 2026-12-29, Rodadas 2 e 3) |
| RN-13 | A autorização deve ser concluída em até 2 segundos, considerando o tempo total da requisição (validação + chamadas externas + persistência + publicação + resposta). | Confirmado pelo usuário (Rodada 6) |
| RN-14 | Se o limite total de 2 segundos for excedido, o processamento é interrompido/cancelado sem gravar autorização nem publicar evento, o `authorizer-api` responde HTTP `504` à bandeira e a bandeira responde ao cliente por conta própria. | Confirmado pelo usuário (Rodada 6) |
| RN-15 | Cada chamada externa tem timeout configurável, e o conjunto fica limitado pelo deadline total de 2 segundos da requisição. | Confirmado pelo usuário (Rodada 6) |
| RN-16 | O `authorization_id` é um UUIDv5 determinístico calculado com o namespace fixo `fb28686a-3a0a-54e7-99e6-4ae20c3bce32` e o JSON canônico compacto de 9 campos na ordem `mti`, `processing_code`, `transaction_amount` (inteiro em centavos), `transmission_date_time`, `stan`, `card_sequence_number`, `terminal_id`, `merchant_id`, `rrn` (strings); os mesmos 9 campos geram o mesmo UUID. | Confirmado pelo usuário (revisão UUIDv5/MTI 2026-12-29, Rodadas 1 e 3) |
| RN-17 | O `authorization_id` UUIDv5 é persistido em coluna própria com índice `UNIQUE` e incluído em `event_data.authorization_id`; não é exposto na resposta HTTP. O `authorization_id_response` aleatório de 6 caracteres permanece na resposta e no evento. | Confirmado pelo usuário (revisão UUIDv5/MTI 2026-12-29, Rodadas 1 e 3) |
| RN-18 | O `mti` da requisição é validado como `^0[0-9]{3}$`; o `mti` da resposta é formado por `1` + os 3 últimos dígitos do request (`0100` → `0110`, `0200` → `0210`, `0400` → `0410`), presente em todos os HTTP `201` (aprovação, recusas de negócio e duplicidade); respostas de erro (`400`/`502`/`503`/`504`/`500`) mantêm apenas `{"error":"..."}`. | Confirmado pelo usuário (revisão UUIDv5/MTI 2026-12-29, Rodadas 2 e 3) |
| RN-19 | Todo MTI aceito (incluindo `0100`, `0400` e merchant return `0100`/`200000`) segue o fluxo padrão único de autorização, de forma independente; o `authorizer-api` não localiza autorização original nem estorna bloqueio. | Confirmado pelo usuário (revisão UUIDv5/MTI 2026-12-29, Rodada 2) |
| RN-20 | O `rrn` continua obrigatório (12 caracteres alfanuméricos), persistido, propagado e incluído no cálculo do UUIDv5; o `stan` também compõe o UUIDv5. | Confirmado pelo usuário (revisão UUIDv5/MTI 2026-12-29, Rodada 1) |
| RN-21 | Em event_data, `mti` continua sendo o MTI do request (ex.: `0100`), não o MTI de resposta. | Confirmado pelo usuário (revisão UUIDv5/MTI 2026-12-29, Rodada 3) |

## Contratos e Dados

### Entrada / requisição (ou comando)

`POST /v1/authorizations`, `Content-Type: application/json`, corpo JSON em `snake_case`. Todos os campos de entrada são obrigatórios.

| Campo/parâmetro | Tipo | Obrigatório | Regra |
|---|---|---|---|
| `mti` | string | sim | Message Type Indicator com exatamente 4 dígitos começando por `0` (`^0[0-9]{3}$`), ex.: `0100`, `0200`, `0400`; não há tratamento especial por valor (todo MTI segue o fluxo padrão). Compõe o UUIDv5, é persistido, enviado a PIN/antifraude e mantido como `event_data.mti`. |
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

> **Nota**: `terminal_id` e `merchant_id` correspondem ao item "Terminal ID / Merchant ID" da história (8 e 15 posições). Os nomes em `snake_case` derivam dos nomes dos campos da história. O `authorization_id` UUIDv5 é calculado a partir dos 9 campos `mti`, `processing_code`, `transaction_amount`, `transmission_date_time`, `stan`, `card_sequence_number`, `terminal_id`, `merchant_id` e `rrn` (incluindo, portanto, `stan` e `rrn`); os demais campos não participam do UUIDv5. O `rrn` permanece obrigatório.

### Saída / resposta

JSON em `snake_case` para todas as respostas HTTP `201` (aprovação, recusas de negócio e duplicidade):

| Campo | Tipo | Regra |
|---|---|---|
| `mti` | string | MTI de resposta derivado do request pela posição de função (`0` request → `1` response): `"1"` + os 3 últimos dígitos do `mti` recebido (ex.: `0100` → `0110`, `0200` → `0210`, `0400` → `0410`). Presente em todos os HTTP `201`; ausente nos corpos de erro `{"error":"..."}`. |
| `authorization_id_response` | string | Código de aprovação de 6 caracteres `[A-Z0-9]` gerado com `crypto/rand`; presente na aprovação; omitido nas recusas de negócio (`05`, `51`, `55`, `94`). |
| `response_code` | string | 2 dígitos: `00` aprovada, `05` não autorizada, `51` saldo insuficiente, `55` senha incorreta, `94` duplicata. |

O `authorization_id` UUIDv5 é uma chave técnica persistida e enviada no evento SNS; **não** aparece no JSON de resposta HTTP.

Status HTTP: `201` para aprovada e recusas de negócio; `400` para validação; `502`/`503`/`504` para falhas técnicas externas; `500` para falha interna. Os corpos de erro mantêm o contrato `{"error":"mensagem curta"}` sem `mti` (DC10).

### Definição canônica do `authorization_id` (UUIDv5)

- **Versão**: UUIDv5 (SHA-1) usando `github.com/google/uuid` (`uuid.NewSHA1`).
- **Namespace fixo**: `fb28686a-3a0a-54e7-99e6-4ae20c3bce32`, constante literal no domínio (valor derivado de `UUIDv5(NAMESPACE_URL, "https://github.com/clodoaldomarques/authorizer-api/authorization")`).
- **Payload**: JSON compacto (sem espaços), codificado em UTF-8, com os 9 campos nesta ordem exata: `mti`, `processing_code`, `transaction_amount`, `transmission_date_time`, `stan`, `card_sequence_number`, `terminal_id`, `merchant_id`, `rrn`.
- **Tipos no JSON**: `transaction_amount` como número inteiro em centavos; todos os outros 8 campos como string. Exemplo:
  `{"mti":"0100","processing_code":"003000","transaction_amount":1234,"transmission_date_time":"1227120000","stan":"000123","card_sequence_number":"001","terminal_id":"12345678","merchant_id":"123456789012345","rrn":"123456789012"}`
- **Propriedade**: os mesmos 9 campos produzem sempre o mesmo `authorization_id`; qualquer alteração em um dos 9 campos produz outro UUID.

### Eventos, integrações e headers

- **Headers**: propagar `x-cid` e `x-tenant` às integrações e ao evento de autorização.
- **Serviço de autenticação**: chamada HTTP/JSON para validar o PIN Block (payload inclui `mti`); aprovação ou recusa (`55`); contrato REST/JSON detalhado na spec (`sdd-plan`/DC2).
- **Serviço de antifraude**: chamada HTTP/JSON para avaliar o risco (payload inclui `mti`); aprovação ou recusa (`05`); contrato REST/JSON detalhado na spec (`sdd-plan`/DC3).
- **card-api**: chamada HTTP/JSON para obter o `account_id` UUID string a partir do PAN; `404` → `201`/`05` (DC4/DC5).
- **balances-api**: chamada HTTP/JSON para bloquear o valor da autorização (`available` DEBIT com `consider_available_balance` e `blocked` CREDIT); confirmação de bloqueio ou saldo insuficiente (`51`); não há mais impactos de estorno/reversão (DC7/DC8; revisão UUIDv5/MTI 2026-12-29).
- **Tópico SNS**: publicar evento no tópico configurado em `SNS_TOPIC_ARN` (`authorizer-api-sns-topic` no ambiente local) com envelope `{event_id, event_type: "authorization.approved", event_data, event_date}`; `event_data` contém os 20 campos da transação (incluindo `mti` do request), `authorization_id` (UUIDv5), `authorization_id_response`, `response_code`, `created_at`, `x_cid` e `x_tenant`. O `event_data.mti` é sempre o MTI recebido no request, não o MTI de resposta.
- **Timeout**: cada chamada externa deve ter timeout configurável, subordinado ao deadline total de 2 segundos.

### Persistência / schema

Tabela MySQL `authorizations`, gravando apenas autorizações aprovadas:

- os 20 campos de entrada da requisição (incluindo `mti CHAR(4) NOT NULL`);
- `authorization_id CHAR(36) NOT NULL` com índice `UNIQUE` (UUIDv5 canônico em minúsculas);
- `authorization_id_response`;
- `response_code`;
- `created_at`.

A chave primária `id BIGINT AUTO_INCREMENT` é mantida; a antiga `UNIQUE KEY uq_authorizations_duplicate (rrn, stan, terminal_id, merchant_id, mti)` é removida. A duplicidade é identificada exclusivamente pelo `authorization_id` UUIDv5; conflito de insert (MySQL `1062`) também resulta em `201`/`94`. O projeto não possui ferramenta de migração: a alteração é feita no DDL de `scripts/sql/init.sql` (DC28).

### Erros e status

| Situação | Status/código | Corpo/mensagem |
|---|---|---|
| Validação de campos (incluindo `mti`) | HTTP `400` | `{"error":"validation failed: <field>"}` ou `{"error":"invalid payload"}` |
| PIN inválido | HTTP `201`, `mti` de resposta derivado, `response_code` `55` | JSON de resposta sem `authorization_id_response` |
| Recusa do antifraude | HTTP `201`, `mti` de resposta derivado, `response_code` `05` | JSON de resposta sem `authorization_id_response` |
| Cartão não encontrado no `card-api` | HTTP `201`, `mti` de resposta derivado, `response_code` `05` | JSON de resposta sem `authorization_id_response` |
| Saldo insuficiente | HTTP `201`, `mti` de resposta derivado, `response_code` `51` | JSON de resposta sem `authorization_id_response` |
| Duplicata (`authorization_id` UUIDv5) | HTTP `201`, `mti` de resposta derivado, `response_code` `94` | JSON de resposta sem `authorization_id_response` |
| Timeout externo ou limite total de 2s | HTTP `504` | `{"error":"dependency timeout"}` |
| Serviço externo indisponível | HTTP `503` | `{"error":"dependency unavailable"}` |
| Resposta inválida de serviço externo | HTTP `502` | `{"error":"invalid dependency response"}` |
| Falha interna | HTTP `500` | `{"error":"internal server error"}` |

## Requisitos Não Funcionais

- **Segurança/isolamento**: a rota de negócio fica atrás do middleware de auth do `core-sdk` (gateway com `x-tenant`/`x-caller`); propagar `x-tenant`. Mascarar `pan` nos logs (ex.: 6 primeiros + 4 últimos); nunca logar `pin_data`, `track_2_data` nem `icc_emv_system_related_data`. Persistir os campos recebidos conforme decisão, protegendo segredos e credenciais. O `authorization_id` UUIDv5 é chave técnica persistida e presente no evento, mas não é exposto na resposta HTTP.
- **Observabilidade**: toda requisição passa por tracer/logger/telemetria do `core-sdk`; propagar `x-cid` e `x-tenant` às chamadas externas e ao evento; usar spans e logs estruturados sem expor dados sensíveis.
- **Performance/limites**: a autorização deve ser concluída em até **2 segundos**, considerando o tempo total da requisição (validação + chamadas externas + persistência + publicação + resposta). Se o limite for excedido, o processamento é interrompido/cancelado, o `authorizer-api` responde HTTP `504` à bandeira e a bandeira responde ao cliente por conta própria; não deve gravar autorização nem publicar evento. Cada chamada externa tem timeout configurável, subordinado ao deadline total de 2 segundos. Não há paginação neste endpoint de criação. A verificação de duplicidade usa o índice `UNIQUE` da coluna `authorization_id`.
- **Configuração/ambiente**: reutilizar `MYSQL_*`, `SNS_TOPIC_ARN` e `AWS_*` existentes; adicionar configuração para URLs/endpoints e timeouts por chamada dos serviços externos, subordinados ao deadline total de 2 segundos (nomes das variáveis e valores default por chamada a definir pelo `sdd-plan`). O namespace do UUIDv5 é constante no código do domínio, sem nova variável de ambiente.
- **Compatibilidade/retrocompatibilidade**: novo endpoint e nova tabela; não há contrato existente de autorização a preservar. Esta revisão altera o contrato da resposta HTTP (passa a incluir `mti` de resposta), adiciona `authorization_id` ao `event_data`, remove a unique key composta e substitui o `DuplicateKey` por UUIDv5; atualizar `scripts/sql/init.sql` (sem ferramenta de migração), `api/openapi.yaml`, `scripts/docker/mockserver/expectations.json`, `docs/specs/platform.md`, `README.md`, `AGENTS.md`, `spec.md`, `plan.md` e `tasks.md`.
- **Outros**: valores monetários no domínio com `shopspring/decimal` (nunca `float64`), conforme a constituição; persistência concluída antes da publicação do evento; o UUIDv5 é calculado no domínio com `github.com/google/uuid` a partir dos 9 campos canônicos, sem `float64`.

## Critérios de Aceite Preliminares

### US1 — Autorização aprovada (Prioridade: P1)

Como bandeira, quero enviar uma autorização válida e receber a aprovação.

**Por que esta prioridade**: é o fluxo principal da funcionalidade.

**Teste independente**: `POST /v1/authorizations` com payload válido e fakes/mocks retornando aprovação em PIN, antifraude, `card-api` e bloqueio.

**Cenários de aceitação**:

1. **Dado** uma requisição válida e não duplicada, **Quando** o PIN é válido, o antifraude aprova, o `card-api` retorna o `account_id` e o `balances-api` bloqueia o valor, **Então** o sistema grava a autorização em `authorizations` com o `authorization_id` UUIDv5, publica o evento no tópico SNS com `authorization_id` e `mti` do request em `event_data`, responde HTTP `201` com `mti` de resposta derivado, `response_code` `00` e `authorization_id_response`, tudo em até 2 segundos.
2. **Dado** uma requisição válida, **Quando** o fluxo é executado, **Então** as integrações são chamadas na ordem autenticação do PIN → antifraude → `card-api` → `balances-api`.
3. **Dado** uma requisição com `mti=0100`, **Quando** aprovada, **Então** a resposta HTTP contém `mti="0110"` e o evento contém `event_data.mti="0100"` e `event_data.authorization_id` igual ao UUIDv5 persistido.

### US2 — Recusas de negócio (Prioridade: P1)

Como bandeira, quero receber o `response_code` correspondente quando a autorização for recusada.

**Por que esta prioridade**: cobre as recusas previstas no contrato da bandeira.

**Teste independente**: payloads válidos com fakes/mocks retornando recusa em cada etapa separadamente.

**Cenários de aceitação**:

1. **Dado** um PIN inválido, **Quando** a autorização é processada, **Então** a resposta é HTTP `201` com `mti` de resposta derivado, `response_code` `55` e sem `authorization_id_response`, sem gravar autorização e sem publicar evento.
2. **Dado** uma recusa do antifraude, **Quando** a autorização é processada, **Então** a resposta é HTTP `201` com `mti` de resposta derivado, `response_code` `05` e sem `authorization_id_response`, sem gravar autorização e sem publicar evento.
3. **Dado** cartão não encontrado no `card-api` (`404`), **Quando** a autorização é processada, **Então** a resposta é HTTP `201` com `mti` de resposta derivado, `response_code` `05` e sem `authorization_id_response`, sem gravar autorização e sem publicar evento.
4. **Dado** saldo insuficiente no `balances-api`, **Quando** a autorização é processada, **Então** a resposta é HTTP `201` com `mti` de resposta derivado, `response_code` `51` e sem `authorization_id_response`, sem gravar autorização e sem publicar evento.

### US3 — Validação de campos (Prioridade: P1)

Como bandeira, quero que requisições inválidas sejam rejeitadas antes das integrações.

**Por que esta prioridade**: evita chamadas e efeitos colaterais com dados inválidos.

**Teste independente**: payloads com campo ausente e com formato/tamanho inválido, incluindo `mti` fora de `^0[0-9]{3}$`.

**Cenários de aceitação**:

1. **Dado** um payload com campo obrigatório ausente ou formato/tamanho inválido entre os 20 campos, **Quando** a requisição chega ao endpoint, **Então** o sistema responde HTTP `400` com `{"error":"validation failed: <campo>"}` (ou `{"error":"invalid payload"}` para JSON inválido), não chama autenticação, antifraude, `card-api` nem `balances-api`, não grava autorização e não publica evento.
2. **Dado** `mti` ausente, vazio, com menos/mais de 4 dígitos, com caractere não numérico ou não começando por `0` (ex.: `1100`), **Quando** a requisição chega, **Então** o sistema responde HTTP `400` com `{"error":"validation failed: mti"}` e não executa o fluxo.

### US4 — Rejeição de duplicata (Prioridade: P2)

Como bandeira, quero que uma requisição repetida seja rejeitada sem repetir efeitos.

**Por que esta prioridade**: evita duplicidade de autorizações e eventos para a mesma transação.

**Teste independente**: enviar duas vezes dados que produzam os mesmos 9 campos canônicos do UUIDv5 e verificar o cálculo determinístico do `authorization_id`.

**Cenários de aceitação**:

1. **Dado** que já existe autorização com o mesmo `authorization_id` UUIDv5 (mesmos `mti`, `processing_code`, `transaction_amount`, `transmission_date_time`, `stan`, `card_sequence_number`, `terminal_id`, `merchant_id` e `rrn`), **Quando** uma nova requisição chega, **Então** o sistema responde HTTP `201` com `mti` de resposta derivado, `response_code` `94` e sem `authorization_id_response`, sem chamar os serviços externos, sem gravar nova autorização e sem publicar evento.
2. **Dado** que a checagem prévia não encontrou o `authorization_id`, mas o insert falha por conflito do índice único (MySQL `1062`), **Quando** a transação é revertida, **Então** a resposta é HTTP `201` com `mti` de resposta derivado, `response_code` `94` e sem evento publicado.
3. **Dado** duas requisições com os mesmos 9 campos canônicos, **Quando** o UUIDv5 é recalculado, **Então** o `authorization_id` é idêntico; alterar qualquer um dos 9 campos gera outro UUID.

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

### US7 — `authorization_id` UUIDv5 determinístico (Prioridade: P1)

Como operador do serviço, quero que a unicidade da autorização seja representada por um UUIDv5 determinístico calculado a partir dos dados da transação, substituindo a struct `DuplicateKey` e a chave composta.

**Por que esta prioridade**: elimina a chave composta e torna a detecção de duplicidade determinística e única por `authorization_id`.

**Teste independente**: calcular o UUIDv5 com o namespace fixo e o JSON canônico de 9 campos, enviar a mesma combinação duas vezes e verificar persistência, evento e resposta `201`/`94`.

**Cenários de aceitação**:

1. **Dado** um payload válido, **Quando** o `authorization_id` UUIDv5 é calculado, **Então** ele usa o namespace `fb28686a-3a0a-54e7-99e6-4ae20c3bce32` e o JSON canônico compacto dos 9 campos na ordem definida, é persistido em `authorizations.authorization_id` com índice `UNIQUE` e enviado em `event_data.authorization_id`; a resposta HTTP não contém `authorization_id`.
2. **Dado** que apenas `pan` ou outros campos fora dos 9 canônicos mudam, mas os 9 campos do UUIDv5 são iguais, **Quando** a requisição é processada, **Então** o `authorization_id` é o mesmo e a requisição é tratada como duplicata (`201`/`94`).
3. **Dado** que qualquer um dos 9 campos canônicos muda, **Quando** o UUIDv5 é recalculado, **Então** o `authorization_id` é diferente e a requisição não é considerada duplicata.

### US8 — MTI de resposta e fluxo único de autorização (Prioridade: P1)

Como bandeira, quero receber o MTI de resposta derivado do meu MTI de requisição e que todo MTI aceito siga o mesmo fluxo de autorização, sem tratamento de reversão nesta API.

**Por que esta prioridade**: alinha a resposta ao padrão ISO 8583 e remove do `authorizer-api` a responsabilidade de reversão.

**Teste independente**: payloads válidos com `mti` `0100`, `0200`, `0400` e `0100`/`200000`, verificando `mti` de resposta e ordem das integrações; payload com `mti` fora de `^0[0-9]{3}$`.

**Cenários de aceitação**:

1. **Dado** um `mti` de requisição começando por `0` (`0100`, `0200`, `0400`), **Quando** a resposta HTTP é `201` (aprovação, recusa ou duplicidade), **Então** o campo `mti` da resposta é `1` + os 3 últimos dígitos (`0110`, `0210`, `0410`); respostas de erro `400`/`502`/`503`/`504`/`500` não incluem `mti`.
2. **Dado** um payload válido com `mti=0400`, **Quando** processado, **Então** ele segue o fluxo padrão de autorização (PIN → antifraude → `card-api` → `balances-api` com bloqueio), sem busca de autorização original, sem estorno e sem branch de reversão; se aprovado, persiste com `mti=0400`, publica evento com `event_data.mti=0400` e responde `201`/`00` com `mti="0410"`.
3. **Dado** um payload válido com `mti=0100` e `processing_code=200000` (merchant return), **Quando** processado, **Então** ele segue o mesmo fluxo padrão, sem tratamento especial.
4. **Dado** `mti` fora de `^0[0-9]{3}$` (ex.: `1100`), **Quando** a requisição chega, **Então** o sistema responde HTTP `400` com `{"error":"validation failed: mti"}`.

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
| DC11 | Duplicidade garantida por índice único em `(rrn, stan, terminal_id, merchant_id)`; corrida no insert (MySQL `1062`) → HTTP `201` com `response_code` `94`; recusas não gravadas podem ser reenviadas. **Alterada em 2026-12-29 (revisão UUIDv5/MTI):** o índice único composto é removido e a duplicidade passa a ser garantida pelo índice `UNIQUE` da coluna `authorization_id` UUIDv5 (ver DC28 e DC29). | Confirmado pelo usuário (sdd-plan Rodada 3); alterada na revisão UUIDv5/MTI 2026-12-29 |
| DC12 | Validação dos 20 campos: todos obrigatórios; `mti` 4 dígitos começando por `0` (`^0[0-9]{3}$`); `processing_code` 6 dígitos; `transaction_amount` inteiro > 0; `transmission_date_time` `MMDDhhmmss`; `stan` 6 dígitos; `local_time_date` `hhmmssMMDD`; `expiration_date` `AAMM`; `mcc` 4 dígitos; `pos_entry_mode` 3 dígitos; `card_sequence_number` 3 dígitos; `pos_condition_code` 2 dígitos; `rrn` 12 alfanuméricos; `terminal_id` 8; `merchant_id` 15; `card_acceptor_name_location` 1–40; `currency_code` 3 dígitos; `pan`, `track_2_data`, `pin_data` 1–255; `icc_emv_system_related_data` 1–4096. **Alterada em 2026-12-29 (revisão UUIDv5/MTI):** antes eram 19 campos e `mti` era validado como `^[0-9]{4}$` (ver DC26); `transaction_amount` continua inteiro em centavos. | Confirmado pelo usuário (sdd-plan Rodada 4; revisão MTI 2026-12-29); alterada na revisão UUIDv5/MTI 2026-12-29 |
| DC13 | Configuração: URLs base `AUTH_SERVICE_URL`, `ANTIFRAUD_URL`, `CARD_API_URL`, `BALANCES_API_URL` (paths fixos no código); timeouts em duração Go `AUTH_SERVICE_TIMEOUT`, `ANTIFRAUD_TIMEOUT`, `CARD_API_TIMEOUT`, `BALANCES_API_TIMEOUT` com default `500ms`; deadline total fixo de 2s no handler. | Confirmado pelo usuário (sdd-plan Rodadas 4 e 6) |
| DC14 | Schema `authorizations`: `id BIGINT AUTO_INCREMENT PRIMARY KEY`; `authorization_id CHAR(36) NOT NULL` com `UNIQUE KEY uq_authorizations_authorization_id (authorization_id)`; `mti CHAR(4) NOT NULL`; `transaction_amount BIGINT`; strings com tamanhos da história (demais `VARCHAR(255)`); `icc_emv_system_related_data TEXT`; `authorization_id_response CHAR(6)`; `response_code CHAR(2)`; `created_at DATETIME(3) DEFAULT CURRENT_TIMESTAMP(3)`. **Alterada em 2026-12-29 (revisão UUIDv5/MTI):** antes eram 19 campos sem `authorization_id` e havia `UNIQUE KEY uq_authorizations_duplicate (rrn, stan, terminal_id, merchant_id)` (depois acrescida de `mti`); a unique key composta é removida e a única restrição de unicidade passa a ser `authorization_id` (ver DC27 e DC28). | Confirmado pelo usuário (sdd-plan Rodada 4; revisão MTI e UUIDv5/MTI 2026-12-29) |
| DC15 | DDL em `scripts/sql/init.sql` (sem ferramenta de migração); `/health/ready` verifica MySQL e SNS; atualizar `.env.example`, `docker-compose.yaml`, `scripts/k8s/configmap.yaml` e `scripts/docker/mockserver/expectations.json`; criar `api/openapi.yaml`. | Confirmado pelo usuário (sdd-plan Rodada 4) |
| DC16 | Logs sem body (`logger.InterceptorWithConfig` com `LogRequestBody=false`; o interceptor padrão do `core-sdk` loga o body cru e `redactSensitive` é no-op); nunca logar `pin_data`, `track_2_data`, `icc_emv_system_related_data`; PAN em logs de negócio sempre mascarado (6 primeiros + 4 últimos); publisher SNS não loga o payload do evento. | Confirmado pelo usuário (sdd-plan Rodada 5) |
| DC17 | Spans para o caso de uso e para cada etapa (autenticação, antifraude, `card-api`, `balances-api`, persistência, evento) com atributos de negócio `rrn`, `stan`, `terminal_id`, `merchant_id`, `response_code`; propagar `x-cid` e `x-tenant` nos headers das chamadas HTTP e no evento; nunca atributos com PAN/PIN/Track2/EMV. | Confirmado pelo usuário (sdd-plan Rodada 5) |
| DC18 | Evento SNS no envelope `core-sdk/pkg/aws/sns.Event`: `{event_id, event_type: "authorization.approved", event_data: {20 campos (incluindo mti do request) + authorization_id, authorization_id_response, response_code, created_at, x_cid, x_tenant}, event_date}`. **Alterada em 2026-12-29 (revisão UUIDv5/MTI):** antes `event_data` tinha 19 campos + 5 campos de controle (incluindo `mti` após a revisão MTI) e não tinha `authorization_id`; agora inclui `authorization_id` (UUIDv5) e mantém `event_data.mti` como o MTI do request (ver DC29 e DC31). | Confirmado pelo usuário (sdd-plan Rodada 5; revisões MTI e UUIDv5/MTI 2026-12-29) |
| DC19 | A autorização é gravada em transação MySQL, o evento é publicado no SNS e o commit só ocorre após sucesso do SNS; se o SNS falhar, a transação é revertida e a resposta é HTTP `503` (`dependency unavailable`), sem autorização persistida. | Confirmado pelo usuário (sdd-plan Rodada 2) |
| DC20 | Default das 4 URLs no código é `""`; `.env.example`, compose e MockServer usam `http://localhost:1080`/`http://mockserver:1080`; `scripts/k8s/configmap.yaml` aponta para `http://mockserver:1080`; `created_at` e `event_date` do evento SNS em RFC3339 UTC (a resposta HTTP segue D13, apenas com `authorization_id_response` e `response_code`); banco grava `DATETIME(3)` em UTC (`loc=UTC`). | Confirmado pelo usuário (sdd-plan Rodada 6) |
| DC21 | `mti` é obrigatório e validado por `^0[0-9]{3}$` (4 dígitos começando por `0`); qualquer MTI aceito, incluindo `0400` e `0100`/`200000`, segue o fluxo padrão de autorização, sem branch de reversão. Substitui a contagem de 19 campos de DC12 acrescentando `mti`. **Alterada em 2026-12-29 (revisão UUIDv5/MTI):** antes era `^[0-9]{4}$` e `0400` tinha fluxo de reversão (DC23); agora `mti` deve começar por `0` e `0400` segue o fluxo padrão (ver DC26 e DC30). | Confirmado pelo usuário (revisão MTI 2026-12-29); alterada na revisão UUIDv5/MTI 2026-12-29 |
| DC22 | `mti` é persistido em `authorizations.mti` e incluído em `event_data.mti` (MTI do request); o `event_type` permanece `authorization.approved`. **Alterada em 2026-12-29 (revisão UUIDv5/MTI):** `mti` deixa de fazer parte da chave única (a chave composta é removida; ver DC28) e a chave técnica de unicidade passa a ser `authorization_id` UUIDv5. | Confirmado pelo usuário (revisão MTI 2026-12-29); alterada na revisão UUIDv5/MTI 2026-12-29 |
| DC23 | Reversão `0400`: após checar duplicidade, localizava a autorização original `0100` pelo mesmo `rrn`/`stan`/`terminal_id`/`merchant_id` (ausente → `201`/`05`), consultava o `card-api`, estornava no `balances-api` (`available` CREDIT e `blocked` DEBIT), sem PIN nem antifraude, persistia, publicava evento `mti=0400` e respondia `201`/`00`. **Revogada em 2026-12-29 (revisão UUIDv5/MTI):** o `authorizer-api` não trata mais reversão `0400`; toda requisição segue o fluxo padrão de autorização e a reversão será tratada futuramente por um worker consumidor do evento (ver DC30). | Confirmado pelo usuário (revisão MTI 2026-12-29); revogada na revisão UUIDv5/MTI 2026-12-29 |
| DC24 | Merchant return (`mti=0100` com `processing_code=200000`) executa exatamente o mesmo fluxo completo de autorização: PIN → antifraude → `card-api` → `balances-api` (bloqueio `available` DEBIT/`blocked` CREDIT) → persistência → evento → resposta. **Alterada em 2026-12-29 (revisão UUIDv5/MTI):** mantida como consequência do fluxo padrão único, sem branch específico (ver DC30). | Confirmado pelo usuário (revisão MTI 2026-12-29); alterada na revisão UUIDv5/MTI 2026-12-29 |
| DC25 | O `mti` é enviado nos payloads de PIN e antifraude (atualiza DC2 e DC3); `card-api` permanece inalterado. **Alterada em 2026-12-29 (revisão UUIDv5/MTI):** os impactos de estorno da reversão são removidos (`balances-api` sempre usa `available` DEBIT/`blocked` CREDIT); `authorization_id` UUIDv5 é incluído em `event_data`; a resposta HTTP passa a incluir `mti` derivado; OpenAPI, MockServer, documentação, DDL e testes são atualizados na mesma alteração. | Confirmado pelo usuário (revisão MTI 2026-12-29); alterada na revisão UUIDv5/MTI 2026-12-29 |
| DC26 | Validação e derivação de `mti`: requisição aceita somente `^0[0-9]{3}$` (4 dígitos começando por `0`); o `mti` de resposta é `"1"` + os 3 últimos dígitos do `mti` da requisição (ex.: `0100` → `0110`, `0200` → `0210`, `0400` → `0410`), presente em todos os HTTP `201` (aprovação, recusas de negócio e duplicidade); respostas de erro `400`/`500`/`502`/`503`/`504` mantêm apenas `{"error":"..."}` sem `mti`; o `event_data.mti` permanece o MTI do request. | Confirmado pelo usuário (revisão UUIDv5/MTI 2026-12-29, Rodadas 2 e 3) |
| DC27 | O `authorization_id` é um UUIDv5 determinístico calculado no domínio com `github.com/google/uuid` (`uuid.NewSHA1`), namespace fixo `fb28686a-3a0a-54e7-99e6-4ae20c3bce32` (constante literal derivada de `UUIDv5(NAMESPACE_URL, "https://github.com/clodoaldomarques/authorizer-api/authorization")`) e JSON compacto em UTF-8 com os 9 campos nesta ordem: `mti`, `processing_code`, `transaction_amount` (inteiro em centavos), `transmission_date_time`, `stan`, `card_sequence_number`, `terminal_id`, `merchant_id`, `rrn`. Os mesmos 9 campos geram o mesmo UUID; `pan` e os demais campos não participam. O `rrn` continua obrigatório. | Confirmado pelo usuário (revisão UUIDv5/MTI 2026-12-29, Rodadas 1 e 3) |
| DC28 | Persistência e unicidade: adicionar `authorization_id CHAR(36) NOT NULL` com índice `UNIQUE` em `authorizations`, remover a unique key composta `(rrn, stan, terminal_id, merchant_id, mti)` e manter `id BIGINT AUTO_INCREMENT PRIMARY KEY`. A struct `DuplicateKey` é removida; a verificação prévia passa a consultar a existência do `authorization_id` UUIDv5 (substituindo `ExistsByDuplicateKey`). A alteração é feita somente em `scripts/sql/init.sql` (projeto sem ferramenta de migração). | Confirmado pelo usuário (revisão UUIDv5/MTI 2026-12-29, Rodadas 2 e 3) |
| DC29 | Exposição do `authorization_id` e resposta HTTP: `authorization_id` é persistido e incluído em `event_data.authorization_id`, mas não aparece no JSON de resposta HTTP. Em todo HTTP `201`, a resposta contém `mti` derivado (DC26) e `response_code`; na aprovação contém também `authorization_id_response` (`[A-Z0-9]{6}` aleatório via `crypto/rand`), omitido nas recusas de negócio (`05`, `51`, `55`, `94`). O evento mantém `event_type` `authorization.approved`. | Confirmado pelo usuário (revisão UUIDv5/MTI 2026-12-29, Rodadas 1, 2 e 3) |
| DC30 | Remoção da reversão: todo MTI aceito (incluindo `0400` e `0100`/`200000`) é tratado de forma independente no fluxo padrão de autorização (PIN → antifraude → `card-api` → `balances-api` com bloqueio `available` DEBIT/`blocked` CREDIT → persistência → evento → resposta). São removidos do `authorizer-api` `IsReversal`, `OriginalKey`, a busca da autorização original `0100`, `BalanceBlockRequest.Reversal`, os impactos de estorno no cliente `balancesapi` e a documentação/testes de reversão; a reversão futura será tratada por um worker consumidor do evento. | Confirmado pelo usuário (revisão UUIDv5/MTI 2026-12-29, Rodada 2) |
| DC31 | Duplicidade mantém o contrato `201`/`94`: se o `authorization_id` UUIDv5 já existir na checagem prévia ou se o insert falhar por conflito do índice único (MySQL `1062`), a resposta é HTTP `201` com `mti` de resposta derivado, `response_code` `94` e sem `authorization_id_response`, sem chamar integrações, sem persistir e sem publicar evento; recusas não persistidas podem ser reenviadas. | Confirmado pelo usuário (revisão UUIDv5/MTI 2026-12-29, Rodadas 1 e 2) |
| DC32 | Atualização de documentação e infraestrutura na mesma alteração: `docs/specs/001-autorizacao-de-transacao/{spec.md,plan.md,tasks.md}`, `docs/specs/README.md`, `docs/specs/platform.md`, `api/openapi.yaml`, `scripts/docker/mockserver/expectations.json`, `README.md`, `AGENTS.md`, DDL e testes; nenhuma nova variável de ambiente (namespace do UUIDv5 é constante no domínio). | Derivado da revisão UUIDv5/MTI 2026-12-29 + `docs/specs/platform.md` |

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

> As linhas acima registram o planejamento original e a revisão MTI de 2026-12-29. As alterações e revogações posteriores da revisão UUIDv5/MTI de 2026-12-29 estão registradas nas linhas marcadas como **Alterada**/**Revogada** em DC e D e nas linhas "Revisão UUIDv5/MTI" da tabela de perguntas do refinamento.

## Decisões Confirmadas

| # | Decisão | Origem |
|---|---|---|
| D1 | Ator principal é a bandeira. | Confirmado pelo usuário (Rodada 1) |
| D2 | Escopo somente de autorização; clearing, captura, estorno e consulta fora do escopo. **Alterada em 2026-12-29 (revisão UUIDv5/MTI):** a reversão `0400` também fica fora do escopo do `authorizer-api` e será tratada por um worker consumidor do evento (ver D38). | Confirmado pelo usuário (Rodada 1); alterada na revisão UUIDv5/MTI 2026-12-29 |
| D3 | Sucesso = autorização aprovada gravada, evento publicado e HTTP `201` retornado; sem métrica quantitativa nesta história. | Confirmado pelo usuário (Rodada 1) |
| D4 | Serviços de autenticação, antifraude e `balances-api` já existem fora do repo; contratos a definir. | Confirmado pelo usuário (Rodada 1) |
| D5 | Validar presença e formatos/tamanhos dos campos. | Confirmado pelo usuário (Rodada 2) |
| D6 | Integrações chamadas sequencialmente: autenticação do PIN → antifraude → `balances-api`. | Confirmado pelo usuário (Rodada 2) |
| D7 | Falha ou recusa interrompe o fluxo sem gravar autorização nem publicar evento. | Confirmado pelo usuário (Rodada 2) |
| D8 | Aprovada/recusa de negócio: HTTP `201` com `response_code`; validação: `400`; falha interna/externa: `5xx`. | Confirmado pelo usuário (Rodada 2) |
| D9 | Duplicata identificada por `rrn` + `stan` + `terminal_id` + `merchant_id` e rejeitada. **Alterada em 2026-12-29 (revisão UUIDv5/MTI):** duplicata identificada pelo `authorization_id` UUIDv5 determinístico (9 campos canônicos) e rejeitada com `201`/`94` (ver D34 e D37). | Confirmado pelo usuário (Rodadas 2 e 5); alterada na revisão UUIDv5/MTI 2026-12-29 |
| D10 | Endpoint `POST /v1/authorizations`. | Confirmado pelo usuário (Rodada 3) |
| D11 | Campos JSON em `snake_case`. | Confirmado pelo usuário (Rodada 3) |
| D12 | `transaction_amount` inteiro em centavos; demais campos string; sem `float`. | Confirmado pelo usuário (Rodada 3) |
| D13 | `authorization_id_response` e `response_code` aparecem somente na resposta. **Alterada em 2026-12-29 (revisão UUIDv5/MTI):** não aparecem na requisição; `authorization_id_response` também compõe o `event_data` do SNS; a resposta HTTP passa a incluir o campo `mti` de resposta derivado; o `authorization_id` UUIDv5 não aparece na resposta. | Confirmado pelo usuário (Rodada 3); alterada na revisão UUIDv5/MTI 2026-12-29 |
| D14 | Contratos REST/JSON mínimos dos serviços externos definidos nesta spec (`sdd-plan`). | Confirmado pelo usuário (Rodada 3) |
| D15 | Tabela MySQL `authorizations` com os 20 campos de entrada (incluindo `mti`), `authorization_id`, `authorization_id_response`, `response_code` e `created_at`; gravar somente aprovadas. **Alterada em 2026-12-29 (revisão UUIDv5/MTI):** antes eram 19 campos sem `authorization_id`; a unique key composta é substituída pela unique de `authorization_id` (ver D35, D40). | Confirmado pelo usuário (Rodada 4; revisões MTI e UUIDv5/MTI 2026-12-29) |
| D16 | Publicar no tópico SNS configurado (`SNS_TOPIC_ARN` / `authorizer-api-sns-topic`) a autorização completa gravada. **Alterada em 2026-12-29 (revisão UUIDv5/MTI):** `event_data` inclui os 20 campos (com `mti` do request), `authorization_id` UUIDv5, `authorization_id_response`, `response_code`, `created_at`, `x_cid` e `x_tenant`. | Confirmado pelo usuário (Rodada 4; revisão UUIDv5/MTI 2026-12-29) |
| D17 | Duplicata responde HTTP `201` com `response_code` `94` e sem `authorization_id_response`. **Alterada em 2026-12-29 (revisão UUIDv5/MTI):** a duplicata é identificada pelo `authorization_id` UUIDv5 e a resposta inclui o `mti` de resposta derivado, mantendo `201`/`94` sem `authorization_id_response` e sem efeitos. | Confirmado pelo usuário (Rodada 4; revisão UUIDv5/MTI 2026-12-29) |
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
| D29 | Campo `mti` obrigatório no payload (`^0[0-9]{3}$`), persistido, propagado a PIN/antifraude, incluído em `event_data.mti` (MTI do request) e não mais incluído na chave de duplicidade. **Alterada em 2026-12-29 (revisão UUIDv5/MTI):** antes era `[0-9]{4}` e fazia parte da chave composta; agora `mti` deve começar por `0` e a chave é `authorization_id` UUIDv5 (ver D36, D38). | Confirmado pelo usuário (revisão MTI 2026-12-29); alterada na revisão UUIDv5/MTI 2026-12-29 |
| D30 | MTI `0400` = reversão do bloqueio, sem PIN nem antifraude, com localização da original `0100` e estorno no `balances-api`. **Revogada em 2026-12-29 (revisão UUIDv5/MTI):** a reversão sai do `authorizer-api` e será tratada por um worker consumidor do evento; todo MTI aceito segue o fluxo padrão de autorização (ver D38). | Confirmado pelo usuário (revisão MTI 2026-12-29); revogada na revisão UUIDv5/MTI 2026-12-29 |
| D31 | MTI `0100` com `processing_code` `200000` (merchant return) segue o mesmo fluxo completo da autorização. **Alterada em 2026-12-29 (revisão UUIDv5/MTI):** mantida como consequência do fluxo padrão único, sem branch específico (ver D38). | Confirmado pelo usuário (revisão MTI 2026-12-29); alterada na revisão UUIDv5/MTI 2026-12-29 |
| D32 | Reversão sem autorização original `0100` correspondente responde `201`/`05`, sem efeitos colaterais. **Revogada em 2026-12-29 (revisão UUIDv5/MTI):** não existe mais fluxo de reversão nem busca de original (ver D30 e D38). | Decisão de implementação (revisão MTI 2026-12-29); revogada na revisão UUIDv5/MTI 2026-12-29 |
| D33 | Evento de reversão mantém `event_type` `authorization.approved`, com `mti=0400` em `event_data`. **Revogada em 2026-12-29 (revisão UUIDv5/MTI):** não há evento de reversão; o evento `authorization.approved` continua sendo publicado para autorizações aprovadas, com `event_data.mti` igual ao MTI do request. | Decisão de implementação (revisão MTI 2026-12-29); revogada na revisão UUIDv5/MTI 2026-12-29 |
| D34 | `authorization_id` é um UUIDv5 determinístico (namespace fixo `fb28686a-3a0a-54e7-99e6-4ae20c3bce32` + JSON canônico compacto de 9 campos: `mti`, `processing_code`, `transaction_amount` inteiro em centavos, `transmission_date_time`, `stan`, `card_sequence_number`, `terminal_id`, `merchant_id`, `rrn`); os mesmos 9 campos geram o mesmo UUID. | Confirmado pelo usuário (revisão UUIDv5/MTI 2026-12-29, Rodadas 1 e 3) |
| D35 | `authorization_id` é persistido em coluna própria `CHAR(36) NOT NULL` com índice `UNIQUE` e incluído em `event_data.authorization_id`; não é exposto na resposta HTTP. O `authorization_id_response` aleatório de 6 caracteres permanece na resposta e no evento. | Confirmado pelo usuário (revisão UUIDv5/MTI 2026-12-29, Rodadas 1 e 3) |
| D36 | O `mti` da requisição é validado como `^0[0-9]{3}$`; o `mti` da resposta é `1` + os 3 últimos dígitos do request (`0100` → `0110`, `0200` → `0210`, `0400` → `0410`) em todos os HTTP `201`; erros `400`/`500`/`502`/`503`/`504` não incluem `mti`; `event_data.mti` é o MTI do request. | Confirmado pelo usuário (revisão UUIDv5/MTI 2026-12-29, Rodadas 2 e 3) |
| D37 | A duplicidade é detectada pela existência prévia do `authorization_id` UUIDv5 (ou conflito `1062` no insert), mantendo HTTP `201` com `response_code` `94`, sem `authorization_id_response`, sem integrações, sem persistência e sem evento. | Confirmado pelo usuário (revisão UUIDv5/MTI 2026-12-29, Rodadas 1 e 2) |
| D38 | O `authorizer-api` não trata reversão `0400`: todo MTI aceito (incluindo `0400` e `0100`/`200000`) segue o fluxo padrão único de autorização; são removidos `DuplicateKey`, `IsReversal`, `OriginalKey`, busca de original, `BalanceBlockRequest.Reversal` e impactos de estorno no `balances-api`; a reversão futura fica para um worker consumidor do evento. | Confirmado pelo usuário (revisão UUIDv5/MTI 2026-12-29, Rodadas 1 e 2) |
| D39 | O `rrn` continua obrigatório (12 alfanuméricos) e participa do UUIDv5 junto com `stan` e os outros 7 campos; `stan` e `rrn` não são removidos do contrato. | Confirmado pelo usuário (revisão UUIDv5/MTI 2026-12-29, Rodada 1) |
| D40 | DDL em `scripts/sql/init.sql` (sem ferramenta de migração): adicionar `authorization_id CHAR(36) NOT NULL` com `UNIQUE`, remover a unique key composta `(rrn, stan, terminal_id, merchant_id, mti)` e manter `id BIGINT AUTO_INCREMENT PRIMARY KEY`. | Confirmado pelo usuário (revisão UUIDv5/MTI 2026-12-29, Rodada 3) |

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
| Revisão UUIDv5/MTI 1 | Onde o UUIDv5 deve atuar? | Chave técnica separada: `authorization_id` UUIDv5 persistido para unicidade/duplicidade, mantendo `authorization_id_response` aleatório de 6 chars na resposta/evento |
| Revisão UUIDv5/MTI 1 | Quais campos devem compor o UUIDv5? | Os 7 campos citados (`CardSequenceNumber`, `MTI`, `ProcessingCode`, `TransactionAmount`, `TerminalID`, `MerchantID`, `TransmissionDateTime`) + `STAN` + `RRN` (9 campos) |
| Revisão UUIDv5/MTI 1 | Se o RRN não fizer parte da chave de duplicidade, qual o tratamento do RRN? | Continua obrigatório (12 caracteres alfanuméricos), persistido e no evento |
| Revisão UUIDv5/MTI 1 | Como a reversão `0400` deve localizar a original com a nova chave? | Por enquanto tratar as requisições de forma independente; a reversão será feita em um worker que vai capturar o evento de autorização |
| Revisão UUIDv5/MTI 1 | Quando o UUIDv5 já existir, qual deve ser o comportamento? | O response deve emitir uma resposta de autorização com um MTI (ISO 8583), esclarecido nas rodadas seguintes como `201`/`94` com `mti` de resposta |
| Revisão UUIDv5/MTI 2 | Como o `authorizer-api` deve tratar `mti=0400`? | Remover reversão; fluxo padrão: toda requisição aceita segue o fluxo padrão de autorização e é tratada de forma independente |
| Revisão UUIDv5/MTI 2 | O que deve mudar no JSON de resposta HTTP para emitir um MTI de resposta? | Adicionar campo `mti` derivado do request (posição de função `0` → `1`; ex.: `0100` → `0110`, `0200` → `0210`, `0400` → `0410`) em todos os HTTP `201`, mantendo `authorization_id_response` e `response_code` |
| Revisão UUIDv5/MTI 2 | Quando o `authorization_id` UUIDv5 já existir no banco, qual o comportamento? | Manter `201`/`94`, sem chamar integrações, gravar ou publicar evento |
| Revisão UUIDv5/MTI 2 | Qual definição canônica adotar para o UUIDv5? | Namespace fixo próprio + JSON canônico dos 9 campos em ordem fixa |
| Revisão UUIDv5/MTI 2 | Como persistir o `authorization_id` UUIDv5 e ajustar a unicidade? | Nova coluna `authorization_id CHAR(36) NOT NULL` com `UNIQUE`, remover a unique key composta antiga, manter `id BIGINT AUTO_INCREMENT` como PK; atualizar somente `scripts/sql/init.sql` |
| Revisão UUIDv5/MTI 3 | Qual UUID fixo usar como namespace do UUIDv5? | `fb28686a-3a0a-54e7-99e6-4ae20c3bce32` (constante literal derivada de `UUIDv5(NAMESPACE_URL, "https://github.com/clodoaldomarques/authorizer-api/authorization")`) |
| Revisão UUIDv5/MTI 3 | Qual serialização canônica dos 9 campos? | JSON compacto sem espaços, na ordem `mti`, `processing_code`, `transaction_amount`, `transmission_date_time`, `stan`, `card_sequence_number`, `terminal_id`, `merchant_id`, `rrn`, com `transaction_amount` como número inteiro em centavos e os demais como string |
| Revisão UUIDv5/MTI 3 | Onde o `authorization_id` UUIDv5 deve aparecer além da coluna persistida? | Persistência + evento (`event_data.authorization_id`); não incluir na resposta HTTP (que mantém `authorization_id_response`) |
| Revisão UUIDv5/MTI 3 | Como tratar requisições cujo `mti` não começa com `0`? | Restringir a validação a `^0[0-9]{3}$`; responder com `1` + os 3 últimos dígitos; demais MTIs retornam `400 validation failed: mti` |
| Revisão UUIDv5/MTI 3 | No evento SNS, qual valor deve ir em `event_data.mti`? | O `mti` do request (ex.: `0100`); apenas a resposta HTTP leva o `mti` de resposta derivado (ex.: `0110`) |

## Premissas e Dependências

- A história original está em `docs/stories/001-autorizacao-de-transacao.md`.
- Os serviços de autenticação, antifraude, `card-api` e `balances-api` já existem fora deste repositório e serão chamados por HTTP/JSON; os contratos detalhados estão na spec (`sdd-plan`/DC2–DC8).
- O MySQL, o SNS (`authorizer-api-sns-topic`) e o gateway de auth (`x-tenant`/`x-caller`) já fazem parte da plataforma do projeto (`docs/specs/platform.md`).
- O projeto segue os princípios de `docs/specs/constitution.md` (hexagonal, observabilidade, efeitos colaterais ordenados, `shopspring/decimal`).
- O `authorization_id` UUIDv5 é calculado no domínio com `github.com/google/uuid`, já presente no projeto; o namespace é constante no código, sem nova variável de ambiente. O `authorization_id_response` continua sendo gerado com `crypto/rand` (6 caracteres `[A-Z0-9]`).
- A reversão `0400` e seu worker consumidor do evento estão fora do escopo desta API; o `authorizer-api` apenas publica o evento `authorization.approved` com `authorization_id` e `mti` do request.
- A duplicidade permanece sem idempotência: `authorization_id` já existente resulta em `201`/`94`, sem chamadas, persistência ou evento.
- Duração default dos timeouts por chamada e nomes das variáveis de ambiente das integrações estão registrados em DC13; o deadline total de 2 segundos da requisição é requisito confirmado.

## Pendências em Aberto

Todas as pendências do refinamento foram resolvidas nas rodadas do `sdd-plan` e registradas em **Decisões Complementares (sdd-plan)** (DC1–DC32) e em **Decisões Confirmadas** (D1–D40). A revisão de 2026-12-29 (UUIDv5, `mti` de resposta e remoção da reversão) está registrada em DC26–DC32 e D34–D40, com as decisões anteriores alteradas/revogadas preservando o rastro. A revisão das specs em 2026-12-29 não gerou novas perguntas nem decisões complementares; não há pendência bloqueante para a implementação.

## Próximo Passo

Executar a skill `sdd-implement` apontando para `docs/specs/001-autorizacao-de-transacao/` (spec/plan/tasks revisados em 2026-12-29: UUIDv5, `mti` de resposta e remoção da reversão `0400`).

> Este arquivo permanece em `docs/plan/001-autorizacao-de-transacao/refinement.md` até a conclusão do `sdd-implement`; a exclusão só acontece após a implementação, mediante solicitação/confirmação do usuário.
