# profile + state (пакеты config-слоя)

FACT: internal/profile файлы: duration.go, defaults.go, load.go, save.go, validate.go, canonical.go (+тесты); internal/state: state.go, atomic.go (+тест).
FACT: API profile: Default(name) *Profile, Normalize(*Profile), Load(file) (*Profile, error), Parse(data []byte, name, src string) (*Profile, error), Validate(*Profile) error, ValidateName(string) error, Save(file string, *Profile) error, Canonical(*Profile) ([]byte, error), Redacted(*Profile) *Profile; Duration методы UnmarshalYAML/MarshalYAML/UnmarshalJSON/MarshalJSON/String/D.
FACT: API state: Load(file) (*State, error) (нет файла → &State{}), Save(file, *State) error (UpdatedAt=now UTC, 0640, атомарно), (*State).Dirty(rev) bool, WriteFile(file, data, perm) error.
FACT: yaml.v3 сохраняет значения отсутствующих полей при Unmarshal поверх непустой структуры, включая вложенные структуры (inbounds.mixed.port перекрывает только port, tun остаётся дефолтным) — ручной merge через yaml.Node НЕ нужен; проверено TestLoadOverlay (internal/profile/profile_test.go).
FACT: yaml.v3 декодирует `headers: null` в непустую пустую map → Normalize ставит map[string]string{} для DNSServer.Headers, иначе Canonical(Default) != Canonical(Load(Save(Default))).
FACT: Canonical не мутирует аргумент: делает deep copy через json round-trip, затем Normalize + json.Marshal (ключи map сортируются).
FACT: Dirty по спецификации: revision!="" && AppliedRevision != revision, т.е. пустой applied_revision при непустой ревизии = dirty=true.
FACT: Save пишет через state.WriteFile (temp в каталоге профиля → Sync → Chmod 0640 → Rename); невалидный профиль не создаёт и не трогает файл.
DEAD: проверка `ManualNode.URI != ""` в Validate — не добавлял (спека перечисляет только Name непуст/уникален); рендерер сам ругается на пустой URI.
TODO: rendering-агентам — тег группы "proxy" по умолчанию и DNS-серверы proxy-dns/direct-dns приходят из Default; Validate требует, чтобы detour DNS-сервера был "direct" или тегом группы.
Q: нужна ли валидация Routing.Rules[].DNS (тег DNS-сервера) — спека не требует, поле может быть пустым.
