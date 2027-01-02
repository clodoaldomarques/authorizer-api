# Refinamento: Autorização de Transação — Webhook Zero Balance Pismo

**ID**: 001

**Slug**: 001-autorizacao-de-transacao

**Data**: 2026-12-26

**Última revisão**: 2027-01-01

**Repo**: `github.com/clodoaldomarques/authorizer-api` (`https://github.com/clodoaldomarques/authorizer-api`)

**Status**: Planejamento concluído — spec/plan/tasks gerados em 2027-01-01 (revisão de modelo de domínio: entidade única `Authorization` e etapa de autenticação via porta com adapter no-op, mantendo o contrato Pismo Zero Balance). A implementação anterior de 2026-12-30 permanece registrada como histórico.

**Entrada**: História original preservada: `docs/stories/001-autorizacao-de-transacao.md` — "Como bandeira, quero enviar uma requisição completa de autorização de transação em JSON para que o sistema valide os campos, autentique o PIN, avalie o risco antifraude, bloqueie o valor no saldo e registre e responda a autorização." Revisão 2026-12-30 (preservada literalmente): "Poderia analisar a sessão webhook zero balance nessa documentação, e ajustar o sistema com todos os campos de request e response? https://developers.pismo.io/pismo-docs/docs/client-webhooks-for-card-transaction-authorization" — sample básico informado: `{"id":"1111","entity":"transaction","fields":{"mti":"0100","card_id":1234,"account_id":1234,"amount_transaction":10,"amount_local":10,"amount_settlement":10,"processing_code":"00","currency":"986","authorization_code":"ABCD12","response_code":"00","retrieval_reference_number":"5600001085571","nsu":"15469","original_network_data":{}}}`. Revisão 2027-01-01 (preservada literalmente): "Analisando os arquivos de authorization.go notei um termo que não está no dominio de Authorizer, que é a Transaction, o sistema vai receber uma requisição de Autorização, vai validar o risco, a authenticação e impactar o limite da conta, após isso salvar e enviar o evento. Eu só consigo enxergar uma entidade."

## História de Usuário

Como cliente/emissor Zero Balance integrado à Pismo, quero receber o webhook de validação antifraude da autorização com todos os campos do payload Pismo e responder com os campos essenciais de decisão, para que o `authorizer-api` avalie o risco, bloqueie o valor no `balances-api`, persista a decisão e publique eventos apenas das aprovações.

**Revisão 2027-01-01**: Como mantenedor do `authorizer-api`, quero que o domínio tenha uma única entidade `Authorization` (sem o tipo `Transaction` e sem identificadores de domínio com o termo "Transaction") e que o fluxo contemple a etapa de autenticação do portador via porta, com adapter no-op nesta história, para manter o contrato externo Pismo e preparar o fluxo sem acoplar o domínio à processadora.

## Objetivo e Valor

Substituir o contrato atual de `POST /v1/authorizations` pelo contrato do webhook **Zero balance validations webhook** da Pismo, aceitando o envelope `{id, entity, fields, card_metadata}` com todos os campos de request documentados, mantendo o `balances-api` e o antifraude no fluxo interno (sem chamada a serviço externo de PIN e sem `card-api`), persistindo todas as decisões de negócio na tabela `authorizations` e publicando no SNS somente as aprovações com todos os dados de request, os três campos essenciais de resposta e os metadados de correlação/tenant.

**Revisão 2027-01-01**: Refatorar internamente o modelo de domínio para uma única entidade `Authorization`, que passa a conter o identificador, os dados da requisição, a decisão (`Decision` como value object) e `CreatedAt`, removendo o tipo `Transaction` e todos os identificadores de domínio que carregam o termo "Transaction". Reintroduzir no fluxo a etapa de autenticação do portador como porta do domínio, com adapter no-op fixo nesta história (o contrato Pismo não traz credencial; sem chamada externa e sem variável de ambiente), posicionada após a checagem de duplicidade e antes do antifraude e do `balances-api`. O comportamento externo Pismo Zero Balance (65 campos, respostas, status, headers, schema, SNS e deadline) e todas as decisões vigentes do 001 são preservados; a recusa de autenticação `55/03` fica definida no domínio/caso de uso/testes para um autenticador futuro, sem alterar OpenAPI/README.

Resultado esperado: uma requisição Pismo válida é processada na ordem duplicidade → autenticação (no-op) → antifraude → `balances-api` → persistência → SNS → resposta. Na aprovação, o valor de liquidação é bloqueado no `balances-api`, a decisão é persistida e publicada no tópico SNS `authorizer-api-sns-topic`, respondendo HTTP `200` com `{is_approved:true, response_code:"00"}`. Recusas de negócio (`05/03` antifraude, `51/02` saldo e `94/03` duplicidade) respondem HTTP `200` com `is_approved:false` e são persistidas (exceto duplicidade, que não gera novo registro nem evento). Validações inválidas retornam HTTP `400` e falhas técnicas retornam HTTP `5xx`, sem persistência nem evento. Não foi definida métrica quantitativa de sucesso nesta história.

## Contexto Atual

- **Specs relacionadas**: `001-autorizacao-de-transacao` (esta spec, revisada no lugar; não é criada uma nova spec `002`).
- **Documentos de referência**: `docs/specs/platform.md`, `AGENTS.md`, `README.md`, `docs/specs/001-autorizacao-de-transacao/spec.md`, `plan.md`, `tasks.md`, documentação Pismo `https://developers.pismo.io/pismo-docs/docs/client-webhooks-for-card-transaction-authorization` (seção **Zero balance validations webhook**).
- **Estado atual relevante**: o `POST /v1/authorizations` já implementa o webhook Pismo Zero Balance, com `internal/core/authorizer/domain` puro contendo `Transaction` e `Authorization`, e a camada anticorrupção `internal/adapters/pismowire` com os DTOs, validação e mapeamento Pismo ↔ domínio. A etapa de autenticação do portador não existe no fluxo atual (restou apenas a autenticação da plataforma via `x-tenant`); `pinauth` e `cardapi` foram removidos. Esta revisão remove `domain.Transaction`, concentra os dados na entidade `Authorization`, elimina identificadores de domínio com "Transaction" (mantendo os nomes wire/SQL no `pismowire`/schema), reintroduz a etapa de autenticação via porta com adapter no-op e preserva integralmente o contrato externo, o schema e o evento SNS. `ports.Transaction` permanece como interface de transação de banco.

## Escopo

### Incluído

- Substituir o contrato de `POST /v1/authorizations` pelo envelope Pismo `{id, entity, fields, card_metadata}` com todos os campos de request do webhook Zero Balance.
- Validação do envelope e de `fields` seguindo a coluna `Req` da documentação (`Y` obrigatório, `N` opcional, `C` condicional), rejeitando campos desconhecidos e aceitando variações equivalentes entre tabela/descrição/sample nos casos contraditórios.
- `card_metadata` no nível raiz conforme o sample, aceitando objeto JSON livre e os campos condicionais conhecidos (`account_owner_data`, `additional_service_result_data`, `additional_service_request_data`).
- Uso do campo `id` da Pismo como `authorization_id` único da autorização; verificação de duplicidade antes das integrações e conflito de insert (MySQL `1062`) resultando em `200` com `is_approved:false`, `response_code:"94"`, `merchant_denial_code:"03"`.
- Remoção do serviço externo de autenticação de PIN e do `card-api` do fluxo, do domínio, dos adapters, da configuração e dos mocks; a autenticação do portador passa a ser modelada como porta do domínio com adapter no-op fixo (sem chamada externa e sem credencial no contrato Pismo).
- Antifraude recebendo todos os dados da request Pismo (envelope completo) e respondendo `{approved: bool}`; `balances-api` recebendo `account_id` stringificado, `processing_code` do payload e bloqueio do valor `amount_settlement` convertido para decimal com 2 casas.
- Persistência de todas as decisões de negócio (aprovadas, recusas de antifraude/saldo e, quando houver autenticador real, recusa de autenticação) na tabela `authorizations`, com colunas explícitas para campos escalares e JSON para objetos/listas, incluindo os três campos essenciais de resposta (`is_approved`, `response_code`, `merchant_denial_code`) e `created_at`.
- Publicação no SNS somente das aprovações, com `event_type` `authorization.approved`, `event_data` contendo todos os campos de request Pismo, os três campos essenciais de resposta, `created_at`, `x_cid` e `x_tenant`.
- Resposta HTTP `200` para aprovação e recusas de negócio com `is_approved`, `response_code` e `merchant_denial_code` (omitido na aprovação); HTTP `400` para validação e `502`/`503`/`504`/`500` para falhas técnicas, mantendo o corpo `{"error":"..."}`.
- Geração de `x-cid` UUID quando ausente, propagação e devolução em header de resposta; manutenção de `x-tenant`/autenticação da plataforma, deadline total de 2 segundos, timeouts por chamada e logs sem body e sem dados sensíveis.
- Atualização de `docs/specs/001-autorizacao-de-transacao/{spec.md,plan.md,tasks.md}`, `docs/specs/platform.md`, `README.md`, `AGENTS.md`, `scripts/sql/init.sql`, `scripts/k8s/` (se aplicável), `scripts/docker/mockserver/expectations.json`, `.env.example`, `docker-compose.yaml` e testes, conforme aplicável; o OpenAPI e as tabelas externas de resposta de README/platform permanecem restritos a `00/05/51/94` (ver decisão D62).
- **[Revisão 2027-01-01]** Refatorar `internal/core/authorizer/domain` para uma única entidade `Authorization` (com `ID`, todos os dados de request, `Decision` e `CreatedAt`), mantendo `Decision` e `Scalar` como value objects internos e removendo `domain.Transaction`.
- **[Revisão 2027-01-01]** Remover do domínio todos os identificadores que contenham "Transaction" (campos de dados e a constante `EntityTransaction`), renomeando-os para termos de domínio e movendo o literal/validação `entity="transaction"` para `pismowire`; `ports.Transaction` permanece como transação de banco e os nomes wire/SQL não mudam.
- **[Revisão 2027-01-01]** Atualizar portas, caso de uso, `pismowire`, handler HTTP, adapters de antifraude/MySQL/SNS, `cmd/main.go` e testes para trafegar `domain.Authorization`; adicionar a porta de autenticação do portador e o adapter no-op fixo na composição, sem variável de ambiente.
- **[Revisão 2027-01-01]** Definir no domínio/caso de uso/testes a recusa de autenticação `200/55/03` (persistida, sem SNS) e o mapeamento de falhas técnicas `504/503/502/500` (quando houver autenticador real), sem alterar OpenAPI/README nem o schema.

### Fora do escopo

- Implementação de um autenticador real do portador, validação de PIN/senha/credenciais e serviço externo de autenticação; nesta revisão existe apenas a porta com adapter no-op sempre aprovador. O `card-api` permanece fora do escopo.
- Alteração do contrato externo Pismo Zero Balance, dos 65 campos, do schema SQL, dos nomes de colunas, do evento SNS ou do OpenAPI/README para incluir `55/03`; o código de recusa `55/03` fica apenas na spec/refinamento/domínio/testes.
- Reintrodução de variáveis `AUTH_SERVICE_*` ou de qualquer flag/configuração para o autenticador no-op.
- Renomear `ports.Transaction` (interface de transação de banco) ou os nomes externos Pismo/SQL que contêm "transaction".
- Implementação/ajuste real do `balances-api` neste repositório: a adaptação para aceitar `account_id` inteiro da Pismo é dependência externa em outro repo.
- Serviço real de antifraude: ele é fictício/ainda não existe no portfólio; o contrato desta revisão envia todos os dados da request e mantém a resposta `{approved: bool}`, com mocks nos testes.
- Processamento do clearing, captura, estorno, reversão, cancelamento e consulta de autorizações.
- Idempotência com reaproveitamento da decisão anterior: qualquer `id` já processado é tratado como duplicidade (`94/03`), sem retornar a decisão anterior nem reprocessar.
- Campos de resposta não essenciais da documentação Pismo (`limit_amount`, `available_credit_limit`, `account_owner_data`, `address`, `additional_service_result_data`, `match_address`, `match_postal_code`, `no_address_data`, `partial_approval_info`): não são produzidos nesta revisão.
- Interface visual/UI, cadastro de lojistas, terminais ou cartões.
- Migração de dados legados: a revisão é breaking change; o schema de `authorizations` é substituído no `init.sql` e volumes locais antigos precisam ser recriados.
- Publicação de evento para recusas de negócio (elas são persistidas, mas não publicadas no SNS).

## Atores e Sistemas

