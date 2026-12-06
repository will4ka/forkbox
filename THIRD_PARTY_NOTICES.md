# Сторонние компоненты и лицензии

Код FORKLIENT (демон, CLI, TUI, схемы, документация) распространяется по
лицензии MIT — см. [LICENSE](LICENSE).

## Ядра

Ядра не линкуются с клиентом: демон запускает их как отдельные процессы и
общается только через конфиг, командную строку и API ядра. Ядра скачиваются по
явному действию пользователя (`forklient-cli core install ...`) и не входят в пакет
клиента.

| Ядро | Лицензия | Источник |
|---|---|---|
| sing-box | GPL-3.0 | https://github.com/SagerNet/sing-box |
| sing-box-lx | GPL-3.0 | https://github.com/Leadaxe/sing-box-lx |
| hiddify-sing-box | GPL-3.0 | https://github.com/hiddify/hiddify-sing-box |
| Xray-core | MPL-2.0 | https://github.com/XTLS/Xray-core |

## Rule-sets и geo-данные

SRS-файлы скачиваются отдельно и несут лицензии своих источников.

| Компонент | Лицензия | Источник |
|---|---|---|
| SagerNet/sing-geoip (код) | GPL-3.0 | https://github.com/SagerNet/sing-geoip |
| GeoIP-данные (GeoLite2) | CC BY-SA 4.0 (MaxMind) | https://www.maxmind.com/en/geolite2/eula |
| SagerNet/sing-geosite (код) | GPL-3.0 | https://github.com/SagerNet/sing-geosite |
| v2fly/domain-list-community (источник geosite) | MIT | https://github.com/v2fly/domain-list-community |
| iso-codes (русские названия стран) | LGPL-2.1 | https://salsa.debian.org/iso-codes-team/iso-codes |

Уточнение по проверке: в репозиториях `SagerNet/sing-geoip` и
`SagerNet/sing-geosite` файл `LICENSE` — GNU GPL v3 (проверено по raw-файлу
`main/LICENSE`); отдельного README с лицензией данных там нет. Сами GeoIP-базы
собраны из GeoLite2 MaxMind и распространяются на условиях CC BY-SA 4.0 с
обязательной атрибуцией; geosite-данные — из v2fly/domain-list-community (MIT)
и аналогичных списков, атрибуция сохраняется в метаданных SRS.

## Оговорка

Это не юридическая консультация. Ядра под GPL-3.0/MPL-2.0 не бандлятся в пакет
клиента: если ядро всё же кладётся в один пакет, к пакету нужно приложить
уведомления, текст лицензии и предложение исходников, как требует GPL. Проще
держать ядра внешними и скачивать по кнопке.
