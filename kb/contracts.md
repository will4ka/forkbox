# Контракты FORKLIENT — обязательны для всех агентов

FACT: module path `forklient`, один go.mod в корне (~/code/forklient/go.mod), Go 1.27, CGO запрещён (CGO_ENABLED=0).
FACT: каркас-типы менять нельзя (только добавлять новые файлы рядом): internal/paths/paths.go, internal/profile/types.go, internal/routing/types.go, internal/core/adapter.go, internal/subscription/node.go.
FACT: upstream sing-box v1.14.7 clash API слушает только TCP (experimental/clashapi/server.go:162) → в рендере `experimental.clash_api.external_controller` = RenderInput.ClashListen, `secret` = RenderInput.ClashSecret; без secret внешний порт не открывается.
FACT: актуальные релизы (GitHub API, 2026-12-06): Leadaxe/sing-box-lx v1.14.7-lx.48 (asset `sing-box-1.14.7-lx.48-linux-amd64.tar.gz`, binary `sing-box`); SagerNet/sing-box v1.14.7 (`sing-box-1.14.7-linux-amd64.tar.gz`, `sing-box`); hiddify/hiddify-sing-box v1.13.0.h5 (`sing-box-1.13.0.h5-linux-amd64.tar.gz`); XTLS/Xray-core v26.11.9 (`Xray-linux-64.zip`, `xray`). Полный sha256 лежит в поле `digest` ассета у GitHub API (`/repos/<repo>/releases/tags/<tag>`).
FACT: система: Go 1.27.4, /usr/sbin/xray и /usr/sbin/hiddify установлены, sing-box нет; python3 есть; эталон парсеров — /home/will/code/test/vpn_rofls/parse-subscription (копировать в testdata, не править оригинал).
RULE: импорты: routing и geo не импортируют profile; profile импортирует routing; core импортирует profile и subscription; subscription и netdial ни от кого из internal не зависят.
RULE: members группы: `sub:<id>` — ноды подписки после фильтра; `manual:<name>` — ручная нода; иной тег — вложенная группа. Подписка с `fold: group` даёт outbound-группу-зонтик с тегом = id подписки (стратегия fastest, test как у дефолта), и тогда `sub:<id>` в members разворачивается ровно в один тег `<id>`; с `fold: ""` — в отдельные ноды. Зонтик создаётся всегда, если fold: group (ноды доступны для ручного выбора).
RULE: reserved-теги: direct, block, теги всех групп (включая зонтики), теги DNS-серверов. Тег ноды при коллизии с reserved или другой нодой получает суффикс " (2)", " (3)"…; реестр выданных тегов ведётся (баг sanitize_tag эталона).
RULE: ревизия сборки = sha256(канонический YAML профиля + sorted(sub id + тело последнего удачного ответа) + "<core>@<version>").
RULE: state.yaml: {active_profile, applied_revision, core, core_version, updated_at}.
RULE: SRS лежат в `<DataDir>/rule-sets/<id>.srs`; id = `geoip-<cc>` | `geosite-<tag>` | кастомный из `profile.rule_sets`. URL: `https://raw.githubusercontent.com/SagerNet/sing-geosite/rule-set/geosite-<tag>.srs`, `https://raw.githubusercontent.com/SagerNet/sing-geoip/rule-set/geoip-<cc>.srs`. В конфиге ядра — `type: local`, `path` — абсолютный путь.
RULE: сохранение ≠ применение: PUT профиля только пишет файл; применяет только POST /v1/apply.
RULE: секреты (uuid/password/URI нод и подписок) не попадают в API и логи; URL подписок в логах — только id и хост.
RULE: язык: идентификаторы, ошибки, комментарии — английский; человекочитаемый вывод CLI и тексты TUI — русский.
RULE: go.mod/go.sum не трогать, `go mod tidy` не запускать (зависимости уже прописаны; tidy удалит чужие).
RULE: git: коммит только своих путей: `git add <свои пути> && git commit -m "<msg>" -- <свои пути>`; при `index.lock` — подождать 3 с и повторить.
