# tui

- FACT: internal/tui — Bubble Tea-клиент только поверх Control API: шов `API` в api.go (реализация NewClientAPI(*api.Client)), fake с записью вызовов в fake.go, Model в model.go, клавиши в keys.go, рендер в view.go.
- FACT: вкладки 0..6 — Статус, Ноды, Группы, Профили, Ядра, Логи, Соединения; 1–7/[ ] переключают, на экране Логов 1–4 = фильтр источников (все/daemon/core/api).
- FACT: имена вкладок и тексты в табах — tabTitles в model.go; золотые снимки лежат в internal/tui/testdata/golden/tab_N.golden, обновление `go test ./internal/tui -run TestGoldenScreens -update`.
- FACT: View детерминирован: время берётся из Options.Now (по умолчанию time.Now), поэтому длительности соединений в goldens фиксированы — internal/tui/model.go Options.
- FACT: SSE-конвейер: cmdStartSSE запускает одну горутину на соединение и отдаёт события через канал evCh; waitSSE конвертирует в sseMsg/sseErrMsg/sseClosedMsg; sseClosedMsg планирует reconnect с задержкой 1s→2s→…→8s.
- FACT: api.Client.Events сам ретраит 500ms..8s, но TUI дополнительно владеет переподключением, чтобы показывать sseClosedMsg и задержку в состоянии.
- FACT: POST /v1/groups/{group}/select принимает тело {"name": tag} — internal/daemonhttp/handler.go groupSelect.
- FACT: GET /v1/logs принимает n, source=csv и follow=1; TUI при входе на вкладку Логи грузит backlog n=500 без source — internal/daemonhttp/handler.go logs.
- FACT: прогресс ядер в карточках берётся из SSE progress (JobProgress.Progress.ID = имя ядра) или Job.Progress; доля = Downloaded/Total, Done → 100%.
- TODO: визуализация выбора версии ядра для X ограничена current/последней установленной — отдельного курсора версий нет.
