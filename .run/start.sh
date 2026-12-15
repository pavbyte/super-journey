#!/bin/zsh
cd /Users/B0301571/projects/ingestra
set -a; . ./.run/env.sh; set +a
for s in server ingest core apicaller; do
  if [ -f .run/$s.pid ] && kill -0 "$(cat .run/$s.pid)" 2>/dev/null; then
    kill "$(cat .run/$s.pid)" 2>/dev/null || true
  fi
done
sleep 0.5
nohup ./bin/server >.run/server.log 2>&1 & echo $! > .run/server.pid
nohup env HTTP_ADDR=:8081 ./bin/ingest >.run/ingest.log 2>&1 & echo $! > .run/ingest.pid
nohup ./bin/core >.run/core.log 2>&1 & echo $! > .run/core.pid
nohup ./bin/apicaller >.run/apicaller.log 2>&1 & echo $! > .run/apicaller.pid
