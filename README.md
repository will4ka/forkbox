# FORKBOX

<!-- Одно-два предложения: что это и для кого. -->

<!--
Скриншоты TUI: закинь в docs/screenshots/ и вставь сюда.
![Status](docs/screenshots/status.png)
-->

## Возможности

<!-- Список того, что умеет клиент. Каркас: -->

- Подписки и отдельные ноды → конфиг ядра, системный TUN или локальные HTTP/SOCKS5-порты.
- Группы нод с балансировкой: `fastest`, `round-robin`, `sticky`, `failover`.
- Маршрутизация: пресеты, geo-правила (GEOIP/GEOSITE), rule-sets.
- Сменные ядра: `sing-box-lx`, `sing-box`, `hiddify-sing-box`, `Xray-core`, `mihomo`.
- TUI, CLI и Control API над одним демоном.

## Состав

| Компонент   | Что это                                                     |
|-------------|-------------------------------------------------------------|
| `forkboxd`  | демон под systemd, владелец состояния и Control API         |
| `forkbox-cli`| CLI для скриптов и офлайн-генерации конфига                 |
| `forkbox`   | TUI (Bubble Tea)                                             |

## Требования

<!-- ОС, ядро, права. Ядра скачиваются отдельно и не входят в пакет. -->

## Установка

<!-- Пакет/релиз или сборка из исходников. -->

```sh
make build
sudo make install
sudo usermod -aG forkbox "$USER"   # перелогиниться, чтобы группа применилась
sudo systemctl enable --now forkbox
```

При обновлении со старого имени (forklient): `sudo ./contrib/migrate-to-forkbox.sh`.

## Быстрый старт

```sh
forkbox-cli core install sing-box-lx
forkbox-cli subs add --url 'https://example/sub' --id work --refresh 24h --hwid auto
forkbox-cli profiles activate work
forkbox-cli apply
forkbox-cli up
forkbox          # TUI
```

<!-- Полный синтаксис — forkbox-cli --help. -->

## Сборка из исходников

Нужен Go 1.27+, CGO не используется.

```sh
make build        # build/forkboxd, build/forkbox-cli, build/forkbox
make test         # unit-тесты
make race         # тесты с -race
make vet
make fmt-check
```

## Документация

- [Архитектура и контракты](docs/architecture.md)
- [Лицензии сторонних компонентов](THIRD_PARTY_NOTICES.md)

<!-- Как добавить ядро/профиль, как устроен Control API — по мере надобности. -->

## Лицензия

<!-- Какая лицензия (см. LICENSE), что это значит для пользователей. -->
