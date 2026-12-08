# FORKBOX — архитектура

Клиент для Linux: подписки/ноды → конфиг → системный прокси (TUN / HTTP / SOCKS5),
балансировка трафика, два клиента — `forkbox-cli` (Cobra) и `forkbox` (Bubble Tea),
демон `forkboxd` под systemd. Ядро — сменный внешний процесс, по умолчанию sing-box-lx.

```
   forkbox-cli (cobra)        forkbox (TUI)
          └──────────┬───────────┘
                     │ HTTP/JSON + SSE
                     │ /run/forkbox/control.sock
              ┌──────┴───────────────┐
              │       forkboxd         │   systemd: forkbox.service
              │ api · profile        │
              │ configgen · subs     │
              │ core manager         │
              └───────┬──────────────┘
                      │ fork/exec + config.json + control API ядра
        ┌─────────────┼──────────────┬───────────────┐
   ┌────┴─────┐  ┌────┴─────┐   ┌────┴─────┐   ┌─────┴────┐
   │sing-box  │  │sing-box  │   │ hiddify  │   │  xray    │  ← активно ровно
   │  -lx     │  │ upstream │   │ sing-box │   │          │    одно ядро
   └──────────┘  └──────────┘   └──────────┘   └──────────┘
                 /var/lib/forkbox/cores/<name>/<version>/
```

## 1. Границы

В продукте: генерация конфига из подписок и ручных нод, TUN/HTTP/SOCKS5 инбаунды,
маршрутизация (direct/block/proxy, rule-set, geo-списки по странам), DNS, группы с балансировкой
(fastest / round-robin / sticky / failover), несколько профилей с переключением,
CLI для скриптов и TUI для людей, установка и переключение ядер, автозапуск.

Не в продукте (пока): GUI, мобильные платформы, multi-user панель, свой прокси-стек,
параллельная работа нескольких ядер (одно активное за раз).

## 2. Компоненты

| Компонент | Что это | Ответственность |
|---|---|---|
| `forkboxd` | демон, root, `forkbox.service` | профили, подписки, сеть, менеджер ядер, API |
| ядро (`core`) | внешний бинарь: sing-box-lx / sing-box / hiddify-sing-box / xray | датаплейн: TUN, инбаунды, аутбаунды, балансер, health-check |
| `forkbox-cli` | CLI (cobra), отдельный бинарь | команды и скрипты, `--json`, офлайн-генерация конфига |
| `forkbox` | Bubble Tea, отдельный бинарь | TUI: статус, ноды, группы, настройки, экран «Ядра» |
| Control API | HTTP/JSON на unix-сокете + SSE | единственный канал CLI/TUI → демон |
| systemd | `forkbox.service` | запуск, рестарт, readiness (Type=notify) |

Правило: CLI и TUI **не читают и не пишут** файлы конфига напрямую (кроме
офлайн-режима `forkbox-cli config gen`). Один писатель состояния — демон.
`forkbox` без аргументов запускает TUI; `forkbox-cli` без аргументов — help. Два
бинаря не тянут зависимости друг друга: в `forkbox` нет cobra, в `forkbox-cli` нет
bubbletea; общий только `internal/api`.

## 3. Модель процесса: ядро — дочерний процесс

Демон не линкует ядро, а запускает его бинарём: пишет `config.json` в
`/run/forkbox/cores/<name>/`, делает fork/exec, следит за процессом и читает
статистику через control API ядра (clash API у семейства sing-box, gRPC у Xray).

Почему не библиотека (пересмотрено из-за сменных ядер):

- **Два sing-box-форка нельзя слинковать в один бинарь** — все они держат module
  path `github.com/sagernet/sing-box`; Xray вообще другая модель конфига и API.
  Библиотечный путь жёстко фиксирует одно ядро.
- **Скачивание и обновление ядра** не требует пересборки клиента и релиза.
- **Изоляция**: падение или зависание ядра не роняет демон (надзор + backoff).
- **Лицензионная граница чище**: ядро — отдельный GPL-бинарь, демон его не линкует.

Цена, которую принимаем:

- применение конфига = рестарт процесса (~1–2 с, соединения рвутся). Для VPN это
  норма: смена ноды/стратегии и так переключает трафик. Тонкий reload — задел на
  потом (SIGHUP у sing-box), не для MVP.
- статистика только через API ядра, не через трекеры в памяти.
- нужен менеджер процессов: запуск, readiness, health, backoff, логи, stop.

Откат: перед стартом сохраняется `last-good` (бинарь + конфиг); если новое ядро
не поднялось за N секунд — возврат к прошлому и состояние `degraded` в API.

## 4. Какие ядра поддерживаем

### sing-box (upstream)

База семейства: TUN, mixed/http/socks, routing/DNS/rule-set, clash API. Есть
`urltest` (fastest) и `selector`; round-robin и sticky — нет. Нужен как эталон
совместимости и как «безопасный» выбор, когда расширения не нужны.

### sing-box-lx — рекомендуемое

Тонкий форк **sing-box v1.14.7**, фичи за build-тегами (`with_xhttp`, `with_awg`,
`with_quic`, `with_lx_command`). Балансировка — режимы `urltest`:

