# board

GOAL: FORKLIENT (~/code/forklient) — M0 + M1 + ядро M2 (API/SSE, профили, подписки, ядра): `go build ./... && go test ./...` зелёные, демон проверен локально в proxy-режиме с реальным ядром.
ARCH: docs/architecture.md — закон. Отклонения фиксировать здесь строками FACT.
STATUS: волна 0 + волна 1 готовы (15 пакетов, `go test ./...` зелёный, HEAD после scaffold-gofmt: b0f5c2a..a575286).
WAVE1 (готово): S1 profile+state | S2 subscription+netdial | S3 routing+geo | S4 api | S5 core+engine | S6 core/singbox | S7 configgen+version | S8 core/clash | S9 packaging.
WAVE2 (параллельно, после контрактов api.Service): D1 internal/daemon (ядро службы, реализует api.Service) | D2 internal/daemonhttp + cmd/lxboxd (роутер, SSE, ETag, sd_notify) | C1 cmd/lxbox-cli (cobra) | T1 cmd/lxbox + internal/tui (bubbletea).
CHECK: менеджер собирает всё сам (`go build ./... && go vet ./... && go test ./...`), e2e-прогон демона с реальным sing-box-lx в proxy-режиме, затем коммит.
FACT: волна 1 — все 13 golden-конфигов singbox проходят `check` реальными ядрами (lx v1.14.7-lx.48, upstream v1.14.7, hiddify v1.13.0.h5); ядра лежат в /home/will/.hermes/cache/scratch/cores/ (вне репо).
FACT: version.Version теперь var (ldflags -X требует var); state.yaml дополнен running/clash_secret/default_core.
TODO: после WAVE2 — e2e, README привести к фактическим командам CLI, xray-адаптер остаётся за рамками (unsupported).