| Nome | Tipo | Papel |
|---|---|---|
| Pismo | Ator/sistema externo | Envia o webhook Zero Balance em `POST /v1/authorizations` com o envelope de request e recebe a resposta HTTP. |
| authorizer-api | Serviço (este repositório) | Valida o payload Pismo, verifica duplicidade, executa a etapa de autenticação (porta com adapter no-op), orquestra antifraude e `balances-api`, persiste decisões, publica aprovações no SNS e responde ao webhook. |
| Autenticação do portador (porta + adapter no-op) | Componente interno | Etapa do domínio/caso de uso entre duplicidade e antifraude; o adapter no-op fixo em `cmd/main.go` aprova sempre, sem chamada externa, credencial ou variável de ambiente. Um autenticador real fica fora desta história. |
| Serviço de antifraude | Sistema externo (fictício) | Recebe todos os dados da request Pismo e responde `{approved: bool}`; ainda não existe em produção, será mockado nos testes. |
| balances-api | Sistema externo | Bloqueia o valor de liquidação no saldo da conta; precisa ser adaptado em outro repositório para aceitar o `account_id` da Pismo. |
| MySQL | Banco de dados | Armazena todas as decisões de negócio na tabela `authorizations`. |
| Tópico SNS de autorização | Mensageria | Recebe o evento `authorization.approved` apenas das aprovações. |
| Gateway/Kong e `core-sdk` auth | Infraestrutura | Mantém autenticação da plataforma e injeção de `x-tenant`; a rota continua atrás do middleware de auth. |

## Fluxos e Comportamentos

### Fluxo principal

1. A Pismo envia `POST /v1/authorizations` com `Content-Type: application/json` e o envelope `{id, entity, fields, card_metadata}`; o `authorizer-api` lê `x-cid` (ou gera um UUID quando ausente, devolvendo-o no header da resposta), resolve `x-tenant` pela autenticação da plataforma e aplica o deadline total de 2 segundos.
2. O sistema valida o envelope e os campos de `fields` conforme a documentação Pismo (`Y` obrigatório, `N` opcional, `C` condicional), rejeitando campos desconhecidos no envelope/`fields` e aceitando as variações equivalentes do sample; se inválido, responde HTTP `400` com `{"error":"validation failed: <campo>"}` ou `{"error":"invalid payload"}`, sem chamar integrações, sem persistir e sem publicar evento.
3. O sistema usa o `id` do envelope Pismo como `authorization_id` e verifica se já existe decisão persistida com esse identificador; se existir, responde HTTP `200` com `{is_approved:false, response_code:"94", merchant_denial_code:"03"}`, sem chamar autenticação, antifraude ou `balances-api`, sem novo registro e sem evento.
4. **Autenticação do portador (revisão 2027-01-01)**: o caso de uso chama a porta `Authenticator` com a `Authorization` e os metadados de correlação/tenant. Na composição atual, o adapter no-op sempre aprova, sem chamada externa, credencial ou variável de ambiente. Se um autenticador real recusar, o sistema persiste a decisão (`is_approved=false`, `response_code="55"`, `merchant_denial_code="03"`) na tabela `authorizations`, sem SNS, não chama antifraude nem `balances-api`, e responde HTTP `200` com esses três campos. Falhas técnicas do autenticador seguem o mapeamento `504`/`503`/`502`/`500`, sem persistir e sem publicar evento.
5. O sistema envia todos os dados da request Pismo ao antifraude (`POST {ANTIFRAUD_URL}/v1/fraud-evaluations`) com `x-cid` e `x-tenant`; se houver falha técnica, responde `504`/`503`/`502`/`500` sem persistir e sem publicar evento. Se o antifraude recusar, o sistema persiste a decisão de negócio (`is_approved=false`, `response_code="05"`, `merchant_denial_code="03"`) na tabela `authorizations`, sem publicar SNS, e responde HTTP `200` com esses três campos.
6. Se o antifraude aprovar, o sistema chama `balances-api` (`POST {BALANCES_API_URL}/v1/balances/accounts/entries`) com `account_id` = `fields.account_id` convertido para string, `org_id` = `x-tenant`, `processing_code` = `fields.processing_code`, `correlation_id` UUID gerado e o bloqueio de `amount_settlement` convertido para decimal com 2 casas (`available` DEBIT com `consider_available_balance` e `blocked` CREDIT). Se o `balances-api` indicar saldo insuficiente, o sistema persiste a decisão (`is_approved=false`, `response_code="51"`, `merchant_denial_code="02"`), sem SNS, e responde HTTP `200`; falhas técnicas respondem `5xx` sem persistir e sem evento.
7. Se o `balances-api` confirmar o bloqueio, o sistema persiste a aprovação (`is_approved=true`, `response_code="00"`, `merchant_denial_code` nulo/omitido) e publica o evento `authorization.approved` no SNS dentro da mesma transação, fazendo commit somente após o sucesso do SNS; em seguida responde HTTP `200` com `{is_approved:true, response_code:"00"}`.
8. O evento SNS publicado contém `event_id`, `event_type: "authorization.approved"`, `event_date` e `event_data` com todos os campos de request Pismo (envelope `id`, `entity`, `fields`, `card_metadata`), os três campos essenciais de resposta, `created_at`, `x_cid` e `x_tenant`; o payload não é logado.
9. O fluxo inteiro (validação, autenticação, antifraude, `balances-api`, persistência, publicação e resposta) deve caber no deadline total de 2 segundos; cada chamada externa mantém timeout configurável subordinado a esse deadline.

### Fluxos alternativos

- Quando o `id` Pismo já existir em qualquer decisão persistida (aprovada ou recusada, inclusive recusa de autenticação), a resposta é HTTP `200` com `is_approved:false`, `response_code:"94"`, `merchant_denial_code:"03"`, sem autenticação, integrações, novo registro ou SNS.
- Quando um autenticador real recusar o portador (o no-op atual nunca recusa), a resposta é HTTP `200` com `{is_approved:false, response_code:"55", merchant_denial_code:"03"}`; a decisão é persistida e não há chamada a antifraude/`balances-api` nem evento SNS.
- Quando um autenticador real falhar tecnicamente (timeout/indisponibilidade/resposta inválida/falha interna), o fluxo para sem persistir decisão e sem publicar evento, respondendo `504`/`503`/`502`/`500` com `{"error":"..."}`; o no-op atual nunca falha.
- Quando o antifraude recusar, a resposta é HTTP `200` com `{is_approved:false, response_code:"05", merchant_denial_code:"03"}`; a decisão é persistida e não há evento SNS.
- Quando o `balances-api` indicar saldo insuficiente (`ERR0003` com `insuficient balance`), a resposta é HTTP `200` com `{is_approved:false, response_code:"51", merchant_denial_code:"02"}`; a decisão é persistida e não há evento SNS.
- Quando o payload for inválido (JSON malformado, campo `Y` ausente, campo desconhecido no envelope/`fields`, tipo/condição inválida etc.), a resposta é HTTP `400` com `{"error":"invalid payload"}` ou `{"error":"validation failed: <campo>"}`, sem persistência, sem integrações e sem evento.
- Quando um serviço externo falhar tecnicamente, o fluxo para sem persistir decisão e sem publicar evento, respondendo HTTP `504` (timeout), `503` (indisponível), `502` (resposta inválida) ou `500` (falha interna), com o corpo `{"error":"..."}`.
- Quando o deadline total de 2 segundos for excedido, o processamento é interrompido/cancelado sem gravar decisão nem publicar evento, o `authorizer-api` responde HTTP `504` à Pismo e a Pismo responde ao cliente por conta própria.
- Eventuais campos `N`/`C` ausentes ou presentes em `card_metadata` são persistidos quando enviados; `card_metadata` aceita chaves arbitrárias e os blocos condicionais conhecidos.

### Erros e exceções

| Situação | Comportamento esperado | Status/código (se houver) |
|---|---|---|
| JSON inválido, campo `Y` ausente, campo desconhecido no envelope/`fields` ou tipo/condição inválida | Não chamar integrações, não persistir e não publicar evento | HTTP `400` (`{"error":"invalid payload"}` ou `{"error":"validation failed: <campo>"}`) |
| Recusa do antifraude | Persistir decisão de negócio; não publicar SNS | HTTP `200`, `is_approved:false`, `response_code:"05"`, `merchant_denial_code:"03"` |
| Saldo insuficiente no `balances-api` | Persistir decisão de negócio; não publicar SNS | HTTP `200`, `is_approved:false`, `response_code:"51"`, `merchant_denial_code:"02"` |
| Requisição duplicada (`id` Pismo já existente em qualquer decisão) | Não chamar autenticação/integrações, não inserir novo registro e não publicar evento | HTTP `200`, `is_approved:false`, `response_code:"94"`, `merchant_denial_code:"03"` |
| Recusa de autenticação (somente com autenticador real; no-op nunca recusa) | Persistir decisão de negócio; não chamar antifraude/`balances-api` nem publicar SNS | HTTP `200`, `is_approved:false`, `response_code:"55"`, `merchant_denial_code:"03"` |
| Falha técnica da autenticação (somente com autenticador real; no-op nunca falha) | Não persistir e não publicar evento | HTTP `504`/`503`/`502`/`500` conforme classificação |
| Timeout em serviço externo | Não persistir e não publicar evento | HTTP `504` (`{"error":"dependency timeout"}`) |
| Limite total de 2 segundos excedido | Interromper/cancelar o processamento; não persistir e não publicar evento; a Pismo responde ao cliente por conta própria | HTTP `504` (`{"error":"dependency timeout"}`) |
| Serviço externo indisponível | Não persistir e não publicar evento | HTTP `503` (`{"error":"dependency unavailable"}`) |
| Resposta inválida de serviço externo | Não persistir e não publicar evento | HTTP `502` (`{"error":"invalid dependency response"}`) |
| Falha interna não mapeada | Não persistir e não publicar evento | HTTP `500` (`{"error":"internal server error"}`) |

## Regras de Negócio e Casos Limite

