# board

GOAL: FORKLIENT (~/code/forklient) — M0 + M1 + ядро M2 (API/SSE, профили, подписки, ядра): `go build ./... && go test ./...` зелёные, демон проверен локально в proxy-режиме с реальным ядром.
ARCH: docs/architecture.md — закон. Отклонения фиксировать здесь строками FACT.
STATUS: волна 0 + волна 1 готовы (15 пакетов, `go test ./...` зелёный); контракты волны 2 закоммичены (b9b8e3e, gofmt fb04176).
WAVE2 (DISPATCHED deleg_6b7e2e19, 4 агента параллельно): D1 internal/daemon (ядро службы, реализует api.Service) | D2 internal/daemonhttp + cmd/lxboxd (роутер, SSE, ETag, sd_notify) | C1 cmd/lxbox-cli (cobra) | T1 cmd/lxbox + internal/tui (bubbletea).
CHECK: менеджер собирает всё сам (`go build ./... && go vet ./... && go test ./...`), e2e-прогон демона с реальным sing-box-lx в proxy-режиме, затем коммит.
FACT: волна 1 — все 13 golden-конфигов singbox проходят `check` реальными ядрами (lx v1.14.7-lx.48, upstream v1.14.7, hiddify v1.13.0.h5); ядра лежат в /home/will/.hermes/cache/scratch/cores/ (вне репо).
FACT: version.Version теперь var (ldflags -X требует var); state.yaml дополнен running/clash_secret/default_core.
TODO: после WAVE2 — e2e, README привести к фактическим командам CLI, xray-адаптер остаётся за рамками (unsupported).
