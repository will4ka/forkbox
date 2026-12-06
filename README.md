# FORKLIENT

VPN-клиент для Linux: подписки и отдельные ноды превращаются в конфиг ядра,
трафик уходит через системный TUN либо локальные HTTP/SOCKS5-порты. Группы
нод балансируются стратегиями `fastest`, `round-robin`, `sticky`, `failover`.

Состав:

- `lxboxd` — демон под systemd, единственный писатель состояния и владелец
  Control API (`/run/lxbox/control.sock`);
- `lxbox-cli` — CLI (cobra) для скриптов и офлайн-генерации конфига;
- `lxbox` — TUI (bubbletea);
- ядро — внешний процесс: `sing-box-lx` (рекомендуется), `sing-box`,
  `hiddify-sing-box`, `Xray-core`. Ядра скачиваются отдельно и не входят в
  пакет клиента.

Полная архитектура и контракты — [docs/architecture.md](docs/architecture.md).
Лицензии сторонних компонентов — [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).

## Сборка

Нужен Go 1.27+, CGO не используется.

```sh
make build        # build/lxboxd, build/lxbox-cli, build/lxbox
make test         # unit-тесты
make race         # тесты с -race
make vet          # go vet
make fmt-check    # проверка gofmt
```

Версия подставляется из `git describe --tags --always` (fallback `0.1.0`)
в `forklient/internal/version.Version`.

## Установка

```sh
sudo make install            # binaries, unit and the lxbox system group
sudo usermod -aG lxbox "$USER"   # перелогиниться, чтобы группа применилась
sudo systemctl enable --now lxbox
```

`make install` кладёт бинари в `/usr/bin`, unit — в
`/usr/lib/systemd/system/lxbox.service`, правило sysusers — в
`/usr/lib/sysusers.d/lxbox.conf`. Группа `lxbox` даёт доступ к сокету Control
API; демон работает от root, потому что TUN требует привилегий.

## Быстрый старт

> Полный синтаксис — `lxbox-cli --help`, контракт HTTP API — §6 в
> `docs/architecture.md`. Сохранение настроек и их применение
> разделены: `profile`/`subscription`/`routing` только пишут профиль, `apply`
> перезапускает ядро.

```sh
# ядро
lxbox-cli cores
lxbox-cli core install sing-box-lx
lxbox-cli core update sing-box-lx

# профиль и подписка
lxbox-cli profiles create work
lxbox-cli subs add --url 'https://example/sub' --id work --refresh 24h --hwid auto
lxbox-cli subs update work
lxbox-cli profiles
lxbox-cli profile get work
lxbox-cli profile validate --file work.yaml
lxbox-cli profile set --file work.yaml          # --if-match ETag для защиты от гонок
lxbox-cli profiles activate work

# проверка и запуск
lxbox-cli apply
lxbox-cli up
lxbox-cli status

# ноды и группы (runtime, профиль не меняется)
lxbox-cli nodes
lxbox-cli nodes test --tags nl-1,de-1
lxbox-cli groups
lxbox-cli groups select proxy home

# маршрутизация и geo
lxbox-cli routing list
lxbox-cli routing add preset ads --target block
lxbox-cli routing add geo --code ru --kinds domains,ips --target direct
lxbox-cli routing move r-1a2b3c4d --up
lxbox-cli routing toggle r-1a2b3c4d
lxbox-cli geo list
lxbox-cli geo download ru --kinds domains,ips
lxbox-cli rule-sets update

# диагностика
lxbox-cli logs -f --source daemon,core
lxbox-cli debug snapshot > snapshot.json
lxbox-cli config gen --profile work --out config.json   # офлайн, без демона

# остановка
lxbox-cli down
```

`--json` печатает ответ API вместо таблицы, `--socket` задаёт путь к сокету
(по умолчанию `$LXBOX_SOCKET` или `/run/lxbox/control.sock`).

TUI: `lxbox` без аргументов. Управление сервисом — обычное:
`sudo systemctl restart lxbox`, `journalctl -u lxbox -f`.
