# FORKBOX

VPN-клиент для Linux: подписки и отдельные ноды превращаются в конфиг ядра,
трафик уходит через системный TUN либо локальные HTTP/SOCKS5-порты. Группы
нод балансируются стратегиями `fastest`, `round-robin`, `sticky`, `failover`.

Состав:

- `forkboxd` — демон под systemd, единственный писатель состояния и владелец
  Control API (`/run/forkbox/control.sock`);
- `forkbox-cli` — CLI (cobra) для скриптов и офлайн-генерации конфига;
- `forkbox` — TUI (bubbletea);
- ядро — внешний процесс: `sing-box-lx` (рекомендуется), `sing-box`,
  `hiddify-sing-box`, `Xray-core`. Ядра скачиваются отдельно и не входят в
  пакет клиента.

Полная архитектура и контракты — [docs/architecture.md](docs/architecture.md).
Лицензии сторонних компонентов — [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).

## Сборка

Нужен Go 1.27+, CGO не используется.

```sh
make build        # build/forkboxd, build/forkbox-cli, build/forkbox
make test         # unit-тесты
make race         # тесты с -race
make vet          # go vet
make fmt-check    # проверка gofmt
```

Версия подставляется из `git describe --tags --always` (fallback `0.1.0`)
в `forkbox/internal/version.Version`.

## Установка

```sh
sudo make install            # binaries, unit and the forkbox system group
sudo usermod -aG forkbox "$USER"   # перелогиниться, чтобы группа применилась
sudo systemctl enable --now forkbox
# при обновлении со старого имени (forklient) — один раз вместо команд выше:
sudo ./contrib/migrate-to-forkbox.sh
```

`make install` кладёт бинари в `/usr/bin`, unit — в
`/usr/lib/systemd/system/forkbox.service`, правило sysusers — в
`/usr/lib/sysusers.d/forkbox.conf`. Группа `forkbox` даёт доступ к сокету Control
API; демон работает от root, потому что TUN требует привилегий.

## Быстрый старт

> Полный синтаксис — `forkbox-cli --help`, контракт HTTP API — §6 в
> `docs/architecture.md`. Сохранение настроек и их применение
> разделены: `profile`/`subscription`/`routing` только пишут профиль, `apply`
> перезапускает ядро.

```sh
# ядро
forkbox-cli cores
forkbox-cli core install sing-box-lx
forkbox-cli core update sing-box-lx

# профиль и подписка
forkbox-cli profiles create work
forkbox-cli subs add --url 'https://example/sub' --id work --refresh 24h --hwid auto
forkbox-cli subs update work
forkbox-cli profiles
forkbox-cli profile get work
forkbox-cli profile validate --file work.yaml
forkbox-cli profile set --file work.yaml          # --if-match ETag для защиты от гонок
forkbox-cli profiles activate work

# проверка и запуск
forkbox-cli apply
forkbox-cli up
forkbox-cli status

# ноды и группы (runtime, профиль не меняется)
forkbox-cli nodes
forkbox-cli nodes test --tags nl-1,de-1
forkbox-cli groups
forkbox-cli groups select proxy home

# маршрутизация и geo
forkbox-cli routing list
forkbox-cli routing add preset ads --target block
forkbox-cli routing add geo --code ru --kinds domains,ips --target direct
forkbox-cli routing move r-1a2b3c4d --up
forkbox-cli routing toggle r-1a2b3c4d
forkbox-cli geo list
forkbox-cli geo download ru --kinds domains,ips
forkbox-cli rule-sets update

# диагностика
forkbox-cli logs -f --source daemon,core
forkbox-cli debug snapshot > snapshot.json
forkbox-cli config gen --profile work --out config.json   # офлайн, без демона

# остановка
forkbox-cli down
```

`--json` печатает ответ API вместо таблицы, `--socket` задаёт путь к сокету
(по умолчанию `$FORKBOX_SOCKET` или `/run/forkbox/control.sock`).

TUI: `forkbox` без аргументов. В **Settings → Layout** выберите блок стрелками,
`Enter` или `Space` — показать/скрыть, `J`/`K` — выше/ниже. Раскладка сохраняется
сразу в `$XDG_CONFIG_HOME/forkbox/ui.yaml` (по умолчанию `~/.config/forkbox/ui.yaml`).
На маленьком экране `PgUp`/`PgDn` листают блоки на **Status**.

Управление сервисом: `sudo systemctl restart forkbox`, `journalctl -u forkbox -f`.