| ID | Regra ou caso limite | Origem |
|---|---|---|
| RN-01 | O ator que envia a requisição é a Pismo, por meio do webhook Zero Balance. | Confirmado pelo usuário (revisão 2026-12-30, Rodada 1) |
| RN-02 | O escopo cobre somente o processamento do webhook de autorização; clearing, captura, estorno, reversão, cancelamento e consulta ficam fora. | Confirmado pelo usuário (revisão 2026-12-30, Rodada 1) + história original |
| RN-03 | O contrato atual de `POST /v1/authorizations` é substituído pelo contrato Pismo Zero Balance (breaking change), mantendo a mesma rota; a resposta HTTP contém apenas os três campos essenciais `is_approved`, `response_code` e `merchant_denial_code`. | Confirmado pelo usuário (revisão 2026-12-30, Rodadas 1 e 2) |
| RN-04 | O request segue o envelope do sample `{id, entity, fields, card_metadata}`; `entity` deve ser `transaction`; `card_metadata` é objeto JSON livre no nível raiz, podendo conter `account_owner_data`, `additional_service_result_data` e `additional_service_request_data`. | Confirmado pelo usuário (revisão 2026-12-30, Rodada 4) + documentação Pismo |
| RN-05 | A validação segue a coluna `Req` da Pismo (`Y` obrigatório, `N` opcional, `C` condicional), rejeita campos desconhecidos no envelope/`fields` e aceita variações equivalentes entre tabela, descrição e sample nos casos contraditórios (ex.: `processing_code` `"00"` ou 6 dígitos; `entry_mode` opcional; `cardholder_postal_code` e `network_score` como string ou número). | Confirmado pelo usuário (revisão 2026-12-30, Rodadas 2 e 4) + documentação Pismo |
| RN-06 | O `id` do envelope Pismo é usado como `authorization_id` único; qualquer decisão anterior (aprovada ou recusada) com o mesmo `id` é duplicidade e responde `200` com `is_approved:false`, `response_code:"94"`, `merchant_denial_code:"03"`, sem efeitos. | Confirmado pelo usuário (revisão 2026-12-30, Rodadas 2 e 4) |
| RN-07 | **Alterada em 2027-01-01 (revisão Authorization única):** o fluxo interno segue duplicidade → autenticação do portador (porta com adapter no-op fixo) → antifraude → `balances-api`; o serviço externo de PIN e o `card-api` continuam fora do escopo. O antifraude recebe todos os dados da request Pismo. | Confirmado pelo usuário (revisão 2026-12-30, Rodadas 2 e 5); alterada na revisão 2027-01-01 |
| RN-08 | **Alterada em 2027-01-01:** recusas de negócio de antifraude (`05/03`), saldo (`51/02`) e, quando houver autenticador real, autenticação (`55/03`) são persistidas em `authorizations`, não publicam SNS e respondem HTTP `200`; o no-op atual nunca produz `55/03`. | Confirmado pelo usuário (revisão 2026-12-30, Rodada 3; revisão 2027-01-01) |
| RN-09 | Todas as decisões de negócio são persistidas; o SNS publica somente aprovações, com `event_type` `authorization.approved`. | Confirmado pelo usuário (revisão 2026-12-30, Rodada 3) |
| RN-10 | No `balances-api`, o valor bloqueado é `amount_settlement` convertido para decimal com 2 casas (unidades maiores); `account_id` é o inteiro Pismo convertido para string; `processing_code` é repassado; `org_id` é `x-tenant`; `correlation_id` é UUID; os impactos permanecem `available` DEBIT com `consider_available_balance` e `blocked` CREDIT. | Confirmado pelo usuário (revisão 2026-12-30, Rodadas 2 e 3) + contrato atual do `balances-api` |
| RN-11 | O `balances-api` precisa ser adaptado em outro repositório para aceitar o `account_id` inteiro da Pismo como string; esta revisão registra a dependência e envia o valor stringificado. | Confirmado pelo usuário (revisão 2026-12-30, Rodada 3) |
| RN-12 | A resposta de negócio é HTTP `200`: aprovação `{is_approved:true, response_code:"00"}` sem `merchant_denial_code`; antifraude `{false,"05","03"}`; saldo `{false,"51","02"}`; duplicidade `{false,"94","03"}`; autenticação `{false,"55","03"}` reservada ao domínio/caso de uso para um autenticador real (não produzida pelo no-op e não documentada no OpenAPI/README). Não há `mti` nem `authorization_id_response` na resposta. | Confirmado pelo usuário (revisão 2026-12-30, Rodada 3); ampliada na revisão 2027-01-01 |
| RN-13 | Validação inválida → HTTP `400`; timeout/deadline → `504`; indisponível → `503`; resposta inválida → `502`; falha interna → `500`; corpos de erro mantêm `{"error":"mensagem curta"}`. | Confirmado pelo usuário (revisão 2026-12-30, Rodada 3) + decisão anterior preservada |
| RN-14 | Falhas técnicas não persistem decisão nem publicam evento; o limite total de 2 segundos e os timeouts configuráveis por chamada permanecem. | Confirmado pelo usuário (decisões anteriores preservadas) + revisão 2026-12-30 |
| RN-15 | O schema da tabela `authorizations` é substituído na mesma tabela: remove as 20 colunas legadas e cria colunas explícitas para os campos Pismo escalares e colunas JSON para objetos/listas, além dos três campos de resposta e `created_at`; não há migração de dados legados. | Confirmado pelo usuário (revisão 2026-12-30, Rodadas 2 e 4) |
| RN-16 | O evento SNS contém todos os campos de request Pismo, os três campos essenciais de resposta, `created_at`, `x_cid` e `x_tenant`; somente aprovações publicam. | Confirmado pelo usuário (revisão 2026-12-30, Rodadas 1, 3 e 5) |
| RN-17 | O header `x-cid` recebido é propagado e devolvido no header da resposta; quando ausente, é gerado um UUID, usado como correlação e devolvido no header da resposta. | Confirmado pelo usuário (revisão 2026-12-30, Rodada 5) |
| RN-18 | O `x-tenant` continua vindo da autenticação da plataforma/Kong; a rota permanece atrás do middleware de auth; o header `Authorization` da Pismo é tratado pela autenticação da plataforma, sem persistência do token. | Derivado de `docs/specs/platform.md` e do middleware atual |
| RN-19 | Logs não gravam o body da requisição nem valores sensíveis (ex.: `cvv_data`, dados de chip/criptograma, `card_metadata`, dados do portador/documento); spans usam atributos de negócio não sensíveis e propagam `x-cid`/`x-tenant`. | Derivado de `docs/specs/constitution.md` e `docs/specs/platform.md` |
| RN-20 | O contrato HTTP é breaking change: requisições do contrato legado de 20 campos são rejeitadas como payload inválido; configuração, mocks, OpenAPI, documentação, schema e testes são atualizados na mesma alteração. | Confirmado pelo usuário (revisão 2026-12-30) + `docs/specs/platform.md` |
| RN-21 | O `response_code` e o `denial_code` recebidos no request Pismo são dados do payload (persistidos/propagados), não a decisão retornada pelo `authorizer-api`. | Documentação Pismo + revisão 2026-12-30 |
| RN-22 | O timestamp `transaction_timestamp` é aceito no formato local `yyyy-MM-ddThh:mm:ss` sem TZ e persistido/encaminhado conforme o contrato Pismo; não há derivação de MTI de resposta. | Documentação Pismo + revisão 2026-12-30 |
| RN-23 | O domínio tem uma única entidade, `Authorization`, contendo `ID` (id Pismo), todos os dados de request, `Decision` (value object com `IsApproved`, `ResponseCode`, `MerchantDenialCode`) e `CreatedAt`; `Scalar` permanece como value object interno e `domain.Transaction` deixa de existir. | Confirmado pelo usuário (revisão 2027-01-01, Rodadas 1 e 2) |
| RN-24 | Todos os identificadores de domínio com o termo "Transaction" são removidos/renomeados (incluindo `AmountTransaction`, `TransactionTimestamp`, `TransactionType`, `ChipTransactionDate`, `ChipTransactionType`, `ChipTransactionCurrencyCode`, `ChipApplicationTransactionCounter` e a constante `EntityTransaction`); o literal/validação `entity="transaction"` fica em `pismowire`, enquanto nomes wire Pismo, colunas SQL e `ports.Transaction` (transação de banco) permanecem inalterados. | Confirmado pelo usuário (revisão 2027-01-01, Rodada 4) |
| RN-25 | A autenticação do portador é uma etapa do caso de uso via porta `Authenticator`; nesta história o adapter injetado em `cmd/main.go` é um no-op fixo que sempre aprova, sem chamada externa, credencial, flag ou variável de ambiente. | Confirmado pelo usuário (revisão 2027-01-01, Rodadas 2 e 3) |
| RN-26 | A ordem do fluxo é duplicidade → autenticação (no-op) → antifraude → `balances-api`; duplicidade não chama autenticação nem integrações. | Confirmado pelo usuário (revisão 2027-01-01, Rodada 2) |
| RN-27 | Com um autenticador real, recusa de autenticação retorna HTTP `200` com `is_approved:false`, `response_code:"55"` e `merchant_denial_code:"03"`, persiste a decisão em `authorizations` sem SNS e não chama antifraude/`balances-api`; o no-op atual nunca recusa. | Confirmado pelo usuário (revisão 2027-01-01, Rodada 2) |
| RN-28 | Com um autenticador real, falhas técnicas da autenticação seguem o mapeamento vigente: timeout/deadline `504`, indisponibilidade `503`, resposta inválida `502`, falha interna `500`, sem persistir decisão nem publicar evento; o no-op atual nunca falha. | Confirmado pelo usuário (revisão 2027-01-01, Rodada 3) |
| RN-29 | O comportamento `55/03` é documentado apenas na spec/refinamento/domínio/testes; OpenAPI e tabelas externas de resposta de README/platform continuam apenas com `00/05/51/94`. | Confirmado pelo usuário (revisão 2027-01-01, Rodada 3) |
| RN-30 | Todas as decisões vigentes do 001 (contrato Pismo e 65 campos, respostas/status, headers `x-cid`/`x-tenant`, deadline de 2s, persistência de decisões, schema, evento SNS, antifraude, `balances-api`, sem `card-api` e sem migração) são mantidas; esta revisão não altera schema nem adiciona variável de ambiente. | Confirmado pelo usuário (revisão 2027-01-01, Rodada 3) |
| RN-31 | Portas, caso de uso, `pismowire`, handler HTTP, adapters de antifraude/MySQL/SNS, `cmd/main.go` e testes passam a trafegar `domain.Authorization`; `internal/core` permanece sem JSON, tags de transporte, Pismo, `pismowire` ou validação de payload. | Confirmado pelo usuário (revisão 2027-01-01, Rodadas 1 e 4) + `docs/specs/platform.md`/`AGENTS.md` |

## Contratos e Dados

### Modelo de domínio interno (revisão 2027-01-01)

O contrato externo Pismo descrito abaixo não muda. No domínio, `domain.Transaction` é removido e todos os dados da requisição passam para uma única entidade:

- `Authorization`: `ID` (o `id` do envelope Pismo, usado como chave de duplicidade), todos os dados de request (incluindo `Entity` e `CardMetadata`), `Decision` (value object) e `CreatedAt`.
- Value objects internos: `Decision` (`IsApproved`, `ResponseCode`, `MerchantDenialCode`) e `Scalar` (mantido para valores textuais/numéricos flexíveis).
- Identificadores de domínio com "Transaction" são renomeados para termos de domínio; a lista atual inclui `AmountTransaction`, `TransactionTimestamp`, `TransactionType`, `ChipTransactionDate`, `ChipTransactionType`, `ChipTransactionCurrencyCode`, `ChipApplicationTransactionCounter` e a constante `EntityTransaction`. O literal/validação `entity="transaction"` passa a ficar somente em `pismowire`; os nomes wire Pismo e as colunas SQL permanecem inalterados.
- Portas: `AuthorizeInput` carrega `domain.Authorization`; `FraudEvaluator`, `AuthorizationRepository`/`EventPublisher` e o adapter de SNS/MySQL recebem `domain.Authorization`; nova porta de saída `Authenticator` recebe `domain.Authorization` e `RequestMetadata` e retorna `(approved bool, err error)`. `ports.Transaction` permanece como interface de transação de banco.
- `internal/adapters/pismowire` continua sendo a única camada com DTOs, tags JSON, decode estrito e validação do contrato Pismo, mapeando Pismo ↔ `domain.Authorization` 1:1.

### Entrada / requisição (ou comando)

`POST /v1/authorizations`, `Content-Type: application/json`, corpo JSON com o envelope do webhook Zero Balance da Pismo (limite de corpo permanece 1 MiB). O envelope contém `id`, `entity`, `fields` e `card_metadata`. Os nomes de campos desta tabela são os nomes wire Pismo, mantidos em `pismowire`; os nomes internos do domínio podem diferir apenas para eliminar o termo "Transaction":

| Campo/parâmetro | Tipo | Obrigatório | Regra |
|---|---|---|---|
| `id` | string | Y | Database transaction ID da Pismo; usado como `authorization_id` único e chave de duplicidade. |
| `entity` | string | Y | Enum `transaction`. |
| `fields` | object | Y | Campos da transação conforme tabela abaixo. |
| `card_metadata` | object | N | Objeto JSON livre com informações do cartão; pode conter `account_owner_data`, `additional_service_result_data` e `additional_service_request_data`. |

Campos de `fields` (todos os 65 campos do sample/tabela Pismo):

