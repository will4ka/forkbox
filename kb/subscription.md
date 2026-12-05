# subscription + netdial — парсеры, форматы, фильтры, fetch, netdial

FACT: пакет internal/subscription: ParseLink(raw string) (Node, error); ParseBody(body []byte) (nodes []Node, warnings []string, err error); ApplyFilter(nodes []Node, include, exclude []string) ([]Node, error); AssignTags(nodes []Node, reserved map[string]bool); RedactURL(raw string) string; ErrNoNodes.
FACT: Fetcher.Fetch(ctx, id, url, hwid string, include, exclude []string) (*Result, error); Result{Nodes, Warnings, Body, Header, UserInfo, FetchedAt, FromCache}; UserInfo{Upload, Download, Total int64, Expire time.Time}.
FACT: пакет internal/netdial: DefaultRouteInterface() string (наименьшая Metric из /proc/net/route, Destination 00000000); BindDialer(iface) func(ctx,network,addr)(net.Conn,error) через SO_BINDTODEVICE; NewClient(Options{BindInterface string, Timeout time.Duration}) *http.Client; ProxyClient(url string, timeout time.Duration) (*http.Client, error).
FACT: ParseLink кладёт в Node.Outbound ключи type/tag(пустой)/server/server_port и никогда не печатает Raw в ошибках — только схему и причину; AssignTags синхронизирует Outbound["tag"] с Tag.
FACT: ss поддерживает 3 формата (userinfo-b64, всё-b64, plain method:pass@host:port); plugin= → ошибка "unsupported shadowsocks plugin", секрет в текст не попадает.
FACT: ParseBody определяет формат: JSON ({/[), base64 (декод содержит ://), Clash (подстрока "proxies:"), иначе raw; битые строки → warning; 0 нод → ErrNoNodes.
FACT: Fetch шлёт User-Agent forklient/0.1.0 sing-box, Accept */*, X-Hwid (auto → HWIDFile 0600, 32 hex); лимит тела 16 MiB; кэш <CacheDir>/<id>.body + .json пишется атомарно; Fallback только при ошибке соединения, не при HTTP-статусе.
FACT: golden-паритет: testdata/legacy/in-01..12.txt + golden-0..11.json, генератор gen_golden.py грузит файл parse-subscription через SourceFileLoader (у файла нет .py); TestLegacyParity сравнивает server/server_port/uuid/password/method/security/alter_id/tls/transport/tag.
DEAD: python-эталон b64decode требует padding — ss userinfo в base64url без "=" эталон не парсит; в in-08/in-10 padding оставлен намеренно.
DEAD: spec_from_file_location не работает для файла без расширения .py — нужен importlib.machinery.SourceFileLoader.
FACT: netdial-тест BindDialer("lo") выполняется только при euid==0, иначе t.Skip; SO_BINDTODEVICE требует CAP_NET_RAW.
TODO: configgen должен передавать в AssignTags полный reserved-набор (direct/block/группы/<группа>-auto/DNS); сейчас Fetch резервирует только direct и block.
