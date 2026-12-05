# configgen + version

FACT: internal/configgen/nodes.go — `ResolveNodes(p, subNodes)` копирует ноды подписки (Tag="", Source="sub:<id>"), фильтрует через `subscription.ApplyFilter`, ручные ноды — `subscription.ParseLink` (Source="manual:<name>", имя профиля перекрывает имя из ссылки), затем `subscription.AssignTags(nodes, reserved)` (мутирует слайс на месте).
FACT: reserved = {direct, block} ∪ {Group.Tag, Group.Tag+"-auto"} ∪ {id, id+"-auto"} для fold:group подписок ∪ DNS-server tags — internal/configgen/nodes.go:71.
FACT: подписка, которой нет в subNodes (старый кэш), пропускается молча; пустой результат фильтра при наличии `sub:<id>` в members — ошибка "subscription ID has no nodes".
DEAD: `type Build` + `func Build` в одном пакете невозможны (общий namespace Go) — тип результата назван `BuildResult`; функция осталась `Build`.
FACT: Build не считает ревизию (тел подписок у него нет) — Revision(p, bodies, coreName, coreVersion) вызывает демон; поле Revision из результата убрано.
FACT: RedactConfig маскирует ключи uuid/password/private_key/secret/pre_shared_key/psk/token/password_hash (case-insensitive, любая вложенность, включая массивы) и userinfo в URL-значениях; вывод — json.MarshalIndent 2.
FACT: Revision = sha256(profile.Canonical + "\n" + для id в сортировке: id+"\n"+len(body)+"\n"+body+"\n" + core+"@"+version), hex 64.
FACT: internal/version — const Version="0.1.0", UserAgent()="forklient/0.1.0 sing-box".