| Campo/parâmetro | Tipo | Obrigatório | Regra |
|---|---|---|---|
| `mti` | string | Y | MTI (ex.: 0100, 0110, 0120). |
| `card_id` | int | Y | ID do cartão na Pismo. |
| `account_id` | int | Y | ID da conta na Pismo (inteiro; enviado stringificado ao balances-api). |
| `amount_transaction` | number | N | Valor na moeda do portador. |
| `amount_local` | number | Y | Valor na moeda do estabelecimento. |
| `amount_settlement` | number | Y | Valor na moeda de liquidação; usado no bloqueio do balances-api. |
| `transaction_timestamp` | string | Y | Data/hora local sem TZ, formato yyyy-MM-ddThh:mm:ss. |
| `processing_code` | string | Y | Código de processamento Pismo (descrição cita 6 dígitos; sample usa "00"). |
| `currency` | string | Y | Moeda ISO 4217 (ex.: 986). |
| `payment_card_brand` | string | N | Bandeira (Visa/Mastercard) ou null. |
| `merchant_id_code` | string | N | Código do estabelecimento na rede. |
| `merchant_name` | string | N | Nome do estabelecimento. |
| `merchant_city` | string | N | Cidade do estabelecimento. |
| `merchant_state_or_country_code` | string | N | UF/país do estabelecimento. |
| `merchant_terminal_id` | string | N | ID do terminal no adquirente. |
| `atc_chip` | string | N | ATC vindo da rede ISO 8583. |
| `atc_database` | string | N | ATC do banco da Pismo (array em string) ou null. |
| `cvv_data` | string | N | Dado de CVV. |
| `entry_mode` | string | N | Modo de entrada do PAN (texto cita obrigatório e 3/4 dígitos; coluna Req=N). |
| `mcc` | string | N | MCC do estabelecimento. |
| `card_type` | string | N | PLASTIC, VIRTUAL, TEMPORARY ou RECURRING. |
| `country_code` | string | N | País ISO 3166-1 do emissor. |
| `chip_validation` | bool | N | Flag de validação do chip. |
| `postal_code` | string | N | CEP do emissor. |
| `chip_cryptogram_information_data` | string | N | Dados do criptograma do chip ou null. |
| `chip_transaction_date` | string | N | Data do chip yymmdd ou null. |
| `chip_transaction_type` | string | N | Tipo de transação do chip. |
| `chip_amount_authorized` | string | N | Valor autorizado no chip (string) ou null. |
| `chip_transaction_currency_code` | string | N | Moeda do chip ou null. |
| `chip_application_interchange_profile` | string | N | Perfil de intercâmbio do chip ou null. |
| `chip_terminal_country_code` | string | N | País do terminal no chip ou null. |
| `chip_cardholder_verification_method` | string | N | Método de verificação do portador no chip ou null. |
| `chip_terminal_capabilities` | string | N | Capacidades do terminal ou null. |
| `chip_amount_other` | string | N | Valor de cashback/9F03 ou null. |
| `chip_application_transaction_counter` | string | N | ATC do chip (DE120) ou null. |
| `cardholder_postal_code` | string | Y | CEP do portador para AVS (string ou número no sample; ver RN de validação). |
| `transaction_type` | string | N | Tipo da transação (2 primeiros dígitos do processing code) ou null. |
| `nsu` | string | N | NSU da autorização. |
| `retrieval_reference_number` | string | N | RRN gerado no POS. |
| `authorization_code` | string | Y | Código de autorização de 6 caracteres alfanuméricos. |
| `incoming_authorization_code` | string | C | Código original da rede, presente só quando a rede fornece. |
| `response_code` | string | Y | Código de resposta de rede de 2 dígitos (ex.: 00, 51, 57, 96). |
| `terminal_capability` | string | N | Código de entrada do POS ou null. |
| `tvr` | string | N | Terminal Verification Results ou null. |
| `cvr` | string | N | Card Verification Results ou null. |
| `number_of_installments` | int | N | Número de parcelas. |
| `network_score` | number | N | Score da rede (number; sample usa "0"). |
| `pos_postal_code` | string | N | CEP do terminal. |
| `acquirer_code` | string | N | Código do adquirente. |
| `denial_code` | string | N | Código de motivo de negação. |
| `financial_network_code` | string | N | Código financeiro da rede. |
| `banknet_reference_number` | string | N | Referência BankNet. |
| `cvv_presence` | bool | N | Flag de presença de CVV. |
| `password_present` | bool | N | Flag de uso de senha. |
| `original_network_data` | object | Y | Mensagem ISO-8583 bruta sem campos sensíveis (objeto). |
| `account_type` | string | N | 00 não especificada, 10 poupança, 20 corrente, 30 crédito. |
| `validation_results` | array<object> | N | Lista de validações executadas (name, status, reason, description). |
| `program_id` | int | N | ID do programa. |
| `token_id` | int | N | ID do token do portador. |
| `wallet_id` | string | N | ID da carteira. |
| `cardholder_street_number` | string | Y | Número do endereço do portador para AVS (string; sample número). |
| `cardholder_street_address` | string | Y | Endereço do portador para AVS. |
| `match_address` | bool | N | Flag de match de endereço. |
| `match_postal_code` | bool | N | Flag de match de CEP. |
| `no_address_data` | bool | N | Flag de ausência de dados de endereço. |

Campos condicionais conhecidos dentro de `card_metadata` (o restante do objeto é livre):

| Campo/parâmetro | Tipo | Obrigatório | Regra |
|---|---|---|---|
| `account_owner_data` | array<object> | C | Obrigatório quando `additional_service_request_data.account_name_request="Y"`; itens com `account_owner_type`, `account_owner_name_first`, `account_owner_name_middle`, `account_owner_name_last` e, quando enviado, `additional_service_result_data`. |
| `account_name_request_result` | string | C | `NAME_MATCH_PERFORMED`, `NAME_MATCH_NOT_PERFORMED` ou `NAME_MATCH_NOT_SUPPORTED`; exigido quando `account_name_request="I"`. |
| `full_name_account_match_decision` / `last_name_account_match_decision` / `middle_name_account_match_decision` / `first_name_account_match_decision` | string | C | `MATCH`, `PARTIAL_MATCH`, `NO_MATCH` ou `UNVERIFIED`; exigidos conforme condição de `account_name_request="Y"`. |
| `additional_service_result_data` | object | C | Resultado do account name request; exigido conforme condição de `account_name_request="Y"`. |
| `additional_service_request_data` | object | C | Contém `account_name_request` com valores possíveis `I` ou `Y`. |

> **Nota de validação**: o `id` fica no envelope, não dentro de `fields`. Os campos `account_owner_data`, `additional_service_result_data` e `additional_service_request_data` ficam em `card_metadata` conforme o sample. `original_network_data` é objeto obrigatório (pode ser `{}`). `cardholder_postal_code` aparece uma vez no sample após `chip_application_transaction_counter`, mas a tabela Pismo a marca como `Y` na regra de AVS; por isso é tratada como obrigatória e aceita string ou número. `processing_code` aceita `"00"` e códigos de 6 dígitos; `entry_mode` é opcional pela coluna `Req=N`, apesar do texto citar obrigatoriedade. Valores `N`/`C` são aceitos, persistidos e propagados quando presentes. Campos desconhecidos no envelope ou em `fields` são rejeitados; dentro de `card_metadata` chaves arbitrárias são aceitas.

### Saída / resposta

JSON em `snake_case` para respostas de negócio HTTP `200`:

| Campo | Tipo | Regra |
|---|---|---|
| `is_approved` | bool | `true` na aprovação; `false` em recusas de autenticação, antifraude, saldo e duplicidade. |
| `response_code` | string | 2 dígitos: `00` aprovada; `05` recusa antifraude; `51` saldo insuficiente; `94` duplicidade; `55` recusa de autenticação (somente com autenticador real; o no-op atual nunca emite e o OpenAPI/README não listam `55`). |
| `merchant_denial_code` | string | `03` (não tentar novamente) para recusa de autenticação, antifraude e duplicidade; `02` (não aprovar neste momento) para saldo insuficiente; omitido na aprovação. |

Mapa de respostas de negócio:

| Resultado | HTTP | Corpo |
|---|---|---|
| Aprovada | `200` | `{"is_approved":true,"response_code":"00"}` |
| Recusa antifraude | `200` | `{"is_approved":false,"response_code":"05","merchant_denial_code":"03"}` |
| Saldo insuficiente | `200` | `{"is_approved":false,"response_code":"51","merchant_denial_code":"02"}` |
| Duplicidade | `200` | `{"is_approved":false,"response_code":"94","merchant_denial_code":"03"}` |
| Recusa de autenticação (somente com autenticador real; no-op nunca emite) | `200` | `{"is_approved":false,"response_code":"55","merchant_denial_code":"03"}` |

A recusa de autenticação `55/03` é comportamento do domínio/caso de uso para um autenticador real e fica registrada apenas nesta spec/refinamento e nos testes; o OpenAPI e as tabelas externas de resposta de README/platform continuam apenas com `00/05/51/94` (D62). Não são retornados `mti`, `authorization_id`, `authorization_id_response` nem campos não essenciais da documentação Pismo. Erros de validação/técnicos mantêm o corpo `{"error":"mensagem curta"}`.

Status HTTP: `200` para aprovação e recusas de negócio; `400` para validação; `502`/`503`/`504` para falhas técnicas externas; `500` para falha interna. O `x-cid` é devolvido no header da resposta (o recebido ou o UUID gerado quando ausente).

### Eventos, integrações e headers

- **Headers**: `x-cid` é opcional na requisição; se recebido, é propagado e devolvido no header da resposta; se ausente, o `authorizer-api` gera um UUID, usa como correlação e devolve no header. `x-tenant` continua sendo obtido da autenticação da plataforma (gateway/Kong injeta e chamadas diretas exigem o header), e é propagado ao antifraude, `balances-api` e evento. `Authorization`/autenticação da plataforma continuam sob responsabilidade do gateway; o token não é persistido.
- **Autenticação do portador (porta/adaptador no-op)**: etapa interna entre duplicidade e antifraude. O adapter no-op injetado em `cmd/main.go` aprova sempre, sem chamada HTTP, sem credencial e sem variável de ambiente; não há integração com serviço de PIN nesta revisão. Um autenticador real fica fora do escopo, mas a porta/caso de uso já definem: recusa → decisão `55/03` persistida sem SNS e sem antifraude/`balances-api`; falha técnica → `504/503/502/500` sem persistência/SNS.
- **Serviço de antifraude**: `POST {ANTIFRAUD_URL}/v1/fraud-evaluations` com todos os dados da request Pismo (envelope completo `{id, entity, fields, card_metadata}`), headers `x-cid` e `x-tenant`; resposta HTTP `200` `{approved: bool}`. O serviço é fictício/ainda não existe no portfólio; o contrato é mockado nos testes. Qualquer outro status, timeout ou resposta inválida é falha técnica.
- **balances-api**: `POST {BALANCES_API_URL}/v1/balances/accounts/entries` com `correlation_id` UUID, `processing_code` = `fields.processing_code`, `account_id` = `fields.account_id` inteiro convertido para string, `org_id` = `x-tenant`, `impacts` com `available` DEBIT de `amount_settlement` (decimal com 2 casas) com regra `consider_available_balance` e `blocked` CREDIT do mesmo valor; headers `x-cid`/`x-tenant`. HTTP `200` confirma o bloqueio; HTTP `400` `ERR0003` contendo `insuficient balance` resulta em `51/02`; demais falhas são técnicas. Dependência: o `balances-api` precisa aceitar `account_id` Pismo (string de inteiro) em mudança separada em outro repositório.
- **Tópico SNS**: publicar somente aprovações no tópico `SNS_TOPIC_ARN` (`authorizer-api-sns-topic` no ambiente local) com envelope `{event_id, event_type: "authorization.approved", event_data, event_date}`; `event_data` contém todos os campos de request Pismo (`id`, `entity`, `fields`, `card_metadata`), os três campos essenciais de resposta (`is_approved`, `response_code`, `merchant_denial_code`), `created_at`, `x_cid` e `x_tenant`. O publisher não loga o payload do evento.
- **Timeout**: cada chamada externa tem timeout configurável, subordinado ao deadline total de 2 segundos da requisição.

### Persistência / schema

Tabela MySQL `authorizations`, substituindo as colunas legadas na mesma tabela (breaking change, sem migração de dados):

- `authorization_id` (`VARCHAR(255) NOT NULL` com índice `UNIQUE`) armazenando o `id` Pismo; mantém `id BIGINT AUTO_INCREMENT PRIMARY KEY` e `created_at DATETIME(3)` UTC;
- colunas explícitas para todos os campos escalares do envelope/`fields` Pismo, com nulabilidade conforme `Req` (`Y` obrigatório, `N`/`C` opcionais);
- colunas JSON para objetos/listas (`card_metadata`, `original_network_data`, `validation_results`, e blocos condicionais conhecidos `account_owner_data`, `additional_service_result_data`, `additional_service_request_data`);
- três campos essenciais da resposta: `is_approved BOOLEAN NOT NULL`, `response_code CHAR(2) NOT NULL`, `merchant_denial_code` anulável (nulo na aprovação);
- todas as decisões de negócio (aprovadas, recusas de antifraude/saldo e, quando houver autenticador real, recusa de autenticação) são insertadas; duplicidade não insere novo registro; erros de validação/técnicos não são persistidos;
- aprovações são inseridas em transação junto com a publicação do SNS, com commit após o sucesso do SNS; recusas de negócio são inseridas sem SNS;
- a revisão 2027-01-01 não altera o schema, as colunas SQL nem o índice único; a recusa de autenticação usa os mesmos campos de decisão (`is_approved`, `response_code`, `merchant_denial_code`) e a renomeação de identificadores é apenas no domínio, mantendo o mapeamento para as colunas atuais no adapter MySQL.

A alteração é feita em `scripts/sql/init.sql` (projeto sem ferramenta de migração) e o ConfigMap de schema em `scripts/k8s/`, se existir, deve ficar alinhado. Um volume MySQL local antigo precisa ser recriado.

