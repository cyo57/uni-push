#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
umask 077
test -f .env || cp .env.example .env
chmod 600 .env
for key in POSTGRES_PASSWORD ADMIN_PASSWORD MASTER_KEY; do
  if grep -q "^$key=$" .env; then
    if [ "$key" = MASTER_KEY ]; then value=$(openssl rand -base64 32); else value=$(openssl rand -hex 24); fi
    sed -i "s|^$key=$|$key=$value|" .env
  fi
done
echo '配置已写入 .env，请妥善保管管理员密码和主密钥。'
