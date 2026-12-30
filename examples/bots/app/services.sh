#!/bin/sh
# What runs next to the bot, without any of its keys. It is opened again if it
# closes.
while :; do
  node --disable-warning=ExperimentalWarning /bot/app.mjs || true
  sleep 1
done