| mode | Выбор | Поведение |
|---|---|---|
| `fastest` (default) | самая быстрая нода | переключение при разнице больше `tolerance`; `tolerance: false` — держать до отказа |
| `balancer` | пул живых нод | round-robin по соединениям, `sticky_hash` привязывает ключ к слоту |
| `failover` | первая живая по порядку | вниз по списку при отказе, вверх — когда нода вернулась |

Поля `balancer`: `pool` (3 по умолчанию), `pool_tolerance`, `sticky_hash`
(`process`, `domain`, `source_ip`, `dest_ip`, `dest_port`, `none`). Пул самолечится
по отказам соединений, ключ привязан к слоту, живые сессии не рвутся. Есть
нативный TUN и CommandClient-наблюдаемость. Это покрывает fastest + round-robin +
sticky тремя полями одного outbound.

### hiddify-sing-box — опция для протоколов

Форк sing-box v1.15: протоколы и транспорты для обхода DPI (WARP/MASQUE,
AmneziaWG, XHTTP, mieru, DNSTT и др.), DNS-группы и отдельный outbound
`type: balancer` со стратегиями `round-robin`, `consistent-hashing`,
`sticky-sessions`, `lowest-delay` (+ `pool`, `ttl`, `max_retry`, `sticky_hash`).
TUN, роутер, DNS, clash API — родные sing-box. Берём, когда нужны именно его
протоколы или consistent-hashing.

### mihomo (Clash.Meta)

Конфиг YAML вместо sing-box JSON: `mixed-port`/`port`/`socks-port`, `tun`
(`stack: mixed`, `auto-route`, `auto-detect-interface`, `dns-hijack: [any:53]`,
`strict-route`), `external-controller` на `127.0.0.1` с тем же секретом, что и
clash API семейства sing-box, `dns` с `enhanced-mode: redir-host` (fake-ip
выключен, ответы остаются настоящими адресами), `proxy-groups` и строки
`rules`. Системный резолвер не трогается: mihomo перехватывает DNS только
внутри TUN. Проверка конфига — `mihomo -t -f config`, запуск —
`mihomo -d <run-dir> -f config`, где `-d` указывает на writable home ядра
(туда же mihomo скачивает `geodata-mode`/`geo-auto-update` базы).

Группы зеркалят структуру sing-box: `select` на профильную группу (первым
идёт авто-подгруппа `<tag>-auto`), авто-подгруппа — `url-test` (fastest,
tolerance), `fallback` (failover) или `load-balance` со стратегией
`round-robin`/`consistent-hashing` (sticky), интервал и url пробы из
`groups[].test` (дефолт 3m и `https://www.gstatic.com/generate_204`). Правила транслируются по порядку:
`DOMAIN-SUFFIX/KEYWORD/REGEX`, `IP-CIDR`/`IP-CIDR6` (+`no-resolve`, когда
sing-box не просит резолвить), `GEOIP,xx` из `geoip-xx` и `GEOSITE,...` из
`geosite-...`, финал — `MATCH,<target>`.

