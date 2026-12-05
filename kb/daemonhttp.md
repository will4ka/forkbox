# daemonhttp + lxboxd (D2)

## Состояние
FACT: internal/daemonhttp/handler.go — Handler(svc) на http.ServeMux (Go 1.22 method+path patterns); pattern(method, tmpl, vars...) в handler.go:46 переводит api.Path* «%s» в «{name}» — handler.go:54-104 регистрирует все маршруты §6.
FACT: ETag ставится как strconv.Quote(doc.ETag) в setETag (handler.go:166); входящий If-Match чистится от кавычек в ifMatch (handler.go:161) и уходит в svc.SaveProfile/SaveActiveProfile как ifMatch.
FACT: bodyYAML (handler.go:118) при Content-Type application/json декодирует api.ProfileDoc и берёт поле yaml, иначе читает сырое тело; лимит 1 МиБ через http.MaxBytesReader; пустое тело → 400 invalid.
FACT: fail (handler.go:146) берёт api.CodeOf/HTTPStatus; для 5xx пишет svc.AddLog(api.SourceAPI, msg); сообщение ServiceError без Cause.
FACT: GET /v1/logs follow=1 — followLogs (handler.go:584): backlog svc.Logs → кадры id/event/data как в internal/api/events.go (writeLogFrame handler.go:662), затем hub.Subscribe; фильтр по ev.Type==EventLog и source (sourceMatch, по JSON LogEntry); ping каждые 15s.
DEAD: регистрация catch-all "/" → notFound делает недостижимым встроенный 405 ServeMux (любой чужой метод на известный путь даёт JSON 404 not_found). Задача допускала 405 текстом, но 404 JSON выбран сознательно ради единого envelope.
FACT: POST /v1/cores/{name}/install принимает InstallCoreRequest с лимитом тела 300 МиБ (maxCoreBody, handler.go:28).
FACT: GET /v1/config/runtime и /v1/debug/snapshot пишут json.RawMessage как есть (writeRaw) без перекодирования.
FACT: cmd/lxboxd/main.go — флаги, paths.Default с override, RunDir 0750 + chown на --socket-group (user.LookupGroup), flock RunDir/lxboxd.lock LOCK_EX|LOCK_NB («another lxboxd is running»), sd_notify READY=1/STOPPING=1 через unixgram на NOTIFY_SOCKET (main.go:92).
FACT: лог демона — slog TextHandler в stderr + logBridge (main.go:58) дублирует каждую запись в d.AddLog(api.SourceDaemon); остальные AddLog для daemon не вызываются.
FACT: tests internal/daemonhttp — fake api.Service, реальный unix-сокет api.NewServer + api.NewClient; go test -race -count=3 зелёный.
FACT: cmd/lxboxd проверен сборкой в scratch-копии (go.mod + internal/api,paths,version,daemonhttp + stub internal/daemon с полным api.Service): main.go компилируется против контракта api.Service.
FACT: на момент коммита daemonhttp пакет internal/daemon (D1) не собирался (daemon.go/apply.go/profiles.go: d.Status multiple-value in single-value context), поэтому go build ./cmd/lxboxd/ в репо красный вне зоны D2 — перепроверить после сдачи D1.
