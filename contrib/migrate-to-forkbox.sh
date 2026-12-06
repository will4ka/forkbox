#!/bin/sh
# One-shot migration from the old "forklient" install to "forkbox".
# Run AFTER installing the forkbox package:
#   cd ~/code/forkbox && sudo make install && sudo ./contrib/migrate-to-forkbox.sh
# Moves config and data (profiles, downloaded cores, rule-sets, state) to the
# new directories, removes every old file, and starts forkbox.
set -eu

OLD=forklient
NEW=forkbox

[ "$(id -u)" -eq 0 ] || { echo "запустите через sudo" >&2; exit 1; }
command -v "$NEW" >/dev/null 2>&1 || { echo "сначала установите $NEW: sudo make install" >&2; exit 1; }

echo "==> останавливаю старую службу $OLD"
systemctl disable --now "$OLD" 2>/dev/null || true

move_dir() {
    src="$1"; dst="$2"
    [ -d "$src" ] || return 0
    if [ -e "$dst" ]; then
        echo "!! $dst уже существует, переношу только отсутствующие файлы из $src"
        cp -an "$src/." "$dst/" 2>/dev/null || true
    else
        mv "$src" "$dst"
    fi
}

echo "==> переношу /etc и /var/lib"
move_dir "/etc/$OLD" "/etc/$NEW"
move_dir "/var/$OLD" "/var/$NEW"
move_dir "/var/lib/$OLD" "/var/lib/$NEW"

echo "==> обновляю старое имя в конфигурации"
grep -rl "$OLD" "/etc/$NEW" 2>/dev/null | xargs -r sed -i "s/$OLD/$NEW/g"

echo "==> создаю группу $NEW и выдаю права"
systemd-sysusers "/usr/lib/sysusers.d/$NEW.conf"
chown -R "root:$NEW" "/etc/$NEW" "/var/lib/$NEW"
chmod 750 "/var/lib/$NEW"

echo "==> удаляю старые файлы"
rm -f "/usr/bin/$OLD" "/usr/bin/$OLD-cli" "/usr/bin/${OLD}d" \
      "/usr/lib/systemd/system/$OLD.service" "/usr/lib/sysusers.d/$OLD.conf"
rm -rf "/usr/share/doc/$OLD" "/run/$OLD"
groupdel "$OLD" 2>/dev/null || true

if [ -n "${SUDO_USER:-}" ]; then
    usermod -aG "$NEW" "$SUDO_USER"
    if loginctl show-user "$SUDO_USER" -p Linger --value 2>/dev/null | grep -q yes; then
        echo "==> у $SUDO_USER включён linger: графическая сессия не обновит группы сама."
        echo "    Выполните одно из двух (сессия будет закрыта — сохраните работу):"
        echo "      sudo systemctl restart user@$(id -u "$SUDO_USER").service   # или просто перезагрузка"
    else
        echo "==> пользователь $SUDO_USER добавлен в группу $NEW (выйдите из сеанса и войдите снова)"
    fi
fi

echo "==> запускаю $NEW"
systemctl daemon-reload
systemctl enable --now "$NEW"

echo "готово: $OLD полностью заменён на $NEW"
