# Packaging: systemd, Makefile, README, CI

Собрано в M0 как «упаковочный» слой. Кода cmd/ ещё нет — Makefile ссылается на
`./cmd/forklientd`, `./cmd/forklient-cli`, `./cmd/forklient`; это контракт имён бинарей.

## Файлы

| Путь | Что |
|---|---|
| `contrib/systemd/forklient.service` | unit демона, Type=notify, root, hardening |
| `contrib/sysusers.d/forklient.conf` | `g forklient - -` — системная группа для сокета |
| `Makefile` | build/test/race/vet/fmt-check/install/clean, VERSION из git |
| `README.md` | русский, сборка/установка/быстрый старт CLI |
| `THIRD_PARTY_NOTICES.md` | MIT клиента, GPL/MPL ядра, лицензии rule-sets |
| `.github/workflows/ci.yml` | vet + test -race на Go 1.27 |

## Решения

- **unit**: `ProtectSystem=strict` делает `/etc` read-only, поэтому в
  `ReadWritePaths` добавлен `/etc/forklient` (демон пишет `/etc/forklient/profiles`).
  `RuntimeDirectory`/`StateDirectory`/`ConfigurationDirectory` создают
  `/run/forklient`, `/var/lib/forklient`, `/etc/forklient` с режимом 0750.
  `AmbientCapabilities=` пуст: TUN требует root, capabilities-режим — post-MVP.
- **root:root на каталогах, root:forklient на сокете**: mode 0750 у `/run/forklient`
  закрывает доступ группе forklient на уровне каталога. Демон должен либо
  выставлять `chgrp forklient` + 0750 на `/run/forklient` при старте, либо нужен
  tmpfiles-rule (`d /run/forklient 0750 root forklient`). В unit значения оставлены по
  §8; при реализации сокета это проверить (иначе CLI под группой forklient получит
  EACCES на connect).
- **install layout**: `/usr/bin/{forklientd,forklient-cli,forklient}`,
  `/usr/lib/systemd/system/forklient.service`, `/usr/lib/sysusers.d/forklient.conf`;
  поддерживаются `PREFIX` и `DESTDIR`.
- **VERSION**: `git describe --tags --always` с fallback `0.1.0`; ldflags
  `-X forklient/internal/version.Version=$(VERSION)`, `-s -w`, `-trimpath`,
  `CGO_ENABLED=0`. Пакет `internal/version` с переменной `Version` должен
  существовать (contract для агента демона/CLI).
  **Важно:** сейчас `internal/version.Version` объявлен как `const`; `-X`
  работает только с `var`, поэтому линковка упадёт с «cannot set with -X».
  Владельцу пакета нужно сделать `var Version = "0.1.0"` (и поправить тест,
  который сравнивает с этой строкой) — Makefile уже готов к инъекции.
- **fmt-check** падает на непустом `gofmt -l` по всем `.go` вне vendor.
- **CI**: пока нет `cmd/`, полный `go build ./...` не проходит; job делает
  только `go vet ./...` и `go test -race ./...`, комментарий в workflow
  напоминает добавить build после появления `cmd/`.

## Лицензии (проверено по raw LICENSE, 2026-12-06)

- `SagerNet/sing-geoip/LICENSE`, `SagerNet/sing-geosite/LICENSE` — GPL-3.0
  (README в репозиториях нет, поэтому лицензия данных отдельным файлом не
  зафиксирована).
- GeoIP-данные — GeoLite2 MaxMind, CC BY-SA 4.0, требуется атрибуция.
- `v2fly/domain-list-community/LICENSE` — MIT (источник geosite).
- iso-codes — LGPL-2.1 (русские названия стран).
- Ядра: sing-box / sing-box-lx / hiddify-sing-box — GPL-3.0, Xray-core —
  MPL-2.0; не линкуются, качаются по действию пользователя.

## Проверка

`make -n build`, `make -n install` — синтаксис; реальный build/install
запускать после появления `cmd/`. `systemd-analyze verify` — после установки
unit (требует существования `/usr/bin/forklientd`).
