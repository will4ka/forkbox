# FORKLIENT

VPN-клиент для Linux: подписки и отдельные ноды превращаются в конфиг ядра,
трафик уходит через системный TUN либо локальные HTTP/SOCKS5-порты. Группы
нод балансируются стратегиями `fastest`, `round-robin`, `sticky`, `failover`.

Состав:

- `forklientd` — демон под systemd, единственный писатель состояния и владелец
  Control API (`/run/forklient/control.sock`);
- `forklient-cli` — CLI (cobra) для скриптов и офлайн-генерации конфига;
- `forklient` — TUI (bubbletea);
- ядро — внешний процесс: `sing-box-lx` (рекомендуется), `sing-box`,
  `hiddify-sing-box`, `Xray-core`. Ядра скачиваются отдельно и не входят в
  пакет клиента.

Полная архитектура и контракты — [docs/architecture.md](docs/architecture.md).
Лицензии сторонних компонентов — [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).

## Сборка

Нужен Go 1.27+, CGO не используется.

```sh
make build        # build/forklientd, build/forklient-cli, build/forklient
make test         # unit-тесты
make race         # тесты с -race
make vet          # go vet
make fmt-check    # проверка gofmt
```

Версия подставляется из `git describe --tags --always` (fallback `0.1.0`)
в `forklient/internal/version.Version`.

## Установка

```sh
sudo make install            # binaries, unit and the forklient system group
sudo usermod -aG forklient "$USER"   # перелогиниться, чтобы группа применилась
sudo systemctl enable --now forklient
```

`make install` кладёт бинари в `/usr/bin`, unit — в
`/usr/lib/systemd/system/forklient.service`, правило sysusers — в
`/usr/lib/sysusers.d/forklient.conf`. Группа `forklient` даёт доступ к сокету Control
API; демон работает от root, потому что TUN требует привилегий.

## Быстрый старт

> Полный синтаксис — `forklient-cli --help`, контракт HTTP API — §6 в
> `docs/architecture.md`. Сохранение настроек и их применение
> разделены: `profile`/`subscription`/`routing` только пишут профиль, `apply`
> перезапускает ядро.

```sh
# ядро
forklient-cli cores
forklient-cli core install sing-box-lx
forklient-cli core update sing-box-lx

# профиль и подписка
forklient-cli profiles create work
forklient-cli subs add --url 'https://example/sub' --id work --refresh 24h --hwid auto
forklient-cli subs update work
forklient-cli profiles
forklient-cli profile get work
forklient-cli profile validate --file work.yaml
forklient-cli profile set --file work.yaml          # --if-match ETag для защиты от гонок
forklient-cli profiles activate work

# проверка и запуск
forklient-cli apply
forklient-cli up
forklient-cli status

# ноды и группы (runtime, профиль не меняется)
forklient-cli nodes
forklient-cli nodes test --tags nl-1,de-1
forklient-cli groups
forklient-cli groups select proxy home

# маршрутизация и geo
forklient-cli routing list
forklient-cli routing add preset ads --target block
forklient-cli routing add geo --code ru --kinds domains,ips --target direct
forklient-cli routing move r-1a2b3c4d --up
forklient-cli routing toggle r-1a2b3c4d
forklient-cli geo list
forklient-cli geo download ru --kinds domains,ips
forklient-cli rule-sets update

# диагностика
forklient-cli logs -f --source daemon,core
forklient-cli debug snapshot > snapshot.json
forklient-cli config gen --profile work --out config.json   # офлайн, без демона

# остановка
forklient-cli down
```

`--json` печатает ответ API вместо таблицы, `--socket` задаёт путь к сокету
(по умолчанию `$FORKLIENT_SOCKET` или `/run/forklient/control.sock`).

TUI: `forklient` без аргументов. Управление сервисом — обычное:
`sudo systemctl restart forklient`, `journalctl -u forklient -f`.
