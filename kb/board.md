# board

GOAL: FORKLIENT (~/code/forklient) — M0 + M1 + ядро M2 (API/SSE, профили, подписки, ядра): `go build ./... && go test ./...` зелёные, демон проверен локально в proxy-режиме с реальным ядром.
ARCH: docs/architecture.md — закон. Отклонения фиксировать здесь строками FACT.
STATUS: M0 + M1 + ядро M2 готовы: 17 пакетов с тестами (`go build ./... && go vet ./... && go test ./...` зелёные), e2e с реальным sing-box-lx 1.14.7-lx.48 в proxy-режиме пройден. Ветка main, дерево чистое.
WAVE2 (DONE): ae216f9 internal/daemon | 295e2da daemonhttp+forklientd | f62b886 cli | cb78ba0 tui | 320148c tui без закруглений | e2e-фиксы f878032, 521732f, 9c3bfcd, 5b864b7, 53ce980, abf9804 | 5bd4022 go mod tidy.
CHECK (e2e, подтверждено вживую): apply → реальный трафик через managed sing-box-lx; down/up (без перерендера config.json)/restart; restore после SIGTERM; ETag-конфликт 409; dirty-флаг; подписки (кэш, загрузка при apply); секреты — 0 утечек в debug snapshot и /v1/config/runtime; SSE, jobs, logs; TUI на pty — 8 вкладок, английский, квадратные маркеры, 0 закруглений.
TUI-REDESIGN (DONE): 4d9c519 scaffold (theme/keymap/tables/form, api DoWith) | 56badd3 view layer | b97e809 flows (settings/profiles/subscriptions/cores) | merge 42cec6e; живой pty-smoke подтверждён (fk/tui_smoke2.py), ключи — kb/tui.md.
FACT: имена — только forklient (требование юзера): forklientd, forklient-cli, forklient; /etc/forklient, /var/lib/forklient, /run/forklient; forklient.service, группа forklient, $FORKLIENT_SOCKET, URL-хост сокета http://forklient. Слово lxbox в репо запрещено; единственное исключение — внешнее Android-приложение L×Box (docs/architecture.md, ссылка на github Leadaxe/LxBox).
FACT: установка: `sudo make install` = 3 бинаря в /usr/bin, contrib/systemd/forklient.service в /usr/lib/systemd/system, sysusers.d/forklient.conf (группа forklient — применяет systemd-sysusers при установке в реальный root, не при DESTDIR), docs в /usr/share/doc/forklient; затем `sudo systemctl enable --now forklient` и `usermod -aG forklient`.
FACT: юнит проверен user-менеджером (tmp copy с ProtectHome вырезанным): Type=notify → active по READY=1, kill -9 → рестарт Restart=on-failure, stop → чисто; ProtectHome=yes в user-менеджере скрывает /run/user (там бинарь), для системного юнита с /usr/bin несущественно.
FACT: engine запускает ядро с cwd = каталог конфига ядра, поэтому forklientd приводит --config-dir/--data-dir/--run-dir к абсолютным путям (cmd/forklientd/main.go): иначе относительный путь к бинарю ядра не находится.
FACT: restore рендерит активный профиль ДО старта ядра и присваивает lastBuild/lastInput сразу после (daemon.go: derivedFor) — API опрашивается, как только ядро сообщает running. При несовпадении ревизии профиля с применённой — лог «restore: profile … changed», ноды пусты до apply.
FACT: в окружении терминала Hermes заданы HTTP(S)_PROXY и NO_PROXY=localhost,127.0.0.1,::1 — проверка локального прокси curl'ом только с `--noproxy ""`, иначе ложный 200 без слушателя.
FACT: `pgrep/pkill -f` с паттерном из собственной команды матчит оболочку самого агента — искать процессы по `pgrep -x <имя>` или PID.
FACT: правило дизайна TUI (прямые углы, NormalBorder, маркер ■ без ● и «пилюль») — kb/contracts.md:30.
TODO: README привести к фактическим командам CLI; xray-адаптер остаётся за рамками (unsupported).
