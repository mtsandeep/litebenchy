FROM dunglas/frankenphp:1-php8.3

RUN install-php-extensions pdo_mysql pdo_pgsql

WORKDIR /app
COPY public ./public
COPY db.php seed.php ./
COPY home.html ./
COPY Caddyfile /etc/caddy/Caddyfile
COPY docker-entrypoint.sh /usr/local/bin/bench-entrypoint
RUN chmod +x /usr/local/bin/bench-entrypoint

EXPOSE 8080
ENTRYPOINT ["bench-entrypoint"]