Чего нет: `.srs` rule-set'ов (mihomo читает только `.dat` geodata, `Caps.GeoSRS
= false`), rule-set'ов вида `tld-*` и произвольных локальных наборов (правило
пропускается с предупреждением), матчинга по sniffed-протоколам в правилах,
AmneziaWG-обфускации (такая нода рендерится обычным WireGuard, параметры
обфускации теряются с предупреждением), hysteria2 port hopping. Неизвестные
типы нод (не vless/vmess/trojan/ss/hysteria2/tuic/wireguard/socks/http)
выкидываются из proxies и групп с предупреждением. Стратегия `sticky` приблизительна:
`load-balance` с `consistent-hashing` привязывает ключ к узлу, но пул живых нод
не ведёт (аналога `pool`/`pool_tolerance` нет).

### Xray-core — экспериментальное

Своя модель конфига (не sing-box JSON), нативный `tun` inbound (Linux/macOS/
Windows/FreeBSD), балансер в routing: `random`, `leastPing`, `leastLoad` +
`observatory` для проб. Round-robin и sticky отсутствуют; `fallbackTag` — не
failover. Статистика — gRPC API (`api` inbound + stats). Значит: отдельный
рендерер конфига, отдельный клиент статистики и честная деградация стратегий
(см. §7). Держим как эксперимент, не как MVP-путь.

## 4.1 Сменное ядро: контракт и менеджер

Статическая часть адаптера (без процесса):

```go
type Adapter interface {
    Name() string
    Capabilities() Caps                        // tun, http, socks, strategies, stats, delay test
    Render(p *profile.Profile) (cfg []byte, warnings []string, err error)
    Args(cfgPath string) []string              // ["run","-c",cfgPath] / ["-c",cfgPath]
    Check(cfgPath string) error                // sing-box check / xray -test
}
```

Плюс `Runner` (Start/Stop/Wait/Healthy) и `Stats`-клиент на ядро. `Caps` — не
справка, а фильтр: UI и configgen не обещают того, чего ядро не умеет.

| ядро | TUN | HTTP/SOCKS | fastest | round-robin | sticky | failover | статистика |
|---|---|---|---|---|---|---|---|
| sing-box | ✓ | ✓ | urltest | — | — | — | clash API |
| sing-box-lx | ✓ | ✓ | `fastest` | `balancer` + `none` | `balancer` + hash | `failover` | clash API |
| hiddify-sing-box | ✓ | ✓ | `lowest-delay` | `round-robin` | `sticky-sessions` | не заявлен | clash API |
| mihomo | ✓ | ✓ | `url-test` | `load-balance` round-robin | `load-balance` consistent-hashing | `fallback` | clash API |
| xray | ✓ (tun inbound) | ✓ | `leastPing` | `random` (приближение) | — | `fallbackTag` (не то же) | gRPC |

Манифест рекомендуемых ядер вшит в клиент (`internal/core/manifest.yaml`):
репозиторий, версия, шаблон asset'а под `linux/amd64`, sha256, лицензия, фичи.
Кнопка «скачать» берёт данные только оттуда — произвольные URL не принимаются
(для офлайна есть `forkbox-cli core install --file ./bin`).

Установка (всё под root, атомарно):

1. resolve asset по манифесту → скачать в `/var/lib/forkbox/cores/.tmp` (лимит размера);
2. сверить sha256 (для MVP — пин в манифесте, позже подпись minisign);
3. распаковать только ожидаемый бинарь (защита от path traversal), chmod 0755;
4. `--version` для проверки запуска и версии;
5. переключить symlink `cores/<name>/current` атомарно;
6. сохранить прошлую версию (откат), GC до двух версий.

Раскладка:

```
/var/lib/forkbox/cores/<name>/<version>/<bin>   # скачанные ядра
/var/lib/forkbox/cores/<name>/current -> ...    # активная версия
/var/lib/forkbox/cores/custom/<name>/<name>     # бинарь пользовательского url-ядра
/var/lib/forkbox/custom-cores.yaml              # определения пользовательских ядер (0600)
/run/forkbox/cores/<name>/config.json           # конфиг запущенного ядра (0600)
```

Одно активное ядро за раз; переключение = stop текущего → start нового (с
подтверждением в TUI, если трафик идёт). Автообновление — только по кнопке
(политика в настройках), потому что это скачивание и запуск кода от root.

Пользовательское ядро (`custom-cores.yaml`) — определение с полями `name`
(строчные буквы, цифры, дефис; не совпадает с id манифеста), `title`,
`renderer` (id существующего адаптера: `sing-box`, `sing-box-lx`,
`hiddify-sing-box`, `xray`), `source` (`path` или `url`), `path` (абсолютный
путь к исполняемому файлу) либо `url` (http/https) с необязательным `sha256`,
и `version_args` (по умолчанию `-v`). Ядро ведёт себя как ядро манифеста: его
можно выбрать в профиле и сделать основным, версия читается запуском бинаря с
`version_args`. `path`-ядро доступно, когда файл существует и исполняем, и не
требует установки; `url`-ядро ставится через `/v1/cores/{name}/install`
(скачивание в `cores/custom/<name>/`, проверка sha256, chmod 0755), обновление
перекачивает файл, а для `path`-ядра install/update отвечают 409.

API для UI (добавляется к §6):

| Метод | Путь | Назначение |
|---|---|---|
| GET | `/v1/cores` | установленные + доступные в манифесте и пользовательские, версии, фичи, рекомендуемое |
| POST | `/v1/cores/{name}/install` | скачать/поставить ядро манифеста или url-ядро (прогресс в SSE) |
| POST | `/v1/cores/{name}/update` | обновить до версии из манифеста или перекачать url-ядро |
| PUT | `/v1/cores/{name}/default` | ядро по умолчанию для новых профилей (активное берётся из профиля) |
| DELETE | `/v1/cores/{name}/{version}` | удалить версию (кроме current) |
| PUT | `/v1/cores/custom` | сохранить определение пользовательского ядра (`CustomCoreDef`) |
| DELETE | `/v1/cores/custom/{name}` | удалить определение и скачанный бинарь |

Экран TUI «Ядра»: карточки с бейджами (рекомендуемое / установлено / экспериментальное),
версия, размер, чипы возможностей, кнопки Скачать / Обновить / Сделать основным /
Удалить, полоса прогресса из SSE. Несовместимые со стратегией фичи показываются
предупреждением, а не молчаливой подменой.

## 5. Конфигурация: профиль и рендерер

1. **Профиль** (`profiles/<name>.yaml`) — стабильный контракт: подписки, ручные
   ноды, группы, инбаунды, DNS, правила, режим, ядро. `/etc/forkbox/profiles/`,
   `0640 root:forkbox`; активный профиль — в `/var/lib/forkbox/state.yaml`.
2. **Рендерер ядра** — `Adapter.Render(profile) → config.json` для конкретного
   ядра. Семейство sing-box — один рендерер с гейтами по `Caps` (поля
   `mode`/`balancer` только для lx, `balancer`-outbound для hiddify, чистый
   `urltest` для upstream). Xray — второй рендерер.
3. **Проверка ядром** — `sing-box check` / `xray -test` до запуска. Своя схема не
   дублирует семантику ядра: ошибки приходят от него.
4. **runtime** — конфиг запущенного процесса; в API отдаётся с вырезанными
   секретами (UUID/пароли/токены подписок).

Сохранение и применение разделены: PUT профиля только пишет файл и валидирует
схему, работающее ядро не трогается. Применение — отдельная явная команда
(`apply`): рендер, `check`, рестарт с откатом на `last-good`. Это осознанная
замена авто-reload: соединение не рвётся при каждом сохранении настроек.
Подробности — §5.1.

### Схема профиля (сокращённо)

```yaml
version: 1
name: work
description: "Работа"
core: sing-box-lx     # какое ядро запускать для этого профиля
engine:
  mode: tun          # tun | proxy
  log_level: info
