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
sudo make install
sudo groupadd -r lxbox
sudo usermod -aG lxbox "$USER"   # перелогиниться, чтобы группа применилась
sudo systemctl enable --now lxbox
```

`make install` кладёт бинари в `/usr/bin`, unit — в
`/usr/lib/systemd/system/lxbox.service`, правило sysusers — в
`/usr/lib/sysusers.d/lxbox.conf`. Группа `lxbox` даёт доступ к сокету Control
API; демон работает от root, потому что TUN требует привилегий.

## Быстрый старт

> Примеры ориентировочные: точный синтаксис — `lxbox-cli --help`, контракт
> HTTP API — §6 в `docs/architecture.md`. Сохранение настроек и их применение
> разделены: `profile`/`subscription`/`routing` только пишут профиль, `apply`
> перезапускает ядро.

```sh
# ядро
lxbox-cli core list
lxbox-cli core install sing-box-lx

# профиль и подписка
lxbox-cli profile add --name work
lxbox-cli subscription add --id work --url 'https://example/sub'
lxbox-cli subscription update work
lxbox-cli profile list
lxbox-cli profile show work
lxbox-cli profile activate work

# проверка и запуск
lxbox-cli apply
lxbox-cli up
lxbox-cli status

# ноды и группы (runtime, профиль не меняется)
lxbox-cli nodes
lxbox-cli groups test proxy
lxbox-cli groups select proxy manual:home

# маршрутизация и geo
lxbox-cli routing list
lxbox-cli routing add preset ads --target block
lxbox-cli routing move 3 1
lxbox-cli routing toggle 2
lxbox-cli geo list
lxbox-cli geo download ru
lxbox-cli geo update --all

# диагностика
lxbox-cli logs --follow
lxbox-cli debug snapshot > snapshot.json
lxbox-cli config gen --profile work --out config.json   # офлайн, без демона

# остановка
lxbox-cli down
```

TUI: `lxbox` без аргументов. Управление сервисом — обычное:
`sudo systemctl restart lxbox`, `journalctl -u lxbox -f`.
