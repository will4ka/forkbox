# Контракты пакетов FORKLIENT

- contracts.md — module path, границы импортов, теги/reserved, members/fold, ревизия, SRS, правила git и языка. Читать всем.
- board.md — цель, статус волн, кто что делает.
- clash.md — internal/core/clash: клиент clash API (version, proxies+history, delay/urltest, select, connections), ErrUnavailable/*APIError, экранирование тегов, тесты.
- profile.md — пакеты internal/profile + internal/state: API, дефолты, overlay-загрузка, валидация, канонический вид, атомарная запись.
- core.md — internal/core (манифест ядер с реальными sha256, installer, runner) и internal/engine (apply+rollback, supervision, readiness, health).
- subscription.md — internal/subscription + internal/netdial: ParseLink/ParseBody/ApplyFilter/AssignTags/RedactURL, Fetch+кэш, golden-паритет с python-эталоном.
- api.md — internal/api: DTO всех эндпоинтов §6, unix-сервер с SO_PEERCRED, клиент с generics, SSE-хаб и SSE-клиент.
- packaging.md — systemd unit + sysusers, Makefile (VERSION, цели), README, THIRD_PARTY_NOTICES, CI; пути установки и лицензии ядер.
- routing.md — пакеты internal/routing (правила, пресеты, validate, compile) и internal/geo (каталог 249 стран/15 категорий, SRS downloader): API, теги sing-geosite/geoip, magic SRS, URL.
- configgen.md — internal/configgen (ResolveNodes, Build→BuildResult, Revision, RedactConfig) + internal/version (Version/UserAgent): reserved-теги, ревизия сборки, redaction.
- singbox.md — internal/core/singbox: единый рендерер lx/upstream/hiddify (Caps-гейты, urltest/balancer поля, golden + check реальными ядрами).
- daemonhttp.md — internal/daemonhttp (маршруты §6 на api.Service, ETag/If-Match, logs follow SSE) + cmd/forklientd (флаги, flock, sd_notify, лог-мост в кольцо демона).
- cli.md — cmd/forklient-cli: cobra-команды и флаги, rawDo для YAML/If-Match, golden-тесты, офлайн config gen.
- tui.md — internal/tui + cmd/forklient: экраны Bubble Tea (7 вкладок), шов API/fake, SSE-переподключение, золотые снимки.
- daemon.md — internal/daemon: реализация api.Service (state/profiles/apply/up/down/restore, engine, runtime poll/nodes/groups/test, subs, geo/rule-sets, cores, jobs/logs/snapshot), тесты с fake-ядром и httptest.
