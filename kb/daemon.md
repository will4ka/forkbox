# internal/daemon — служба forklientd (реализация api.Service)

FACT: пакет internal/daemon — единственная реализация api.Service; статическая проверка в internal/daemon/service_assert.go:6.
FACT: Daemon хранит state под d.mu, сериализует силовые операции d.applyMu; engine event callback вызывает publishState без удержания d.mu (иначе deadlock) — internal/daemon/daemon.go:44, internal/daemon/apply.go:19.
FACT: applyLocked: assemble→missing rule sets→lastInput→engineFor→eng.Apply; state.AppliedRevision не двигается при RolledBack, Running=true сохраняется (degraded виден через engine.Status) — internal/daemon/apply.go:79.
FACT: engineFor кэширует версию бинаря в d.versions и создаёт engine с ReadyTimeout 15s/StopTimeout 5s/StableWindow 180s/MaxRestarts 3/HealthEvery 10s — internal/daemon/apply.go:19.
FACT: Up при совпадении ревизии с applied и наличии config.json запускает core без рендера (mtime config.json не меняется) — internal/daemon/apply.go:158.
FACT: missing rule sets определяются парсингом route.rule_set[].tag из отрендеренного конфига и geo.Downloader.Exists — internal/daemon/build.go:96.
FACT: runtime poll: clash Proxies+Connections, скорости = дельта totals/секунды; nodes/groups публикуются по sha256 изменению JSON — internal/daemon/runtime.go:40.
FACT: Nodes/Groups лениво делают refreshRuntime, если снимок ещё не снят, и копируют карту proxies под мьютексом (иначе гонка с jobs) — internal/daemon/runtime.go:176.
FACT: TestNodes — job с семафором 8, clash.Delay(5s), обновляет rt.proxies[tag].History и rt.nodeErr; все ошибки → JobError — internal/daemon/runtime.go:426.
FACT: подписки: Fetch через копию Fetcher с Fallback = HTTP/SOCKS клиент на mixed/socks/http inbound запущенного ядра; subErr хранит redacted host+причину — internal/daemon/subs.go:245.
FACT: NodeCount кэшируется по mtime+size файла CacheDir/<id>.body; UpdatedAt/UserInfo читаются из <id>.json — internal/daemon/subs.go:116.
FACT: GeoDownload/UpdateRuleSets используют копию geo.Downloader с OnProgress, чтобы избежать гонки общего поля — internal/daemon/geo.go:78.
FACT: DeleteRuleSet проверяет все профили: p.RuleSets и routing.Compile(...).RuleSets; занятый id → conflict — internal/daemon/geo.go:169.
FACT: InstallCore(Data) пишет CoresDir/.tmp/upload-<hex> и вызывает InstallFile, затем удаляет файл; прогресс Install → api.Progress{ID:name,Stage} — internal/daemon/cores.go:87.
FACT: логи — единое кольцо 2000 (daemon+api) + engine.Logs (Source core); Logs() сливает, сортирует по времени и берёт последние n — internal/daemon/debug.go:48.
FACT: Snapshot включает version/status/state/profile(redacted)/subscriptions/runtime_config(redacted)/cores/nodes(без outbound)/logs — internal/daemon/debug.go:113.
FACT: тесты internal/daemon/daemon_test.go: fake-ядро tar.gz (version/check/run), CRASH-маркер для rollback, httptest clash и subscription; 13 кейсов, -race зелёный.
TODO: engine.Status.CoreVersion не заполняется движком — daemon берёт версию из state.yaml/installer (fallback в Status).