inbounds:
  tun:   { address: ["172.19.0.1/30"], stack: mixed, auto_route: true, strict_route: true }
  mixed: { listen: 127.0.0.1, port: 2080 }
  http:  { enabled: false }     # отдельный http-инбаунд, если нужен
  socks: { enabled: false }     # отдельный socks-инбаунд
dns:
  strategy: prefer_ipv4
  servers:
    - { type: https, tag: proxy-dns, server: 1.1.1.1, detour: proxy }
    - { type: udp,   tag: direct-dns, server: 8.8.8.8 }
groups:
  - tag: proxy
    strategy: fastest            # fastest | round-robin | sticky | failover
    test: { url: https://www.gstatic.com/generate_204, interval: 3m, tolerance: 50 }
    balancer: { pool: 3, pool_tolerance: 0 }   # только round-robin/sticky
    members: [sub:work, manual:home]
routing:
  final: proxy
  rules:
    - preset: private-ips     # материализуется в правила при добавлении
    - preset: ads
    - geo: { code: ru, kinds: [domains, ips], target: direct }
    - { domain_suffix: ["example.com"], target: proxy }
    - { ip_cidr: ["10.0.0.0/8"], target: direct }
    - { process: [curl, /usr/bin/wget, /usr/lib/firefox/], target: direct }
      # имя, точный путь или каталог (со слэшем на конце = всё внутри);
      # sing-box: process_name / process_path / process_path_regex (+
      # find_process: true), mihomo: PROCESS-NAME / -PATH / -PATH-REGEX.
      # Виды матчеров внутри одного правила — ИЛИ, с остальными — И.
subscriptions:
  - id: work
    url: https://example/sub
    refresh: 24h
    hwid: auto                # X-Hwid, случайный на установку
    fold: group               # подписка = одна группа, а не 50 нод
    filter: { include: [], exclude: ["(?i)ads"] }
    disabled: false          # true: подписка сохранена, но нод не даёт и не обновляется
nodes: []                        # ручные ноды: vless/vmess/ss/trojan/hysteria2/tuic
  # - name: home
  #   uri: ...
  #   disabled: false        # true: нода сохранена, но вне конфига ядра
```

### Профили и применение

Профиль — самостоятельный конфиг: свои подписки, ноды, группы, правила и ядро.
Живут в `/etc/forkbox/profiles/<name>.yaml`; активный записан в
`/var/lib/forkbox/state.yaml` вместе с применённой ревизией и ядром.

| Действие | Что происходит |
|---|---|
| сохранить профиль | атомарная запись (`temp` → `rename`), проверка схемы; ядро не трогается |
| обновить подписку | обновляется кэш источника, ревизия сборки меняется; ядро не трогается |
| переключить профиль | активный меняется; если VPN запущен — явный рестарт с подтверждением |
| применить (`apply`) | рендер → `core check` → рестарт → при ошибке откат на `last-good` |

Ревизия сборки = sha256(канонический профиль + тела подписок + версия ядра).
`applied_revision` пишется только после успешного старта, `status.dirty` — когда
они расходятся. TUI показывает баннер «Есть неприменённые изменения» с кнопкой
«Перезапустить VPN». Автоприменения нет ни для настроек, ни для подписок:
обновились ноды — применяешь сам, когда удобно.

Исключение — runtime-действия, которые не меняют конфиг: ручной выбор ноды в
группе (clash selector), тест задержек, просмотр соединений. Они не пишутся в
профиль и не требуют рестарта.

Профилей может быть сколько угодно (work/home/ручной), у каждого своё ядро;
переключение — stop текущего ядра → start нового с конфигом профиля. Удалить
активный профиль нельзя.

### Маршрутизация и geo-списки

Правила — упорядоченный список типизированных записей, а не сырой JSON. Сверху
всегда системные (`sniff`, `hijack-dns`), снизу `final`; пользовательские
правила идут в своём порядке, TUI двигает их вверх/вниз и выключает чекбоксом.

| Тип правила | Матчер | Куда |
|---|---|---|
| `preset` | набор из библиотеки (private-ips, ads, torrent, games, ai, telegram) | группа / direct / block |
| `geo` | страна: `geoip-<cc>` и домены (`geosite-category-<cc>` или TLD) | группа / direct / block |
| `domain` | suffix / keyword / regex | то же |
| `ip` | CIDR, private | то же |
| `rule_set` | любой SRS, включая свой URL | то же |
| `process` | приложение: имя, путь или `dir/` (все бинарники внутри); TUI берёт имена из запущенных процессов и .desktop | то же |

Пресет при добавлении **материализуется** в правила (копия, как в
sing-box-launcher): профиль остаётся явным и детерминированным, обновление
библиотеки не переписывает чужие настройки. Порядок важен: ads/block раньше
country-правил, private-IP раньше всего, `final` — последний.

Geo-каталог вшит в клиент и обновляется с релизом:

- IP страны — `geoip-<cc>.srs` из `SagerNet/sing-geoip` (есть для всех стран);
- домены страны — `geosite-category-<cc>.srs` из `SagerNet/sing-geosite`, если
  такой тег существует; иначе честный TLD-суффикс (`.ru`), и UI показывает,
  что именно матчится, без тихой подмены;
- категории — `geosite-category-ads-all`, `...-games`, `telegram`, `youtube`,
  `openai` и подобные.

Кнопка «Скачать списки» / «Обновить все»:

1. демон качает SRS напрямую (не через TUN, см. §8) в
   `/var/lib/forkbox/rule-sets/<id>.srs`, запись `temp` → `rename`;
2. проверяет размер и непустоту; битый или слишком большой файл — отказ,
   прошлый остаётся;
3. конфиг ссылается на `type: local, path`, поэтому ядро не ходит в сеть за
   списками и работает офлайн;
4. отсутствующий список — ошибка валидации: `apply` не стартует, TUI
   подсвечивает «скачать: ru, cn»;
5. возраст > 30 дней — бейдж «устарело», но автоскачивания нет: только кнопка,
   чтобы конфиг не менялся за спиной.

DNS: для geo-правила с `target: direct` добавляется DNS-правило на direct-
резолвер, для `target: proxy` — на proxy-резолвер (иначе страна «напрямую»
всё равно получит отравленный DNS). Явный `dns:` в правиле переопределяет.

Размеры SRS — от единиц КБ до единиц МБ; UI показывает `Content-Length` и
занятое место, качается только выбранное. CLI: `forkbox-cli geo list`,
`geo download ru cn`, `geo update --all`, `routing add preset ads --target
block`, `routing list|move|toggle`. TUI: экран «Маршрутизация» — список с
перемещением, библиотека пресетов, выбор страны (домены/IP/куда), бейджи
размера и возраста, кнопка скачивания с прогрессом из SSE. Форма добавления:
тип → матчер → цель, внизу живой предпросмотр сгенерированного правила.

Для xray geo-списки в таком виде не поддерживаются (у него свои `geoip.dat`/
`geosite.dat`): предупреждение в UI и деградация до TLD/`geoip:cc`, если ядро
умеет.

### Наследие `parse-subscription`

Старый питоновский генератор — источник парсеров и дефолтов, но не эталон стратегий.

Берём:

- парсеры URI (`vless/vmess/ss/trojan/hy2`) и конвертер Xray→sing-box — как корпус
  golden-тестов для Go-порта (M0), с их краевыми случаями;
- `extract_links` — четыре формата подписки (raw, base64, Clash YAML, sing-box JSON);
- классификацию direct/block/proxy из файлов — заготовка `routing`;
- дефолты TUN `172.19.0.1/30`, mixed `1080`, split-DNS — как стартовый профиль.

Не берём: `type: loadbalance` со `strategy` — устаревший outbound. В lx это
`urltest.mode: fastest|balancer|failover`, в Hiddify — `type: balancer`; старые
имена `least_test`/`round_robin` lx принимает только как алиасы с warning.
Маппинг стратегий — в §7, а не из скрипта.

Известные баги скрипта, которые в порте надо закрыть сразу: `--strategy none`
оставляет `final: proxy` без такого outbound; `ss://` с plain userinfo ломается
(b64-декод от `method:pass`); `hy2://` проходит проверку схемы, но не парсер;
regex vless/trojan требуют `?` и `#` и не понимают IPv6; `sanitize_tag` не
регистрирует сгенерированные суффиксы; Clash-YAML теряет все типы кроме vless;
`cache.db` — относительный путь (под systemd cwd=/); clash API открыт на
`127.0.0.1:9090` без secret; URL подписки с токеном печатается в лог.

## 6. Control API

Unix-сокет `/run/forkbox/control.sock`, `root:forkbox 0660`, HTTP/1.1 + JSON,
префикс `/v1`, стриминг — SSE. Авторизация: `SO_PEERCRED` (uid/группа). Ошибки:
`{"error":{"code":"...","message":"..."}}`, коды стабильные.

| Метод | Путь | Назначение |
|---|---|---|
| GET | `/v1/status` | ядро и версия, активный профиль, `revision`/`applied_revision`, `dirty`, режим, трафик |
| GET | `/v1/nodes` | ноды: тип, группа, задержка, alive, последняя ошибка |
| POST | `/v1/nodes/test` | проверка (`{tags, url}`), job id |
| GET | `/v1/groups` | группы, стратегии, состав, предупреждения о деградации |
| POST | `/v1/groups/{tag}/select` | ручной выбор ноды (runtime, профиль не меняется) |
| GET | `/v1/profiles` | список: имя, описание, ядро, ревизия, active, dirty |
| POST | `/v1/profiles` | создать профиль (пустой или клон) |
| GET/PUT | `/v1/profiles/{name}` | чтение/сохранение (валидация без применения) |
| DELETE | `/v1/profiles/{name}` | удалить (кроме активного) |
| POST | `/v1/profiles/{name}/activate` | сделать активным (при запущенном VPN — рестарт) |
| GET/PUT | `/v1/profile` | активный профиль (shortcut) + ETag |
| POST | `/v1/profile/validate` | схема + warnings по выбранному ядру |
| GET | `/v1/geo/catalog` | страны и категории: что есть, установлено/нет, размер, возраст |
| POST | `/v1/geo/download` | скачать выбранные (`{items:[{code, kinds}]}`), прогресс в SSE |
| GET | `/v1/rule-sets` | установленные SRS: id, файл, размер, mtime |
| POST | `/v1/rule-sets/update` | обновить все или выбранные |
| DELETE | `/v1/rule-sets/{id}` | удалить (если не используется в профиле) |
| POST | `/v1/apply` | применить: `check` → рестарт ядра → откат при ошибке |
| GET/POST | `/v1/subscriptions` | список / добавить |
| POST | `/v1/subscriptions/{id}/update` | принудительное обновление |
| DELETE | `/v1/subscriptions/{id}` | удалить |
| GET | `/v1/config/runtime` | сгенерированный конфиг без секретов |
| GET | `/v1/debug/snapshot` | профиль + состояние + конфиг одним JSON для багрепорта |
| GET | `/v1/cores` | §4.1 |
| POST/DELETE/PUT | `/v1/cores/...` | установка, удаление, выбор, пользовательские ядра (§4.1) |
| GET | `/v1/connections` | активные соединения (нода, хост, трафик) |
| GET | `/v1/events` | SSE: трафик, задержки, состояние, прогресс установки |
| GET | `/v1/logs?follow=1&source=daemon,core,api` | три потока логов (ring buffer + стрим) |

Клиент API — `internal/api`, общий для CLI и TUI. Версионирование: `/v1` живёт,
пока жива схема profile `version: 1`; несовместимое — `/v2` + миграция.

## 7. Балансировщик: маппинг по ядрам

Политика — в профиле, выбор ноды — в ядре. Один и тот же `strategy` разворачивается
по-разному; если ядро не умеет — `warnings[]`, а не тихая подмена.

| `strategy` | sing-box-lx | hiddify-sing-box | xray | sing-box |
|---|---|---|---|---|
| `fastest` | `mode: fastest` + `tolerance` | `balancer` + `lowest-delay` | `leastPing` + observatory | `urltest` |
| `round-robin` | `mode: balancer`, `sticky_hash: ["none"]` | `balancer` + `round-robin` | `random` (приближение, warning) | — |
| `sticky` | `mode: balancer`, `sticky_hash: ["process","domain"]` | `balancer` + `sticky-sessions` | — | — |
| `failover` | `mode: failover` | не заявлен | `fallbackTag` (не то же) | — |

Детали, которые важны для UI:

- `pool` (3) — сколько нод в ротации; проверяются только они, поэтому список
  может быть в сотни нод. `pool_tolerance: 0` — набирать живые без сравнения
  задержек; `> 0` — держать самые быстрые.
- Привязка в lx идёт к **слоту**, а не к ноде: слот заменился — ключи переехали,
  остальные сессии не тронуты. `sticky_hash: []` — это дефолт, выключает только
  `["none"]`.
- UDP/QUIC: сессия остаётся на одной ноде.
- Пробы: URL (204), интервал, таймаут; рекорд задержки общий для ядра, поэтому
  ручной тест и провал соединения влияют на выбор группы.
- Тест одной ноды: clash API `/proxies/{tag}/delay` у семейства sing-box; у xray —
  пробы `observatory` (отдельного «дёрнуть ноду» API нет).
- Точный состав пула в lx (`GetPool`) отдаёт CommandClient под тегом
  `with_lx_command`; для MVP не обязателен — TUI живёт на задержках и выбранной
  ноде.

В TUI: список нод с задержками, стратегия и размер пула, «протестировать всё»,
ручной выбор ноды (selector поверх группы), предупреждение при деградации.

## 8. Сеть, права, файлы

Режимы: `tun` (весь трафик, root + CAP_NET_ADMIN) и `proxy` (только
mixed/http/socks порты, можно без TUN). TUN — основной; при `auto_route`
sing-tun сам прописывает системному резолверу TUN-линк (`resolvectl dns/domain
~.`), поэтому все системные запросы идут через ядро: это делает осмысленными
пер-правильные семейства адресов (`ipv4_only` у direct-ответов гасит AAAA,
иначе приложения получают v6 от DNS провайдера мимо ядра и падают на direct
без IPv6-маршрута). Правило `hijack-dns` ловит оставшиеся udp/tcp:53.

MVP — Linux x86_64 (Arch/deb/rpm), статический демон (`CGO_ENABLED=0`); ядра —
готовые релизы под linux/amd64 (arm64 позже, манифест уже per-arch).

`forkboxd` — root под systemd с ужесточением: `NoNewPrivileges=yes`,
`ProtectSystem=strict`, `ProtectHome=yes`, `PrivateTmp=yes`,
`ReadWritePaths=/run/forkbox /var/lib/forkbox`, `LimitNOFILE=65535`,
`Restart=on-failure`, `RestartSec=2`, `Type=notify`. Ядро — дочерний процесс
демона, наследует привилегии; альтернатива без root (ambient caps) — после MVP.

| Путь | Что |
|---|---|
| `/etc/forkbox/profiles/<name>.yaml` | профили (0640 root:forkbox) |
| `/var/lib/forkbox/state.yaml` | активный профиль, применённая ревизия, ядро |
| `/var/lib/forkbox/cores/` | скачанные ядра по версиям + `current`; `custom/<name>/<name>` — url-ядра |
| `/var/lib/forkbox/custom-cores.yaml` | определения пользовательских ядер (0600) |
| `/var/lib/forkbox/cache/` | тела подписок (последний удачный ответ), `last-good.json` |
| `/var/lib/forkbox/rule-sets/` | скачанные SRS: `<id>.srs`, общие для профилей |
| `/run/forkbox/control.sock` | Control API |
| `/run/forkbox/cores/<name>/config.json` | конфиг запущенного ядра (0600) |

Секреты: profile и кэш 0600/0640, в API и логах маскируются; URL подписок с
токенами не попадают в journal (только `id` и хост). Смена файлов — только
демоном, атомарно (temp + rename).

Скачивание подписок и SRS не должно уходить в TUN: демон биндит сокет к
физическому интерфейсу default route (`SO_BINDTODEVICE`) и только при неудаче
идёт через локальный mixed-порт. Иначе классическая петля «список качается
через VPN, который ещё не поднялся».

## 9. Репозиторий

```
forkbox/
├── cmd/forkbox-cli/      # CLI (cobra): команды, скрипты, config gen
├── cmd/forkbox/          # TUI (bubbletea), без cobra
├── cmd/forkboxd/         # демон
├── internal/api/       # типы, unix-сервер, клиент, SSE
├── internal/profile/   # схемы, дефолты, валидация, миграции, ревизии
├── internal/state/     # активный профиль, applied revision, атомарные записи
├── internal/core/      # Adapter, Caps, манифест, installer, runner
│   ├── singbox/        # рендерер семейства sing-box (lx/upstream/hiddify)
│   ├── xray/           # рендерер + gRPC-статистика
│   └── clash/          # клиент clash API (трафик, задержки, соединения)
├── internal/configgen/ # профиль → Adapter.Render → config (общая обвязка)
├── internal/subscription/ # fetch, кэш, парсеры (порт parse-subscription)
├── internal/routing/   # типы правил, пресеты, компиляция в config
├── internal/geo/       # каталог стран/категорий, загрузчик SRS
├── internal/engine/    # менеджер процесса ядра: start/stop/rollback/health
├── internal/tui/       # bubbletea: status, profiles, nodes, groups, cores, logs
├── contrib/systemd/forkbox.service
├── docs/architecture.md
├── parse-subscription  # python-эталон для golden-тестов (потом в testdata)
└── go.work
```

Демон **не импортирует** код ядра: только JSON-схемы, процесс и API ядра.
Зависимости: `forkbox-cli` — `spf13/cobra`, `gopkg.in/yaml.v3`; `forkbox` —
`charmbracelet/bubbletea` (+ `bubbles`, `lipgloss`). БД нет: profile + кэш
подписок + установленные ядра.

## 10. Тестирование

- `configgen`/рендереры: golden-тесты (profile → JSON) на каждое ядро, паритет с
  текущим `parse-subscription` для семейства sing-box.
- `subscription`: табличные тесты парсеров (vless/vmess/ss/trojan/hy2/tuic,
  base64/Clash/Xray/sing-box), включая битые ссылки.
- `profiles`: сохранение не трогает ядро; `dirty` считается по ревизии;
  атомарная запись (kill -9); миграции `state.yaml`; удаление активного запрещено.
- `routing`/`geo`: порядок правил и материализация пресетов; отсутствующий SRS
  блокирует `apply`; загрузка через `httptest`, атомарная замена, отказ на битом
  файле, запрет удаления используемого списка.
- `engine`: fake-бинарь (shell) + `httptest` для installer'а (скачивание, sha256,
  path traversal, откат); интерфейс `Engine` для API/TUI.
