#!/bin/sh
set -eu

exec docker compose up --build server
