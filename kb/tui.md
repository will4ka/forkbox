# tui

- FACT: internal/tui — Bubble Tea-клиент только поверх Control API: шов `API` в api.go (реализация NewClientAPI(*api.Client)), fake с записью вызовов в fake.go, Model в model.go, клавиши в keys.go, рендер в view.go.
- FACT: интерфейс на английском (требование юзера), 8 вкладок 0..7 — Status, Nodes, Groups, Profiles, Subscriptions, Cores, Logs, Connections; клавиши 1–8/[ ] переключают; на экране Логов `l` циклит источник (all/daemon/core/api), 1–8 там больше не фильтр.
- FACT: имена вкладок и тексты в табах — tabTitles в model.go; золотые снимки лежат в internal/tui/testdata/golden/tab_N.golden, обновление `go test ./internal/tui -run TestGoldenScreens -update`.
- FACT: View детерминирован: время берётся из Options.Now (по умолчанию time.Now), поэтому длительности соединений в goldens фиксированы — internal/tui/model.go Options.
- FACT: SSE-конвейер: cmdStartSSE запускает одну горутину на соединение и отдаёт события через канал evCh; waitSSE конвертирует в sseMsg/sseErrMsg/sseClosedMsg; sseClosedMsg планирует reconnect с задержкой 1s→2s→…→8s.
- FACT: api.Client.Events сам ретраит 500ms..8s, но TUI дополнительно владеет переподключением, чтобы показывать sseClosedMsg и задержку в состоянии.
- FACT: POST /v1/groups/{group}/select принимает тело {"name": tag} — internal/daemonhttp/handler.go groupSelect.
- FACT: GET /v1/logs принимает n, source=csv и follow=1; TUI при входе на вкладку Логи грузит backlog n=500 без source — internal/daemonhttp/handler.go logs.
- FACT: прогресс ядер в карточках берётся из SSE progress (JobProgress.Progress.ID = имя ядра) или Job.Progress; доля = Downloaded/Total, Done → 100%.
- FACT: «Settings» = редактор активного профиля (mode/inbounds/DNS/routing/стратегии групп), открывается `,` или `e`; форма — form.go (поля fText/fSelect/fToggle/fAction/fInfo), ctrl+s → Normalize/Canonical/Validate/SaveProfile с If-Match, 409 → текст в форме, `r` перечитывает — keys.go openSettings.
- FACT: подписки — отдельная вкладка 5 (cmdSubs в model.go, tabHints в keymap.go): a добавить URL, u обновить, x удалить; ручные ноды — Nodes `a`.
- FACT: переключение ядра = Cores `enter` («Use for profile») пишет поле core профиля и делает save+apply; `d` — ядро по умолчанию для новых профилей; `i` install, `u` update, `x` remove version — keys.go.
- FACT: overlay() в theme.go приглушает фон (dim, [2m, цвета фона вырезаются sgrRe), чтобы диалог/справка читались как единственный живой слой; TestNoRoundedCorners в tui_test.go охраняет отсутствие ╭╮╰╯.
- FACT: живой pty-прогон: /home/will/.hermes/cache/scratch/fk/tui_smoke2.py (venv fk/pv с pyte, снимки экрана по времени), сценарии full 120x40 / small 100x30, проверки: кириллица 0, закругления 0, переполнение 0, panic 0 — снимки в fk/smoke/*.txt.
- TODO: визуализация выбора версии ядра для X ограничена current/последней установленной — отдельного курсора версий нет.