- `caps`: таблица «стратегия × ядро» — рендер не обещает неподдержанное, warnings
  соответствуют матрице.
- e2e: netns — TUN, HTTP/SOCKS через локальный эхо-сервер; без root — `-short`.
- `go test -race` на api/engine; ядра ставятся из локальных файлов, сеть не нужна.

## 11. Этапы

| Этап | Результат | Критерий готовности |
|---|---|---|
| M0 | `internal/profile`, `internal/configgen`, рендерер sing-box, порт парсеров | golden-тесты совпадают с эталоном на 10+ подписках |
| M1 | `forkboxd` + runner + установка sing-box-lx + один профиль + save/apply + сокет + unit | `forkbox-cli core install sing-box-lx` ставит ядро, `forkbox-cli up` поднимает TUN, падение ядра перезапускается; сохранение настроек не рвёт соединение, `apply` применяет |
| M2 | профили и переключение, подписки, ноды, группы, три стратегии, `/v1/*` + SSE, экран «Ядра» | fastest/round-robin/sticky на 3+ нодах; переключение профиля поднимает его ядро; `dirty` виден в TUI |
| M3 | TUI: редакторы профиля, маршрутизации, инбаундов, DNS, geo-каталог, логи | всё из M1–M2 и загрузка списков делаются из TUI без CLI |
| M4 | второе ядро (sing-box upstream) через тот же контракт; деградация стратегий | смена ядра из TUI без правки кода, warnings корректны |
| M5 | xray (экспериментально), откат, маскировка, пакеты | смена ядра не ломает профиль; упавший конфиг откатывается |

