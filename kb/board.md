# board

GOAL: FORKLIENT (~/code/forklient) — M0 + M1 + ядро M2 (API/SSE, профили, подписки, ядра): `go build ./... && go test ./...` зелёные, демон проверен локально в proxy-режиме с реальным ядром.
ARCH: docs/architecture.md — закон. Отклонения фиксировать здесь строками FACT.
STATUS: волна 0 (каркас-контракты) готова.
WAVE1 (параллельно): S1 profile+state | S2 subscription+netdial | S3 routing+geo | S4 api | S5 core(manifest,installer,runner)+engine | S6 core/singbox рендерер | S7 configgen | S8 core/clash | S9 packaging(systemd, Makefile, README).
WAVE2 (после WAVE1): D1 daemon+cmd/lxboxd | C1 cmd/lxbox-cli | T1 cmd/lxbox+internal/tui.
CHECK: менеджер собирает всё сам (`go build ./... && go vet ./... && go test ./...`), e2e-прогон демона, затем коммит.
FACT: clash API upstream sing-box — только TCP, порт 127.0.0.1 + secret (см. contracts.md).
TODO: после WAVE1 менеджеру — `go mod tidy`, снизить go-директиву go.mod, если зависимости позволяют.
