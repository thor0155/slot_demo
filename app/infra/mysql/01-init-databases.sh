#!/bin/bash
# Runs once on first start of the MySQL container (empty data dir).
# Each service owns its own database and user; no cross-database grants.
set -euo pipefail

mysql -uroot -p"${MYSQL_ROOT_PASSWORD}" <<SQL
CREATE DATABASE IF NOT EXISTS auth_db  CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci;
CREATE DATABASE IF NOT EXISTS game_db  CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci;
CREATE DATABASE IF NOT EXISTS admin_db CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci;

CREATE USER IF NOT EXISTS 'auth'@'%'  IDENTIFIED BY '${AUTH_DB_PASSWORD}';
CREATE USER IF NOT EXISTS 'game'@'%'  IDENTIFIED BY '${GAME_DB_PASSWORD}';
CREATE USER IF NOT EXISTS 'admin'@'%' IDENTIFIED BY '${ADMIN_DB_PASSWORD}';

GRANT ALL PRIVILEGES ON auth_db.*  TO 'auth'@'%';
GRANT ALL PRIVILEGES ON game_db.*  TO 'game'@'%';
GRANT ALL PRIVILEGES ON admin_db.* TO 'admin'@'%';
FLUSH PRIVILEGES;
SQL