## 12. Решения и открытые вопросы

Закрыто: MVP — Linux x86_64; лицензия клиента — MIT; несколько профилей с
переключением; стратегии — fastest, round-robin, sticky (+ failover, где ядро
умеет); ядро сменное, по умолчанию sing-box-lx; сохранение настроек не
применяется само — только явный `apply`/рестарт; маршрутизация — пресеты +
geo-списки, скачивание по кнопке.

Открыто:

1. Xray реально нужен аудитории или хватит семейства sing-box? Он тянет второй
   рендерер + gRPC-статистику + вечную деградацию стратегий.
2. Автообновление ядер: только кнопкой или ещё при старте демона (риск: подмена
   бинаря, который работает от root).
3. Подпись манифеста (minisign/cosign) сразу или после MVP; sha256 из того же
   GitHub-релиза — слабая защита от компромата аккаунта.
4. Продуктовое имя: бинари зафиксированы (`forkbox` — TUI, `forkbox-cli` — CLI,
   `forkboxd` — демон), но `L×Box` (Android) уже существует; оставляем или
   переименовываем продукт целиком.

## 13. Опыт sing-box-launcher

Соседний проект того же автора (GPL-3.0, GUI, Windows/macOS/Linux) — проверенный
набор решений вокруг того же ядра и того же форка. Берём идеи, не код.

