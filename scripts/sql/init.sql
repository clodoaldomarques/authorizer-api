-- Schema do banco local.
-- As tabelas, índices e constraints deste projeto são adicionados pelas specs
-- em docs/specs/NNN-slug/ (sdd-implement). Mantenha este arquivo e o ConfigMap
-- de schema em scripts/k8s/ alinhados.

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
