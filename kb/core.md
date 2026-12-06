# core — манифест, установщик, runner, engine

FACT: manifest.yaml зашит через //go:embed в internal/core/manifest.go; 4 ядра, платформы linux-amd64/linux-arm64; sha256 взяты из GitHub API asset.digest (формат sha256:HEX), 2026-12-06.
FACT: sing-box-lx v1.14.7-lx.48 amd64 asset sing-box-1.14.7-lx.48-linux-amd64.tar.gz, sha256 970058caee536ccf6203b4a9dcaede68908f831db481db1492e05bc0971667bf, size 31193454; arm64 9f77f5c578d0f1b6412d1e80a7287e1a3266faa4b075aff2d1d20549156e8876, 28488851.
FACT: внутри lx-архива (amd64) плоско: sing-box, LICENSE, README.md (без каталога-обёртки); бинарь amd64 реально запущен: первая строка `sing-box version 1.14.7-lx.48`, далее Environment: go1.26.11 linux/amd64, Tags: with_gvisor,…,with_xhttp,with_awg,with_lx_command,with_lxd,with_lx_chain,with_trusttunnel,with_lx_impair; CGO: enabled (у форка), Platform: linux-amd64.
FACT: upstream SagerNet/sing-box v1.14.7 amd64 asset sing-box-1.14.7-linux-amd64.tar.gz, sha256 f75e976ec0159c7d4734708d66247303a3f5c923614aa37c5764bfd82e57b97a, size 32006206; arm64 281d1ac13395622b14c79db146403fdae6d16b1eb7ac421dfbc29e55a6e0d54a, 29416390.
FACT: внутри upstream-архива каталог sing-box-1.14.7-linux-amd64/ с sing-box, LICENSE, libcronet.so; `sing-box version` печатает `sing-box version 1.14.7` (Environment go1.26.11 linux/amd64, CGO: disabled).
FACT: hiddify/hiddify-sing-box v1.13.0.h5 amd64 asset sing-box-1.13.0.h5-linux-amd64.tar.gz, sha256 e6d6ce960f964a247edd47adf0f50d466e7eebcb5e8c1fad566035079a035956, size 28165938; arm64 e0335de55ccdcc1b5ca19282e63e06353baa90a2ecd5c72f3d398a0b50b919ee, 25888112.
FACT: внутри hiddify-архива каталог sing-box-1.13.0.h5-linux-amd64/ с бинарём `sing-box` (не hiddify), LICENSE, libcronet.so; вывод `sing-box version 1.13.0.h5` (go1.25.6, CGO: disabled, with_clash_api, with_v2ray_api).
FACT: XTLS/Xray-core v26.11.9 amd64 asset Xray-linux-64.zip, sha256 b651f7e1d9966ee2c1b1ee1bf8b52c72771824d3065dce96bbc8bcc19ed95f82, size 16754078; arm64 Xray-linux-arm64-v8a.zip, sha256 64ed6858982a7f5eb85d88b811089063bd4f17561f4c8f44e0f1dc8e6f6430be, 15231921.
FACT: Xray-zip содержит xray, LICENSE, README.md, geoip.dat, geosite.dat; `xray version` первая строка `Xray 26.11.9 (Xray, Penetrates Everything.) 676eaf6 (go1.27.3 linux/amd64)` → ParseCoreVersion берёт 26.11.9.
FACT: для всех четырёх ядер version-команда — аргумент `version` без дефисов (не `--version`).
FACT: Installer переписывает только regular file с base-именем manifest.binary: LICENSE/README/libcronet.so/geo*.dat не извлекаются; tar TypeSymlink/TypeLink и zip symlink на binary — отказ; entry с `..`/абсолютным путём — отказ на любом entry.
FACT: GC оставляет current + самый свежий по mtime другой каталог версии; .tmp/.new-*/.old-* скрытые и не считаются версиями.
FACT: engine.Apply порядок: Render → ad.Render → CoreRunDir/name/config.new.json(0600) → ad.Check → saveLastGood(cache/last-good.json c base64 config) → Stop → rename config.json → Start; провал старта → последний last-good пишется в config.json → Start → State Degraded + RolledBack.
FACT: readiness без портов = процесс жив 700ms; с портами — TCP dial 127.0.0.1:<first enabled> каждые 100ms до ReadyTimeout; health — 3 подряд неудачи dial → SIGKILL группе, дальше supervision как unplanned exit.
FACT: backoff 1s<<attempts (2,4,8s, cap 8s); attempts сбрасывается в 1, если процесс прожил > StableWindow; attempts > MaxRestarts → Degraded, LastError `core exited N times`.
HYP: Xray arm64-архив содержит тот же набор файлов, что amd64 (скачан только amd64) — проверить при надобности.
TODO: Status.CoreVersion пока не заполняется (engine не знает версию бинаря); заполнить из state.yaml/installer при интеграции с демоном.
DEAD: upstream tar.gz amd64 при распаковке GNU tar ругнулся `Unexpected EOF in archive` в конце, но sha256 совпал с digest и бинарь извлёкся полностью — не считать признаком битого ассета.

## Пользовательские ядра (custom cores)

FACT: определения хранятся в `/var/lib/forkbox/custom-cores.yaml` (DataDir, режим 0600, атомарная запись temp+rename): `version: 1` + список `cores` с полями name, title, renderer, source (path|url), path, url, sha256, version_args; реализация — internal/daemon/custom.go.
FACT: рендерер — id существующего адаптера из registry (`sing-box`, `sing-box-lx`, `hiddify-sing-box`, `xray`); daemon.adapterFor(name) сначала ищет адаптер по имени, затем берёт `d.adapters[def.Renderer]`, поэтому custom-ядро можно указать в профиле и сделать DefaultCore.
FACT: бинарь: source path — сам файл (проверка absolute + regular + executable на PUT), без установки; source url — `/var/lib/forkbox/cores/custom/<name>/<name>`, ставится job'ом POST /v1/cores/{name}/install (скачивание, sha256 при наличии, chmod 0755), update перекачивает; для path-ядра install/update → 409 conflict.
FACT: версия читается запуском бинаря с version_args (по умолчанию `-v`) через core.ParseCoreVersion; engineFor берёт бинарь из daemon.coreBinary (custom → path/скачанный файл, иначе inst.Binary).
FACT: DELETE /v1/cores/custom/{name} удаляет определение, каталог cores/custom/<name> и сбрасывает DefaultCore, если он указывал на это ядро.
FACT: тесты internal/daemon/custom_test.go — path-ядро (версия, adapterFor, default, 409 на install/update, удаление), таблица валидации (имя, рендерер, относительный path, не-http url, sha256, коллизия с манифестом) и url-установка через httptest (sha256 ok, update, неверная сумма → job error без файла).