Полезное для FORKBOX:

- **Профили под цель** — у них профиль на каждую машину/движок; у нас профиль —
  пользовательский конфиг (work/home) со своим ядром.
- **ParserConfig** — фильтры подписки, «свернуть подписку в группу» одним
  переключателем, кэш последнего удачного тела при падении провайдера.
- **Заголовки панелей** — `X-Hwid`/`X-Hwid-Limit`, `Subscription-Userinfo`,
  `profile-update-interval`; HWID случайный на установку. Нужно для Marzban,
  Remnawave и подобных.
- **Directions** — правило ссылается на именованную цель, а не на тег ноды,
  который провайдер перегенерирует. У нас это уже решают стабильные теги групп.
- **Пресеты правил** с чекбоксами (private, ads, ru-direct, torrent) и SRS —
  материализуются в правила профиля.
- **SRS по кнопке** — локальный кэш, проверка размера, обновление только по
  действию пользователя и не через ещё не поднятый VPN.
- **Сохранение ≠ применение**, атомарные записи, версионирование состояния,
  `/debug/snapshot` для багрепортов — совпадает с §5.1.
- **Наблюдение**: счётчики срабатываний правил (`GetRules` у lx), три потока
  логов (демон / ядро / API), диагностика URL и STUN. Профилировщик трафика по
  процессам — позже.