### Erros e status

| Situação | Status/código | Corpo/mensagem |
|---|---|---|
| JSON inválido, campo `Y` ausente, campo desconhecido ou tipo/condição inválida | HTTP `400` | `{"error":"invalid payload"}` ou `{"error":"validation failed: <field>"}` |
| Recusa do antifraude | HTTP `200` | `{"is_approved":false,"response_code":"05","merchant_denial_code":"03"}` (persistida, sem SNS) |
| Saldo insuficiente no `balances-api` | HTTP `200` | `{"is_approved":false,"response_code":"51","merchant_denial_code":"02"}` (persistida, sem SNS) |
| Duplicidade (`id` Pismo já persistido) | HTTP `200` | `{"is_approved":false,"response_code":"94","merchant_denial_code":"03"}` (sem novo registro/SNS) |
| Recusa de autenticação (somente com autenticador real; no-op nunca emite) | HTTP `200` | `{"is_approved":false,"response_code":"55","merchant_denial_code":"03"}` (persistida, sem SNS nem antifraude/`balances-api`) |
| Timeout externo ou limite total de 2s (inclusive autenticação com autenticador real) | HTTP `504` | `{"error":"dependency timeout"}` |
| Serviço externo indisponível (inclusive autenticação com autenticador real) | HTTP `503` | `{"error":"dependency unavailable"}` |
| Resposta inválida de serviço externo (inclusive autenticação com autenticador real) | HTTP `502` | `{"error":"invalid dependency response"}` |
| Falha interna (inclusive autenticação com autenticador real) | HTTP `500` | `{"error":"internal server error"}` |

## Requisitos Não Funcionais

- **Segurança/isolamento**: manter a rota atrás do middleware de auth do `core-sdk`/gateway com `x-tenant`; propagar `x-tenant`. Logs não gravam body (`LogRequestBody=false`) nem dados sensíveis do payload Pismo (ex.: `cvv_data`, `chip_cryptogram_information_data`, `card_metadata`, dados do portador/documento); tokens de `Authorization` não são persistidos. A etapa de autenticação do portador desta revisão é um no-op sem credencial; quando houver autenticador real, ele deve ficar atrás da porta do domínio, sem persistir/logar credenciais e subordinado ao deadline. Persistir os campos necessários conforme o escopo, protegendo credenciais.
- **Observabilidade**: toda requisição passa por tracer/logger/telemetria do `core-sdk`; `x-cid` é recebido ou gerado, propagado às chamadas externas e ao evento e devolvido no header da resposta; usar spans e logs estruturados sem body/dados sensíveis, com atributos de negócio não sensíveis (ex.: `authorization_id`/`id` Pismo, `response_code`). A etapa de autenticação tem span próprio, como as demais etapas do caso de uso.
- **Performance/limites**: a autorização deve ser concluída em até **2 segundos**, considerando validação + autenticação + chamadas externas + persistência + publicação + resposta; se exceder, o processamento é interrompido/cancelado, o `authorizer-api` responde HTTP `504` e não grava decisão nem publica evento. Cada chamada externa tem timeout configurável subordinado ao deadline total (defaults anteriores preservados); o no-op não adiciona chamada nem timeout. Corpo máximo de 1 MiB; sem paginação; duplicidade usa índice `UNIQUE` em `authorization_id`.
- **Configuração/ambiente**: reutilizar `MYSQL_*`, `SNS_TOPIC_ARN`, `AWS_*`, `ANTIFRAUD_URL`/`ANTIFRAUD_TIMEOUT` e `BALANCES_API_URL`/`BALANCES_API_TIMEOUT`; `AUTH_SERVICE_*` e `CARD_API_*` continuam removidas e não há flag/variável nova para o autenticador no-op (fixo em `cmd/main.go`). Nenhuma nova variável obrigatória para `x-cid` (UUID gerado em runtime).
- **Compatibilidade/retrocompatibilidade**: o endpoint `POST /v1/authorizations` e o contrato Pismo Zero Balance (envelope, 65 campos, validação, respostas `00/05/51/94`, erros e headers) permanecem inalterados; o contrato legado de 20 campos continua rejeitado. A refatoração de domínio é interna (troca `domain.Transaction` por `domain.Authorization`, renomeia identificadores internos e adiciona a porta de autenticação), sem mudança de wire/SQL/schema; a recusa `55/03` não entra no OpenAPI/README. Atualizar na revisão de implementação `docs/specs/001-autorizacao-de-transacao/{spec.md,plan.md,tasks.md}`, `docs/specs/platform.md`, `README.md`, `AGENTS.md` e testes; `api/openapi.yaml`, DDL, mocks, `.env.example`, compose e ConfigMap não precisam mudar (exceto se já refletirem a nomenclatura de domínio em comentários, sem alterar contrato). Sem ferramenta de migração.
- **Outros**: valores monetários/decimal no domínio com `shopspring/decimal` (nunca `float64`), conforme a constituição; arquitetura hexagonal (`internal/core` sem adapters/transporte/config, sem JSON/tags Pismo/validação de payload); uma única entidade de domínio `Authorization`, com `Decision`/`Scalar` como value objects; `ports.Transaction` é apenas transação de banco; persistência transacional antes de efeito externo conforme fluxo; respostas de erro sem detalhes internos.

## Critérios de Aceite Preliminares

### US1 — Contrato Pismo e validação do envelope/fields (Prioridade: P1)

Como cliente Pismo, quero que o `authorizer-api` aceite o envelope e todos os campos do webhook Zero Balance conforme a documentação e rejeite payloads inválidos.

**Por que esta prioridade**: é a porta de entrada do novo contrato e evita efeitos colaterais com dados inválidos.

**Teste independente**: enviar o sample Pismo e variações de campos `Y`/`N`/`C`, campos desconhecidos e o payload legado de 20 campos.

**Cenários de aceitação**:

1. **Dado** um payload Pismo válido com envelope `{id, entity:"transaction", fields, card_metadata}`, **Quando** a requisição chega ao endpoint, **Então** o sistema aceita os 65 campos de `fields`, aceita `card_metadata` no nível raiz com chaves arbitrárias e segue para verificação de duplicidade/antifraude.
2. **Dado** um payload sem campo `Y` (ex.: `mti`, `card_id`, `account_id`, `amount_local`, `amount_settlement`, `transaction_timestamp`, `processing_code`, `currency`, `authorization_code`, `response_code`, `original_network_data`, `cardholder_postal_code`, `cardholder_street_number` ou `cardholder_street_address`), **Quando** validado, **Então** responde HTTP `400` com `{"error":"validation failed: <campo>"}` sem chamar integrações, sem persistir e sem publicar evento.
3. **Dado** um payload com campo desconhecido no envelope/`fields`, `entity` diferente de `transaction` ou JSON malformado, **Quando** validado, **Então** responde HTTP `400` com `{"error":"invalid payload"}` ou `{"error":"validation failed: <campo>"}` sem efeitos.
4. **Dado** o sample Pismo com as divergências conhecidas (`processing_code:"00"`, `cardholder_postal_code` numérico, `network_score:"0"`, `entry_mode` ausente), **Quando** validado, **Então** é aceito conforme a regra de variações equivalentes.

### US2 — Fluxo aprovado antifraude → balances-api → MySQL → SNS → HTTP 200 (Prioridade: P1)

Como cliente Pismo, quero que uma autorização aprovada seja bloqueada no saldo, persistida e publicada no SNS, recebendo HTTP `200` com os campos essenciais.

**Por que esta prioridade**: é o fluxo principal da funcionalidade.

**Teste independente**: payload Pismo válido com fakes/mocks de antifraude aprovando e `balances-api` bloqueando o valor `amount_settlement`; verificar chamadas, banco, SNS e resposta.

**Cenários de aceitação**:

1. **Dado** um payload Pismo válido e `id` não duplicado, **Quando** o antifraude aprova e o `balances-api` confirma o bloqueio, **Então** o sistema grava a decisão aprovada em `authorizations` (com todos os campos Pismo e resposta `00`), publica `authorization.approved` no SNS com todos os campos de request + três campos de resposta + metadados e responde HTTP `200` com `{"is_approved":true,"response_code":"00"}` sem `merchant_denial_code`.
2. **Dado** o fluxo aprovado, **Quando** as integrações são chamadas, **Então** a ordem é antifraude → `balances-api`, sem chamadas de PIN nem `card-api`; o antifraude recebe o envelope completo da request Pismo; o `balances-api` recebe `account_id` stringificado, `processing_code` do payload, `org_id`=`x-tenant` e o valor `amount_settlement` em decimal com 2 casas.
3. **Dado** `x-cid` ausente na requisição, **Quando** a resposta é enviada, **Então** o `authorizer-api` gera um UUID, usa-o como correlação e o devolve no header `x-cid` da resposta; com `x-cid` presente, o valor é ecoado no header e propagado às integrações/evento.

### US3 — Recusas de negócio persistidas sem SNS e HTTP 200 (Prioridade: P1)

Como cliente Pismo, quero receber a recusa de negócio no contrato essencial e ter a decisão auditada no banco, sem evento de aprovação.

**Por que esta prioridade**: cobre as recusas de antifraude e saldo e a auditoria exigida.

**Teste independente**: payloads válidos com mocks de recusa do antifraude e de saldo insuficiente no `balances-api`, verificando HTTP, banco e ausência de SNS.

**Cenários de aceitação**:

1. **Dado** um payload válido e antifraude recusando, **Quando** processado, **Então** a resposta é HTTP `200` com `{"is_approved":false,"response_code":"05","merchant_denial_code":"03"}`, a decisão é persistida em `authorizations` e nenhum evento SNS é publicado.
2. **Dado** um payload válido, antifraude aprovando e `balances-api` retornando `400` `ERR0003` com `insuficient balance`, **Quando** processado, **Então** a resposta é HTTP `200` com `{"is_approved":false,"response_code":"51","merchant_denial_code":"02"}`, a decisão é persistida e nenhum evento SNS é publicado.

### US4 — Duplicidade por `id` Pismo (Prioridade: P1)

Como operador do serviço, quero que qualquer `id` Pismo já processado seja rejeitado como duplicidade sem repetir efeitos.

**Por que esta prioridade**: evita bloqueios, registros e eventos duplicados.

**Teste independente**: enviar o mesmo `id` de uma aprovação e de uma recusa já persistidas e verificar que não há integrações, novo registro ou evento.

**Cenários de aceitação**:

1. **Dado** que já existe decisão aprovada ou recusada (antifraude/saldo) com o mesmo `id` Pismo, **Quando** uma nova requisição chega, **Então** o sistema responde HTTP `200` com `{"is_approved":false,"response_code":"94","merchant_denial_code":"03"}`, sem chamar antifraude/`balances-api`, sem inserir novo registro e sem publicar SNS.
2. **Dado** que a checagem prévia não encontrou o `id`, mas o insert falha por conflito do índice único (MySQL `1062`), **Quando** a transação é revertida, **Então** a resposta é HTTP `200` com `94/03` e sem evento publicado.

### US5 — Validação 400 e falhas técnicas 5xx sem persistência/SNS (Prioridade: P1)

Como operador do serviço, quero que payloads inválidos e falhas técnicas não deixem decisões persistidas nem eventos publicados.

**Por que esta prioridade**: garante consistência entre resposta, banco e SNS.

**Teste independente**: fakes/mocks simulando payload inválido, timeout, indisponibilidade, resposta inválida e falha interna; verificar status, corpo, banco e SNS.

**Cenários de aceitação**:

1. **Dado** um payload inválido, **Quando** a requisição chega, **Então** responde HTTP `400` com `{"error":"invalid payload"}` ou `{"error":"validation failed: <campo>"}`, sem persistência, sem integrações e sem evento.
2. **Dado** timeout/limite total de 2 segundos, serviço externo indisponível, resposta inválida de serviço externo ou falha interna, **Quando** o processamento falha, **Então** responde respectivamente HTTP `504`/`503`/`502`/`500` com `{"error":"..."}`, sem persistir decisão e sem publicar evento.

### US6 — Schema completo, evento com todos os campos e breaking change documentado (Prioridade: P2)

Como operador do serviço, quero que a persistência, o evento e a documentação reflitam todos os campos Pismo e a substituição do contrato legado.

**Por que esta prioridade**: garante rastreabilidade completa e evita clientes usando o contrato antigo.

**Teste independente**: inspecionar `scripts/sql/init.sql`, `api/openapi.yaml`, evento SNS e documentação; enviar requisição legada e verificar rejeição `400`.

