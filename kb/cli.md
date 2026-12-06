# cmd/forklient-cli

FACT: cmd/forklient-cli — один пакет main; файлы root.go, status.go, nodes.go, profiles.go, subs.go, routing.go, geo.go, logs.go, configgen.go, render.go.
FACT: api.Client кодирует тело только как JSON и не даёт заголовков; YAML-профили CLI шлёт через rawDo (свой unix-диалер, Content-Type application/yaml, If-Match) — root.go.
FACT: в HEAD не было cobra в go.mod; добавлены github.com/spf13/cobra v1.10.1, pflag v1.0.9, mousetrap v1.1.0 (go mod edit + offline build).
FACT: routing-* читают профиль GET /v1/profile или /v1/profiles/{name}, меняют Routing.Rules (routing.Materialize/NewID/Move) и PUT с If-Match = ETag документа; yaml.Marshal(profile).
FACT: routing move принимает ID [ЧИСЛО] либо --up/--down; toggle инвертирует Disabled; rm фильтрует по ID.
FACT: config gen читает подписки из CacheDir/<id>.body (нет файла — предупреждение и пропуск), adapter из singbox.Adapters() по p.Core/--core, SRS проверяются в RuleSetsDir, в конце предупреждение о секретах в stderr.
FACT: waitJob опрашивает GET /v1/jobs/{id} каждые 500ms (jobPollInterval), прогресс — в stderr, ошибка job.Error возвращается как ошибка.
FACT: тесты: golden-снимки render* в cmd/forklient-cli/testdata (go test ./cmd/forklient-cli/ -run TestRender -update), mock api.Server на unix-сокете для waitJob/routing add preset, config gen на временном профиле.
