# História de Usuário: Autorização de Transação

**ID**: 001

**Slug**: autorizacao-de-transacao

**Data**: 2026-12-26

**Projeto**: authorizer-api

## História de Usuário

Como bandeira, quero enviar uma requisição completa de autorização de transação em JSON para que o sistema valide os campos, autentique o PIN, avalie o risco antifraude, bloqueie o valor no saldo e registre e responda a autorização.

## Caso de Uso: Autorização

### Fluxo principal

1. A bandeira envia a requisição completa em formato JSON contendo os campos listados em [Dados da requisição](#dados-da-requisição).
2. O sistema valida os campos e inicia o processo de autorização.
3. O sistema envia o PIN Block para o serviço de autenticação para validar.
4. O sistema envia a requisição para o serviço de antifraude para avaliar os riscos.
5. O sistema faz uma requisição ao serviço `balances-api` para bloquear o valor da autorização; esse valor será movimentado em definitivo quando o clearing for processado.
6. Após todas essas validações, o sistema grava a autorização na base de dados, envia um evento de autorização no tópico e responde à bandeira com um `201`, respeitando o limite total de 2 segundos para conclusão da autorização.

### Diagrama de sequência

```mermaid
sequenceDiagram
    autonumber
    participant B as Bandeira
    participant A as authorizer-api
    participant AU as Serviço de Autenticação
    participant AF as Serviço de Antifraude
    participant BAL as balances-api
    participant DB as Base de Dados
    participant T as Tópico de Autorização

    B->>A: Requisição de autorização (JSON)
    A->>A: Valida os campos da requisição
    A->>AU: Envia PIN Block para validação
    AU-->>A: Resultado da autenticação
    A->>AF: Envia requisição para avaliação de risco
    AF-->>A: Resultado da análise antifraude
    A->>BAL: Solicita bloqueio do valor da autorização
    Note over BAL: Valor será movimentado em definitivo<br/>quando o clearing for processado
    BAL-->>A: Confirmação do bloqueio
    A->>DB: Grava a autorização
    A->>T: Publica evento de autorização
    A-->>B: Resposta 201
    Note over A: Limite total da requisição: 2s<br/>Excedeu → HTTP 504 sem gravar/publicar
```

## Requisitos Não Funcionais

- **Tempo limite**: a autorização deve ser concluída em até **2 segundos**, considerando o tempo total da requisição (validação + chamadas aos serviços externos + persistência + publicação do evento + resposta).
- **Timeout para a bandeira**: se o limite de 2 segundos for excedido, o `authorizer-api` responde HTTP `504` à bandeira, interrompe/cancela o processamento sem gravar a autorização nem publicar o evento; a bandeira responde ao cliente por conta própria.
- **Timeouts das integrações**: cada chamada externa tem timeout configurável, e o conjunto fica limitado pelo deadline total de 2 segundos da requisição.

## Dados da requisição

| Campo | Descrição |
|---|---|
| PAN (Primary Account Number) | Número do cartão do portador (ou token de rede, em pagamentos por aproximação/carteira digital). |
| Processing Code | Código de 6 dígitos que identifica o tipo da transação (ex.: `003000` para compra no crédito à vista, `002000` para débito). |
| Transaction Amount | Valor total da transação em centavos, preenchido com zeros à esquerda. |
| Transmission Date & Time | Data e hora em que a mensagem foi transmitida (formato `MMDDhhmmss`). |
| STAN (System Trace Audit Number) | Número sequencial gerado pelo terminal/adquirente para rastrear a transação. |
| Local Time / Date | Hora (`hhmmss`) e data (`MMDD`) locais da maquininha. |
| Expiration Date | Data de validade do cartão (`AAMM`). |
| MCC (Merchant Category Code) | Código de 4 dígitos que identifica o ramo de atividade do lojista. |
| POS Entry Mode | Como os dados foram capturados (ex.: `051` = chip com capacidade de PIN; `071` = aproximação/contactless; `801`/`901` = tarja/fallback). |
| Card Sequence Number | Número de sequência do aplicativo no chip EMV (diferencia cartões adicionais/reemitidos com o mesmo PAN). |
| POS Condition Code | Ambiente da venda (ex.: `00` = transação presencial normal). |
| Track 2 Data | Dados equivalentes à trilha magnética 2 lidos do chip ou da tarja. |
| RRN (Retrieval Reference Number) | Código alfanumérico de 12 posições usado para conciliação e localização da transação. |
| Authorization ID Response | Código de aprovação de 6 caracteres retornado pelo banco emissor (enviado na resposta 0110/0210). |
| Response Code | Código de 2 dígitos com o status da resposta (ex.: `00` = Aprovada, `05` = Não autorizada, `51` = Saldo insuficiente, `55` = Senha incorreta). |
| Terminal ID / Merchant ID | Identificação única do terminal POS (8 posições) e do estabelecimento comercial na adquirente (15 posições). |
| Card Acceptor Name/Location | Nome fantasia, cidade e país do estabelecimento (40 posições, exibido na fatura). |
| Currency Code | Código numérico ISO 4217 da moeda (`986` para Real Brasileiro). |
| PIN Data | Bloco criptografado da senha digitada pelo cliente no terminal (PIN Block). |
| ICC / EMV System Related Data | Pacote de dados criptográficos do chip/contactless em formato TLV (Tag-Length-Value), incluindo o ARQC (criptograma da transação), ATC e TVR. |

## Integrações e sistemas envolvidos

| Sistema | Papel no fluxo |
|---|---|
| Bandeira | Envia a requisição completa em JSON e recebe a resposta `201`. |
| authorizer-api | Valida os campos, orquestra as validações, grava a autorização, publica o evento e responde à bandeira. |
| Serviço de autenticação | Valida o PIN Block enviado pelo `authorizer-api`. |
| Serviço de antifraude | Avalia os riscos da transação. |
| balances-api | Bloqueia o valor da autorização. |
| Base de dados | Armazena a autorização gravada. |
| Tópico de autorização | Recebe o evento de autorização publicado pelo sistema. |

## Pontos em aberto

- Regras de validação dos campos e formato exato do payload JSON de entrada/saída não foram detalhadas.
- Comportamento em falhas de validação, autenticação, antifraude, bloqueio de saldo e persistência (status, códigos e mensagens) não foi especificado.
- Nome do tópico de autorização, estrutura do evento e contrato dos serviços de autenticação, antifraude e `balances-api` não foram definidos.