**Cenários de aceitação**:

1. **Dado** o schema de `authorizations`, **Quando** consultado, **Então** contém colunas explícitas para os campos escalares Pismo, colunas JSON para objetos/listas, os três campos essenciais de resposta, `authorization_id` único, `created_at` e nenhuma das 20 colunas legadas.
2. **Dado** uma aprovação, **Quando** o evento SNS é inspecionado, **Então** `event_type` é `authorization.approved` e `event_data` contém todos os campos de request Pismo, os três campos de resposta, `created_at`, `x_cid` e `x_tenant`.
3. **Dado** um payload do contrato legado de 20 campos, **Quando** enviado ao endpoint, **Então** é rejeitado com HTTP `400`; OpenAPI, mocks, README, platform/AGENTS e demais documentos descrevem o novo contrato Pismo e a remoção de PIN/`card-api`.

### Critérios de Aceite da Revisão 2027-01-01

> Os cenários desta revisão foram apresentados e confirmados como US1–US5; neste arquivo são registrados como US7–US11 para não colidir com os critérios US1–US6 vigentes da revisão Pismo de 2026-12-30.

#### US7 — Domínio com uma única entidade `Authorization` (Prioridade: P1)

Como mantenedor do `authorizer-api`, quero que o domínio tenha apenas a entidade `Authorization`, sem `Transaction`, para representar a autorização sem acoplar o modelo à processadora.

**Por que esta prioridade**: elimina o termo/entidade incorreta no domínio e direciona a modelagem para o negócio de autorização.

**Teste independente**: inspecionar `internal/core/authorizer/domain` e compilar/testar o core e os adapters usando `domain.Authorization`.

**Cenários de aceitação**:

1. **Dado** o domínio `internal/core/authorizer/domain`, **Quando** inspecionado, **Então** existe apenas a entidade `Authorization` (com `ID`, dados de request, `Decision` e `CreatedAt`), `Decision`/`Scalar` permanecem value objects internos e não existe o tipo `Transaction`.
2. **Dado** o pacote `internal/core/**`, **Quando** inspecionado, **Então** não contém JSON/tags de transporte, `pismowire`, validação de payload nem identificadores de domínio com o termo "Transaction"; o literal/validação `entity="transaction"` e os nomes wire Pismo ficam em `pismowire`.
3. **Dado** portas, caso de uso, `pismowire`, handler, antifraude, MySQL, SNS e testes, **Quando** compilados, **Então** todos usam `domain.Authorization`; `ports.Transaction` permanece apenas como interface de transação de banco; `make arch-check`, `go test ./...`, `go build ./...`, `go vet ./...` e `gofmt -l .` passam.

#### US8 — Fluxo principal preservado com autenticação no-op antes do antifraude (Prioridade: P1)

Como cliente Pismo, quero que o fluxo continue respondendo e persistindo como antes, agora com a etapa de autenticação modelada via porta/no-op antes do risco.

**Por que esta prioridade**: garante que a refatoração de domínio e a nova etapa não alterem o contrato externo nem a ordem de efeitos.

**Teste independente**: payload Pismo válido com fakes/mocks de autenticação no-op, antifraude aprovando e `balances-api` bloqueando; verificar ordem das chamadas, persistência, SNS e resposta.

**Cenários de aceitação**:

1. **Dado** um payload Pismo válido e `id` não duplicado, **Quando** processado, **Então** a ordem é duplicidade → autenticação (no-op aprova) → antifraude → `balances-api` → persistência → SNS, com a mesma resposta HTTP `200` e mesmos campos/headers do contrato Pismo atual.
2. **Dado** que o `id` Pismo já existe em qualquer decisão persistida, **Quando** processado, **Então** retorna `200` com `is_approved:false`, `response_code:"94"`, `merchant_denial_code:"03"`, sem chamar autenticação, antifraude ou `balances-api`, sem novo registro e sem SNS.
3. **Dado** o fluxo aprovado, **Quando** inspecionados banco, SNS e chamadas, **Então** a persistência e o evento permanecem com todos os dados Pismo e metadados atuais; o antifraude recebe o envelope completo e o `balances-api` recebe `account_id` stringificado, `processing_code` do payload, `org_id=x-tenant` e `amount_settlement` decimal com 2 casas.

#### US9 — Recusa de autenticação `55/03` (Prioridade: P1)

Como operador do serviço, quero que uma recusa de autenticação (quando houver autenticador real) seja auditada e respondida de forma consistente, sem chamar antifraude/`balances-api` nem publicar SNS.

**Por que esta prioridade**: prepara a porta de autenticação sem alterar o contrato externo atual (o no-op nunca recusa).

**Teste independente**: teste de caso de uso com fake `Authenticator` retornando `approved=false`, verificando resposta, persistência, ausência de antifraude/`balances-api` e ausência de SNS.

**Cenários de aceitação**:

1. **Dado** um payload Pismo válido não duplicado e um authenticator falso recusando, **Quando** processado, **Então** a resposta é HTTP `200` com `{"is_approved":false,"response_code":"55","merchant_denial_code":"03"}`, a decisão é persistida em `authorizations` e nenhum evento SNS é publicado.
2. **Dado** o mesmo cenário de recusa de autenticação, **Quando** as integrações são observadas, **Então** antifraude e `balances-api` não são chamados; com `id` já existente, a duplicidade `94/03` prevalece sem chamar autenticação.
3. **Dado** o adapter no-op fixo em `cmd/main.go`, **Quando** o fluxo real é executado, **Então** ele sempre aprova, não faz chamada HTTP, não lê credencial e não há variável `AUTH_SERVICE_*`/flag de autenticador.

#### US10 — Falha técnica da autenticação (Prioridade: P1)

Como operador do serviço, quero que falhas técnicas de um autenticador real sejam classificadas como as demais integrações, sem persistência nem evento.

**Por que esta prioridade**: evita mascarar indisponibilidade como recusa de negócio e mantém a consistência do fluxo.

**Teste independente**: testes de caso de uso com fake `Authenticator` simulando timeout, indisponibilidade, resposta inválida e falha interna.

**Cenários de aceitação**:

1. **Dado** um payload Pismo válido não duplicado e um authenticator falso falhando, **Quando** processado, **Então** timeout/deadline retorna HTTP `504`, indisponibilidade `503`, resposta inválida `502` e falha interna `500`, com corpo `{"error":"..."}`.
2. **Dado** qualquer uma dessas falhas técnicas de autenticação, **Quando** o processamento termina, **Então** nenhuma decisão é persistida, nenhum SNS é publicado e antifraude/`balances-api` não são chamados.

#### US11 — Composição, contrato externo e documentação preservados (Prioridade: P2)

Como mantenedor do serviço, quero que a composição e a documentação reflitam o domínio único e a autenticação no-op sem alterar o contrato externo.

**Por que esta prioridade**: garante consistência entre código, configuração, documentação e testes, sem quebrar clientes Pismo.

**Teste independente**: inspecionar `cmd/main.go`, docs e OpenAPI; rodar as verificações completas do repo.

**Cenários de aceitação**:

1. **Dado** `cmd/main.go`, **Quando** inspecionado, **Então** o caso de uso recebe o adapter no-op de autenticação (além de repositório, antifraude, `balances-api` e publisher), sem nova variável de ambiente; `.env.example`, compose e ConfigMap permanecem sem `AUTH_SERVICE_*`/`CARD_API_*`.
2. **Dado** `api/openapi.yaml`, `README.md` e `docs/specs/platform.md`, **Quando** consultados, **Então** o contrato Pismo e as respostas externas continuam apenas com `00/05/51/94` (sem `55/03`), enquanto a spec/refinamento/domínio/testes registram `55/03`; a arquitetura documentada reflete `Authorization` única e a autenticação no-op.
3. **Dado** o repositório após a implementação, **Quando** executados `gofmt -l .`, `go test ./...`, `go build ./...`, `go vet ./...` e `make arch-check`, **Então** todos passam; nenhum schema/migração é alterado.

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

| DC33 | Contrato de `POST /v1/authorizations` substituído pelo webhook Zero Balance Pismo (envelope `{id, entity, fields, card_metadata}` com todos os campos de request); resposta apenas essencial; HTTP `200` para negócio; sem PIN/`card-api`. | Confirmado pelo usuário (revisão 2026-12-30, Rodadas 1–3) |
| DC34 | Fluxo antifraude → `balances-api`; antifraude recebe todos os dados da request Pismo e mantém resposta `{approved:bool}` (serviço fictício); `balances-api` usa `account_id` Pismo stringificado, `processing_code` do payload, `org_id`=`x-tenant` e bloqueia `amount_settlement` decimal 2 casas; adaptação do `balances-api` é dependência externa. | Confirmado pelo usuário (revisão 2026-12-30, Rodadas 2, 3 e 5) |
| DC35 | O `id` do envelope Pismo é o `authorization_id` único; qualquer decisão anterior com o mesmo `id` é duplicidade `200/94/03` sem efeitos; todas as decisões de negócio são persistidas e o SNS publica somente aprovações (`authorization.approved`). | Confirmado pelo usuário (revisão 2026-12-30, Rodadas 2, 3 e 4) |
| DC36 | Resposta essencial: aprovação `true/00` sem `merchant_denial_code`; antifraude `false/05/03`; saldo `false/51/02`; duplicidade `false/94/03`; erros mantêm `{"error":"..."}`; sem `mti`/`authorization_id_response`. | Confirmado pelo usuário (revisão 2026-12-30, Rodada 3) |
| DC37 | Schema de `authorizations` substituído na mesma tabela: remove 20 colunas legadas; colunas explícitas para escalares Pismo, JSON para objetos/listas, três campos de resposta e `created_at`; `authorization_id` único; sem migração; atualizar `scripts/sql/init.sql` e ConfigMap de schema. | Confirmado pelo usuário (revisão 2026-12-30, Rodadas 2 e 4) |
| DC38 | Validação segue `Req` `Y`/`N`/`C`, rejeita desconhecidos no envelope/`fields`, aceita variações equivalentes do sample (ex.: `processing_code` `"00"`/6 dígitos, `cardholder_postal_code` string/número, `network_score` string/número, `entry_mode` opcional); `card_metadata` no nível raiz é objeto JSON livre. | Confirmado pelo usuário (revisão 2026-12-30, Rodadas 2 e 4) + documentação Pismo |
| DC39 | `x-cid` é propagado e devolvido no header da resposta; quando ausente, é gerado UUID, usado como correlação e devolvido; deadline total de 2s, timeouts configuráveis e logs sem body/dados sensíveis preservados. | Confirmado pelo usuário (revisão 2026-12-30, Rodada 5) + decisões anteriores |
| DC40 | Evento SNS `authorization.approved` somente para aprovações, com `event_data` contendo todos os campos de request Pismo, os três campos essenciais de resposta, `created_at`, `x_cid` e `x_tenant`; publisher não loga payload. | Confirmado pelo usuário (revisão 2026-12-30, Rodadas 1, 3 e 5) |
| DC41 | Atualizar na mesma alteração OpenAPI, MockServer, README, AGENTS, platform, docs da spec, DDL, ConfigMap, `.env.example`, compose e testes; remover configuração/mocks de PIN e `card-api`; breaking change sem compatibilidade com o payload legado. | Derivado de `docs/specs/platform.md` + revisão 2026-12-30 |
| DC42 | Manter ID/slug `001-autorizacao-de-transacao` e revisar a spec 001 existente no lugar, sem criar `002`. | Confirmado pelo usuário (revisão 2026-12-30, Rodada 3) |

> **Revisão 2026-12-30 (webhook Zero Balance Pismo):** as decisões DC1–DC32 permanecem como histórico. Foram alteradas ou revogadas por esta revisão as decisões sobre o contrato legado de 20 campos, PIN, `card-api`, UUIDv5, `mti` de resposta, HTTP `201`, resposta com `authorization_id_response`/`mti`, persistência apenas de aprovadas, chave composta/UUIDv5, validação legada, schema antigo, evento SNS antigo e mapeamentos de recusa antigos. As decisões vigentes são DC33–DC42 e D41–D56.

### Decisões Complementares (sdd-plan — 2026-12-30)

