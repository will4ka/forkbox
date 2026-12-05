# internal/core/clash — клиент clash API ядра sing-box

FACT: пакет `forklient/internal/core/clash` — только std, polling, без websocket; файлы client.go + client_test.go — internal/core/clash/client.go:1.
FACT: `New(base, secret)`; http.Client timeout 10s (`DefaultTimeout`); Authorization `Bearer <secret>` только при непустом secret — internal/core/clash/client.go:47.
FACT: не-2xx → `*APIError{Status, Message}`; message берётся из `{"message":...}` либо `{"error":{"message":...}}`, иначе сырое тело/StatusText — internal/core/clash/client.go:104.
FACT: транспортные ошибки (refused/timeout) оборачиваются `%w` в `ErrUnavailable` → errors.Is(err, ErrUnavailable); HTTP-ошибка с message НЕ ErrUnavailable — internal/core/clash/client.go:81.
FACT: Delay — свой бюджет: ctx = timeout + 5s (ядерный timeout уходит в query `timeout` в мс), поэтому дефолтный 10s клиента пробу не режет — internal/core/clash/client.go:194.
FACT: `/proxies/{tag}/delay` может отдать 200 + `{"message":...}` → тоже *APIError (status 200) — internal/core/clash/client.go:214.
FACT: теги/ID экранируются url.PathEscape, `/` → %2F (тег `sub/a b` → `/proxies/sub%2Fa%20b/delay`) — internal/core/clash/client.go:131.
FACT: API: GET /version→version; GET /proxies→proxies map; GET /proxies/TAG/delay?url=&timeout= (мс)→delay; PUT /proxies/GROUP {"name":tag}→204; GET /connections→{downloadTotal,uploadTotal,connections}; DELETE /connections/ID и /connections → 204.
FACT: JSON-теги как в API: `sourceIP`, `destinationIP`, `sourcePort`, `destinationPort` (строки!), `processPath` (поле Process в ConnMeta) — internal/core/clash/client.go:224.
FACT: пустое тело ответа (200, нет JSON) у Connections даёт нулевое значение без ошибки — internal/core/clash/client.go:91.
FACT: тесты: httptest фикстуры реального формата, PUT-body, bearer, экранирование, закрытый порт → ErrUnavailable, 20 горутин под -race — internal/core/clash/client_test.go:1.
FACT: go test -race ./internal/core/clash/... зелёный, gofmt чистый (2026-12-06).
HYP: sing-box v1.14.7 /connections metadata может не иметь `process` (только processPath); если TUI нужен процесс — читать processPath, иначе поле пустое — проверить на живом ядре.
TODO: если понадобится SSE/трафик в реальном времени — это не clash API polling, а отдельный источник (демон считает дельты между опросами).