- **Надзор за ядром**: 3 попытки, окно стабильности 180 с, сброс счётчика после
  стабильной работы — берём как есть.
- **Два движка за одним швом** (спавн + daemon-gRPC) подтверждают наш Adapter:
  daemon-движок можно добавить позже без смены API.

Не берём: GUI и трей, Windows/macOS, удалённый флот по mTLS, self-update
лаунчера, автоприменение подписок.

## 14. Лицензия

Код FORKBOX (демон, CLI, TUI, схемы, документация) — **MIT**, файл `LICENSE`.
Ядра — отдельные процессы со своими лицензиями: sing-box, sing-box-lx и
hiddify-sing-box — GPL-3.0, Xray-core — MPL-2.0. Демон их не линкует, только
запускает и общается через конфиг и API, поэтому MIT клиента сохраняется
(не юридическая консультация). Ядра качаются с релизов по кнопке; если ядро
кладётся в один пакет с клиентом, к пакету прикладываются уведомления и исходники
по GPL — проще этого избегать. Список — `THIRD_PARTY_NOTICES.md`; сами SRS и
geo-базы несут лицензии источников, они там же.

## 15. Ссылки

- sing-box — https://sing-box.sagernet.org
- sing-box-lx — https://github.com/Leadaxe/sing-box-lx
  (`docs-lx/lx-urltest.md`, `lx-observability.md`, `lx-config.md`)
- L×Box (Android на том же ядре) — https://github.com/Leadaxe/LxBox
- sing-box-launcher (идеи и UX) — https://github.com/Leadaxe/singbox-launcher,
  `docs/ParserConfig.md`, `docs/API.md`, `docs/ARCHITECTURE.md`
- hiddify-sing-box — https://github.com/hiddify/hiddify-sing-box,
  балансер: https://hiddify.com/core/features/groups/balancer/
- Xray-core — https://xtls.github.io (routing/balancer, tun inbound, api/stats)