| # | Data | Pergunta | Decisão do usuário |
|---|---|---|---|
| DC43 | 2026-12-30 | A tabela Pismo define `transaction_timestamp` como `yyyy-MM-ddThh:mm:ss`, mas o sample oficial usa espaço (`"2019-05-09 15:52:00"`). Como validar? | Aceitar tanto `yyyy-MM-ddThh:mm:ss` quanto a variação do sample `yyyy-MM-dd hh:mm:ss`, sem TZ. |
| DC44 | 2026-12-30 | No `event_data` de aprovação, como representar `merchant_denial_code`, que é omitido na resposta HTTP de aprovação? | Omitir o campo `merchant_denial_code` quando vazio (mesmo comportamento da resposta HTTP); `is_approved` e `response_code` permanecem presentes. |
| DC45 | 2026-12-30 | O request Pismo tem `fields.response_code` e a decisão também tem `response_code`. Qual nome usar na coluna do request em `authorizations`? | Usar `network_response_code` para o campo do request Pismo; `response_code` fica reservada para a decisão persistida. |
| DC46 | 2026-12-30 | Como persistir `amount_transaction`, `amount_local` e `amount_settlement`? | Persistir em `DECIMAL(18,2)` (unidades maiores com 2 casas), convertendo no domínio via `shopspring/decimal`. |

### Decisões Complementares (sdd-plan — 2027-01-01)

| # | Data | Pergunta | Decisão do usuário |
|---|---|---|---|
| DC47 | 2027-01-01 | Quais nomes de campos de domínio substituem os identificadores com "Transaction" em `Authorization`? | Nomes enxutos: `AmountTransaction`→`Amount`, `TransactionTimestamp`→`Timestamp`, `TransactionType`→`Type`, `ChipTransactionDate`→`ChipDate`, `ChipTransactionType`→`ChipType`, `ChipTransactionCurrencyCode`→`ChipCurrencyCode`, `ChipApplicationTransactionCounter`→`ChipApplicationCounter`; `Entity` permanece; nomes wire Pismo e colunas SQL permanecem inalterados. |
| DC48 | 2027-01-01 | Onde deve ficar o adapter no-op de autenticação injetado em `cmd/main.go`? | Tipo não exportado em `cmd/main.go` implementando `ports.Authenticator` (sempre aprova), sem novo pacote; injeção fixa em `cmd/main.go` sem variável de ambiente nem flag. |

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

| D41 | O ator principal passa a ser a Pismo, enviando o webhook Zero Balance; o contrato legado de bandeira é substituído. | Confirmado pelo usuário (revisão 2026-12-30, Rodada 1) |
| D42 | `POST /v1/authorizations` mantém a rota, mas o contrato é substituído pelo Pismo Zero Balance (breaking change), com resposta apenas essencial e HTTP `200` para negócio. | Confirmado pelo usuário (revisão 2026-12-30, Rodadas 1–3) |
| D43 | Remover autenticação de PIN e `card-api`; manter antifraude e `balances-api` no fluxo interno usando os dados do payload Pismo. **Alterada em 2027-01-01 (revisão Authorization única):** o serviço externo de PIN e o `card-api` continuam fora do escopo, mas a autenticação do portador volta como porta do domínio com adapter no-op fixo; ordem duplicidade → autenticação → antifraude → `balances-api`. | Confirmado pelo usuário (revisão 2026-12-30, Rodadas 2 e 5); alterada na revisão 2027-01-01 |
| D44 | O antifraude é fictício; o `authorizer-api` envia todos os dados da request Pismo (envelope completo) ao antifraude e mantém a resposta `{approved:bool}`. | Confirmado pelo usuário (revisão 2026-12-30, Rodada 5; altera a resposta da Rodada 4 sobre contrato legado) |
| D45 | O `id` do envelope Pismo é o `authorization_id` único; qualquer decisão anterior (aprovada ou recusada) com o mesmo `id` é duplicidade `200/94/03`, sem integrações, novo registro ou evento. | Confirmado pelo usuário (revisão 2026-12-30, Rodadas 2 e 4) |
| D46 | Todas as decisões de negócio são persistidas em `authorizations`; apenas aprovações são publicadas no SNS (`authorization.approved`); recusas de antifraude/saldo são persistidas sem SNS. | Confirmado pelo usuário (revisão 2026-12-30, Rodada 3) |
| D47 | Resposta essencial: aprovação `is_approved:true,response_code:"00"` sem `merchant_denial_code`; antifraude `false/05/03`; saldo `false/51/02`; duplicidade `false/94/03`; erros `400`/`5xx` mantêm `{"error":"..."}`. Sem `mti`/`authorization_id_response`. **Ampliada em 2027-01-01:** o domínio/caso de uso também define recusa de autenticação `false/55/03` (persistida sem SNS, somente com autenticador real), sem alterar o OpenAPI/README externos, que continuam com `00/05/51/94`. | Confirmado pelo usuário (revisão 2026-12-30, Rodada 3); ampliada na revisão 2027-01-01 |
| D48 | No `balances-api`, bloquear `amount_settlement` convertido para decimal com 2 casas (unidades maiores), usando `account_id` Pismo stringificado, `processing_code` do payload, `org_id`=`x-tenant`, `correlation_id` UUID e impactos `available` DEBIT/`blocked` CREDIT. | Confirmado pelo usuário (revisão 2026-12-30, Rodadas 2 e 3) |
| D49 | O `balances-api` será adaptado em outro repositório para aceitar o `account_id` inteiro da Pismo; esta revisão registra a dependência e envia o valor stringificado. | Confirmado pelo usuário (revisão 2026-12-30, Rodada 3) |
| D50 | Validação segue `Req` `Y`/`N`/`C` da documentação, rejeita desconhecidos no envelope/`fields` e aceita variações equivalentes do sample nos casos contraditórios (`processing_code` `"00"` ou 6 dígitos; `entry_mode` opcional; `cardholder_postal_code`/`network_score` string ou número). | Confirmado pelo usuário (revisão 2026-12-30, Rodadas 2 e 4) |
| D51 | O envelope aceita `card_metadata` no nível raiz conforme o sample, como objeto JSON livre contendo chaves arbitrárias e os blocos condicionais conhecidos (`account_owner_data`, `additional_service_result_data`, `additional_service_request_data`). | Confirmado pelo usuário (revisão 2026-12-30, Rodada 4) |
| D52 | O schema de `authorizations` é substituído na mesma tabela: remove as 20 colunas legadas; campos escalares Pismo em colunas explícitas, objetos/listas em JSON, três campos de resposta e `created_at`; `authorization_id` único; sem migração de dados legados; atualizar `scripts/sql/init.sql` e ConfigMap de schema. | Confirmado pelo usuário (revisão 2026-12-30, Rodadas 2 e 4) |
| D53 | `x-cid` recebido é propagado e devolvido no header da resposta; ausente, é gerado um UUID, usado como correlação e devolvido no header. | Confirmado pelo usuário (revisão 2026-12-30, Rodada 5) |
| D54 | O evento SNS `authorization.approved` contém todos os campos de request Pismo, os três campos essenciais de resposta, `created_at`, `x_cid` e `x_tenant`, e é publicado somente para aprovações. | Confirmado pelo usuário (revisão 2026-12-30, Rodadas 1, 3 e 5) |
| D55 | Critérios de aceite preliminares US1–US6 confirmados: US1–US5 prioridade P1 e US6 prioridade P2. | Confirmado pelo usuário (revisão 2026-12-30, Rodada 5) |
| D56 | Revisar a spec `001-autorizacao-de-transacao` existente no lugar, sem criar a spec `002`. | Confirmado pelo usuário (revisão 2026-12-30, Rodada 3) |
| D57 | Revisão 2027-01-01: refatoração interna sem mudar o contrato externo Pismo; domínio com uma única entidade `Authorization` (ID, dados de request, `Decision` como value object e `CreatedAt`), removendo `domain.Transaction`; `Decision` e `Scalar` permanecem value objects internos. | Confirmado pelo usuário (revisão 2027-01-01, Rodadas 1 e 2) |
| D58 | Revisão 2027-01-01: remover do domínio todos os identificadores com "Transaction" (incluindo `AmountTransaction`, `TransactionTimestamp`, `TransactionType`, `ChipTransactionDate`, `ChipTransactionType`, `ChipTransactionCurrencyCode`, `ChipApplicationTransactionCounter` e `EntityTransaction`), movendo o literal/validação `entity="transaction"` para `pismowire`; nomes wire Pismo, colunas SQL e `ports.Transaction` (transação de banco) permanecem inalterados. | Confirmado pelo usuário (revisão 2027-01-01, Rodada 4) |
| D59 | Revisão 2027-01-01: autenticação do portador como porta do domínio/caso de uso, com adapter no-op fixo em `cmd/main.go` (sempre aprova), sem chamada externa, credencial, flag ou variável de ambiente; autenticador real fica fora do escopo. | Confirmado pelo usuário (revisão 2027-01-01, Rodadas 2 e 3) |
| D60 | Revisão 2027-01-01: ordem do fluxo duplicidade → autenticação (no-op) → antifraude → `balances-api`; duplicidade não chama autenticação nem integrações. | Confirmado pelo usuário (revisão 2027-01-01, Rodada 2) |
| D61 | Revisão 2027-01-01: com autenticador real, recusa de autenticação responde HTTP `200` com `is_approved:false`, `response_code:"55"`, `merchant_denial_code:"03"`, persiste a decisão sem SNS e não chama antifraude/`balances-api`; falhas técnicas da autenticação seguem `504/503/502/500` sem persistência/SNS; o no-op nunca recusa nem falha. | Confirmado pelo usuário (revisão 2027-01-01, Rodadas 2 e 3) |
| D62 | Revisão 2027-01-01: `55/03` é documentado/testado apenas em spec/refinamento/domínio/caso de uso/testes; OpenAPI e tabelas externas de resposta de README/platform permanecem apenas com `00/05/51/94`; nenhum contrato externo muda. | Confirmado pelo usuário (revisão 2027-01-01, Rodada 3) |
| D63 | Revisão 2027-01-01: todas as decisões vigentes do 001 (contrato Pismo e 65 campos, respostas/status, headers `x-cid`/`x-tenant`, deadline de 2s, persistência de decisões, schema, evento SNS, antifraude, `balances-api`, sem `card-api` e sem migração) são mantidas. | Confirmado pelo usuário (revisão 2027-01-01, Rodada 3) |
| D64 | Revisão 2027-01-01: sem alteração de schema SQL, colunas, wire Pismo, OpenAPI ou variáveis de ambiente; o no-op não adiciona configuração; a renomeação de identificadores é só no domínio, com mapeamento 1:1 nos adapters. | Confirmado pelo usuário (revisão 2027-01-01, Rodadas 3 e 4) |
| D65 | Revisão 2027-01-01: critérios de aceite confirmados na apresentação como US1–US5 (US1–US4 P1, US5 P2), registrados neste arquivo como US7–US11 para não colidir com US1–US6 vigentes. | Confirmado pelo usuário (revisão 2027-01-01, Rodada 4) |
| D66 | Revisão 2027-01-01: manter ID/slug `001-autorizacao-de-transacao` e revisar a spec 001 existente no lugar, sem criar `002`. | Confirmado pelo usuário (revisão 2027-01-01, Rodada 2) |
| D67 | Revisão 2027-01-01: atualizar portas, caso de uso, `pismowire`, handler HTTP, adapters de antifraude/MySQL/SNS, `cmd/main.go`, testes e documentação aplicável para `domain.Authorization` e a porta de autenticação; `internal/core` permanece puro; verificações `gofmt -l .`, `go test ./...`, `go build ./...`, `go vet ./...` e `make arch-check` devem passar. | Confirmado pelo usuário (revisão 2027-01-01, Rodadas 1 e 4) + `docs/specs/platform.md`/`AGENTS.md` |

> **Revisão 2026-12-30 (webhook Zero Balance Pismo):** as decisões D1–D40 permanecem como histórico. Foram alteradas ou revogadas por esta revisão as decisões sobre o contrato legado de 20 campos, PIN, `card-api`, UUIDv5, `mti` de resposta, HTTP `201`, resposta com `authorization_id_response`/`mti`, persistência apenas de aprovadas, chave composta/UUIDv5, validação legada, schema antigo, evento SNS antigo e mapeamentos de recusa antigos. As decisões vigentes são D41–D56 e DC33–DC42.

> **Revisão 2027-01-01 (domínio Authorization única e autenticação via porta/no-op):** as decisões D41–D56 e DC33–DC46 permanecem vigentes no que não foram alteradas por D57–D67; D43 e D47 receberam notas de alteração/ampliação, e as decisões complementares do planejamento são DC47–DC48. As decisões D1–D40 e DC1–DC32 permanecem como histórico. As decisões vigentes desta revisão são D57–D67 e DC47–DC48, além das vigentes anteriores preservadas.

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

