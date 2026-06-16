# --- Stage 1: build the website (Vite + TS + React) ----------------------
# Runs on the runner's native arch (BUILDPLATFORM) for speed — output is
# static JS/CSS/HTML so the bundle works on any target arch.
FROM --platform=$BUILDPLATFORM node:22-alpine AS web
WORKDIR /web
COPY package.json package-lock.json ./
COPY website/package.json website/
RUN npm ci
COPY website/ website/
RUN npm run build --workspace=website

# --- Stage 2: runtime (nginx + python bot + cron, on TARGETPLATFORM) -----
FROM python:3.12-slim

RUN apt-get update \
 && apt-get install -y --no-install-recommends nginx supervisor cron tini ca-certificates \
 && rm -rf /var/lib/apt/lists/* \
 && pip install --no-cache-dir pynacl==1.5.0 websockets==13.1 yfinance==0.2.66

WORKDIR /app

COPY bot/ /app/bot/
COPY bot/instruments.toml.example /app/bot/instruments.toml.example
COPY website/build_data.py /app/website/build_data.py
COPY --from=web /web/website/dist/ /usr/share/nginx/html/

RUN mkdir -p /usr/share/nginx/html/data \
 && mkdir -p /var/lib/fx_monitor/snapshots \
 && ln -sf /var/lib/fx_monitor /root/fx_monitor

COPY deploy/nginx.conf /etc/nginx/nginx.conf
COPY deploy/supervisord.conf /etc/supervisor/conf.d/market-tracker.conf
COPY deploy/cron.sh /app/cron.sh
COPY deploy/tick.sh /app/tick.sh
COPY deploy/digest.sh /app/digest.sh
COPY deploy/hourly.sh /app/hourly.sh
COPY deploy/run-once.sh /app/run-once.sh
COPY deploy/entrypoint.sh /app/entrypoint.sh
COPY deploy/crontab /etc/cron.d/market-tracker

RUN chmod +x /app/cron.sh /app/tick.sh /app/digest.sh /app/hourly.sh /app/run-once.sh /app/entrypoint.sh \
 && chmod 0644 /etc/cron.d/market-tracker \
 && crontab /etc/cron.d/market-tracker

EXPOSE 80

ENTRYPOINT ["/usr/bin/tini", "--"]
CMD ["/app/entrypoint.sh"]
