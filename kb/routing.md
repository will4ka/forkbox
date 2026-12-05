# routing + geo

FACT: sing-geosite/sing-geoip ветка `rule-set` хранит SRS в КОРНЕ репозитория, не в каталоге `rule-set/`; https://api.github.com/repos/SagerNet/sing-geosite/contents/rule-set?ref=rule-set даёт 404, список файлов — только через `GET /repos/SagerNet/sing-geosite/git/trees/rule-set?recursive=1` (2015 файлов `geosite-*.srs`).
FACT: URL rule-set: `https://raw.githubusercontent.com/SagerNet/sing-geosite/rule-set/geosite-<tag>.srs` и `https://raw.githubusercontent.com/SagerNet/sing-geoip/rule-set/geoip-<cc>.srs`; код страны в имени файла строго в нижнем регистре (`geoip-RU.srs` → 404, `geoip-ru.srs` → 200).
FACT: SRS начинается с ASCII `SRS` (3 байта), далее zstd (`53 52 53 01 78 da`) — проверено на реальном geoip-ru.srs (/tmp/geoip-ru.srs).
FACT: HEAD geoip-ru/us/de/cn/ir.srs → 200, geoip есть для всех стран.
FACT: geosite-теги стран `geosite-category-<cc>` существуют только для ir, pt, ru, tm (из 2015 файлов); у остальных домены страны — TLD-суффикс с Approx=true.
FACT: точное имя тега ИИ-чатов — `geosite-category-ai-chat-!cn` (файл geosite-category-ai-chat-!cn.srs); есть и `@ads`/`@telemetry` варианты, они не используются.
FACT: /usr/share/iso-codes/json/iso_3166-1.json содержит только английские `name` (ключи: alpha_2, alpha_3, flag, name, numeric), русских названий НЕТ; русское название берётся из country-codes.csv колонки `UNTERM Russian Short`, ccTLD — из колонки `TLD` (первый из `;`-списка). Каталог: 249 стран, 15 категорий.
FACT: geo.Item/Category: каталог индексируется по ID (`geosite-category-ru`, `geoip-ru`, `geoip-telegram`, `geosite-telegram`); tld-страны имеют ID `tld-<cc>`, source=tld, approx=true, tld=<cc> без точки.
FACT: Downloader.Download возвращает по результату на каждый id и joined-ошибку (errors.Join) при любом сбое; старый файл сохраняется при 404/битом magic/переполнении, запись temp → fsync → rename. Лимит по умолчанию 64 МиБ, magic проверяется по первым 3 байтам.
FACT: Compile: Block → `action: reject` (без outbound); tld-страны → domain_suffix `.ru`; geosite → `rule_set`; DNS-правила только при доменных матчерах, geoip-* из DNS rule_set исключаются; RuleSets = все локальные SRS, sorted unique.
TODO: если sing-geosite переименует category-ai-chat-!cn — обновить generator (testdata/gen_catalog.py) и catalog.json.