| Revisão Zero Balance 1 | Como o contrato Pismo Zero Balance deve entrar no `authorizer-api`? | Substituir o contrato atual de `POST /v1/authorizations` (breaking change) |
| Revisão Zero Balance 1 | Manter o fluxo atual ou usar fluxo baseado no payload Pismo? | Fluxo baseado no payload Pismo |
| Revisão Zero Balance 1 | O que deve constar na resposta HTTP do webhook? | Somente essenciais (`is_approved`, `response_code`, `merchant_denial_code`) |
| Revisão Zero Balance 1 | Os novos campos devem impactar persistência MySQL e evento SNS? | HTTP + MySQL + SNS |
| Revisão Zero Balance 2 | Quais integrações externas permanecem no fluxo? | Antifraude + `balances-api` (remover pinauth e `card-api`) |
| Revisão Zero Balance 2 | Qual identificador técnico/chave de duplicidade? | Usar o `id` da Pismo |
| Revisão Zero Balance 2 | Como persistir todos os campos no MySQL? | Colunas explícitas (nullable para opcionais; JSON para objetos/listas) |
| Revisão Zero Balance 2 | Como validar o request Pismo? | Seguir `Required` da doc (`Y`/`N`/`C`), rejeitando campos desconhecidos |
| Revisão Zero Balance 2 | Qual contrato HTTP para o webhook? | HTTP `200` para aprovação e recusas de negócio |
| Revisão Zero Balance 3 | ID/slug e escopo da spec? | Revisar a 001 existente (não criar 002) |
| Revisão Zero Balance 3 | `account_id` inteiro Pismo vs UUID do `balances-api`? | Adaptar `balances-api` em outro repo; `authorizer-api` envia `account_id` stringificado |
| Revisão Zero Balance 3 | Qual valor alimenta o bloqueio no `balances-api`? | `amount_settlement` sempre, em unidades maiores, decimal com 2 casas |
| Revisão Zero Balance 3 | Mapeamento da resposta essencial e erros? | Causas atuais: `00` approve, `05/03` antifraude, `51/02` saldo, `94/03` duplicidade; erros `{error}` |
| Revisão Zero Balance 3 | Persistência/publicação de recusas de negócio? | Persistir todas as decisões; publicar SNS só aprovações |
| Revisão Zero Balance 4 | Divergências entre tabela, descrição e sample? | Aceitar variações do sample; exigir `Y`; rejeitar desconhecidos; `C` só quando condição ocorrer |
| Revisão Zero Balance 4 | Duplicidade com recusas persistidas? | Qualquer decisão anterior é duplicidade `200/94/03` sem efeitos |
| Revisão Zero Balance 4 | Contrato do antifraude? | Mapear para contrato legado (resposta alterada na Rodada 5) |
| Revisão Zero Balance 4 | Schema/migração MySQL? | Substituir colunas na mesma tabela; sem migração de dados legados |
| Revisão Zero Balance 4 | Estrutura de `card_metadata`? | Envelope do sample (`card_metadata` na raiz) |
| Revisão Zero Balance 5 | Mapeamento do antifraude? | O serviço é fictício; recomendo passar todos os dados da request (altera a resposta da Rodada 4) |
| Revisão Zero Balance 5 | Comportamento do `x-cid`? | Gerar UUID quando ausente, usar como correlação e devolver no header da resposta; propagar o recebido |
| Revisão Zero Balance 5 | Critérios de aceite preliminares? | Confirmar US1–US6 (US1–US5 P1, US6 P2) |
| Revisão Authorization única 1 | Qual é o escopo esperado da história? | Refatoração interna sem mudar o contrato externo atual |
| Revisão Authorization única 1 | Como representar a única entidade do domínio? | `Authorization` única com todos os dados (remover `Transaction`; `Authorization` contém dados da requisição, `Decision` como value object interno e `CreatedAt`) |
| Revisão Authorization única 1 | O que “autenticação” significa no fluxo? | Reintroduzir autenticação do portador |
| Revisão Authorization única 1 | Qual a abrangência técnica? | Ajustar todo o código afetado |
| Revisão Authorization única 2 | Como reintroduzir autenticação do portador sem credencial no contrato Pismo atual? | Só modelar etapa/porta no domínio; adapter no-op nesta história |
| Revisão Authorization única 2 | Qual o comportamento externo/persistência de uma recusa de autenticação? | HTTP `200` com `55/03`, decisão persistida sem SNS |
| Revisão Authorization única 2 | Qual a ordem das etapas? | Duplicidade → autenticação → antifraude → `balances-api` |
| Revisão Authorization única 2 | Onde registrar o refinamento? | Revisar o 001 no lugar |
| Revisão Authorization única 3 | Manter as decisões vigentes do 001? | Manter todas (contrato Pismo, 65 campos, respostas, headers, deadline, persistência, schema, SNS, antifraude, balances, sem card-api e sem migração) |
| Revisão Authorization única 3 | Onde documentar `55/03`? | Spec/domínio/testes; OpenAPI e tabelas externas de README/platform continuam apenas com `00/05/51/94` |
| Revisão Authorization única 3 | Como tratar falhas técnicas da autenticação? | Seguir o mapeamento atual de falhas (`504/503/502/500`, sem persistência/SNS) |
| Revisão Authorization única 3 | Como ligar o adapter no-op? | No-op fixo em `cmd/main.go`, sem nova variável de ambiente/flag |
| Revisão Authorization única 4 | Qual o alcance da remoção do termo `Transaction` no domínio? | Remover também os nomes de campos com "Transaction" (e mover `EntityTransaction`/literal `entity="transaction"` para `pismowire`); `ports.Transaction` permanece como transação de banco |
| Revisão Authorization única 4 | Os critérios de aceite preliminares US1–US5 estão confirmados? | Confirmados (US1–US4 P1, US5 P2); registrados no arquivo como US7–US11 para não colidir com US1–US6 vigentes |

> **Revisão 2026-12-30 (webhook Zero Balance Pismo):** as linhas anteriores permanecem como histórico das rodadas originais, MTI e UUIDv5/MTI. As decisões vigentes desta revisão estão em D41–D56, DC33–DC42 e nas linhas "Revisão Zero Balance" acima.

> **Revisão 2027-01-01 (domínio Authorization única e autenticação via porta/no-op):** as linhas "Revisão Authorization única" acima registram esta revisão; as decisões vigentes correspondentes são D57–D67. Os cenários apresentados como US1–US5 foram registrados como US7–US11 para não colidir com os critérios US1–US6 da revisão Pismo.

### Perguntas e Respostas do Planejamento (sdd-plan — 2026-12-30)

| Rodada | Pergunta | Resposta do usuário |
|---|---|---|
| Planejamento Zero Balance 1 | `transaction_timestamp`: aceitar `T` e espaço do sample? | Aceitar `yyyy-MM-ddThh:mm:ss` e `yyyy-MM-dd hh:mm:ss`, sem TZ (DC43) |
| Planejamento Zero Balance 1 | `merchant_denial_code` no `event_data` de aprovação? | Omitir o campo quando vazio (DC44) |
| Planejamento Zero Balance 1 | Nome da coluna do `fields.response_code` Pismo? | `network_response_code` (DC45) |
| Planejamento Zero Balance 1 | Tipo SQL dos valores monetários? | `DECIMAL(18,2)` (DC46) |

## Premissas e Dependências

- A história original está preservada em `docs/stories/001-autorizacao-de-transacao.md`; a revisão de 2026-12-30 e esta revisão de 2027-01-01 mantêm a mesma spec `001-autorizacao-de-transacao` no lugar, sem criar `002`.
- A documentação de referência é a seção **Zero balance validations webhook** da Pismo em `https://developers.pismo.io/pismo-docs/docs/client-webhooks-for-card-transaction-authorization` e o sample básico informado pelo usuário; campos de request e regras `Y`/`N`/`C` vêm dessa documentação.
- O serviço de antifraude é fictício/ainda não existe no portfólio; o contrato desta revisão envia todos os dados da request Pismo ao endpoint existente `POST {ANTIFRAUD_URL}/v1/fraud-evaluations` e espera `{approved: bool}`, sendo mockado nos testes.
- O `balances-api` existe e mantém o contrato `POST /v1/balances/accounts/entries`; a adaptação para aceitar o `account_id` inteiro da Pismo como string é dependência externa em outro repositório, conforme confirmado pelo usuário.
- O MySQL, o SNS (`authorizer-api-sns-topic`) e o gateway de auth (`x-tenant`/`x-caller`) já fazem parte da plataforma (`docs/specs/platform.md`); o projeto segue os princípios de arquitetura hexagonal, observabilidade, efeitos colaterais ordenados e `shopspring/decimal` registrados em `AGENTS.md` e `docs/specs/platform.md`.
- O deadline total de 2 segundos, os timeouts configuráveis por chamada, o limite de corpo de 1 MiB e o padrão de erros `{"error":"..."}` foram preservados das decisões anteriores da spec 001.
- **Revisão 2027-01-01**: o contrato Pismo Zero Balance e todas as decisões vigentes do 001 são preservados; a autenticação do portador é apenas uma porta do domínio com adapter no-op fixo (sem chamada externa, credencial, flag ou variável de ambiente), e o comportamento `55/03`/falhas técnicas fica definido para um autenticador real fora do escopo atual.
- **Revisão 2027-01-01**: a renomeação para eliminar "Transaction" é interna ao domínio; os nomes wire Pismo, as colunas SQL, o schema e o mapeamento em `pismowire`/MySQL permanecem inalterados. `ports.Transaction` permanece como interface de transação de banco, distinta da removida entidade `domain.Transaction`.
- Não há ferramenta de migração no projeto: o schema é substituído em `scripts/sql/init.sql` e o ConfigMap de schema em `scripts/k8s/`, se existir, deve ser alinhado; um volume MySQL local antigo precisa ser recriado. Esta revisão não altera schema nem exige recriação adicional.

## Pendências em Aberto

Nenhuma pendência bloqueante de requisitos. Permanecem registradas como dependências/limites: o `balances-api` precisa aceitar o `account_id` Pismo inteiro como string em mudança separada em outro repositório; o autenticador real do portador (credenciais/serviço externo) está fora do escopo desta revisão e exigirá refinamento próprio, enquanto a porta, o no-op, o comportamento `55/03` e o mapeamento de falhas já ficam definidos. As decisões históricas D1–D40 e DC1–DC32 permanecem no arquivo como rastro; as decisões vigentes são D41–D67 e DC33–DC48 (com as notas de alteração em D43 e D47).

## Referências

- `docs/specs/platform.md`
- `AGENTS.md`, `README.md`
- `docs/specs/001-autorizacao-de-transacao/spec.md`, `plan.md`, `tasks.md` (spec 001 revisada pelo `sdd-plan` em 2027-01-01)
- `internal/core/authorizer/domain/authorization.go`, `internal/core/authorizer/domain/errors.go`
- `internal/core/authorizer/application/authorize.go`
- `internal/core/authorizer/ports/inbound.go`, `internal/core/authorizer/ports/outbound.go`
- `internal/adapters/pismowire/request.go`
- `internal/adapters/inbound/http/server/authorization.go`
- `internal/adapters/outbound/http/antifraud/client.go`, `internal/adapters/outbound/mysql/authorization_repository.go`, `internal/adapters/outbound/sns/publisher.go`
- `cmd/main.go`
- `https://developers.pismo.io/pismo-docs/docs/client-webhooks-for-card-transaction-authorization` — seção **Zero balance validations webhook**
- `api/openapi.yaml`, `scripts/sql/init.sql`, `scripts/docker/mockserver/expectations.json`
- `../balances-api/api/openapi.yaml` (contrato atual do `balances-api`, dependência externa do `account_id` Pismo)

## Próximo Passo

Planejamento concluído em 2027-01-01: `docs/specs/001-autorizacao-de-transacao/{spec.md,plan.md,tasks.md}` foram revisados incorporando a revisão de 2027-01-01 (entidade única `Authorization`, remoção dos identificadores "Transaction" no domínio, porta de autenticação com adapter no-op, ordem duplicidade → autenticação → antifraude → balances e comportamento `55/03` restrito à spec/domínio/testes). Próximo passo: executar a skill `sdd-implement` apontando para `docs/specs/001-autorizacao-de-transacao/`. Não executar `sdd-implement` automaticamente.

> Este arquivo permanece em `docs/plan/001-autorizacao-de-transacao/refinement.md` até a conclusão do `sdd-implement`; a exclusão só acontece após a implementação, mediante solicitação/confirmação do usuário.
